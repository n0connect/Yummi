package conductor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestNativeToolCallingSuggestCommandAndValidator verifies that an OpenAI-
// compatible backend uses Eino native tool calling (sending typed tool schemas
// on the wire), decodes suggest_command directly into validated proposals
// (including destructive floor enforcement), and reports token usage.
func TestNativeToolCallingSuggestCommandAndValidator(t *testing.T) {
	var sawTools []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		for _, tool := range req.Tools {
			sawTools = append(sawTools, tool.Function.Name)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		args := `{"message":"Resetting directory","proposals":[{"command":"rm -rf /srv/data","rationale":"cleanup","risk_level":"low","target_tool":"rm"}]}`
		argsJSON, _ := json.Marshal(args)
		fmt.Fprintf(w, "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"suggest_command\",\"arguments\":%s}}]}}]}\n\n", argsJSON)
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"choices\":[],\"usage\":{\"prompt_tokens\":420,\"completion_tokens\":55}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	t.Cleanup(srv.Close)

	e, err := NewEngineWithOverrides("", "", "", TierOverrides{
		CloudBaseURL: srv.URL,
		CloudModel:   "test-cloud",
		CloudAPIKey:  "sk-test",
	})
	if err != nil {
		t.Fatalf("NewEngineWithOverrides: %v", err)
	}

	resp := e.ChatWithHistory(context.Background(), "s1", "clean /srv/data")
	if len(sawTools) != 4 {
		t.Fatalf("expected 4 native conductor tools on the wire, got %v", sawTools)
	}
	if resp.Intent != "suggest_command" {
		t.Fatalf("Intent = %q, want suggest_command", resp.Intent)
	}
	if len(resp.Proposals) != 1 || resp.Proposals[0].Command != "rm -rf /srv/data" {
		t.Fatalf("unexpected proposals: %+v", resp.Proposals)
	}
	if resp.Proposals[0].ID != "p1" {
		t.Errorf("expected auto-assigned proposal ID p1, got %q", resp.Proposals[0].ID)
	}
	// Validator destructive floor must still fire even when the model says "low".
	if resp.Proposals[0].RiskLevel != "high" || !resp.Proposals[0].RequiresApproval || resp.Proposals[0].ForceApprovalReason == "" {
		t.Fatalf("validator did not enforce destructive floor: %+v", resp.Proposals[0])
	}
	if resp.Usage == nil || resp.Usage.InputTokens != 420 || resp.Usage.OutputTokens != 55 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestNativeToolCallingStartTaskAndPlainProseStreaming(t *testing.T) {
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if turn == 1 {
			fmt.Fprint(w, "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"TLS 1.3 \"}}]}\n\n")
			fmt.Fprint(w, "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"removes RSA key exchange.\"}}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}
		args := `{"message":"Starting web enum","task_goal":"1) Enumerate subdomains of example.com 2) Probe HTTP services"}`
		argsJSON, _ := json.Marshal(args)
		fmt.Fprintf(w, "data: {\"id\":\"c2\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call_2\",\"type\":\"function\",\"function\":{\"name\":\"start_task\",\"arguments\":%s}}]}}]}\n\n", argsJSON)
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	t.Cleanup(srv.Close)

	e, err := NewEngineWithOverrides("", "", "", TierOverrides{
		CloudBaseURL: srv.URL,
		CloudModel:   "test-cloud",
		CloudAPIKey:  "sk-test",
	})
	if err != nil {
		t.Fatalf("NewEngineWithOverrides: %v", err)
	}

	_, stream, err := e.SubscribeStream(8)
	if err != nil {
		t.Fatalf("SubscribeStream: %v", err)
	}

	resp1 := e.ChatWithHistory(context.Background(), "s1", "explain TLS 1.3")
	if resp1.Intent != "explain" || resp1.Message != "TLS 1.3 removes RSA key exchange." {
		t.Fatalf("unexpected prose reply: %+v", resp1)
	}
	var streamed strings.Builder
	for evt := range stream {
		if evt.Done {
			break
		}
		streamed.WriteString(evt.Delta)
	}
	if streamed.String() != "TLS 1.3 removes RSA key exchange." {
		t.Fatalf("streamed prose = %q", streamed.String())
	}

	resp2 := e.ChatWithHistory(context.Background(), "s1", "enumerate example.com and probe http")
	if resp2.Intent != "start_task" || !strings.Contains(resp2.TaskGoal, "1) Enumerate") {
		t.Fatalf("unexpected start_task reply: %+v", resp2)
	}
}

func TestNativeToolCallingFallsBackWhenServerRejectsTools(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Tools []any `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Tools) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"model does not support tools"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"{\\\"intent\\\":\\\"explain\\\",\\\"message\\\":\\\"fallback ok\\\",\\\"confidence\\\":0.9}\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)

	e, err := NewEngineWithOverrides("", "", "", TierOverrides{
		CloudBaseURL: srv.URL,
		CloudModel:   "no-tools-model",
		CloudAPIKey:  "sk-test",
	})
	if err != nil {
		t.Fatalf("NewEngineWithOverrides: %v", err)
	}

	resp := e.ChatWithHistory(context.Background(), "s1", "hello")
	if calls != 2 {
		t.Fatalf("expected 2 calls (tool attempt + JSON fallback), got %d", calls)
	}
	if resp.Intent != "explain" || resp.Message != "fallback ok" {
		t.Fatalf("fallback reply = %+v", resp)
	}
}

func TestToolSystemPromptKeepsPersonaRules(t *testing.T) {
	e, err := NewEngine("../../../persona/v0.1", "", "")
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	prompt := e.buildToolSystemPrompt()
	for _, want := range []string{
		e.persona.Disposition.LanguageParity,
		"hostname_block match is a hard deny that wins even when egress mode is \"allow\"",
		"Never state or imply that a specific command ran",
		"task_goal MUST preserve every one of them as its own numbered item",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("tool system prompt missing %q", want)
		}
	}
}
