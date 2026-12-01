package daemonruntime

import (
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/chatcommands"
	"github.com/quailyquaily/mistermorph/internal/taskdomain"
)

// ClearTopic starts a new conversation within an existing topic. A single journal event
// advances the generation. The tasks, including unfinished work, stay in the journal.
func (s *ConsoleFileStore) ClearTopic(id string) (TopicInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" || IsCronTopicID(id) || IsAgentLinkTopicID(id) || id == ConsoleAwarenessTopicID {
		return TopicInfo{}, BadRequest("this topic cannot be cleared")
	}
	unlock, err := s.lockShared()
	if err != nil {
		return TopicInfo{}, err
	}
	defer unlock()

	topic, ok := s.topics[id]
	if !ok || topicDeleted(topic) {
		return TopicInfo{}, ErrTopicNotFound
	}
	// The Console restores the topic's profile from its latest non-steered turn. Keep
	// that choice available even while the next generation has no turns.
	for _, taskID := range s.orderedIDsByTopic[id] {
		task := s.items[taskID]
		word, _ := chatcommands.ParseCommand(task.Task)
		command := chatcommands.NormalizeCommand(word)
		if task.TopicGeneration != topic.Generation || task.SteerTargetTaskID != "" ||
			soloRecordID(task.ID) || (command != "" && command != "/think") {
			continue
		}
		topic.LastLLMProfile = task.LLMProfile
		break
	}
	topic.Generation++
	now := time.Now().UTC()
	cursor, err := s.appendTopicEventLocked(taskdomain.JournalTypeTopicCleared, topic, now, TaskTrigger{})
	if err != nil {
		return TopicInfo{}, err
	}
	s.topics[id] = topic
	s.projectionCursor = cursor
	s.persistTopicsProjectionLocked(now)
	return topic, nil
}
