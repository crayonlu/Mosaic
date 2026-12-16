package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/chat"
	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/stream"
)

const maxChatBody = 1 << 20

// registerChatRoutes mounts the streaming conversation endpoints. The chat and
// stream endpoints speak the AI SDK UI Message Stream protocol.
func registerChatRoutes(r chi.Router, chats *chat.Service, hub *stream.Hub) {
	serve(r, "/memos/{id}/conversations", map[string]http.HandlerFunc{
		http.MethodGet:  listConversationsHandler(chats),
		http.MethodPost: openConversationHandler(chats),
	})
	serve(r, "/conversations/{id}/messages", map[string]http.HandlerFunc{
		http.MethodGet: conversationMessagesHandler(chats),
	})
	serve(r, "/conversations/{id}/chat", map[string]http.HandlerFunc{
		http.MethodPost: chatSendHandler(chats, hub),
	})
	serve(r, "/conversations/{id}/stream", map[string]http.HandlerFunc{
		http.MethodGet: chatResumeHandler(chats, hub),
	})
	serve(r, "/runs/{id}/cancel", map[string]http.HandlerFunc{
		http.MethodPost: cancelRunHandler(chats),
	})
	serve(r, "/stream", map[string]http.HandlerFunc{
		http.MethodGet: userStreamHandler(hub),
	})
}

type uiMessageDTO struct {
	ID       string         `json:"id"`
	Role     string         `json:"role"`
	Parts    []chat.Part    `json:"parts"`
	Metadata map[string]any `json:"metadata"`
}

func toUIMessage(m chat.Message) uiMessageDTO {
	meta := make(map[string]any, len(m.Metadata)+4)
	for k, v := range m.Metadata {
		meta[k] = v
	}
	meta["status"] = m.Status
	meta["createdAt"] = m.CreatedAt
	if m.ErrorMessage != nil {
		meta["errorMessage"] = *m.ErrorMessage
	}
	if m.ClientMessageID != nil {
		meta["clientMessageId"] = m.ClientMessageID.String()
	}
	parts := m.Parts
	if parts == nil {
		parts = []chat.Part{}
	}
	return uiMessageDTO{ID: m.ID.String(), Role: m.Role, Parts: parts, Metadata: meta}
}

type conversationDTO struct {
	ID             string            `json:"id"`
	MemoID         string            `json:"memoId"`
	Bot            domain.BotSummary `json:"bot"`
	RevisionNumber *int32            `json:"revisionNumber"`
	ActiveRunID    *string           `json:"activeRunId"`
	LastMessageAt  int64             `json:"lastMessageAt"`
	CreatedAt      int64             `json:"createdAt"`
	LastMessage    *uiMessageDTO     `json:"lastMessage"`
}

func toConversationDTO(v chat.ConversationView) conversationDTO {
	dto := conversationDTO{
		ID: v.ID.String(), MemoID: v.MemoID.String(), Bot: v.Bot, RevisionNumber: v.RevisionNumber,
		LastMessageAt: v.LastMessageAt, CreatedAt: v.CreatedAt,
	}
	if v.ActiveRunID != nil {
		id := v.ActiveRunID.String()
		dto.ActiveRunID = &id
	}
	if v.LastMessage != nil {
		m := toUIMessage(*v.LastMessage)
		dto.LastMessage = &m
	}
	return dto
}

func listConversationsHandler(chats *chat.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := callerID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		memoID, err := pathIDParam(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		views, err := chats.Conversations(r.Context(), userID, memoID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		out := make([]conversationDTO, 0, len(views))
		for _, v := range views {
			out = append(out, toConversationDTO(v))
		}
		WriteJSON(w, http.StatusOK, out)
	}
}

type openConversationRequest struct {
	BotID string `json:"botId" validate:"required"`
}

func openConversationHandler(chats *chat.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := callerID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		memoID, err := pathIDParam(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		var req openConversationRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, r, err)
			return
		}
		botID, err := uuid.Parse(req.BotID)
		if err != nil {
			writeError(w, r, domain.InvalidUUID(err))
			return
		}
		view, err := chats.OpenConversation(r.Context(), userID, memoID, botID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, toConversationDTO(view))
	}
}

func conversationMessagesHandler(chats *chat.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := callerID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		convID, err := pathIDParam(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		msgs, err := chats.History(r.Context(), userID, convID, before, limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		out := make([]uiMessageDTO, 0, len(msgs))
		for _, m := range msgs {
			out = append(out, toUIMessage(m))
		}
		WriteJSON(w, http.StatusOK, out)
	}
}

type chatUIMessage struct {
	ID    string      `json:"id"`
	Role  string      `json:"role"`
	Parts []chat.Part `json:"parts"`
}

// chatRequest is the AI SDK DefaultChatTransport body. Clients send only the
// last message (prepareSendMessagesRequest); a full messages array also works.
type chatRequest struct {
	ID              string          `json:"id"`
	Trigger         string          `json:"trigger"`
	MessageID       string          `json:"messageId"`
	Message         *chatUIMessage  `json:"message"`
	Messages        []chatUIMessage `json:"messages"`
	ClientMessageID string          `json:"clientMessageId"`
}

func chatSendHandler(chats *chat.Service, hub *stream.Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := callerID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		convID, err := pathIDParam(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxChatBody)
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, r, domain.InvalidInput("Malformed JSON body"))
			return
		}

		var res chat.StartRunResult
		if req.Trigger == "regenerate-message" {
			res, err = chats.Regenerate(r.Context(), userID, convID)
		} else {
			msg := req.Message
			if msg == nil && len(req.Messages) > 0 {
				msg = &req.Messages[len(req.Messages)-1]
			}
			if msg == nil || msg.Role != "user" {
				writeError(w, r, domain.InvalidInput("A user message is required"))
				return
			}
			clientID := req.ClientMessageID
			if clientID == "" {
				clientID = msg.ID
			}
			res, err = chats.Send(r.Context(), userID, convID, chat.SendInput{ClientMessageID: clientID, Parts: msg.Parts})
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		if res.Existing && !res.Run.Live() {
			// A resend of a finished turn: replay the stored answer instead of
			// waiting on events that may have expired.
			writeStoredMessageStream(w, res.Assistant)
			return
		}
		hub.ServeRun(w, r, res.Run.ID)
	}
}

// chatResumeHandler follows the conversation's live run from its start, as AI
// SDK useChat({resume:true}) expects. Without a live run it answers 204.
func chatResumeHandler(chats *chat.Service, hub *stream.Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := callerID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		convID, err := pathIDParam(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		run, ok, err := chats.ActiveRun(r.Context(), userID, convID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		hub.ServeRun(w, r, run.ID)
	}
}

func cancelRunHandler(chats *chat.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := callerID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		runID, err := pathIDParam(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if err := chats.Cancel(r.Context(), userID, runID); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// userStreamHandler streams the caller's notifications (run started/finished,
// new auto replies) until the client disconnects.
func userStreamHandler(hub *stream.Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := callerID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		id, err := uuid.Parse(userID)
		if err != nil {
			writeError(w, r, domain.InvalidUUID(err))
			return
		}
		hub.ServeTopic(w, r, stream.UserTopic(id))
	}
}

// adminStreamHandler streams dashboard notifications.
func adminStreamHandler(hub *stream.Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hub.ServeTopic(w, r, stream.AdminTopic)
	}
}

// writeStoredMessageStream renders a finished assistant message as a complete
// UI Message Stream.
func writeStoredMessageStream(w http.ResponseWriter, m chat.Message) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set(stream.ProtocolHeader, "v1")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	send(map[string]any{"type": "start", "messageId": m.ID.String(), "messageMetadata": toUIMessage(m).Metadata})
	for i, p := range m.Parts {
		kind, _ := p["type"].(string)
		id := fmt.Sprintf("%s-%d", kind, i)
		switch {
		case kind == "step-start":
			send(map[string]any{"type": "start-step"})
		case kind == "text" || kind == "reasoning":
			text, _ := p["text"].(string)
			send(map[string]any{"type": kind + "-start", "id": id})
			send(map[string]any{"type": kind + "-delta", "id": id, "delta": text})
			send(map[string]any{"type": kind + "-end", "id": id})
		case kind == "dynamic-tool":
			callID, _ := p["toolCallId"].(string)
			send(map[string]any{"type": "tool-input-available", "toolCallId": callID,
				"toolName": p["toolName"], "input": p["input"], "dynamic": true})
			switch p["state"] {
			case "output-available":
				send(map[string]any{"type": "tool-output-available", "toolCallId": callID,
					"output": p["output"], "dynamic": true})
			case "output-error":
				send(map[string]any{"type": "tool-output-error", "toolCallId": callID,
					"errorText": p["errorText"], "dynamic": true})
			}
		case strings.HasPrefix(kind, "data-"):
			send(p)
		}
	}
	switch {
	case m.Status == chat.StatusFailed && m.ErrorMessage != nil:
		send(map[string]any{"type": "error", "errorText": *m.ErrorMessage})
	case m.Status == chat.StatusInterrupted:
		send(map[string]any{"type": "abort", "reason": "interrupted"})
	default:
		send(map[string]any{"type": "finish", "finishReason": "stop"})
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	_ = http.NewResponseController(w).Flush()
}
