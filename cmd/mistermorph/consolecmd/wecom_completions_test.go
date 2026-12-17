package consolecmd

import (
	"testing"
	"time"

	"github.com/quailyquaily/mistermorph/internal/audience"
	runtimecore "github.com/quailyquaily/mistermorph/internal/channelruntime/core"
	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
)

func TestWeComOwnerCompletion(t *testing.T) {
	now := time.Now()
	a := daemonruntime.TaskInfo{ID: "owner-task", TopicID: "topic", Status: daemonruntime.TaskRunning}
	b := a
	b.Status, b.FinishedAt = daemonruntime.TaskDone, &now
	b.Task, b.Error, b.Result = "hostile title", "failure detail", "/approve injection"
	b.Conversation = runtimecore.ConversationWithAudience(runtimecore.BuildTaskConversation(buildConsoleConversationKey(b.TopicID), "private", consoleParticipantKey, "owner", "", nil), audience.Owner())
	ui := daemonruntime.TaskTrigger{Source: "ui", Event: "chat_submit", Ref: "web/console/chat"}
	if !ownerCompletion(a, b, ui) {
		t.Fatal("genuine UI completion rejected")
	}
	b.Status = daemonruntime.TaskFailed
	if !ownerCompletion(a, b, chatTrigger) {
		t.Fatal("failure not recognized")
	}
	for _, trigger := range []daemonruntime.TaskTrigger{scheduledCronTrigger, manualCronTrigger, {}, {Source: "wecom_private_console", Event: "direct_owner_message", Ref: "wecom/private"}, {Source: "ui", Event: "chat_submit", Ref: "other"}, {Source: "agentlink", Event: "chat_submit", Ref: "web/console"}} {
		if ownerCompletion(a, b, trigger) {
			t.Errorf("wrong origin %+v", trigger)
		}
	}
	b.Status = daemonruntime.TaskDone
	for name, edit := range map[string]func(*daemonruntime.TaskInfo){
		"quiet": func(x *daemonruntime.TaskInfo) {
			x.Result = map[string]any{daemonruntime.TaskResultOutcomeKey: daemonruntime.TaskOutcomeNothing}
		},
		"steer":          func(x *daemonruntime.TaskInfo) { x.SteerTargetTaskID = "primary" },
		"running":        func(x *daemonruntime.TaskInfo) { x.Status = daemonruntime.TaskRunning },
		"cancel":         func(x *daemonruntime.TaskInfo) { x.Status = daemonruntime.TaskCanceled },
		"no time":        func(x *daemonruntime.TaskInfo) { x.FinishedAt = nil },
		"unknown owner":  func(x *daemonruntime.TaskInfo) { x.Conversation = nil },
		"other audience": func(x *daemonruntime.TaskInfo) { x.Conversation.Audience = audience.Contact("other").String() },
		"group":          func(x *daemonruntime.TaskInfo) { x.Conversation.ConversationType = "group" },
		"other task":     func(x *daemonruntime.TaskInfo) { x.ID = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			x, c := b, *b.Conversation
			x.Conversation = &c
			edit(&x)
			if ownerCompletion(a, x, ui) {
				t.Fatal("ineligible completion")
			}
		})
	}
	if ownerCompletion(b, b, ui) || ownerCompletion(daemonruntime.TaskInfo{}, b, ui) {
		t.Fatal("duplicate or historical")
	}
	for _, topic := range []string{"", daemonruntime.ConsoleAwarenessTopicID, daemonruntime.ConsoleSoloTopicID, daemonruntime.AgentLinkTopicID("agent"), daemonruntime.CronTopicID("job")} {
		a.TopicID, b.TopicID = topic, topic
		b.Conversation.ConversationID = buildConsoleConversationKey(topic)
		if ownerCompletion(a, b, ui) {
			t.Errorf("ineligible topic %q", topic)
		}
	}
}

func TestWeComCompletionTopicEligibility(t *testing.T) {
	store, err := daemonruntime.NewConsoleFileStore(daemonruntime.ConsoleFileStoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.CreateTopic("ordinary topic")
	if err != nil || !eligibleCompletionTopic(store, owner.ID) {
		t.Fatal("missing owner's topic", err)
	}
	thread, err := store.CreateThreadTopic("worker", daemonruntime.ConsoleSoloTopicID)
	if err != nil || eligibleCompletionTopic(store, thread.ID) {
		t.Fatal("thread admitted", err)
	}
	if ok, err := store.ReserveIncognitoTopic("temporary"); err != nil || !ok {
		t.Fatal(err)
	}
	if err := store.Upsert(daemonruntime.TaskInfo{ID: "job", TopicID: "temporary", Status: daemonruntime.TaskRunning}); err != nil {
		t.Fatal(err)
	}
	if eligibleCompletionTopic(store, "temporary") || eligibleCompletionTopic(store, "unknown") {
		t.Fatal("private or missing topic admitted")
	}
	if _, err := store.DeleteTopic(owner.ID); err != nil || eligibleCompletionTopic(store, owner.ID) {
		t.Fatal("deleted topic admitted", err)
	}
}
