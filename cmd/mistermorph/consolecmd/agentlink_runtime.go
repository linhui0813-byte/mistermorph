package consolecmd

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quailyquaily/mistermorph/internal/agentlink"
	agentlinkruntime "github.com/quailyquaily/mistermorph/internal/channelruntime/agentlink"
	"github.com/quailyquaily/mistermorph/internal/configdefaults"
	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
	"github.com/quailyquaily/mistermorph/internal/jobtriggers"
)

// reloadAgentLinkRunner restarts the runner that answers Agent Link messages, on the current
// generation's configuration.
func (r *consoleLocalRuntime) reloadAgentLinkRunner() {
	if r == nil {
		return
	}
	r.stopAgentLinkRunner()
	r.awarenessMu.Lock()
	workersCtx := r.workersCtx
	r.awarenessMu.Unlock()
	if workersCtx == nil {
		return
	}
	generation, err := r.captureGeneration()
	if err != nil {
		return
	}
	reader := generation.reader
	if !canSubmitGeneration(generation) || reader == nil || !reader.GetBool("contacts.agent_link.enabled") {
		generation.release()
		return
	}
	stop := agentlinkruntime.Start(workersCtx, generation.commonDeps, agentlinkruntime.Options{
		TaskTimeout:       consoleDefaultTimeoutFromReader(reader),
		AgentLimits:       consoleAgentLimitsFromReader(reader),
		EngineToolsConfig: consoleEngineToolsConfigFromReader(reader),
		MaxHops:           reader.GetInt("contacts.agent_link.max_hops"),
		QueueTTL:          reader.GetDuration("contacts.agent_link.queue_ttl"),
		InactiveAfter:     reader.GetDuration("contacts.agent_link.inactive_after"),
		TaskStore:         r.store,
		LateReply:         r.deliverAgentLinkLateReply,
		JobTriggers:       jobtriggers.New(generation.paths.CronPath, r.runCron, slog.Default()),
	})
	r.awarenessMu.Lock()
	r.agentLinkStop = func() {
		stop()
		generation.release()
	}
	r.awarenessMu.Unlock()
}

func (r *consoleLocalRuntime) stopAgentLinkRunner() {
	if r == nil {
		return
	}
	r.awarenessMu.Lock()
	stop := r.agentLinkStop
	r.agentLinkStop = nil
	r.awarenessMu.Unlock()
	if stop != nil {
		stop()
	}
}

// deliverAgentLinkLateReply brings an agent's answer that came after agent_send stopped waiting into
// the Console topic that asked: into its run if one is going, or else as a new task in it.
func (r *consoleLocalRuntime) deliverAgentLinkLateReply(ctx context.Context, reply agentlinkruntime.LateReply) error {
	if reply.Origin.Runtime != "console" || strings.TrimSpace(reply.Origin.TopicID) == "" {
		return fmt.Errorf("the answer was not asked for from a Console topic")
	}
	topicID := strings.TrimSpace(reply.Origin.TopicID)
	key := buildConsoleConversationKey(topicID)
	var originGeneration uint64
	if originKey := reply.Origin.ConversationKey; originKey != "" && originKey != key {
		suffix, ok := strings.CutPrefix(originKey, key+":generation:")
		parsed, err := strconv.ParseUint(suffix, 10, 64)
		if !ok || err != nil {
			return fmt.Errorf("invalid Console conversation key for the late reply")
		}
		originGeneration = parsed
	}
	peer := strings.TrimSpace(reply.PeerName)
	if peer == "" {
		peer = reply.ContactID
	}
	task := fmt.Sprintf("[Agent Link] %s (%s) answered the message you sent it:\n\n%s", peer, reply.ContactID, agentlink.TextWithAttachmentNotes(reply.Message))
	trigger := daemonruntime.TaskTrigger{Source: "agentlink", Event: "reply", Ref: reply.Message.MessageID}
	r.topicAdmissionMu.Lock()
	unlock := sync.OnceFunc(r.topicAdmissionMu.Unlock)
	defer unlock()
	if originGeneration != r.topicGeneration(topicID) {
		now := time.Now().UTC()
		info := daemonruntime.TaskInfo{
			ID: "agentlink-reply:" + reply.Message.MessageID, Task: task, TopicID: topicID,
			Status: daemonruntime.TaskDone, CreatedAt: now, FinishedAt: &now,
		}
		return r.store.AdmitTaskInGeneration(&info, trigger, originGeneration)
	}
	if r.runControl != nil && r.runControl.Steer("console", daemonruntime.ConsoleRunKey(key, originGeneration), task).Found {
		return nil
	}
	generation, err := r.captureGeneration()
	if err != nil {
		return err
	}
	timeout := configdefaults.DefaultTaskTimeout
	if generation.reader != nil {
		timeout = consoleDefaultTimeoutFromReader(generation.reader)
	}
	job, resp, _, err := r.admitTask(generation, task, "", "", timeout, topicID, "", "", nil, trigger,
		consoleTaskAdmission{topicGeneration: &originGeneration})
	unlock()
	if err != nil {
		generation.release()
		return err
	}
	_, ownershipTransferred, err := r.publishAcceptedTask(ctx, job, resp)
	if !ownershipTransferred {
		generation.release()
	}
	return err
}
