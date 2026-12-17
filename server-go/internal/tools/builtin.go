package tools

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/llm"
	"github.com/crayonlu/mosaic/server-go/internal/service"
)

// MemoSearcher ranks a user's memos (service.HybridSearchService).
type MemoSearcher interface {
	Search(ctx context.Context, userID string, query domain.MemoSearchQuery, embedding []float32) (service.HybridSearchResult, error)
}

// QueryEmbedder turns a search query into an embedding for the semantic leg.
type QueryEmbedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
}

// MemoReader reads one memo (service.MemoService).
type MemoReader interface {
	Get(ctx context.Context, userID string, memoID uuid.UUID) (service.MemoWithResources, error)
}

// DiaryReader reads one day's diary (service.DiaryService).
type DiaryReader interface {
	Get(ctx context.Context, userID string, date domain.Date) (*service.DiaryDetail, error)
}

// Builtins are the services the built-in tools read from. A missing one
// disables the tools that need it.
type Builtins struct {
	Search   MemoSearcher
	Embedder QueryEmbedder
	Memos    MemoReader
	Diaries  DiaryReader
}

// ToolInfo names a tool for the dashboard.
type ToolInfo struct {
	Name        string
	Description string
}

type builtinTool struct {
	def       llm.Tool
	available func(Builtins) bool
	run       func(ctx context.Context, b Builtins, userID string, in map[string]any) (any, error)
}

func objectSchema(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func prop(typ, desc string) map[string]any {
	return map[string]any{"type": typ, "description": desc}
}

var builtinTools = []builtinTool{
	{
		def: llm.Tool{
			Name:        "search_memos",
			Description: "Search the user's memos by meaning and keywords. Returns the best matches with short excerpts and their ids.",
			Parameters: objectSchema(map[string]any{
				"query":     prop("string", "What to look for"),
				"limit":     prop("integer", "How many memos to return, 1-10 (default 5)"),
				"startDate": prop("string", "Only memos on or after this date, YYYY-MM-DD"),
				"endDate":   prop("string", "Only memos on or before this date, YYYY-MM-DD"),
			}, "query"),
		},
		available: func(b Builtins) bool { return b.Search != nil },
		run:       searchMemos,
	},
	{
		def: llm.Tool{
			Name:        "read_memo",
			Description: "Read one of the user's memos in full by its id.",
			Parameters:  objectSchema(map[string]any{"id": prop("string", "The memo id")}, "id"),
		},
		available: func(b Builtins) bool { return b.Memos != nil },
		run:       readMemo,
	},
	{
		def: llm.Tool{
			Name:        "read_diary",
			Description: "Read the user's diary summary and mood for one day.",
			Parameters:  objectSchema(map[string]any{"date": prop("string", "The day, YYYY-MM-DD")}, "date"),
		},
		available: func(b Builtins) bool { return b.Diaries != nil },
		run:       readDiary,
	},
}

// BuiltinTools lists the built-in tools a bot can be given.
func BuiltinTools() []ToolInfo {
	out := make([]ToolInfo, 0, len(builtinTools))
	for _, t := range builtinTools {
		out = append(out, ToolInfo{Name: t.def.Name, Description: t.def.Description})
	}
	return out
}

func isBuiltin(name string) bool {
	for _, t := range builtinTools {
		if t.def.Name == name {
			return true
		}
	}
	return false
}

func searchMemos(ctx context.Context, b Builtins, userID string, in map[string]any) (any, error) {
	query := stringArg(in, "query")
	if query == "" {
		return nil, errors.New("query is required")
	}
	limit := intArg(in, "limit", 5, 1, 10)
	q := domain.MemoSearchQuery{Query: query, Page: 1, PageSize: uint32(limit)}
	if s := stringArg(in, "startDate"); s != "" {
		q.StartDate = &s
	}
	if s := stringArg(in, "endDate"); s != "" {
		q.EndDate = &s
	}
	var embedding []float32
	if b.Embedder != nil {
		// Without an embedding the search still ranks by keywords.
		if e, err := b.Embedder.EmbedQuery(ctx, query); err == nil {
			embedding = e
		}
	}
	res, err := b.Search.Search(ctx, userID, q, embedding)
	if err != nil {
		return nil, err
	}
	memos := make([]map[string]any, 0, len(res.Items))
	for _, item := range res.Items {
		m := item.Memo
		memos = append(memos, map[string]any{
			"id":        m.ID.String(),
			"createdAt": formatMillis(m.CreatedAt),
			"tags":      m.Tags,
			"excerpt":   truncate(m.Content, 280),
		})
	}
	return map[string]any{"total": res.Total, "memos": memos}, nil
}

func readMemo(ctx context.Context, b Builtins, userID string, in map[string]any) (any, error) {
	id, err := uuid.Parse(stringArg(in, "id"))
	if err != nil {
		return nil, errors.New("id must be a memo id")
	}
	memo, err := b.Memos.Get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	m := memo.Memo
	out := map[string]any{
		"id":         m.ID.String(),
		"createdAt":  formatMillis(m.CreatedAt),
		"tags":       m.Tags,
		"content":    truncate(m.Content, 6000),
		"imageCount": len(memo.Resources),
	}
	if m.AiSummary != nil && *m.AiSummary != "" {
		out["aiSummary"] = *m.AiSummary
	}
	return out, nil
}

func readDiary(ctx context.Context, b Builtins, userID string, in map[string]any) (any, error) {
	raw := stringArg(in, "date")
	date, err := domain.ParseDate(raw)
	if err != nil {
		return nil, errors.New("date must be YYYY-MM-DD")
	}
	detail, err := b.Diaries.Get(ctx, userID, date)
	if err != nil {
		return nil, err
	}
	if detail == nil {
		return nil, errors.New("there is no diary for that day")
	}
	return map[string]any{
		"date":      raw,
		"summary":   truncate(detail.Diary.Summary, 6000),
		"mood":      detail.Diary.MoodKey,
		"moodScore": detail.Diary.MoodScore,
		"memoCount": len(detail.Memos),
	}, nil
}

func formatMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func stringArg(in map[string]any, key string) string {
	s, _ := in[key].(string)
	return strings.TrimSpace(s)
}

func intArg(in map[string]any, key string, def, lo, hi int) int {
	n := def
	switch v := in[key].(type) {
	case float64:
		n = int(v)
	case string:
		if p, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			n = p
		}
	}
	return max(lo, min(hi, n))
}

// truncate keeps the first n characters and marks the cut.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…[truncated]"
}
