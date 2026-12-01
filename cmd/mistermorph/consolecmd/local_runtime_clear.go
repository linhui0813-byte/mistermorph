package consolecmd

import (
	"strconv"
	"strings"

	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
)

// The stable conversation key still identifies workspace attachments and task records. Use a
// separate key for the runner, coder sessions, checkpoints and context inspector after a clear.
func consoleRunKey(conversationKey string, generation uint64) string {
	if generation == 0 {
		return conversationKey
	}
	return conversationKey + ":generation:" + strconv.FormatUint(generation, 10)
}

func (job consoleLocalTaskJob) runKey() string {
	return consoleRunKey(job.ConversationKey, job.TopicGeneration)
}

func (r *consoleLocalRuntime) topicGeneration(id string) uint64 {
	if id = strings.TrimSpace(id); id == "" {
		id = daemonruntime.ConsoleDefaultTopicID
	}
	if topic, ok := r.store.GetTopic(id); ok {
		return topic.Generation
	}
	return 0
}

func (r *consoleLocalRuntime) currentTopicRunKey(id string) string {
	return consoleRunKey(buildConsoleConversationKey(id), r.topicGeneration(id))
}

func (r *consoleLocalRuntime) clearTopic(id string) (daemonruntime.TopicInfo, error) {
	r.topicAdmissionMu.Lock()
	// Keep a Solo terminal update on one side of the generation change.
	r.soloMu.Lock()
	topic, err := r.store.ClearTopic(id)
	r.soloMu.Unlock()
	r.topicAdmissionMu.Unlock()
	if err != nil {
		return daemonruntime.TopicInfo{}, err
	}
	r.notificationHub.publish(consoleNotification{
		ID:         "topic-clear:" + consoleRunKey(topic.ID, topic.Generation),
		Type:       "topic_cleared",
		TopicID:    topic.ID,
		Generation: topic.Generation,
	})
	if r.consoleExecutionState != nil && r.runControl != nil {
		previousKey := consoleRunKey(buildConsoleConversationKey(topic.ID), topic.Generation-1)
		r.runControl.Stop("console", previousKey, "/clear")
	}
	return topic, nil
}
