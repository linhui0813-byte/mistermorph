package consolecmd

import (
	"strings"

	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
)

// The stable conversation key still identifies workspace attachments and task records. Use a
// separate key for the runner, coder sessions, checkpoints and context inspector after a clear.
func (job consoleLocalTaskJob) runKey() string {
	return daemonruntime.ConsoleRunKey(job.ConversationKey, job.TopicGeneration)
}

func (r *consoleLocalRuntime) topicGeneration(id string) uint64 {
	if id = strings.TrimSpace(id); id == "" {
		id = daemonruntime.ConsoleDefaultTopicID
	}
	if topic, ok := r.store.PeekTopic(id); ok {
		return topic.Generation
	}
	return 0
}

func (r *consoleLocalRuntime) currentTopicRunKey(id string) string {
	return daemonruntime.ConsoleRunKey(buildConsoleConversationKey(id), r.topicGeneration(id))
}

func (r *consoleLocalRuntime) clearTopic(id string, generation uint64) (daemonruntime.TopicInfo, error) {
	r.topicAdmissionMu.Lock()
	// Order linked Solo card and summary writes with the generation change.
	r.soloMu.Lock()
	topic, err := r.store.ClearTopic(id, generation)
	r.soloMu.Unlock()
	r.topicAdmissionMu.Unlock()
	if err != nil {
		return daemonruntime.TopicInfo{}, err
	}
	r.notificationHub.publish(consoleNotification{
		ID:         "topic-clear:" + daemonruntime.ConsoleRunKey(topic.ID, topic.Generation),
		Type:       "topic_cleared",
		TopicID:    topic.ID,
		Generation: topic.Generation,
	})
	if r.consoleExecutionState != nil && r.runControl != nil {
		previousKey := daemonruntime.ConsoleRunKey(buildConsoleConversationKey(topic.ID), topic.Generation-1)
		r.runControl.Stop("console", previousKey, "/clear")
	}
	return topic, nil
}
