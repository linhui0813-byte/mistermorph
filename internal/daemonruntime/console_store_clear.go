package daemonruntime

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/chatcommands"
	"github.com/quailyquaily/mistermorph/internal/chathistory"
	"github.com/quailyquaily/mistermorph/internal/llmselect"
	"github.com/quailyquaily/mistermorph/internal/llmutil"
	"github.com/quailyquaily/mistermorph/internal/runtimecontrol"
	"github.com/quailyquaily/mistermorph/internal/taskdomain"
)

var ErrTopicGenerationChanged = errors.New("the conversation has changed. Review the latest messages and try again.")

// ConsoleRunKey identifies the conversation state of one topic generation.
func ConsoleRunKey(conversationKey string, generation uint64) string {
	if generation == 0 {
		return conversationKey
	}
	return conversationKey + ":generation:" + strconv.FormatUint(generation, 10)
}

// ClearTopic starts a new conversation only if the observed generation is still current.
// A single journal event advances the generation. Its tasks stay in the journal.
func (s *ConsoleFileStore) ClearTopic(id string, generation uint64) (TopicInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" || IsCronTopicID(id) || IsAgentLinkTopicID(id) || id == ConsoleAwarenessTopicID {
		return TopicInfo{}, BadRequest("this topic cannot be cleared")
	}
	unlock, err := s.lockSharedProjection()
	if err != nil {
		return TopicInfo{}, err
	}
	defer unlock()

	topic, ok := s.topics[id]
	if !ok || topicDeleted(topic) {
		return TopicInfo{}, ErrTopicNotFound
	}
	if topic.Generation != generation {
		return TopicInfo{}, ErrTopicGenerationChanged
	}
	if err := s.recoverSharedTasksLocked(); err != nil {
		return TopicInfo{}, err
	}
	// The Console restores the topic's profile from its latest model turn or selection command. Keep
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
	// Older clear events could save a confirmed reset as an empty profile. Recover
	// that choice from the last model selection in the archived history.
	var priorProfile string
	var priorGeneration uint64
	var foundPrior bool
	for _, taskID := range s.orderedIDsByTopic[topic.ID] {
		task := s.items[taskID]
		if task.TopicGeneration > topic.Generation || soloRecordID(task.ID) {
			continue
		}
		current := task.TopicGeneration == topic.Generation
		if !current && (topic.LastLLMProfile != "" || (foundPrior && task.TopicGeneration <= priorGeneration)) {
			continue
		}
		profile, selected := consoleTaskLLMProfile(task)
		if !selected {
			continue
		}
		if current {
			return profile
		}
		priorProfile, priorGeneration, foundPrior = profile, task.TopicGeneration, true
	}
	if priorProfile == llmutil.RouteProfileDefault {
		return priorProfile
	}
	return topic.LastLLMProfile
}

// Commands that reach the model follow the same profile rules as a regular turn.
// Confirmed /models selections also apply before the next turn.
func consoleTaskLLMProfile(task TaskInfo) (string, bool) {
	if task.SteerTargetTaskID != "" || task.SteerRejected {
		return "", false
	}
	if result, ok := task.Result.(map[string]any); ok && result["steer_reply_status"] == string(runtimecontrol.SteerNotQueued) {
		return "", false
	}
	word, _ := chatcommands.ParseCommand(task.Task)
	switch chatcommands.NormalizeCommand(word) {
	case "/reset", "/clear":
		return "", false
	case "/models":
		if len(task.FileReferences) > 0 {
			return task.LLMProfile, true
		}
		// Check the journaled result since failed synthetic commands also finish with TaskDone.
		if task.Status != TaskDone || task.StartedAt != nil || task.Error != "" {
			return "", false
		}
		command, handled, err := llmselect.ParseCommand(task.Task)
		if !handled || err != nil {
			return "", false
		}
		firstLine, _, _ := strings.Cut(chathistory.TaskResultOutput(task.Result), "\n")
		switch command.Action {
		case llmselect.CommandReset:
			return llmutil.RouteProfileDefault, firstLine == llmselect.ResetTextHeading
		case llmselect.CommandSet:
			// Older completed tasks only recorded the rendered command result.
			legacySuccess := task.LLMProfile == "" && strings.HasPrefix(firstLine, llmselect.SetTextPrefix+command.ProfileName+" | inference_provider=")
			return command.ProfileName, task.LLMProfile == command.ProfileName || legacySuccess
		default:
			return "", false
		}
	case "/help", "/skills", "/workspace", "/stop":
		// File attachments bypass the synthetic command handlers.
		return task.LLMProfile, len(task.FileReferences) > 0
	case "/ctx":
		return task.LLMProfile, len(task.FileReferences) > 0 || chatcommands.IsContextCompactCommand(task.Task)
	case "/init":
		// With an existing guide, /init just reads it.
		firstLine, _, _ := strings.Cut(chathistory.TaskResultOutput(task.Result), "\n")
		return task.LLMProfile, firstLine != "--- AGENTS.md ---"
	default:
		return task.LLMProfile, true
	}
}
