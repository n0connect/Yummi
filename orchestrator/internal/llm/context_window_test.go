package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

func TestFetchOpenRouterContextLengthAnonymousAndAccurate(t *testing.T) {
	var seenHeaders http.Header
	var seenPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenHeaders = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": [
				{"id": "other/model", "context_length": 64000},
				{"id": "nvidia/nemotron-3.5-lightning:free", "context_length": 1000000}
			]
		}`))
	}))
	t.Cleanup(srv.Close)

	got, err := FetchOpenRouterContextLength(context.Background(), srv.URL+"/api/v1/", "nvidia/nemotron-3.5-lightning:free")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 1_000_000 {
		t.Fatalf("context_length = %d, want 1000000", got)
	}
	if seenPath != "/api/v1/models" {
		t.Fatalf("path = %q, want /api/v1/models", seenPath)
	}
	for _, forbidden := range []string{"Authorization", "HTTP-Referer", "Referer", "X-Title", "Cookie", "User-Agent"} {
		if v := seenHeaders.Get(forbidden); v != "" {
			t.Fatalf("anonymous catalog request must not send %s, got %q", forbidden, v)
		}
	}

	// Model absent from catalog returns 0 with nil error.
	missing, err := FetchOpenRouterContextLength(context.Background(), srv.URL+"/api/v1", "nonexistent/model")
	if err != nil || missing != 0 {
		t.Fatalf("missing model = (%d, %v), want (0, nil)", missing, err)
	}
}

func TestFetchOpenRouterContextLengthErrorsCarryCodes(t *testing.T) {
	badStatus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(badStatus.Close)

	if _, err := FetchOpenRouterContextLength(context.Background(), badStatus.URL, "a/b"); apperr.CodeOf(err) != apperr.ModelRejected {
		t.Fatalf("status error code = %v, want %v (err=%v)", apperr.CodeOf(err), apperr.ModelRejected, err)
	}

	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{broken`))
	}))
	t.Cleanup(badJSON.Close)

	if _, err := FetchOpenRouterContextLength(context.Background(), badJSON.URL, "a/b"); apperr.CodeOf(err) != apperr.ModelReplyInvalid {
		t.Fatalf("json error code = %v, want %v (err=%v)", apperr.CodeOf(err), apperr.ModelReplyInvalid, err)
	}

	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()

	if _, err := FetchOpenRouterContextLength(context.Background(), closedURL, "a/b"); apperr.CodeOf(err) != apperr.ModelUnreachable {
		t.Fatalf("unreachable error code = %v, want %v (err=%v)", apperr.CodeOf(err), apperr.ModelUnreachable, err)
	}
}
