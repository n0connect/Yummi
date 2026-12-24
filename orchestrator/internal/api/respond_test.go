package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

func TestErrorResponseCarriesCodesAndNoSystemText(t *testing.T) {
	system := errors.New("dial unix /run/yummi/gateway.sock: connection refused")
	cause := apperr.Wrap(apperr.GatewayUnavailable, system, "connect to gateway")

	w := httptest.NewRecorder()
	writeError(w, apperr.RuleNotAdded, cause)

	var body problem
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != apperr.RuleNotAdded.Status() || body.Status != w.Code || body.Code != apperr.RuleNotAdded.ID() {
		t.Fatalf("status %d, body %+v", w.Code, body)
	}
	if body.Cause == nil || body.Cause.Code != apperr.GatewayUnavailable.ID() {
		t.Fatalf("the failure behind it is missing: %+v", body)
	}
	if strings.Contains(w.Body.String(), "gateway.sock") {
		t.Fatalf("system text reached the client: %s", w.Body)
	}
	if got := w.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Fatalf("content type %q", got)
	}
}

func TestRejectSaysWhatIsWrong(t *testing.T) {
	w := httptest.NewRecorder()
	reject(w, apperr.FieldRequired, "url is required")
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"detail":"url is required"`) || strings.Contains(w.Body.String(), `"cause"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestDecodeOptionalTellsMissingFromMalformed(t *testing.T) {
	var into struct{ Reason string }
	for body, want := range map[string]bool{"": true, `{"reason":"x"}`: true, `{"reason":`: false, `[]`: false} {
		w := httptest.NewRecorder()
		if got := decodeOptional(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), &into); got != want {
			t.Errorf("decodeOptional(%q) = %v, want %v", body, got, want)
		}
	}
}
