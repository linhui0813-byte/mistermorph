package daemonruntime

import (
	"strconv"
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/chatcommands"
	"github.com/quailyquaily/mistermorph/internal/chathistory"
	"github.com/quailyquaily/mistermorph/internal/taskdomain"
)

// ConsoleRunKey identifies the conversation state of one topic generation.
func ConsoleRunKey(conversationKey string, generation uint64) string {
	if generation == 0 {
		return conversationKey
	}
	return conversationKey + ":generation:" + strconv.FormatUint(generation, 10)
}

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
		if task.TopicGeneration != topic.Generation || task.SteerTargetTaskID != "" ||
			soloRecordID(task.ID) || !usesConsoleModelProfile(task) {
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

// Commands that reach the model follow the same profile rules as a regular turn. Keep
// this in step with lastUsedChatLLMProfile in the Console, including for old task records.
func usesConsoleModelProfile(task TaskInfo) bool {
	word, _ := chatcommands.ParseCommand(task.Task)
	switch chatcommands.NormalizeCommand(word) {
	case "/reset", "/clear":
		return false
	case "/help", "/models", "/skills", "/workspace", "/stop":
		// File attachments bypass the synthetic command handlers.
		return len(task.FileReferences) > 0
	case "/ctx":
		return len(task.FileReferences) > 0 || chatcommands.IsContextCompactCommand(task.Task)
	case "/init":
		// With an existing guide, /init just reads it.
		firstLine, _, _ := strings.Cut(chathistory.TaskResultOutput(task.Result), "\n")
		return firstLine != "--- AGENTS.md ---"
	default:
		return true
	}
}
