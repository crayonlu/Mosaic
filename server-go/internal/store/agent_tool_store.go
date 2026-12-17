package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

const mcpServerColumns = `id, user_id, name, url, headers_sealed, header_names, enabled,
	tools_cache, last_error, checked_at, created_at, updated_at`

const skillColumns = `id, user_id, name, description, body, enabled, version, created_at, updated_at`

// AgentToolStore reads and writes MCP servers, skills and bot capabilities.
type AgentToolStore struct {
	pool *pgxpool.Pool
}

func NewAgentToolStore(pool *pgxpool.Pool) *AgentToolStore {
	return &AgentToolStore{pool: pool}
}

func uniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ---- MCP servers ----

func scanMCPServer(row pgx.Row) (domain.MCPServer, error) {
	var (
		s     domain.MCPServer
		names []byte
		tools []byte
	)
	err := row.Scan(&s.ID, &s.UserID, &s.Name, &s.URL, &s.HeadersSealed, &names, &s.Enabled,
		&tools, &s.LastError, &s.CheckedAt, &s.CreatedAt, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.MCPServer{}, domain.ErrNoRows
	}
	if err != nil {
		return domain.MCPServer{}, err
	}
	_ = json.Unmarshal(names, &s.HeaderNames)
	_ = json.Unmarshal(tools, &s.Tools)
	if s.HeaderNames == nil {
		s.HeaderNames = []string{}
	}
	if s.Tools == nil {
		s.Tools = []domain.MCPTool{}
	}
	return s, nil
}

func collectMCPServers(rows pgx.Rows, err error) ([]domain.MCPServer, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.MCPServer, error) { return scanMCPServer(row) })
}

func (s *AgentToolStore) ListMCPServers(ctx context.Context, userID uuid.UUID) ([]domain.MCPServer, error) {
	return collectMCPServers(s.pool.Query(ctx,
		`SELECT `+mcpServerColumns+` FROM mcp_servers WHERE user_id = $1 ORDER BY created_at, name`, userID))
}

func (s *AgentToolStore) MCPServer(ctx context.Context, userID, id uuid.UUID) (domain.MCPServer, error) {
	return scanMCPServer(s.pool.QueryRow(ctx,
		`SELECT `+mcpServerColumns+` FROM mcp_servers WHERE id = $1 AND user_id = $2`, id, userID))
}

func headerNamesJSON(names []string) (string, error) {
	if names == nil {
		names = []string{}
	}
	raw, err := json.Marshal(names)
	return string(raw), err
}

func (s *AgentToolStore) CreateMCPServer(ctx context.Context, srv domain.MCPServer) (domain.MCPServer, error) {
	names, err := headerNamesJSON(srv.HeaderNames)
	if err != nil {
		return domain.MCPServer{}, err
	}
	out, err := scanMCPServer(s.pool.QueryRow(ctx,
		`INSERT INTO mcp_servers (user_id, name, url, headers_sealed, header_names, enabled, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $7)
		 RETURNING `+mcpServerColumns,
		srv.UserID, srv.Name, srv.URL, srv.HeadersSealed, names, srv.Enabled, srv.CreatedAt))
	if uniqueViolation(err) {
		return domain.MCPServer{}, domain.Conflict("An MCP server with this name already exists")
	}
	return out, err
}

// UpdateMCPServer saves name, URL, headers and enabled. A new URL drops the
// cached tool list, which belonged to the old server.
func (s *AgentToolStore) UpdateMCPServer(ctx context.Context, srv domain.MCPServer) (domain.MCPServer, error) {
	names, err := headerNamesJSON(srv.HeaderNames)
	if err != nil {
		return domain.MCPServer{}, err
	}
	out, err := scanMCPServer(s.pool.QueryRow(ctx,
		`UPDATE mcp_servers SET name = $3, url = $4, headers_sealed = $5, header_names = $6::jsonb,
		        enabled = $7, updated_at = $8,
		        tools_cache = CASE WHEN url = $4 THEN tools_cache ELSE '[]'::jsonb END
		 WHERE id = $1 AND user_id = $2
		 RETURNING `+mcpServerColumns,
		srv.ID, srv.UserID, srv.Name, srv.URL, srv.HeadersSealed, names, srv.Enabled, srv.UpdatedAt))
	if uniqueViolation(err) {
		return domain.MCPServer{}, domain.Conflict("An MCP server with this name already exists")
	}
	return out, err
}

// SetMCPTools records a check. A nil tool list keeps the cached one.
func (s *AgentToolStore) SetMCPTools(ctx context.Context, id uuid.UUID, tools []domain.MCPTool, lastError *string, checkedAt int64) (domain.MCPServer, error) {
	var raw *string
	if tools != nil {
		b, err := json.Marshal(tools)
		if err != nil {
			return domain.MCPServer{}, err
		}
		text := string(b)
		raw = &text
	}
	return scanMCPServer(s.pool.QueryRow(ctx,
		`UPDATE mcp_servers SET tools_cache = COALESCE($2::jsonb, tools_cache), last_error = $3, checked_at = $4
		 WHERE id = $1
		 RETURNING `+mcpServerColumns,
		id, raw, lastError, checkedAt))
}

func (s *AgentToolStore) DeleteMCPServer(ctx context.Context, userID, id uuid.UUID) (bool, error) {
	return s.deleteOwned(ctx, `DELETE FROM mcp_servers WHERE id = $1 AND user_id = $2`, domain.CapabilityMCP, userID, id)
}

// deleteOwned removes a server or skill and every bot's grant of it.
func (s *AgentToolStore) deleteOwned(ctx context.Context, query, kind string, userID, id uuid.UUID) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, query, id, userID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM bot_capabilities WHERE kind = $1 AND ref = $2`, kind, id.String()); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// ---- skills ----

func scanSkill(row pgx.Row) (domain.Skill, error) {
	var sk domain.Skill
	err := row.Scan(&sk.ID, &sk.UserID, &sk.Name, &sk.Description, &sk.Body, &sk.Enabled,
		&sk.Version, &sk.CreatedAt, &sk.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Skill{}, domain.ErrNoRows
	}
	if err != nil {
		return domain.Skill{}, err
	}
	sk.Files = []domain.SkillFile{}
	return sk, nil
}

func (s *AgentToolStore) querySkills(ctx context.Context, query string, args ...any) ([]domain.Skill, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	skills, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Skill, error) { return scanSkill(row) })
	if err != nil {
		return nil, err
	}
	return skills, s.attachFileList(ctx, skills)
}

// attachFileList fills each skill's file paths and sizes, without content.
func (s *AgentToolStore) attachFileList(ctx context.Context, skills []domain.Skill) error {
	if len(skills) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(skills))
	index := make(map[uuid.UUID]int, len(skills))
	for i, sk := range skills {
		ids[i] = sk.ID
		index[sk.ID] = i
	}
	rows, err := s.pool.Query(ctx,
		`SELECT skill_id, path, size FROM skill_files WHERE skill_id = ANY($1) ORDER BY path`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id uuid.UUID
			f  domain.SkillFile
		)
		if err := rows.Scan(&id, &f.Path, &f.Size); err != nil {
			return err
		}
		if i, ok := index[id]; ok {
			skills[i].Files = append(skills[i].Files, f)
		}
	}
	return rows.Err()
}

func (s *AgentToolStore) ListSkills(ctx context.Context, userID uuid.UUID) ([]domain.Skill, error) {
	return s.querySkills(ctx, `SELECT `+skillColumns+` FROM skills WHERE user_id = $1 ORDER BY name`, userID)
}

func (s *AgentToolStore) Skill(ctx context.Context, userID, id uuid.UUID) (domain.Skill, error) {
	skills, err := s.querySkills(ctx, `SELECT `+skillColumns+` FROM skills WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return domain.Skill{}, err
	}
	if len(skills) == 0 {
		return domain.Skill{}, domain.ErrNoRows
	}
	return skills[0], nil
}

func (s *AgentToolStore) SkillFile(ctx context.Context, skillID uuid.UUID, path string) (domain.SkillFile, error) {
	var f domain.SkillFile
	err := s.pool.QueryRow(ctx,
		`SELECT path, content, size FROM skill_files WHERE skill_id = $1 AND path = $2`, skillID, path).
		Scan(&f.Path, &f.Content, &f.Size)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SkillFile{}, domain.ErrNoRows
	}
	return f, err
}

// UpsertSkill inserts a skill, or replaces the one with the same name (keeping
// its enabled flag and bumping its version), together with its files.
func (s *AgentToolStore) UpsertSkill(ctx context.Context, skill domain.Skill) (domain.Skill, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Skill{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out, err := scanSkill(tx.QueryRow(ctx,
		`INSERT INTO skills (user_id, name, description, body, enabled, version, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 1, $6, $6)
		 ON CONFLICT (user_id, name) DO UPDATE
		   SET description = EXCLUDED.description, body = EXCLUDED.body,
		       version = skills.version + 1, updated_at = EXCLUDED.updated_at
		 RETURNING `+skillColumns,
		skill.UserID, skill.Name, skill.Description, skill.Body, skill.Enabled, skill.UpdatedAt))
	if err != nil {
		return domain.Skill{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM skill_files WHERE skill_id = $1`, out.ID); err != nil {
		return domain.Skill{}, err
	}
	for _, f := range skill.Files {
		if _, err := tx.Exec(ctx,
			`INSERT INTO skill_files (skill_id, path, content, size) VALUES ($1, $2, $3, $4)`,
			out.ID, f.Path, f.Content, f.Size); err != nil {
			return domain.Skill{}, err
		}
		out.Files = append(out.Files, domain.SkillFile{Path: f.Path, Size: f.Size})
	}
	return out, tx.Commit(ctx)
}

func (s *AgentToolStore) SetSkillEnabled(ctx context.Context, userID, id uuid.UUID, enabled bool, now int64) (domain.Skill, error) {
	skills, err := s.querySkills(ctx,
		`UPDATE skills SET enabled = $3, updated_at = $4 WHERE id = $1 AND user_id = $2 RETURNING `+skillColumns,
		id, userID, enabled, now)
	if err != nil {
		return domain.Skill{}, err
	}
	if len(skills) == 0 {
		return domain.Skill{}, domain.ErrNoRows
	}
	return skills[0], nil
}

func (s *AgentToolStore) DeleteSkill(ctx context.Context, userID, id uuid.UUID) (bool, error) {
	return s.deleteOwned(ctx, `DELETE FROM skills WHERE id = $1 AND user_id = $2`, domain.CapabilitySkill, userID, id)
}

// ---- bot capabilities ----

func (s *AgentToolStore) BotCapabilities(ctx context.Context, botID uuid.UUID) ([]domain.BotCapability, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT kind, ref FROM bot_capabilities WHERE bot_id = $1 ORDER BY kind, ref`, botID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.BotCapability, error) {
		var c domain.BotCapability
		err := row.Scan(&c.Kind, &c.Ref)
		return c, err
	})
}

func (s *AgentToolStore) ReplaceBotCapabilities(ctx context.Context, botID uuid.UUID, caps []domain.BotCapability, now int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM bot_capabilities WHERE bot_id = $1`, botID); err != nil {
		return err
	}
	for _, c := range caps {
		if _, err := tx.Exec(ctx,
			`INSERT INTO bot_capabilities (bot_id, kind, ref, created_at) VALUES ($1, $2, $3, $4)`,
			botID, c.Kind, c.Ref, now); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// BotToolset loads what the user's bot may use in a run: its built-in tools and
// its enabled MCP servers and skills.
func (s *AgentToolStore) BotToolset(ctx context.Context, userID, botID uuid.UUID) (domain.BotToolset, error) {
	set := domain.BotToolset{}
	rows, err := s.pool.Query(ctx,
		`SELECT c.ref FROM bot_capabilities c JOIN bots b ON b.id = c.bot_id
		 WHERE c.bot_id = $1 AND b.user_id = $2 AND c.kind = 'builtin' ORDER BY c.ref`, botID, userID)
	if err != nil {
		return set, err
	}
	if set.Builtins, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return set, err
	}
	if set.Servers, err = collectMCPServers(s.pool.Query(ctx,
		`SELECT `+mcpServerColumns+` FROM mcp_servers
		 WHERE user_id = $1 AND enabled
		   AND id::text IN (SELECT ref FROM bot_capabilities WHERE bot_id = $2 AND kind = 'mcp')
		 ORDER BY name`, userID, botID)); err != nil {
		return set, err
	}
	if set.Skills, err = s.querySkills(ctx,
		`SELECT `+skillColumns+` FROM skills
		 WHERE user_id = $1 AND enabled
		   AND id::text IN (SELECT ref FROM bot_capabilities WHERE bot_id = $2 AND kind = 'skill')
		 ORDER BY name`, userID, botID); err != nil {
		return set, err
	}
	return set, nil
}
