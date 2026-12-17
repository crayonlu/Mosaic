package httpapi

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestRequestLoggerSupportsStreaming guards the SSE path: a handler behind
// RequestLogger must be able to flush and clear its write deadline through
// http.ResponseController, and the client must see the first event before the
// handler finishes.
func TestRequestLoggerSupportsStreaming(t *testing.T) {
	release := make(chan struct{})
	flushErr := make(chan error, 1)

	handler := RequestLogger()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		if err := rc.SetWriteDeadline(time.Time{}); err != nil {
			flushErr <- fmt.Errorf("SetWriteDeadline: %w", err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: first\n\n")
		flushErr <- rc.Flush()
		<-release
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))

	srv := httptest.NewServer(handler)
	defer srv.Close()
	defer close(release)

	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	if err := <-flushErr; err != nil {
		t.Fatalf("flush through RequestLogger failed: %v", err)
	}

	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(line) != "data: first" {
		t.Fatalf("first line = %q, want the flushed event before the handler returns", line)
	}
}

func TestCORSAllowsStreamingHeaders(t *testing.T) {
	h := CORS(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	preflight := httptest.NewRequest(http.MethodOptions, "/api/conversations/x/stream", nil)
	preflight.Header.Set("Origin", "https://admin.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, preflight)
	allow := rec.Header().Get("Access-Control-Allow-Headers")
	for _, want := range []string{"Last-Event-ID", "Idempotency-Key", "Authorization"} {
		if !strings.Contains(allow, want) {
			t.Errorf("Access-Control-Allow-Headers = %q, missing %s", allow, want)
		}
	}

	get := httptest.NewRequest(http.MethodGet, "/api/conversations/x/stream", nil)
	get.Header.Set("Origin", "https://admin.example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, get)
	if got := rec.Header().Get("Access-Control-Expose-Headers"); !strings.Contains(got, "x-vercel-ai-ui-message-stream") {
		t.Errorf("Access-Control-Expose-Headers = %q, want x-vercel-ai-ui-message-stream", got)
	}
}
