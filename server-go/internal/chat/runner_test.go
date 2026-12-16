package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/llm"
	"github.com/crayonlu/mosaic/server-go/internal/service"
)

// ---- fakes ----

type fakeRunStore struct {
	mu          sync.Mutex
	conv        Conversation
	runs        map[uuid.UUID]*Run
	msgs        []Message
	checkpoints int
	finished    []FinishRunInput
}

func (s *fakeRunStore) RunByID(_ context.Context, id uuid.UUID) (Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.runs[id]; ok {
		return *r, nil
	}
	return Run{}, domain.ErrNoRows
}

func (s *fakeRunStore) ConversationForRun(context.Context, uuid.UUID) (Conversation, error) {
	return s.conv, nil
}

func (s *fakeRunStore) Messages(context.Context, uuid.UUID, int64, int) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.msgs...), nil
}

func (s *fakeRunStore) MessageByID(_ context.Context, id uuid.UUID) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.msgs {
		if m.ID == id {
			return m, nil
		}
	}
	return Message{}, domain.ErrNoRows
}

func (s *fakeRunStore) MarkRunRunning(_ context.Context, id uuid.UUID, _ int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.runs[id]
	if r == nil || !r.Live() {
		return false, nil
	}
	r.Status = RunRunning
	return true, nil
}

func (s *fakeRunStore) CheckpointAssistant(_ context.Context, id uuid.UUID, parts []Part, _ int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkpoints++
	for i := range s.msgs {
		if s.msgs[i].ID == id {
			s.msgs[i].Parts = parts
		}
	}
	return nil
}

func (s *fakeRunStore) FinishRun(_ context.Context, in FinishRunInput) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.runs[in.RunID]
	if r == nil || !r.Live() {
		return false, nil
	}
	r.Status = in.RunStatus
	r.StepCount = in.StepCount
	for i := range s.msgs {
		if s.msgs[i].ID == r.AssistantMessageID {
			s.msgs[i].Parts = in.Parts
			s.msgs[i].Status = in.MessageStatus
			s.msgs[i].ErrorMessage = in.ErrorMessage
		}
	}
	s.finished = append(s.finished, in)
	return true, nil
}

func (s *fakeRunStore) assistant(id uuid.UUID) Message {
	m, _ := s.MessageByID(context.Background(), id)
	return m
}

type fakeHub struct {
	mu         sync.Mutex
	chunks     []map[string]any
	done       bool
	broadcasts []map[string]any
}

func (h *fakeHub) Publish(_ context.Context, _ uuid.UUID, chunk any) (int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.chunks = append(h.chunks, chunk.(map[string]any))
	return int64(len(h.chunks)), nil
}

func (h *fakeHub) Finish(context.Context, uuid.UUID) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.done = true
	return nil
}

func (h *fakeHub) Broadcast(topic string, event any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	e := map[string]any{"topic": topic}
	for k, v := range event.(map[string]any) {
		e[k] = v
	}
	h.broadcasts = append(h.broadcasts, e)
	return nil
}

func (h *fakeHub) types() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.chunks))
	for _, c := range h.chunks {
		out = append(out, c["type"].(string))
	}
	return strings.Join(out, ",")
}

func (h *fakeHub) last() map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.chunks[len(h.chunks)-1]
}

type fakeStep struct {
	events []llm.Event
	result llm.Result
	err    error
	block  bool
}

type fakeLLM struct {
	mu       sync.Mutex
	steps    []fakeStep
	requests []llm.Request
	blocked  chan struct{}
}

func (f *fakeLLM) Stream(ctx context.Context, req llm.Request, emit func(llm.Event) error) (llm.Result, error) {
	f.mu.Lock()
	i := len(f.requests)
	req.Messages = append([]llm.Message(nil), req.Messages...)
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	step := f.steps[i]
	for _, e := range step.events {
		if err := emit(e); err != nil {
			return llm.Result{}, err
		}
	}
	if step.block {
		close(f.blocked)
		<-ctx.Done()
		return llm.Result{}, ctx.Err()
	}
	return step.result, step.err
}

type fakeBots struct{}

func (fakeBots) ByID(_ context.Context, _, botID uuid.UUID) (domain.Bot, error) {
	return domain.Bot{ID: botID, Name: "小助手", Description: "a friendly bot"}, nil
}

func (fakeBots) MemoForBot(_ context.Context, userID, memoID uuid.UUID) (domain.Memo, error) {
	return domain.Memo{ID: memoID, UserID: userID, Content: "memo body", RevisionCount: 1}, nil
}

func (fakeBots) RevisionsForContext(context.Context, uuid.UUID, int32) ([]domain.MemoRevision, error) {
	return nil, nil
}

type fakeMemory struct{}

func (fakeMemory) BuildForMemo(context.Context, domain.Memo) (domain.BotMemoryContext, error) {
	return domain.BotMemoryContext{}, nil
}

func (fakeMemory) PersistForBot(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, domain.BotMemoryContext) error {
	return nil
}

type fakeConfigs struct{}

func (fakeConfigs) ChatConfig(context.Context, uuid.UUID) (domain.AIConfig, error) {
	return domain.AIConfig{Provider: "openai", BaseURL: "https://p.example", APIKey: "k", Model: "m"}, nil
}

type fakeImages struct{}

func (fakeImages) MemoImages(context.Context, uuid.UUID, uuid.UUID, int) ([]service.ImageInput, error) {
	return nil, nil
}

func (fakeImages) OwnedImages(_ context.Context, _ uuid.UUID, ids []uuid.UUID, limit int) ([]service.ImageInput, error) {
	out := []service.ImageInput{}
	for range ids[:min(len(ids), limit)] {
		out = append(out, service.ImageInput{MimeType: "image/png", Data: []byte{1}})
	}
	return out, nil
}

type fakeTZ struct{}

func (fakeTZ) Timezone(context.Context) *time.Location { return time.UTC }

type fakeToolbox struct{}

func (fakeToolbox) Definitions() []llm.Tool {
	return []llm.Tool{{Name: "search_memos", Parameters: map[string]any{"type": "object"}}}
}

func (fakeToolbox) Call(_ context.Context, name string, input any) (any, error) {
	if name != "search_memos" {
		return nil, errors.New("unknown tool")
	}
	return map[string]any{"n": 1, "query": input.(map[string]any)["q"]}, nil
}

// ---- fixture ----

type fixture struct {
	store  *fakeRunStore
	hub    *fakeHub
	llm    *fakeLLM
	runner *Runner
	run    Run
}

func newFixture(t *testing.T, withUserTurn bool, tools ToolProvider, steps ...fakeStep) *fixture {
	t.Helper()
	conv := Conversation{ID: uuid.New(), UserID: uuid.New(), MemoID: uuid.New(), BotID: uuid.New()}
	run := Run{ID: uuid.New(), ConversationID: conv.ID, AssistantMessageID: uuid.New(), Trigger: TriggerAuto, Status: RunQueued}
	var msgs []Message
	if withUserTurn {
		run.Trigger = TriggerUser
		msgs = append(msgs,
			Message{ID: uuid.New(), Role: "assistant", Status: StatusCompleted,
				Parts: []Part{{"type": "reasoning", "text": "old"}, {"type": "text", "text": "root answer"}}},
			Message{ID: uuid.New(), Role: "user", Status: StatusCompleted, Parts: []Part{
				{"type": "text", "text": "继续说"},
				{"type": "file", "mediaType": "image/png", "url": ResourceURL(uuid.New())},
			}},
		)
	}
	msgs = append(msgs, Message{ID: run.AssistantMessageID, Role: "assistant", Status: StatusStreaming, Parts: []Part{}})
	store := &fakeRunStore{conv: conv, runs: map[uuid.UUID]*Run{run.ID: &run}, msgs: msgs}
	hub := &fakeHub{}
	model := &fakeLLM{steps: steps, blocked: make(chan struct{})}
	var clock int64 = 1_000
	var clockMu sync.Mutex
	runner := NewRunner(Deps{
		Store: store, Hub: hub, LLM: model, Bots: fakeBots{}, Memory: fakeMemory{},
		Configs: fakeConfigs{}, Images: fakeImages{}, Timezones: fakeTZ{}, Tools: tools,
		Now: func() int64 {
			clockMu.Lock()
			defer clockMu.Unlock()
			clock += 400 // so emit checkpoints every few chunks
			return clock
		},
	})
	return &fixture{store: store, hub: hub, llm: model, runner: runner, run: run}
}

func (f *fixture) status() string {
	r, _ := f.store.RunByID(context.Background(), f.run.ID)
	return r.Status
}

// ---- tests ----

func TestRunnerFollowUpStreamsAndStores(t *testing.T) {
	f := newFixture(t, true, nil, fakeStep{
		events: []llm.Event{
			{Type: llm.EventReasoningDelta, Delta: "想想"},
			{Type: llm.EventTextDelta, Delta: "好"},
			{Type: llm.EventTextDelta, Delta: "的😀"},
		},
		result: llm.Result{Text: "好的😀", FinishReason: "stop", Usage: llm.Usage{TotalTokens: 5}},
	})
	if err := f.runner.Execute(context.Background(), f.run.ID, 1); err != nil {
		t.Fatal(err)
	}
	want := "start,start-step,reasoning-start,reasoning-delta,reasoning-end,text-start,text-delta,text-delta,text-end,finish-step,finish"
	if got := f.hub.types(); got != want {
		t.Fatalf("chunks:\n got %s\nwant %s", got, want)
	}
	if f.hub.chunks[0]["messageId"] != f.run.AssistantMessageID.String() || !f.hub.done {
		t.Fatalf("start=%v done=%v", f.hub.chunks[0], f.hub.done)
	}
	if f.status() != RunSucceeded {
		t.Fatalf("run status = %s", f.status())
	}
	msg := f.store.assistant(f.run.AssistantMessageID)
	if msg.Status != StatusCompleted || msg.Text() != "好的😀" {
		t.Fatalf("assistant = %+v", msg)
	}
	if f.store.checkpoints == 0 {
		t.Fatal("no checkpoint was written while streaming")
	}

	req := f.llm.requests[0]
	var roles []string
	for _, m := range req.Messages {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, ",") != "user,assistant,user" {
		t.Fatalf("roles = %v", roles)
	}
	if anchor, _ := req.Messages[0].Content.(string); !strings.Contains(anchor, "memo body") {
		t.Fatalf("memo anchor = %v", req.Messages[0].Content)
	}
	if req.Messages[1].Content != "root answer" {
		t.Fatalf("history assistant = %v (reasoning must not be sent)", req.Messages[1].Content)
	}
	if parts, ok := req.Messages[2].Content.([]any); !ok || len(parts) != 2 {
		t.Fatalf("question with image = %v", req.Messages[2].Content)
	}
	if !strings.Contains(req.SystemPrompt, "小助手") {
		t.Fatalf("system prompt missing the bot name: %q", req.SystemPrompt)
	}

	var statuses []string
	for _, b := range f.hub.broadcasts {
		statuses = append(statuses, b["status"].(string))
	}
	if strings.Join(statuses, ",") != "running,running,succeeded,succeeded" {
		t.Fatalf("broadcast statuses = %v", statuses)
	}
}

func TestRunnerAutoReplyUsesTheAutoPrompt(t *testing.T) {
	f := newFixture(t, false, nil, fakeStep{
		events: []llm.Event{{Type: llm.EventTextDelta, Delta: "hi"}},
		result: llm.Result{Text: "hi", FinishReason: "stop"},
	})
	if err := f.runner.Execute(context.Background(), f.run.ID, 1); err != nil {
		t.Fatal(err)
	}
	req := f.llm.requests[0]
	if len(req.Messages) != 1 || req.Messages[0].Role != "user" {
		t.Fatalf("auto messages = %+v", req.Messages)
	}
	if text, _ := req.Messages[0].Content.(string); !strings.Contains(text, "memo body") {
		t.Fatalf("auto prompt = %v", req.Messages[0].Content)
	}
	if f.status() != RunSucceeded {
		t.Fatalf("status = %s", f.status())
	}
}

func TestRunnerRunsToolsBetweenSteps(t *testing.T) {
	tools := func(context.Context, Conversation, domain.Bot) (Toolbox, error) { return fakeToolbox{}, nil }
	f := newFixture(t, true, tools,
		fakeStep{
			events: []llm.Event{
				{Type: llm.EventToolCallStart, ToolCallID: "c1", ToolName: "search_memos"},
				{Type: llm.EventToolCallDelta, ToolCallID: "c1", Delta: `{"q":"a"}`},
			},
			result: llm.Result{FinishReason: "tool_calls",
				ToolCalls: []llm.ToolCall{{ID: "c1", Name: "search_memos", Arguments: `{"q":"a"}`}}},
		},
		fakeStep{
			events: []llm.Event{{Type: llm.EventTextDelta, Delta: "找到一条"}},
			result: llm.Result{Text: "找到一条", FinishReason: "stop"},
		},
	)
	if err := f.runner.Execute(context.Background(), f.run.ID, 1); err != nil {
		t.Fatal(err)
	}
	if len(f.llm.requests) != 2 || len(f.llm.requests[0].Tools) != 1 {
		t.Fatalf("requests = %d tools = %v", len(f.llm.requests), f.llm.requests[0].Tools)
	}
	second := f.llm.requests[1].Messages
	call, result := second[len(second)-2], second[len(second)-1]
	if call.Role != "assistant" || len(call.ToolCalls) != 1 || result.Role != "tool" ||
		result.ToolCallID != "c1" || !strings.Contains(result.Content.(string), `"n":1`) {
		t.Fatalf("tool turns = %+v / %+v", call, result)
	}
	msg := f.store.assistant(f.run.AssistantMessageID)
	var kinds []string
	for _, p := range msg.Parts {
		kinds = append(kinds, p["type"].(string))
	}
	if strings.Join(kinds, ",") != "step-start,dynamic-tool,step-start,text" {
		t.Fatalf("parts = %v", kinds)
	}
	if msg.Parts[1]["state"] != "output-available" {
		t.Fatalf("tool part = %v", msg.Parts[1])
	}
	if r, _ := f.store.RunByID(context.Background(), f.run.ID); r.StepCount != 2 || r.Status != RunSucceeded {
		t.Fatalf("run = %+v", r)
	}
}

func runUntilBlocked(t *testing.T, f *fixture) (context.CancelFunc, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.runner.Execute(ctx, f.run.ID, 1) }()
	select {
	case <-f.llm.blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("the model call never started")
	}
	return cancel, done
}

func TestRunnerStopKeepsThePartialText(t *testing.T) {
	f := newFixture(t, true, nil, fakeStep{
		events: []llm.Event{{Type: llm.EventTextDelta, Delta: "半句"}},
		block:  true,
	})
	cancel, done := runUntilBlocked(t, f)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f.status() != RunCancelled || f.hub.last()["type"] != "abort" {
		t.Fatalf("status = %s last = %v", f.status(), f.hub.last())
	}
	msg := f.store.assistant(f.run.AssistantMessageID)
	if msg.Status != StatusInterrupted || msg.Text() != "半句" {
		t.Fatalf("assistant = %+v", msg)
	}
}

func TestRunnerShutdownMarksInterrupted(t *testing.T) {
	f := newFixture(t, true, nil, fakeStep{
		events: []llm.Event{{Type: llm.EventTextDelta, Delta: "半"}},
		block:  true,
	})
	cancel, done := runUntilBlocked(t, f)
	f.runner.BeginShutdown()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f.status() != RunInterrupted || f.hub.last()["type"] != "error" {
		t.Fatalf("status = %s last = %v", f.status(), f.hub.last())
	}
}

func TestRunnerRescueAttemptFinalisesWithoutGenerating(t *testing.T) {
	f := newFixture(t, true, nil)
	f.store.runs[f.run.ID].Status = RunRunning
	f.store.msgs[len(f.store.msgs)-1].Parts = []Part{{"type": "text", "text": "checkpointed"}}
	if err := f.runner.Execute(context.Background(), f.run.ID, 2); err != nil {
		t.Fatal(err)
	}
	if len(f.llm.requests) != 0 {
		t.Fatal("a rescued run called the model again")
	}
	msg := f.store.assistant(f.run.AssistantMessageID)
	if f.status() != RunInterrupted || msg.Text() != "checkpointed" || !f.hub.done {
		t.Fatalf("status = %s text = %q done = %v", f.status(), msg.Text(), f.hub.done)
	}
}

func TestRunnerProviderFailure(t *testing.T) {
	f := newFixture(t, true, nil, fakeStep{err: llm.ErrIdleTimeout})
	if err := f.runner.Execute(context.Background(), f.run.ID, 1); err != nil {
		t.Fatal(err)
	}
	msg := f.store.assistant(f.run.AssistantMessageID)
	if f.status() != RunFailed || msg.Status != StatusFailed || msg.ErrorMessage == nil ||
		*msg.ErrorMessage != "The model stopped responding." {
		t.Fatalf("status = %s msg = %+v", f.status(), msg)
	}
	if last := f.hub.last(); last["type"] != "error" || last["errorText"] != "The model stopped responding." {
		t.Fatalf("last chunk = %v", last)
	}
}

func TestRunnerSkipsARunThatAlreadyEnded(t *testing.T) {
	f := newFixture(t, true, nil)
	f.store.runs[f.run.ID].Status = RunCancelled
	if err := f.runner.Execute(context.Background(), f.run.ID, 1); err != nil {
		t.Fatal(err)
	}
	if len(f.llm.requests) != 0 || len(f.hub.chunks) != 0 {
		t.Fatal("an ended run was executed")
	}
}
