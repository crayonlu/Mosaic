package chat

import (
	"errors"

	"github.com/google/uuid"
)

// Run statuses.
const (
	RunQueued      = "queued"
	RunRunning     = "running"
	RunSucceeded   = "succeeded"
	RunFailed      = "failed"
	RunCancelled   = "cancelled"
	RunInterrupted = "interrupted"
)

// Run triggers.
const (
	TriggerUser       = "user"
	TriggerAuto       = "auto"
	TriggerRegenerate = "regenerate"
)

// ErrRunActive reports that a conversation already has a queued or running run.
var ErrRunActive = errors.New("chat: a run is already active for this conversation")

// Conversation is one bot's thread on one memo revision.
type Conversation struct {
	ID             uuid.UUID
	UserID         uuid.UUID
	MemoID         uuid.UUID
	BotID          uuid.UUID
	RevisionNumber *int32
	Title          string
	ActiveRunID    *uuid.UUID
	LastMessageAt  int64
	CreatedAt      int64
	UpdatedAt      int64
}

// Run is one generation of an assistant message.
type Run struct {
	ID                 uuid.UUID
	ConversationID     uuid.UUID
	AssistantMessageID uuid.UUID
	RiverJobID         *int64
	Trigger            string
	Status             string
	Model              string
	StepCount          int32
	CreatedAt          int64
	StartedAt          *int64
	FinishedAt         *int64
}

// Live reports whether the run can still produce output.
func (r Run) Live() bool { return r.Status == RunQueued || r.Status == RunRunning }

// StartRunInput describes a new run. UserMessage is nil for auto replies and
// regenerations.
type StartRunInput struct {
	ConversationID     uuid.UUID
	Trigger            string
	UserMessage        *Message
	AssistantMessageID uuid.UUID
	ParentMessageID    *uuid.UUID // regenerate: the user message being answered again
	SupersedeMessageID *uuid.UUID // regenerate: the answer being replaced
	Model              string
	Now                int64
}

// StartRunResult is the stored run. Existing is true when the client message had
// already been sent and the earlier run is returned instead of a new one.
type StartRunResult struct {
	Run         Run
	UserMessage *Message
	Assistant   Message
	Existing    bool
}

// FinishRunInput records how a run ended.
type FinishRunInput struct {
	RunID          uuid.UUID
	RunStatus      string
	MessageStatus  string
	Parts          []Part
	ErrorMessage   *string
	Usage          any
	StepCount      int32
	MessageMetaKey string // optional metadata key set to MessageMetaVal
	MessageMetaVal any
	Now            int64
}
