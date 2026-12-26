package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/config"
)

func TestOpenAPIEndpointServesContractSchemasAndErrorCodes(t *testing.T) {
	router := NewRouter(Deps{Config: &config.Config{}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9080/api/v1/openapi.json", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/openapi.json status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var doc struct {
		OpenAPI    string `json:"openapi"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
				Enum       []string       `json:"enum"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal openapi.json: %v", err)
	}
	if doc.OpenAPI == "" {
		t.Fatal("missing openapi version field")
	}
	for _, name := range []string{
		"AgentTask", "Decision", "ExecutionRecord", "ChatProposal",
		"Finding", "GatewayStatus", "SystemStatusResponse", "AgentTerminal", "ServerErrorCode",
	} {
		if _, ok := doc.Components.Schemas[name]; !ok {
			t.Errorf("openapi.json missing schema %q", name)
		}
	}

	// Every registered apperr code must appear in ServerErrorCode enum.
	gotCodes := make(map[string]bool)
	for _, id := range doc.Components.Schemas["ServerErrorCode"].Enum {
		gotCodes[id] = true
	}
	for _, code := range apperr.All() {
		if !gotCodes[code.ID()] {
			t.Errorf("ServerErrorCode enum missing %s", code.ID())
		}
	}
}
