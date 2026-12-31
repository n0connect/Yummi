package eino

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/llm"
)

// retryingModel is the model that a task uses, with a wait between its attempts that
// suits a test.
func retryingModel(t *testing.T, address string, timeout time.Duration) *resilientChatModel {
	t.Helper()
	inner, err := llm.NewOpenAIChatModel(context.Background(), llm.OpenAIChatConfig{
		BaseURL: address + "/v1", Model: "test", Timeout: timeout,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &resilientChatModel{inner: inner, maxAttempts: 3, baseDelay: time.Millisecond}
}

// failingOnce serves fail for the first request and an answer for all others. It
// returns its address and the number of requests so far.
func failingOnce(t *testing.T, fail http.HandlerFunc) (address string, requests *atomic.Int32) {
	t.Helper()
	requests = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case requests.Add(1) == 1:
			fail(w, r)
		case strings.Contains(string(body), `"stream":true`):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"pong"}}]}`+"\n\ndata: [DONE]\n\n")
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"pong"}}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, requests
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// reset breaks the connection off, as a gateway does that restarts.
func reset(w http.ResponseWriter, _ *http.Request) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		panic(err)
	}
	_ = conn.(*net.TCPConn).SetLinger(0)
	_ = conn.Close()
}

func TestModelIsAskedAgainOnlyAfterATransientFailure(t *testing.T) {
	const reason = `{"error":{"message":%q,"type":"t"}}`
	tests := []struct {
		name  string
		fail  http.HandlerFunc
		again bool
	}{
		{"429 with a reason", answer(429, fmt.Sprintf(reason, "slow down")), true},
		{"503 with a reason", answer(503, fmt.Sprintf(reason, "server busy")), true},
		{"502 with the page of a gateway", answer(502, "<html><h1>oops</h1></html>"), true},
		{"504 without a body", answer(504, ""), true},
		{"a reset connection", reset, true},
		{"400 that names a number of tokens", answer(400, fmt.Sprintf(reason, "at most 4290 tokens, got 15030")), false},
		{"401 that talks of a rate limit", answer(401, fmt.Sprintf(reason, "this key has no rate limit")), false},
		{"404 whose page holds a status", answer(404, "<html>request 502-503-504</html>"), false},
		{"500", answer(500, fmt.Sprintf(reason, "internal error")), false},
		{"503 for a prompt that is too long", answer(503, fmt.Sprintf(reason, "context_length_exceeded")), false},
	}
	calls := map[string]func(*resilientChatModel) error{
		"generate": func(m *resilientChatModel) error {
			_, err := m.Generate(context.Background(), []*schema.Message{schema.UserMessage("ping")})
			return err
		},
		"stream": func(m *resilientChatModel) error {
			sr, err := m.Stream(context.Background(), []*schema.Message{schema.UserMessage("ping")})
			if err == nil {
				sr.Close()
			}
			return err
		},
	}
	for _, tt := range tests {
		for call, ask := range calls {
			t.Run(tt.name+"/"+call, func(t *testing.T) {
				address, requests := failingOnce(t, tt.fail)
				err := ask(retryingModel(t, address, 5*time.Second))
				if tt.again && (err != nil || requests.Load() != 2) {
					t.Errorf("%d requests, error %v; want a second one that succeeds", requests.Load(), err)
				}
				if !tt.again && (err == nil || requests.Load() != 1) {
					t.Errorf("%d requests, error %v; want the first failure alone", requests.Load(), err)
				}
			})
		}
	}
}

// listenOnPortLike listens on a free port whose number contains digits.
func listenOnPortLike(t *testing.T, digits string) net.Listener {
	t.Helper()
	for _, format := range []string{"4%s%d", "3%s%d", "2%s%d", "1%s%d"} {
		for last := range 10 {
			listener, err := net.Listen("tcp", "127.0.0.1:"+fmt.Sprintf(format, digits, last))
			if err == nil {
				return listener
			}
		}
	}
	t.Fatalf("no free port contains %s", digits)
	return nil
}

// The text of a timeout names the address of the server, and one port in fifty looks
// like a status there.
func TestPortOfTheModelServerIsNoStatus(t *testing.T) {
	for _, digits := range []string{"429", "502", "503", "504"} {
		t.Run(digits, func(t *testing.T) {
			var requests atomic.Int32
			release := make(chan struct{})
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				requests.Add(1)
				<-release
			}))
			_ = srv.Listener.Close()
			srv.Listener = listenOnPortLike(t, digits)
			srv.Start()
			defer srv.Close()
			defer close(release)

			_, err := retryingModel(t, srv.URL, 100*time.Millisecond).
				Generate(context.Background(), []*schema.Message{schema.UserMessage("ping")})
			if err == nil || !strings.Contains(err.Error(), digits) {
				t.Fatalf("error = %v, want a timeout that names the port", err)
			}
			if got := requests.Load(); got != 1 {
				t.Errorf("a stalled server at %s was asked %d times", srv.URL, got)
			}
		})
	}
}
