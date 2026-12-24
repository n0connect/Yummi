package apperr

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestEveryCodeIsUniqueAndComplete(t *testing.T) {
	shape := regexp.MustCompile(`^OR-[A-Z]{2,3}-\d{3}$`)
	seen := map[string]bool{}
	for _, code := range All() {
		if !shape.MatchString(code.ID()) {
			t.Errorf("malformed id %q", code.ID())
		}
		if seen[code.ID()] {
			t.Errorf("duplicate id %q", code.ID())
		}
		seen[code.ID()] = true
		if http.StatusText(code.Status()) == "" || code.Status() < 400 {
			t.Errorf("%s: status %d is not an error status", code.ID(), code.Status())
		}
		if !strings.HasSuffix(code.Message(), ".") {
			t.Errorf("%s: message is not a sentence: %q", code.ID(), code.Message())
		}
	}
}

func TestCodeOfFindsTheOrigin(t *testing.T) {
	origin := New(ModelUnreachable, "ollama request")
	wrapped := fmt.Errorf("step: %w", Wrap(PlanningFailed, origin, "plan"))
	if got := CodeOf(wrapped); got != ModelUnreachable {
		t.Fatalf("CodeOf = %s, want the code closest to the origin", got.ID())
	}
	if got := CodeOf(errors.New("foreign")); got != Unclassified {
		t.Fatalf("CodeOf(foreign) = %s", got.ID())
	}
	if CodeOf(nil) != nil {
		t.Fatal("nil has no code")
	}
}

func TestSystemTextStaysOutOfTheDescription(t *testing.T) {
	_, system := os.Open("/nonexistent/secret-path")
	err := Wrap(StoreOpen, system, "open %s", "database")
	if !strings.Contains(err.Error(), "secret-path") {
		t.Fatalf("the log lost the cause: %q", err)
	}
	if got := Describe(err); got != "open database" {
		t.Fatalf("Describe = %q", got)
	}
	if got := Describe(system); got != "" {
		t.Fatalf("Describe(system error) = %q, want nothing", got)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the cause is no longer reachable with errors.Is")
	}
}

func TestSentinelsKeepTheirIdentity(t *testing.T) {
	sentinel := New(TaskNotFound, "task not found")
	other := New(TaskNotFound, "task not found")
	err := fmt.Errorf("%w: %s", sentinel, "t1")
	if !errors.Is(err, sentinel) || errors.Is(err, other) {
		t.Fatal("errors.Is has to compare the sentinel, not its code")
	}
	if CodeOf(err) != TaskNotFound {
		t.Fatal("the sentinel lost its code")
	}
}
