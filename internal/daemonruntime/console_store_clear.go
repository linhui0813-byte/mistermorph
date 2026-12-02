package daemonruntime

import (
	"strconv"
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/chatcommands"
	"github.com/quailyquaily/mistermorph/internal/chathistory"
	"github.com/quailyquaily/mistermorph/internal/llmselect"
	"github.com/quailyquaily/mistermorph/internal/runtimecontrol"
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
	// The Console restores the topic's profile from its latest model turn or reset. Keep
	// that choice available even while the next generation has no turns.
	topic.LastLLMProfile = s.currentTopicLLMProfileLocked(topic)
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

func (s *ConsoleFileStore) currentTopicLLMProfileLocked(topic TopicInfo) string {
	for _, taskID := range s.orderedIDsByTopic[topic.ID] {
		task := s.items[taskID]
		if task.TopicGeneration != topic.Generation || soloRecordID(task.ID) || !usesConsoleModelProfile(task) {
			continue
		}
		return task.LLMProfile
	}
	return topic.LastLLMProfile
}

// Commands that reach the model follow the same profile rules as a regular turn. Keep
// this in step with lastUsedChatLLMProfile in the Console, including for old task records.
func usesConsoleModelProfile(task TaskInfo) bool {
	if task.SteerTargetTaskID != "" || task.SteerRejected {
		return false
	}
	if result, ok := task.Result.(map[string]any); ok && result["steer_reply_status"] == string(runtimecontrol.SteerNotQueued) {
		return false
	}
	word, _ := chatcommands.ParseCommand(task.Task)
	switch chatcommands.NormalizeCommand(word) {
	case "/reset", "/clear":
		return false
	case "/models":
		if len(task.FileReferences) > 0 {
			return true
		}
		// A successful synthetic reset is journaled with an empty profile (explicit Default).
		// Check its recorded result since failed synthetic commands also finish with TaskDone.
		if task.Status != TaskDone || task.StartedAt != nil || task.Error != "" {
			return false
		}
		command, handled, err := llmselect.ParseCommand(task.Task)
		firstLine, _, _ := strings.Cut(chathistory.TaskResultOutput(task.Result), "\n")
		return handled && err == nil && command.Action == llmselect.CommandReset && firstLine == llmselect.ResetTextHeading
	case "/help", "/skills", "/workspace", "/stop":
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
