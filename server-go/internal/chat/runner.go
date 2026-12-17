package chat

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/admin"
	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/llm"
	"github.com/crayonlu/mosaic/server-go/internal/service"
	"github.com/crayonlu/mosaic/server-go/internal/stream"
)

const (
	defaultMaxSteps    = 6
	maxHistoryMessages = 16
	maxQuestionImages  = 4
	maxHistoryImages   = 8
	checkpointEvery    = time.Second
)

// RunStore is the persistence a run needs.
type RunStore interface {
	RunByID(ctx context.Context, runID uuid.UUID) (Run, error)
	ConversationForRun(ctx context.Context, runID uuid.UUID) (Conversation, error)
	Messages(ctx context.Context, conversationID uuid.UUID, beforeMs int64, limit int) ([]Message, error)
	MessageByID(ctx context.Context, id uuid.UUID) (Message, error)
	MarkRunRunning(ctx context.Context, runID uuid.UUID, now int64) (bool, error)
	CheckpointAssistant(ctx context.Context, messageID uuid.UUID, parts []Part, now int64) error
	FinishRun(ctx context.Context, in FinishRunInput) (bool, error)
}

// Publisher fans chunks and notifications out to clients (stream.Hub).
type Publisher interface {
	Publish(ctx context.Context, runID uuid.UUID, chunk any) (int64, error)
	Finish(ctx context.Context, runID uuid.UUID) error
	Broadcast(topic string, event any) error
}

// Streamer runs one streamed model call (llm.Client).
type Streamer interface {
	Stream(ctx context.Context, req llm.Request, emit func(llm.Event) error) (llm.Result, error)
}

// BotSource loads the bot and memo a conversation is about.
type BotSource interface {
	ByID(ctx context.Context, userID, botID uuid.UUID) (domain.Bot, error)
	MemoForBot(ctx context.Context, userID, memoID uuid.UUID) (domain.Memo, error)
	RevisionsForContext(ctx context.Context, memoID uuid.UUID, upTo int32) ([]domain.MemoRevision, error)
}

// Toolbox is the set of tools one run may call.
type Toolbox interface {
	Definitions() []llm.Tool
	Call(ctx context.Context, name string, input any) (any, error)
}

// ToolProvider builds the toolbox for a conversation. A nil toolbox disables tools.
type ToolProvider func(ctx context.Context, conv Conversation, bot domain.Bot) (Toolbox, error)

// Deps wires a Runner.
type Deps struct {
	Store     RunStore
	Hub       Publisher
	LLM       Streamer
	Bots      BotSource
	Memory    service.MemoryContextBuilder
	Configs   service.ChatConfigProvider
	Images    service.ImageProvider
	Timezones service.TimezoneProvider
	Tools     ToolProvider
	Activity  *admin.ActivityLog
	Now       func() int64
	MaxSteps  int
	Logger    *slog.Logger
}

// Runner executes chat runs. It is called by the River worker.
type Runner struct {
	d            Deps
	shuttingDown atomic.Bool
}

func NewRunner(d Deps) *Runner {
	if d.Now == nil {
		d.Now = func() int64 { return time.Now().UnixMilli() }
	}
	if d.MaxSteps <= 0 {
		d.MaxSteps = defaultMaxSteps
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	return &Runner{d: d}
}

// BeginShutdown makes runs cancelled from now on end as interrupted rather
// than as stopped by the user. Call it before stopping the River client.
func (r *Runner) BeginShutdown() { r.shuttingDown.Store(true) }

type outcome struct {
	run     string
	message string
	errText string
	reason  string
}

type prepared struct {
	request llm.Request
	toolbox Toolbox
}

// Execute runs one attempt of a run. A second attempt only happens after the
// first was lost (process crash, rescued by River); it does not generate again
// but finalises the run as interrupted, keeping the last checkpoint.
func (r *Runner) Execute(ctx context.Context, runID uuid.UUID, attempt int) error {
	run, err := r.d.Store.RunByID(ctx, runID)
	if errors.Is(err, domain.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !run.Live() {
		return nil
	}
	conv, err := r.d.Store.ConversationForRun(ctx, runID)
	if err != nil {
		return err
	}
	if attempt > 1 {
		return r.interrupt(ctx, run, conv)
	}
	started, err := r.d.Store.MarkRunRunning(ctx, runID, r.d.Now())
	if err != nil {
		return err
	}
	if !started {
		return nil
	}
	r.notify(conv, run, RunRunning)
	return r.generate(ctx, run, conv)
}

func (r *Runner) generate(ctx context.Context, run Run, conv Conversation) error {
	final := context.WithoutCancel(ctx)
	var asm *Assembler
	lastCheckpoint := r.d.Now()
	asm = NewAssembler(func(chunk map[string]any) error {
		if _, err := r.d.Hub.Publish(final, run.ID, chunk); err != nil {
			return err
		}
		if now := r.d.Now(); now-lastCheckpoint >= checkpointEvery.Milliseconds() {
			lastCheckpoint = now
			if err := r.d.Store.CheckpointAssistant(final, run.AssistantMessageID, asm.Parts(), now); err != nil {
				r.d.Logger.Warn("checkpointing an assistant message", "runId", run.ID, "err", err)
			}
		}
		return nil
	})

	if err := asm.Start(run.AssistantMessageID.String(), map[string]any{
		"runId": run.ID.String(), "botId": conv.BotID.String(),
	}); err != nil {
		return r.stop(ctx, run, conv, asm, err, llm.Usage{}, 0)
	}
	prep, err := r.prepare(ctx, run, conv)
	if err != nil {
		return r.stop(ctx, run, conv, asm, err, llm.Usage{}, 0)
	}
	// A toolbox may hold connections (MCP sessions) for the length of the run.
	if closer, ok := prep.toolbox.(interface{ Close() error }); ok {
		defer func() { _ = closer.Close() }()
	}

	var (
		usage  llm.Usage
		steps  int32
		reason string
	)
	for int(steps) < r.d.MaxSteps {
		steps++
		if err := asm.StartStep(); err != nil {
			return r.stop(ctx, run, conv, asm, err, usage, steps)
		}
		res, err := r.d.LLM.Stream(ctx, prep.request, asm.Event)
		if err != nil {
			return r.stop(ctx, run, conv, asm, err, usage, steps)
		}
		usage = addUsage(usage, res.Usage)
		reason = res.FinishReason
		if len(res.ToolCalls) == 0 || prep.toolbox == nil {
			if err := asm.FinishStep(); err != nil {
				return r.stop(ctx, run, conv, asm, err, usage, steps)
			}
			break
		}
		prep.request.Messages = append(prep.request.Messages,
			llm.Message{Role: "assistant", Content: res.Text, ToolCalls: res.ToolCalls})
		for _, call := range res.ToolCalls {
			content, err := r.callTool(ctx, asm, prep.toolbox, call)
			if err != nil {
				return r.stop(ctx, run, conv, asm, err, usage, steps)
			}
			prep.request.Messages = append(prep.request.Messages,
				llm.Message{Role: "tool", Content: content, ToolCallID: call.ID})
		}
		if err := asm.FinishStep(); err != nil {
			return r.stop(ctx, run, conv, asm, err, usage, steps)
		}
		if ctx.Err() != nil {
			return r.stop(ctx, run, conv, asm, ctx.Err(), usage, steps)
		}
	}

	if err := asm.Finish(reason, map[string]any{"usage": usage}); err != nil {
		r.d.Logger.Warn("publishing the finish chunk", "runId", run.ID, "err", err)
	}
	return r.finalize(final, run, conv,
		outcome{run: RunSucceeded, message: StatusCompleted, reason: FinishReason(reason)},
		asm.Parts(), usage, steps)
}

func (r *Runner) callTool(ctx context.Context, asm *Assembler, tb Toolbox, call llm.ToolCall) (string, error) {
	input, ok, err := asm.ToolInput(call)
	if err != nil {
		return "", err
	}
	if !ok {
		return `{"error":"invalid tool arguments"}`, nil
	}
	out, callErr := tb.Call(ctx, call.Name, input)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if callErr != nil {
		if err := asm.ToolError(call.ID, callErr.Error()); err != nil {
			return "", err
		}
		b, _ := json.Marshal(map[string]string{"error": callErr.Error()})
		return string(b), nil
	}
	if err := asm.ToolOutput(call.ID, out); err != nil {
		return "", err
	}
	if s, ok := out.(string); ok {
		return s, nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// prepare builds the model request. A conversation without user turns before
// this run (an auto reply, or regenerating it) uses the auto-reply prompt;
// otherwise the thread prompt anchors the memo before the history.
func (r *Runner) prepare(ctx context.Context, run Run, conv Conversation) (prepared, error) {
	bot, err := r.d.Bots.ByID(ctx, conv.UserID, conv.BotID)
	if errors.Is(err, domain.ErrNoRows) {
		return prepared{}, domain.BotNotFound()
	}
	if err != nil {
		return prepared{}, err
	}
	memo, err := r.d.Bots.MemoForBot(ctx, conv.UserID, conv.MemoID)
	if errors.Is(err, domain.ErrNoRows) {
		return prepared{}, domain.MemoNotFound()
	}
	if err != nil {
		return prepared{}, err
	}
	config, err := r.d.Configs.ChatConfig(ctx, conv.UserID)
	if err != nil {
		return prepared{}, err
	}
	loc := r.d.Timezones.Timezone(ctx)
	now := r.d.Now()

	memoryPrefix := ""
	if memoryContext, err := r.d.Memory.BuildForMemo(ctx, memo); err != nil {
		r.d.Logger.Warn("building bot memory context", "memoId", memo.ID, "err", err)
	} else {
		if err := r.d.Memory.PersistForBot(ctx, conv.UserID, memo.ID, bot.ID, memoryContext); err != nil {
			r.d.Logger.Warn("persisting memory context", "err", err)
		}
		memoryPrefix = service.BuildMemoryPrefix(memoryContext.SimilarMemos, now, loc)
	}

	history, hasUserTurns, err := r.history(ctx, run, conv)
	if err != nil {
		return prepared{}, err
	}
	model := ""
	if bot.Model != nil {
		model = *bot.Model
	}
	currentTime := service.FormatCurrentTime(now, loc)

	var p prepared
	if !hasUserTurns {
		memoContent := memo.Content
		if memo.RevisionCount > 1 {
			if revisions, err := r.d.Bots.RevisionsForContext(ctx, memo.ID, memo.RevisionCount); err == nil {
				memoContent = service.BuildRevisionContext(revisions)
			} else {
				r.d.Logger.Warn("loading revisions for bot context", "memoId", memo.ID, "err", err)
			}
		}
		images, err := r.d.Images.MemoImages(ctx, conv.UserID, memo.ID, maxQuestionImages)
		if err != nil {
			return prepared{}, err
		}
		angle := service.ReplyAngleForBot(bot)
		p.request = llm.Request{
			Config:       service.AutoReplyConfig(config, bot, angle),
			SystemPrompt: service.BuildAutoReplySystemPromptWithAngle(bot.Name, bot.Description, currentTime, angle),
			Messages:     toLLM(service.BuildAutoReplyMessages(memoContent, memoryPrefix, images)),
			Model:        model,
		}
	} else {
		messages := make([]llm.Message, 0, len(history)+1)
		messages = append(messages, llm.Message{Role: "user", Content: service.BuildMemoBlock(memo.Content, memoryPrefix)})
		messages = append(messages, history...)
		p.request = llm.Request{
			Config:       config,
			SystemPrompt: service.BuildThreadSystemPrompt(bot.Name, bot.Description, currentTime),
			Messages:     messages,
			Model:        model,
		}
	}

	if r.d.Tools != nil {
		tb, err := r.d.Tools(ctx, conv, bot)
		if err != nil {
			return prepared{}, err
		}
		if tb != nil {
			p.toolbox = tb
			p.request.Tools = tb.Definitions()
			// How to treat tool output, and which skills exist.
			if pr, ok := tb.(interface{ Prompt() string }); ok && pr.Prompt() != "" {
				p.request.SystemPrompt += "\n\n" + pr.Prompt()
			}
		}
	}
	return p, nil
}

// history returns the model turns before this run's assistant message, up to
// and including the last user turn (so a regeneration drops the answer it
// replaces), and whether there is any user turn at all.
func (r *Runner) history(ctx context.Context, run Run, conv Conversation) ([]llm.Message, bool, error) {
	msgs, err := r.d.Store.Messages(ctx, conv.ID, 0, 500)
	if err != nil {
		return nil, false, err
	}
	cut := len(msgs)
	for i, m := range msgs {
		if m.ID == run.AssistantMessageID {
			cut = i
			break
		}
	}
	msgs = msgs[:cut]
	lastUser := -1
	for i, m := range msgs {
		if m.Role == "user" {
			lastUser = i
		}
	}
	if lastUser < 0 {
		return nil, false, nil
	}
	msgs = msgs[:lastUser+1]
	if len(msgs) > maxHistoryMessages {
		msgs = msgs[len(msgs)-maxHistoryMessages:]
	}
	load := func(ids []uuid.UUID, limit int) ([]service.ImageInput, error) {
		return r.d.Images.OwnedImages(ctx, conv.UserID, ids, limit)
	}
	out, err := ModelMessages(msgs, maxHistoryImages, maxQuestionImages, load)
	return out, true, err
}

// stop ends a run that did not finish normally.
func (r *Runner) stop(
	ctx context.Context,
	run Run,
	conv Conversation,
	asm *Assembler,
	cause error,
	usage llm.Usage,
	steps int32,
) error {
	o := r.outcomeFor(ctx, cause)
	if o.run == RunCancelled {
		_ = asm.Abort("stopped by user")
	} else {
		_ = asm.Fail(o.errText)
	}
	if o.run == RunFailed {
		r.d.Logger.Error("chat run failed", "runId", run.ID, "err", cause)
	}
	return r.finalize(context.WithoutCancel(ctx), run, conv, o, asm.Parts(), usage, steps)
}

func (r *Runner) outcomeFor(ctx context.Context, err error) outcome {
	if r.shuttingDown.Load() {
		return outcome{run: RunInterrupted, message: StatusInterrupted, reason: "other",
			errText: "The server restarted while replying. Try again."}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return outcome{run: RunFailed, message: StatusFailed, reason: "error",
			errText: "The reply took too long."}
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return outcome{run: RunCancelled, message: StatusInterrupted, reason: "abort"}
	}
	if errors.Is(err, llm.ErrIdleTimeout) {
		return outcome{run: RunFailed, message: StatusFailed, reason: "error",
			errText: "The model stopped responding."}
	}
	text := "The reply could not be generated."
	var domainErr *domain.Error
	if errors.As(err, &domainErr) && domainErr.Message != "" {
		text = domainErr.Message
	}
	return outcome{run: RunFailed, message: StatusFailed, reason: "error", errText: text}
}

// interrupt finalises a run whose previous attempt was lost.
func (r *Runner) interrupt(ctx context.Context, run Run, conv Conversation) error {
	ctx = context.WithoutCancel(ctx)
	parts := []Part{}
	if msg, err := r.d.Store.MessageByID(ctx, run.AssistantMessageID); err == nil {
		parts = msg.Parts
	}
	o := outcome{run: RunInterrupted, message: StatusInterrupted, reason: "other",
		errText: "The reply was interrupted. Try again."}
	if _, err := r.d.Hub.Publish(ctx, run.ID, map[string]any{"type": "error", "errorText": o.errText}); err != nil {
		r.d.Logger.Warn("publishing the interruption", "runId", run.ID, "err", err)
	}
	return r.finalize(ctx, run, conv, o, parts, llm.Usage{}, run.StepCount)
}

// finalize stores the outcome before ending the stream, so a client that sees
// [DONE] and refetches gets the final message.
func (r *Runner) finalize(
	ctx context.Context,
	run Run,
	conv Conversation,
	o outcome,
	parts []Part,
	usage llm.Usage,
	steps int32,
) error {
	var errMsg *string
	if o.errText != "" {
		text := o.errText
		errMsg = &text
	}
	ok, err := r.d.Store.FinishRun(ctx, FinishRunInput{
		RunID: run.ID, RunStatus: o.run, MessageStatus: o.message, Parts: parts,
		ErrorMessage: errMsg, Usage: usage, StepCount: steps,
		MessageMetaKey: "finishReason", MessageMetaVal: o.reason, Now: r.d.Now(),
	})
	if hubErr := r.d.Hub.Finish(ctx, run.ID); hubErr != nil {
		r.d.Logger.Warn("ending the run stream", "runId", run.ID, "err", hubErr)
	}
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	r.notify(conv, run, o.run)
	if r.d.Activity != nil {
		id := run.ID.String()
		r.d.Activity.RecordInfo("chat_run_"+o.run, "run", &id, "Bot chat run "+o.run)
	}
	return nil
}

func (r *Runner) notify(conv Conversation, run Run, status string) {
	event := map[string]any{
		"type": "run.updated", "runId": run.ID.String(), "conversationId": conv.ID.String(),
		"memoId": conv.MemoID.String(), "botId": conv.BotID.String(),
		"trigger": run.Trigger, "status": status,
	}
	_ = r.d.Hub.Broadcast(stream.UserTopic(conv.UserID), event)
	_ = r.d.Hub.Broadcast(stream.AdminTopic, event)
}

func toLLM(messages []service.ChatMessage) []llm.Message {
	out := make([]llm.Message, 0, len(messages))
	for _, m := range messages {
		out = append(out, llm.Message{Role: m.Role, Content: m.Content})
	}
	return out
}

func addUsage(a, b llm.Usage) llm.Usage {
	return llm.Usage{
		PromptTokens:     a.PromptTokens + b.PromptTokens,
		CompletionTokens: a.CompletionTokens + b.CompletionTokens,
		TotalTokens:      a.TotalTokens + b.TotalTokens,
	}
}
