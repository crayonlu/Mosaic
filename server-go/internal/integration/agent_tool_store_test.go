package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/store"
)

func TestAgentToolStoreServersSkillsAndCapabilities(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	s := store.NewAgentToolStore(h.pool)
	botID := seedAutoReplyBot(t, h)
	now := time.Now().UnixMilli()

	// MCP servers.
	srv, err := s.CreateMCPServer(ctx, domain.MCPServer{
		UserID: h.userID, Name: "docs", URL: "https://mcp.example.com/mcp",
		HeadersSealed: []byte{1, 2, 3}, HeaderNames: []string{"Authorization"},
		Enabled: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if srv.ID == uuid.Nil || len(srv.HeaderNames) != 1 || string(srv.HeadersSealed) != "\x01\x02\x03" || len(srv.Tools) != 0 {
		t.Fatalf("created server = %+v", srv)
	}
	_, err = s.CreateMCPServer(ctx, domain.MCPServer{
		UserID: h.userID, Name: "docs", URL: "https://other.example.com/mcp", CreatedAt: now, UpdatedAt: now,
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate name err = %v", err)
	}
	if _, err := s.MCPServer(ctx, uuid.New(), srv.ID); !errors.Is(err, domain.ErrNoRows) {
		t.Fatalf("another user's server err = %v, want not found", err)
	}

	listed := []domain.MCPTool{{Name: "search", Description: "Search docs", InputSchema: map[string]any{"type": "object"}}}
	srv, err = s.SetMCPTools(ctx, srv.ID, listed, nil, now+1)
	if err != nil || len(srv.Tools) != 1 || srv.Tools[0].Name != "search" || srv.CheckedAt == nil || srv.LastError != nil {
		t.Fatalf("set tools = %+v, %v", srv, err)
	}
	failure := "connection refused"
	srv, err = s.SetMCPTools(ctx, srv.ID, nil, &failure, now+2)
	if err != nil || len(srv.Tools) != 1 || srv.LastError == nil || *srv.LastError != failure {
		t.Fatalf("failed check = %+v, %v; want the cached tools kept", srv, err)
	}
	srv.Name = "docs-renamed"
	srv.UpdatedAt = now + 3
	srv, err = s.UpdateMCPServer(ctx, srv)
	if err != nil || srv.Name != "docs-renamed" || len(srv.Tools) != 1 {
		t.Fatalf("rename = %+v, %v; want the cached tools kept", srv, err)
	}
	srv.URL = "https://moved.example.com/mcp"
	srv, err = s.UpdateMCPServer(ctx, srv)
	if err != nil || len(srv.Tools) != 0 {
		t.Fatalf("new URL = %+v, %v; want the cached tools dropped", srv, err)
	}
	off, err := s.CreateMCPServer(ctx, domain.MCPServer{
		UserID: h.userID, Name: "off", URL: "https://off.example.com/mcp", Enabled: false, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if servers, err := s.ListMCPServers(ctx, h.userID); err != nil || len(servers) != 2 {
		t.Fatalf("list servers = %d, %v", len(servers), err)
	}

	// Skills: a re-upload replaces files, bumps the version and keeps the enabled flag.
	skill, err := s.UpsertSkill(ctx, domain.Skill{
		UserID: h.userID, Name: "demo", Description: "v1", Body: "Use it.", Enabled: true, UpdatedAt: now,
		Files: []domain.SkillFile{{Path: "a.md", Content: "alpha", Size: 5}, {Path: "b.md", Content: "beta", Size: 4}},
	})
	if err != nil || skill.Version != 1 || len(skill.Files) != 2 || !skill.Enabled {
		t.Fatalf("upload = %+v, %v", skill, err)
	}
	if _, err := s.SetSkillEnabled(ctx, h.userID, skill.ID, false, now+1); err != nil {
		t.Fatal(err)
	}
	again, err := s.UpsertSkill(ctx, domain.Skill{
		UserID: h.userID, Name: "demo", Description: "v2", Body: "Use it.", Enabled: true, UpdatedAt: now + 2,
		Files: []domain.SkillFile{{Path: "a.md", Content: "alpha2", Size: 6}},
	})
	if err != nil || again.ID != skill.ID || again.Version != 2 || again.Enabled || len(again.Files) != 1 {
		t.Fatalf("re-upload = %+v, %v", again, err)
	}
	if file, err := s.SkillFile(ctx, skill.ID, "a.md"); err != nil || file.Content != "alpha2" || file.Size != 6 {
		t.Fatalf("skill file = %+v, %v", file, err)
	}
	if _, err := s.SkillFile(ctx, skill.ID, "b.md"); !errors.Is(err, domain.ErrNoRows) {
		t.Fatalf("replaced file err = %v, want not found", err)
	}
	got, err := s.Skill(ctx, h.userID, skill.ID)
	if err != nil || got.Body != "Use it." || got.Description != "v2" || len(got.Files) != 1 || got.Files[0].Content != "" {
		t.Fatalf("skill = %+v, %v", got, err)
	}
	if _, err := s.Skill(ctx, uuid.New(), skill.ID); !errors.Is(err, domain.ErrNoRows) {
		t.Fatalf("another user's skill err = %v, want not found", err)
	}
	if _, err := s.SetSkillEnabled(ctx, h.userID, skill.ID, true, now+3); err != nil {
		t.Fatal(err)
	}
	offSkill, err := s.UpsertSkill(ctx, domain.Skill{
		UserID: h.userID, Name: "off-skill", Description: "off", Body: "Unused.", Enabled: false, UpdatedAt: now,
	})
	if err != nil || offSkill.Enabled {
		t.Fatalf("disabled skill = %+v, %v", offSkill, err)
	}

	// Capabilities: the toolset holds only enabled servers and skills of the owner.
	caps := []domain.BotCapability{
		{Kind: domain.CapabilityBuiltin, Ref: "search_memos"},
		{Kind: domain.CapabilityMCP, Ref: srv.ID.String()},
		{Kind: domain.CapabilityMCP, Ref: off.ID.String()},
		{Kind: domain.CapabilitySkill, Ref: skill.ID.String()},
		{Kind: domain.CapabilitySkill, Ref: offSkill.ID.String()},
	}
	if err := s.ReplaceBotCapabilities(ctx, botID, caps, now); err != nil {
		t.Fatal(err)
	}
	if stored, err := s.BotCapabilities(ctx, botID); err != nil || len(stored) != len(caps) {
		t.Fatalf("capabilities = %+v, %v", stored, err)
	}
	set, err := s.BotToolset(ctx, h.userID, botID)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Builtins) != 1 || set.Builtins[0] != "search_memos" ||
		len(set.Servers) != 1 || set.Servers[0].ID != srv.ID ||
		len(set.Skills) != 1 || set.Skills[0].ID != skill.ID || len(set.Skills[0].Files) != 1 {
		t.Fatalf("toolset = %+v", set)
	}
	stranger, err := s.BotToolset(ctx, uuid.New(), botID)
	if err != nil || len(stranger.Builtins)+len(stranger.Servers)+len(stranger.Skills) != 0 {
		t.Fatalf("another user's toolset = %+v, %v", stranger, err)
	}

	// Deleting a server or skill removes every bot's grant of it.
	if ok, err := s.DeleteSkill(ctx, h.userID, skill.ID); err != nil || !ok {
		t.Fatalf("delete skill = %v, %v", ok, err)
	}
	if ok, err := s.DeleteSkill(ctx, h.userID, skill.ID); err != nil || ok {
		t.Fatalf("delete skill twice = %v, %v", ok, err)
	}
	if ok, err := s.DeleteMCPServer(ctx, uuid.New(), off.ID); err != nil || ok {
		t.Fatalf("another user's delete = %v, %v", ok, err)
	}
	if ok, err := s.DeleteMCPServer(ctx, h.userID, srv.ID); err != nil || !ok {
		t.Fatalf("delete server = %v, %v", ok, err)
	}
	if stored, err := s.BotCapabilities(ctx, botID); err != nil || len(stored) != 3 {
		t.Fatalf("capabilities after deletes = %+v, %v", stored, err)
	}
	if err := s.ReplaceBotCapabilities(ctx, botID, nil, now); err != nil {
		t.Fatal(err)
	}
	if stored, err := s.BotCapabilities(ctx, botID); err != nil || len(stored) != 0 {
		t.Fatalf("cleared capabilities = %+v, %v", stored, err)
	}
}
