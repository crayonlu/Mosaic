package tools

import (
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/adrg/frontmatter"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

const (
	maxSkillMarkdownBytes = 64 << 10
	maxSkillFiles         = 32
	maxSkillFileBytes     = 256 << 10
	maxSkillTotalBytes    = 1 << 20
	maxSkillPathLength    = 200
)

// Agent Skills names: lowercase letters and digits joined by single hyphens.
var skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// SkillDocument is a parsed SKILL.md.
type SkillDocument struct {
	Name        string
	Description string
	Body        string
}

// SkillFileInput is a reference file as uploaded.
type SkillFileInput struct {
	Path    string
	Content string
}

type skillFrontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// ParseSkill reads SKILL.md: YAML frontmatter with name and description, then
// the instructions, following the Agent Skills format.
func ParseSkill(markdown string) (SkillDocument, error) {
	if len(markdown) > maxSkillMarkdownBytes {
		return SkillDocument{}, domain.InvalidInput("SKILL.md is larger than 64 KB")
	}
	if !utf8.ValidString(markdown) {
		return SkillDocument{}, domain.InvalidInput("SKILL.md must be UTF-8 text")
	}
	var meta skillFrontmatter
	rest, err := frontmatter.MustParse(strings.NewReader(markdown), &meta)
	if err != nil {
		return SkillDocument{}, domain.InvalidInput("SKILL.md must start with YAML frontmatter holding name and description")
	}
	name := strings.TrimSpace(meta.Name)
	if len(name) > 64 || !skillNamePattern.MatchString(name) {
		return SkillDocument{}, domain.InvalidInput("A skill name uses 1-64 lowercase letters and digits joined by single hyphens")
	}
	desc := strings.TrimSpace(meta.Description)
	if desc == "" || utf8.RuneCountInString(desc) > 1024 {
		return SkillDocument{}, domain.InvalidInput("A skill description is 1-1024 characters")
	}
	body := strings.TrimSpace(string(rest))
	if body == "" {
		return SkillDocument{}, domain.InvalidInput("SKILL.md needs instructions after the frontmatter")
	}
	return SkillDocument{Name: name, Description: desc, Body: body}, nil
}

// ValidateSkillFiles checks reference file paths and sizes. Paths are
// relative, forward-slash and already clean (no "..", no empty segments).
func ValidateSkillFiles(files []SkillFileInput) ([]domain.SkillFile, error) {
	if len(files) > maxSkillFiles {
		return nil, domain.InvalidInputf("A skill can have at most %d reference files", maxSkillFiles)
	}
	out := make([]domain.SkillFile, 0, len(files))
	seen := map[string]bool{}
	total := 0
	for _, f := range files {
		p := f.Path
		if p == "" || len(p) > maxSkillPathLength || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") ||
			path.Clean(p) != p || p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.EqualFold(p, "SKILL.md") {
			return nil, domain.InvalidInputf("The file path %q is not allowed", p)
		}
		if seen[p] {
			return nil, domain.InvalidInputf("The file path %q appears twice", p)
		}
		seen[p] = true
		if !utf8.ValidString(f.Content) {
			return nil, domain.InvalidInputf("%s must be UTF-8 text", p)
		}
		if len(f.Content) > maxSkillFileBytes {
			return nil, domain.InvalidInputf("%s is larger than 256 KB", p)
		}
		total += len(f.Content)
		if total > maxSkillTotalBytes {
			return nil, domain.InvalidInput("A skill's files total more than 1 MB")
		}
		out = append(out, domain.SkillFile{Path: p, Content: f.Content, Size: int32(len(f.Content))})
	}
	return out, nil
}
