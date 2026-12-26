package skill

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

// legacy.go is the only reader of the single-file YAML form of earlier
// releases, which users still hold as approved skill files and as drafts in the
// database.

const (
	legacyExt = ".yaml"
	// migratedExt marks a converted file. It is kept, never deleted.
	migratedExt = ".migrated"
)

// DecodeDraft parses a stored curator draft, in the current or the earlier form.
// Drafts are generated, so one without a declared origin is "auto".
func DecodeDraft(text string) (Skill, error) {
	var s Skill
	var err error
	if strings.HasPrefix(text, frontmatterOpen) {
		s, err = Decode([]byte(text))
	} else if yerr := yaml.Unmarshal([]byte(text), &s); yerr != nil {
		err = apperr.Wrap(apperr.SkillInvalid, yerr, "skill: parse draft")
	}
	if err != nil {
		return Skill{}, err
	}
	if strings.TrimSpace(s.Provenance.Origin) == "" {
		s.Provenance.Origin = "auto"
	}
	return s, nil
}

// MigrateLegacyDir converts every approved *.yaml skill in dir into the
// directory form. A file that cannot be converted stays as it is. A missing dir
// has nothing to convert.
func MigrateLegacyDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logging.Failure("convert earlier skills", apperr.Wrap(apperr.SkillSkipped, err, "skill: read dir %s", dir))
		}
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), legacyExt) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if err := migrateLegacyFile(dir, path); err != nil {
			logSkipped(path, err)
		}
	}
}

func migrateLegacyFile(dir, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return apperr.Wrap(apperr.SkillSkipped, err, "skill: read %s", path)
	}
	s, err := DecodeDraft(string(b))
	if err != nil {
		return err
	}
	s = Normalize(s)
	if err := Validate(s); err != nil {
		return err
	}
	// An existing SKILL.md is a newer approval of the same skill: keep it.
	_, err = os.Stat(filepath.Join(dir, s.Name, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		// The earlier path as source would name a file that is gone.
		if s.Provenance.Source == path {
			s.Provenance.Source = ""
		}
		err = Write(dir, s)
	}
	if err != nil {
		return apperr.Wrap(apperr.SkillSkipped, err, "skill: convert %s", path)
	}
	if err := os.Rename(path, path+migratedExt); err != nil {
		return apperr.Wrap(apperr.SkillSkipped, err, "skill: set %s aside", path)
	}
	return nil
}
