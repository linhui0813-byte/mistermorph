package consolecmd

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
)

// Only committed local task records. Never read the journal, chat, title,
// task result, logs, attachments or output of a tool to identify a run.
func (r *consoleLocalRuntime) observeFactoryRun(prev, next daemonruntime.TaskInfo, t daemonruntime.TaskTrigger) {
	ch := r.wecomRuntime.Load()
	if ch == nil {
		return
	}
	if run, ok := factoryRunTransition(prev, next, t); ok {
		ch.ObserveFactoryRun(run.repo, run.action, next.ID, run.phase, run.at, run.items...)
	}
}

type factoryRun struct {
	repo, action, phase string
	at                  time.Time
	items               []string
}

func factoryRunTransition(prev, next daemonruntime.TaskInfo, t daemonruntime.TaskTrigger) (factoryRun, bool) {
	var run factoryRun
	if next.ID == "" || next.TopicID == "" || next.SteerTargetTaskID != "" || prev.Status == next.Status || len(next.Task) > 65536 {
		return run, false
	}
	// The scheduler inserts a running task directly; the canvas queues first.
	scheduled := t.Source == "console" && t.Event == daemonruntime.CronRunTriggerEvent && (t.Ref == daemonruntime.CronRunTriggerRefSchedule || t.Ref == daemonruntime.CronRunTriggerRefManual) && t.TraceID == next.ID && strings.HasPrefix(next.ID, "cron:") && daemonruntime.CronTopicJobID(next.TopicID) != ""
	if prev.ID == "" {
		if !scheduled || next.Status != daemonruntime.TaskRunning || prev.Status != "" {
			return run, false
		}
	} else {
		if prev.ID != next.ID || prev.TopicID != next.TopicID || prev.Task != next.Task {
			return run, false
		}
		switch prev.Status {
		case daemonruntime.TaskQueued, daemonruntime.TaskRunning, daemonruntime.TaskPending:
		default:
			return run, false
		}
	}
	switch {
	case scheduled:
		run.repo, run.action = scheduledFactory(next.Task)
	case t.Source == "canvas" && t.Event == "canvas_action" && !daemonruntime.IsCronTopicID(next.TopicID):
		run.action = strings.TrimPrefix(t.Ref, "plugin:factory#")
		if run.action == t.Ref {
			return run, false
		}
		run.repo, run.items = canvasFactory(next.Task, run.action)
	default:
		return run, false
	}
	if run.repo == "" {
		return run, false
	}
	switch run.action {
	case "build", "review", "ship":
	default:
		return run, false
	}
	at := next.FinishedAt
	var phase string
	switch next.Status {
	case daemonruntime.TaskRunning:
		phase = "started"
		at = next.StartedAt
		if prev.Status == daemonruntime.TaskPending {
			phase = "resumed"
			at = next.ResumedAt
		}
	case daemonruntime.TaskPending:
		phase = "waiting for input"
		at = next.PendingAt
	case daemonruntime.TaskDone:
		phase = "finished"
	case daemonruntime.TaskFailed:
		phase = "failed"
	case daemonruntime.TaskCanceled:
		phase = "canceled"
	}
	if phase == "" || at == nil {
		return run, false
	}
	run.phase, run.at = phase, *at
	return run, true
}

// Factory's documented job input block and a structured review handoff.
// Require a real scheduler record and a single unambiguous declaration. None
// of this text is copied to a message; the runtime enforces the repo catalog.
var factoryJobInputs = regexp.MustCompile(`(?m)^RUN: (build|review|ship)\n(?:ITEMS: auto\n)?REPO: ([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)$`)
var factoryJobSkill = regexp.MustCompile(`(?:^|[ \n])\$factory(?::factory)?(?:[. ,\n]|$)`)
var factoryReviewHandoff = regexp.MustCompile(`(?m)^Review \$factory:factory queue: ([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)$`)

func scheduledFactory(task string) (string, string) {
	task = strings.ReplaceAll(task, "\r\n", "\n")
	if !factoryJobSkill.MatchString(task) || strings.Contains(task, "```") {
		return "", ""
	}
	runs, repos := strings.Count(task, "RUN:"), strings.Count(task, "REPO:")
	handoffs := factoryReviewHandoff.FindAllStringSubmatch(task, 2)
	if len(handoffs) > 0 {
		if runs == 0 && repos == 0 && len(handoffs) == 1 && strings.Contains(task, "Handoff:\n"+handoffs[0][0]) {
			return handoffs[0][1], "review"
		}
		return "", ""
	}
	if runs != 1 || repos != 1 {
		return "", ""
	}
	m := factoryJobInputs.FindStringSubmatch(task)
	if m == nil || strings.Count(task, "ITEMS:") != strings.Count(m[0], "ITEMS:") || (strings.Contains(m[0], "ITEMS:") && m[1] != "ship") {
		return "", ""
	}
	return m[2], m[1]
}

func canvasFactory(task, action string) (string, []string) {
	prefix := "Canvas action `" + action + "` of plugin `factory`\n\n```json\n"
	raw, ok := strings.CutPrefix(task, prefix)
	if !ok {
		return "", nil
	}
	raw, ok = strings.CutSuffix(raw, "\n```")
	if !ok || !json.Valid([]byte(raw)) {
		return "", nil
	}
	d := json.NewDecoder(strings.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return "", nil
	}
	var repo string
	var items []string
	seen := map[string]bool{}
	for d.More() {
		key, e := d.Token()
		name, ok := key.(string)
		if e != nil || !ok || seen[name] {
			return "", nil
		}
		seen[name] = true
		switch name {
		case "repo":
			if d.Decode(&repo) != nil {
				return "", nil
			}
		case "item":
			var item string
			if seen["items"] || d.Decode(&item) != nil || item == "" {
				return "", nil
			}
			items = []string{item}
		case "items":
			if seen["item"] || d.Decode(&items) != nil || len(items) == 0 {
				return "", nil
			}
		case "reviewer":
			var reviewer string
			if action != "review" || d.Decode(&reviewer) != nil || reviewer != "reviewer" {
				return "", nil
			}
		default:
			return "", nil
		}
	}
	return repo, items
}
