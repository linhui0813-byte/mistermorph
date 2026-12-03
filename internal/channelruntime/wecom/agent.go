package wecom

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/quailyquaily/mistermorph/agent"
	"github.com/quailyquaily/mistermorph/contacts"
	"github.com/quailyquaily/mistermorph/internal/audience"
	"github.com/quailyquaily/mistermorph/internal/channelruntime/depsutil"
	"github.com/quailyquaily/mistermorph/internal/channelruntime/taskruntime"
	"github.com/quailyquaily/mistermorph/internal/channels"
	"github.com/quailyquaily/mistermorph/internal/chathistory"
	"github.com/quailyquaily/mistermorph/internal/llmstats"
	"github.com/quailyquaily/mistermorph/internal/outputfmt"
	"github.com/quailyquaily/mistermorph/internal/runtimelock"
	"github.com/quailyquaily/mistermorph/internal/taskdomain"
	"github.com/quailyquaily/mistermorph/internal/topiccontext"
	"github.com/quailyquaily/mistermorph/llm"
	"github.com/quailyquaily/mistermorph/tools"
)

// Run starts an outbound-only, text-only WeCom bot for the life of ctx.
func Run(ctx context.Context, deps depsutil.CommonDependencies, opts Options, config agent.Config, tasks taskdomain.TaskWriter) (runErr error) {
	if strings.TrimSpace(opts.BotID) == "" || strings.TrimSpace(opts.Secret) == "" {
		return errors.New("WeCom Bot ID and Secret are required")
	}
	botHash := sha256.Sum256([]byte(opts.BotID))
	lock, err := runtimelock.Acquire(deps.RuntimePaths.StateDir, fmt.Sprintf("wecom-%x", botHash[:16]), "console")
	if err != nil {
		return errors.New("could not acquire the WeCom bot runtime lock")
	}
	defer lock.Release()
	inbox := contacts.NewStoreInStateDir(deps.RuntimePaths.StateDir, deps.RuntimePaths.ContactsDir)
	if err := inbox.Ensure(ctx); err != nil {
		return errors.New("could not open the WeCom callback inbox")
	}

	engineTools := agent.EngineToolsConfig{}
	engine, err := taskruntime.NewRunPreparer(deps, taskruntime.BootstrapOptions{AgentConfig: config, EngineToolsConfig: &engineTools})
	if err != nil {
		return errors.New("could not initialize the WeCom agent runtime")
	}
	defer func() {
		if err := engine.Close(); err != nil {
			runErr = errors.Join(runErr, errors.New("could not close the WeCom agent runtime"))
		}
	}()
	if opts.TaskTimeout <= 0 || opts.TaskTimeout > maxTaskTime {
		opts.TaskTimeout = maxTaskTime
	}
	r := &runtime{
		opts: opts, logger: engine.Logger.With("channel", channels.WeCom),
		dial: dialWeCom, inbox: inbox, pause: wait,
		reply: func(ctx context.Context, key string, current chathistory.ChatHistoryItem, history []chathistory.ChatHistoryItem) (string, error) {
			return runAgent(ctx, engine, tasks, key, current, history)
		},
	}
	r.run(ctx)
	return nil
}

func runAgent(ctx context.Context, engine *taskruntime.Runtime, tasks taskdomain.TaskWriter, key string, current chathistory.ChatHistoryItem, history []chathistory.ChatHistoryItem) (string, error) {
	id := "wecom_" + uuid.NewString()
	who := audience.Conversation(key)
	ctx = taskruntime.WithMemoriesReadOnly(audience.NewContext(ctx, who))
	ctx = topiccontext.WithScope(ctx, topiccontext.Scope{Runtime: channels.WeCom, ConversationKey: key, TopicID: key})
	ctx = llmstats.WithMetadata(ctx, id, current.MessageID)
	now := time.Now().UTC()
	chatType := "private"
	if current.ChatType == "group" {
		chatType = "group"
	}
	trigger := taskdomain.TaskTrigger{Source: channels.WeCom, Event: "text", Ref: key, TraceID: id}
	if err := taskdomain.RecordTaskUpsert(tasks, taskdomain.TaskInfo{
		ID: id, Task: current.Text, TopicID: key, Status: taskdomain.TaskRunning,
		CreatedAt: now, StartedAt: &now, Conversation: &taskdomain.TaskConversation{
			ConversationID: key, ConversationType: chatType, Audience: who.String(),
		},
	}, trigger); err != nil {
		return "", err
	}
	msg := llm.Message{Role: "user", Content: chathistory.RenderCurrentMessage(current)}
	result, err := engine.Run(ctx, taskruntime.RunRequest{
		Task: current.Text, CurrentMessage: &msg, History: chathistory.RenderHistoryMessages(history),
		Scene: "wecom.loop", SessionID: key, Registry: tools.NewRegistry(),
		Meta: taskruntime.ApplyObservationMeta(map[string]any{"trigger": channels.WeCom}, taskruntime.ObservationMetaIDs{
			TaskID: id, TraceID: id, TopicID: key, OriginEventID: current.MessageID,
		}),
		DisableRuntimeTools: true, DisableTodoWorkflow: true, DisableContextCompaction: true,
		LightweightDecided: true,
	})
	text := outputfmt.FormatFinalOutput(result.Final)
	if updateErr := taskdomain.RecordTaskUpdate(tasks, id, trigger, func(task *taskdomain.TaskInfo) {
		finished := time.Now().UTC()
		task.FinishedAt = &finished
		switch {
		case taskdomain.EndedByCancellation(ctx, err):
			task.Status = taskdomain.TaskCanceled
		case err != nil:
			task.Status = taskdomain.TaskFailed
			task.Error = "WeCom agent run failed"
		default:
			task.Status = taskdomain.TaskDone
			task.Result = text
		}
	}); updateErr != nil {
		engine.Logger.Warn("wecom_task_status_write_failed")
	}
	return text, err
}
