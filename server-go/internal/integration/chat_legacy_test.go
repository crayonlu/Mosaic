package integration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

type legacyNode struct {
	ID              string       `json:"id"`
	Content         string       `json:"content"`
	Status          string       `json:"status"`
	UserQuestion    *string      `json:"userQuestion"`
	ClientRequestID *string      `json:"clientRequestId"`
	ThreadCount     int64        `json:"threadCount"`
	LatestReplyID   string       `json:"latestReplyId"`
	Children        []legacyNode `json:"children"`
}

type legacyThread struct {
	LatestReplyID string `json:"latestReplyId"`
	Messages      []struct {
		ID              string  `json:"id"`
		Role            string  `json:"role"`
		Content         string  `json:"content"`
		Status          string  `json:"status"`
		ClientRequestID *string `json:"clientRequestId"`
	} `json:"messages"`
}

// TestLegacyBotEndpointsRunOnConversations drives the four endpoints older apps
// use and checks they are served from conversations and River runs.
func TestLegacyBotEndpointsRunOnConversations(t *testing.T) {
	e := newChatE2E(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	memo := e.h.seedMemoRow(t, "an older app wrote this")
	seedAutoReplyBot(t, e.h)

	res := e.request(t, ctx, http.MethodPost, "/api/memos/"+memo.id.String()+"/trigger-replies", "")
	res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("trigger = %d", res.StatusCode)
	}

	var roots []legacyNode
	waitFor(t, "the auto reply", func() bool {
		e.getJSON(t, "/api/memos/"+memo.id.String()+"/bot-replies", &roots)
		return len(roots) == 1 && roots[0].Status == "completed"
	})
	root := roots[0]
	if root.Content != "你好呀😀" || root.UserQuestion != nil || root.ThreadCount != 1 {
		t.Fatalf("root = %+v", root)
	}

	clientID := uuid.NewString()
	body := `{"question":"再说说","clientRequestId":"` + clientID + `"}`
	reply := func() (int, legacyNode) {
		res := e.request(t, ctx, http.MethodPost, "/api/bot-replies/"+root.ID+"/reply", body)
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		var node legacyNode
		if err := json.Unmarshal(raw, &node); err != nil {
			t.Fatalf("reply body %s: %v", raw, err)
		}
		return res.StatusCode, node
	}
	status, node := reply()
	if status != http.StatusCreated || node.Status != "completed" || node.Content != "你好呀😀" ||
		node.UserQuestion == nil || *node.UserQuestion != "再说说" || node.ThreadCount != 2 || node.LatestReplyID != node.ID {
		t.Fatalf("reply = %d %+v", status, node)
	}
	calls := e.provider.requests.Load()
	status, again := reply()
	if status != http.StatusCreated || again.ID != node.ID || e.provider.requests.Load() != calls {
		t.Fatalf("resend = %d %+v (provider calls %d→%d)", status, again, calls, e.provider.requests.Load())
	}

	var thread legacyThread
	e.getJSON(t, "/api/bot-replies/"+root.ID+"/thread", &thread)
	if len(thread.Messages) != 3 || thread.Messages[0].Role != "assistant" || thread.Messages[1].Role != "user" ||
		thread.Messages[1].Content != "再说说" || thread.Messages[1].ClientRequestID == nil ||
		*thread.Messages[1].ClientRequestID != clientID || thread.LatestReplyID != node.ID {
		t.Fatalf("thread = %+v", thread)
	}

	e.getJSON(t, "/api/memos/"+memo.id.String()+"/bot-replies", &roots)
	if len(roots) != 1 || len(roots[0].Children) != 1 || roots[0].Children[0].ID != node.ID {
		t.Fatalf("tree after reply = %+v", roots)
	}

	// A second trigger for the same revision does not start another auto reply.
	res = e.request(t, ctx, http.MethodPost, "/api/memos/"+memo.id.String()+"/trigger-replies", "")
	res.Body.Close()
	time.Sleep(300 * time.Millisecond)
	e.getJSON(t, "/api/memos/"+memo.id.String()+"/bot-replies", &roots)
	if len(roots) != 1 || roots[0].ThreadCount != 2 {
		t.Fatalf("tree after second trigger = %+v", roots)
	}
}
