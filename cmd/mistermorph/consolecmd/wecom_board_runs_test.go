package consolecmd

import (
	"testing"
	"time"

	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
)

func TestWeComFactoryCanvas(t *testing.T) {
	now := time.Now()
	tr := daemonruntime.TaskTrigger{Source: "canvas", Event: "canvas_action", Ref: "plugin:factory#build"}
	a := daemonruntime.TaskInfo{ID: "test", TopicID: "topic", Task: "Canvas action `build` of plugin `factory`\n\n```json\n{\"repo\":\"example/sample-project\"}\n```", Status: daemonruntime.TaskQueued}
	b := a
	b.Status = daemonruntime.TaskRunning
	b.StartedAt = &now
	run, ok := factoryRunTransition(a, b, tr)
	if !ok || run.repo != "example/sample-project" || run.action != "build" || run.phase != "started" || !run.at.Equal(now) {
		t.Fatal("missing run")
	}
	for _, field := range []string{"chat", "ref", "repeat", "injection"} {
		p, n, trigger := a, b, tr
		switch field {
		case "chat":
			trigger.Source = "ui"
		case "ref":
			trigger.Ref = "plugin:factory#review"
		case "repeat":
			p = n
		case "injection":
			n.Task += " extra"
			p.Task = n.Task
		}
		if _, ok := factoryRunTransition(p, n, trigger); ok {
			t.Fatal(field)
		}
	}
}

func TestWeComFactorySelectedItems(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		action, args string
		count        int
	}{
		{"ship", `{"repo":"example/sample-project","items":["EX1","EX2"]}`, 2},
		{"review", `{"repo":"example/sample-project","reviewer":"reviewer"}`, 0},
		{"build", `{"repo":"example/sample-project","item":"EX1"}`, 1},
		{"ship", `{"repo":"example/sample-project","items":["EX1"],"items":["EX2"]}`, -1},
		{"ship", `{"repo":"example/sample-project","items":["EX1"],"item":"EX2"}`, -1},
		{"ship", `{"repo":"example/sample-project","Repo":"other"}`, -1},
		{"review", `{"repo":"example/sample-project","reviewer":"other"}`, -1},
	} {
		tr := daemonruntime.TaskTrigger{Source: "canvas", Event: "canvas_action", Ref: "plugin:factory#" + tc.action}
		a := daemonruntime.TaskInfo{ID: "run", TopicID: "topic", Task: "Canvas action `" + tc.action + "` of plugin `factory`\n\n```json\n" + tc.args + "\n```", Status: daemonruntime.TaskRunning}
		b := a
		b.Status = daemonruntime.TaskFailed
		b.FinishedAt = &now
		b.Error = "private EX99"
		b.Result = map[string]any{"output": "private EX88"}
		run, ok := factoryRunTransition(a, b, tr)
		if ok != (tc.count >= 0) || ok && (run.phase != "failed" || len(run.items) != tc.count || tc.count > 0 && run.items[0] != "EX1") {
			t.Fatal(tc, run)
		}
	}
}

func TestWeComFactorySchedulerWithoutBoardEdit(t *testing.T) {
	const repo = "example/sample-project"
	const task = "Fixture.\nRUN: ship\nITEMS: auto\nREPO: " + repo + "\nUse $factory:factory."
	const id = "cron:20000101T120000.000000000Z"
	now := time.Now()
	a := daemonruntime.TaskInfo{ID: id, TopicID: daemonruntime.CronTopicID("job-test"), Task: task, Status: daemonruntime.TaskRunning, CreatedAt: now, StartedAt: &now}
	tr := daemonruntime.TaskTrigger{Source: "console", Event: daemonruntime.CronRunTriggerEvent, Ref: daemonruntime.CronRunTriggerRefSchedule, TraceID: id}
	var observed []factoryRun
	store, err := daemonruntime.NewConsoleFileStore(daemonruntime.ConsoleFileStoreOptions{OnTaskUpdate: func(p, n daemonruntime.TaskInfo, tg daemonruntime.TaskTrigger) {
		if run, ok := factoryRunTransition(p, n, tg); ok {
			observed = append(observed, run)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.UpsertWithTrigger(a, tr, "not a routing key"); err != nil {
		t.Fatal(err)
	}
	if err = store.RecordTaskUpdate(id, tr, func(n *daemonruntime.TaskInfo) {
		n.Status = daemonruntime.TaskFailed
		n.Error = "private"
		n.FinishedAt = &now
	}); err != nil {
		t.Fatal(err)
	}
	if len(observed) != 2 || observed[0].phase != "started" || observed[1].phase != "failed" {
		t.Fatal(observed)
	}
	for _, run := range observed {
		if run.repo != repo || run.action != "ship" || len(run.items) != 0 {
			t.Fatal(run)
		}
	}
	for _, bad := range []string{"ui", "event", "topic", "trace", "ref", "duplicate", "fence", "collector", "wrong action", "mixed"} {
		n, tg := a, tr
		switch bad {
		case "ui":
			tg.Source = "ui"
		case "event":
			tg.Event = "chat_submit"
		case "topic":
			n.TopicID = "topic"
		case "trace":
			tg.TraceID = "another-run"
		case "ref":
			tg.Ref = ""
		case "duplicate":
			n.Task += "\nREPO: other/repo"
		case "fence":
			n.Task = "```\n" + task + "\n```"
		case "collector":
			n.Task = "Silent private Factory collector, not a run."
		case "wrong action":
			n.Task = "Use $factory.\nRUN: clean\nREPO: " + repo
		case "mixed":
			n.Task = "Use $factory.\nRUN: build\nITEMS: auto\nREPO: " + repo
		}
		if _, ok := factoryRunTransition(daemonruntime.TaskInfo{}, n, tg); ok {
			t.Fatal(bad)
		}
	}
	for action, prompt := range map[string]string{"build": "RUN: build\nREPO: " + repo + "\nUse $factory:factory.", "review": "Handoff:\nReview $factory:factory queue: " + repo + "\n", "ship": "Use $factory.\nRUN: ship\nITEMS: auto\nREPO: " + repo} {
		p := a
		p.Task = prompt
		n := p
		n.PendingAt = &now
		n.Status = daemonruntime.TaskPending
		run, ok := factoryRunTransition(p, n, tr)
		if !ok || run.action != action || run.repo != repo || run.phase != "waiting for input" {
			t.Fatal(action, run)
		}
		n.Status = daemonruntime.TaskDone
		n.FinishedAt = &now
		n.Result = map[string]any{"final": "shipped EX8"}
		run, ok = factoryRunTransition(p, n, tr)
		if !ok || run.phase != "finished" || len(run.items) > 0 {
			t.Fatal("assumed shipment")
		}
	}
}
