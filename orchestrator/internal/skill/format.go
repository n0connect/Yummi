package skill

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/renameio/v2"
	"go.yaml.in/yaml/v3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// format.go is the one reader and writer of the Agent Skills form:
// <skills dir>/<name>/SKILL.md, YAML frontmatter followed by the knowledge text.

// FileName is the file every skill directory holds.
const FileName = "SKILL.md"

const (
	frontmatterOpen  = "---\n"
	frontmatterClose = "\n---\n"
	sourcesHeading   = "\n## Sources\n\n"
	sourceBullet     = "- "
)

// The keys of the frontmatter's metadata map, which holds strings only.
const (
	metaVersion  = "version"
	metaTriggers = "triggers"
	metaTools    = "tools"
	metaOrigin   = "origin"
	metaSource   = "source"
)

type frontmatter struct {
	Name        string            `yaml:"name"`
	Description string            `yaml:"description"`
	Metadata    map[string]string `yaml:"metadata,omitempty"`
}

// Encode renders s as the content of a SKILL.md file.
func Encode(s Skill) ([]byte, error) {
	head, err := yaml.Marshal(frontmatter{Name: s.Name, Description: s.Description, Metadata: metadataOf(s)})
	if err != nil {
		return nil, apperr.Wrap(apperr.EncodeFailed, err, "skill %s: encode frontmatter", s.Name)
	}
	var b bytes.Buffer
	b.WriteString(frontmatterOpen)
	b.Write(head)
	b.WriteString(frontmatterOpen)
	b.WriteString(joinSources(s.Knowledge, s.References))
	return b.Bytes(), nil
}

// Decode parses the content of a SKILL.md file. It does not validate.
func Decode(data []byte) (Skill, error) {
	// A checkout with CRLF line ends holds the same skill.
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	rest, opened := strings.CutPrefix(text, frontmatterOpen)
	head, body, closed := strings.Cut(rest, frontmatterClose)
	if !opened || !closed {
		return Skill{}, apperr.New(apperr.SkillInvalid, "skill file has no frontmatter")
	}
	var f frontmatter
	if err := yaml.Unmarshal([]byte(head), &f); err != nil {
		return Skill{}, apperr.Wrap(apperr.SkillInvalid, err, "skill: parse frontmatter")
	}
	knowledge, references := splitSources(body)
	return Skill{
		Name:        f.Name,
		Description: f.Description,
		Version:     f.Metadata[metaVersion],
		Triggers:    splitList(f.Metadata[metaTriggers]),
		Tools:       splitList(f.Metadata[metaTools]),
		Knowledge:   knowledge,
		References:  references,
		Provenance:  Provenance{Origin: f.Metadata[metaOrigin], Source: f.Metadata[metaSource]},
	}, nil
}

// Write stores s as <dir>/<name>/SKILL.md, replacing an earlier version in one
// step.
func Write(dir string, s Skill) error {
	// The name becomes a directory name, so it must not be able to leave dir.
	if !skillNamePattern.MatchString(s.Name) {
		return apperr.New(apperr.SkillInvalid, "invalid skill name %q", s.Name)
	}
	body, err := Encode(s)
	if err != nil {
		return err
	}
	target := filepath.Join(dir, s.Name)
	if err := os.MkdirAll(target, 0o755); err != nil {
		return apperr.Wrap(apperr.SkillNotActivated, err, "skill %s: create directory", s.Name)
	}
	if err := renameio.WriteFile(filepath.Join(target, FileName), body, 0o644); err != nil {
		return apperr.Wrap(apperr.SkillNotActivated, err, "skill %s: write file", s.Name)
	}
	return nil
}

func metadataOf(s Skill) map[string]string {
	m := map[string]string{}
	for key, value := range map[string]string{
		metaVersion:  s.Version,
		metaTriggers: joinList(s.Triggers),
		metaTools:    joinList(s.Tools),
		metaOrigin:   s.Provenance.Origin,
		metaSource:   s.Provenance.Source,
	} {
		if value != "" {
			m[key] = value
		}
	}
	return m
}

// joinList writes a list as one string: comma separated, or one item per line
// (marked by the final newline) when an item itself holds a comma.
func joinList(items []string) string {
	for _, item := range items {
		if strings.Contains(item, ",") {
			return strings.Join(items, "\n") + "\n"
		}
	}
	return strings.Join(items, ", ")
}

func splitList(value string) []string {
	separator := ","
	if strings.Contains(value, "\n") {
		separator = "\n"
	}
	var items []string
	for _, item := range strings.Split(value, separator) {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// joinSources appends the references to the knowledge as a "Sources" section.
func joinSources(knowledge string, references []string) string {
	if len(references) == 0 {
		return knowledge
	}
	var b strings.Builder
	b.WriteString(knowledge)
	b.WriteString(sourcesHeading)
	for _, ref := range references {
		b.WriteString(sourceBullet + ref + "\n")
	}
	return b.String()
}

// splitSources is the inverse of joinSources, so the references stay out of
// what the model is shown. A "Sources" heading followed by anything but bullets
// is ordinary knowledge.
func splitSources(body string) (knowledge string, references []string) {
	at := strings.LastIndex(body, sourcesHeading)
	if at < 0 {
		return body, nil
	}
	for _, line := range strings.Split(strings.TrimRight(body[at+len(sourcesHeading):], "\n"), "\n") {
		ref, ok := strings.CutPrefix(line, sourceBullet)
		if !ok {
			return body, nil
		}
		references = append(references, ref)
	}
	return body[:at], references
}
