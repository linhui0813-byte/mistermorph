package consolecmd

import (
	"strings"

	"github.com/quailyquaily/mistermorph/internal/audience"
	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
)

// This runs under the task-store lock. Accept only a real terminal transition
// of the local owner's topic task. In particular, a Console job started by
// WeCom (including its own final reply) cannot feed this channel.
func (r *consoleLocalRuntime) observeWeComCompletion(previous, next daemonruntime.TaskInfo, trigger daemonruntime.TaskTrigger) {
	channel := r.wecomRuntime.Load()
	if channel == nil || !ownerCompletion(previous, next, trigger) {
		return
	}
	topicID := next.TopicID
	channel.ObserveCompletion(next.ID, *next.FinishedAt, next.Status == daemonruntime.TaskFailed, func() bool {
		// Executed by the channel worker after the store callback returns.
		return eligibleCompletionTopic(r.store, topicID) && channel == r.wecomRuntime.Load()
	})
}

func eligibleCompletionTopic(store *daemonruntime.ConsoleFileStore, topicID string) bool {
	topic, ok := store.GetTopic(topicID)
	return ok && topic != nil && !topic.Incognito && topic.DeletedAt == nil && topic.JobID == "" && topic.StartedFrom == ""
}

func ownerCompletion(previous, next daemonruntime.TaskInfo, trigger daemonruntime.TaskTrigger) bool {
	if trigger.Source != "ui" || trigger.Event != "chat_submit" || (trigger.Ref != "web/console/chat" && trigger.Ref != "web/console") ||
		next.ID == "" || previous.ID != next.ID || previous.TopicID != next.TopicID ||
		!notifiesTopicTask(next, trigger) || daemonruntime.IsCronTopicID(next.TopicID) || daemonruntime.IsSoloTopicID(next.TopicID) ||
		strings.TrimSpace(next.TopicID) != next.TopicID || previous.SteerTargetTaskID != "" || next.FinishedAt == nil ||
		(next.Status != daemonruntime.TaskDone && next.Status != daemonruntime.TaskFailed) || daemonruntime.IsQuietTask(next) {
		return false
	}
	switch previous.Status {
	case daemonruntime.TaskQueued, daemonruntime.TaskRunning, daemonruntime.TaskPending:
	default:
		return false
	}
	c := next.Conversation
	return c != nil && c.ConversationType == "private" && c.ConversationID == buildConsoleConversationKey(next.TopicID) &&
		c.Audience == audience.Owner().String() && len(c.Participants) == 1 && c.Participants[0].ID == consoleParticipantKey
}
