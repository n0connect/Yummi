package agent

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGateApprove(t *testing.T) {
	g := NewGate()
	ch := g.Request("task-1", "p1", "nmap -sV 192.168.1.5", "medium")

	go func() {
		time.Sleep(10 * time.Millisecond)
		if err := g.Resolve("task-1", "p1", true, ""); err != nil {
			t.Errorf("resolve: %v", err)
		}
	}()

	select {
	case v := <-ch:
		if !v.Approved {
			t.Fatal("expected approved verdict")
		}
	case <-time.After(time.Second):
		t.Fatal("verdict timeout")
	}
}

func TestGateDenyWithReason(t *testing.T) {
	g := NewGate()
	ch := g.Request("task-1", "p1", "cmd", "high")
	_ = g.Resolve("task-1", "p1", false, "too noisy")
	v := <-ch
	if v.Approved || v.Reason != "too noisy" {
		t.Fatalf("unexpected verdict: %+v", v)
	}
}

func TestGateResolveUnknown(t *testing.T) {
	g := NewGate()
	if err := g.Resolve("nope", "p1", true, ""); err == nil {
		t.Fatal("expected error for unknown pending approval")
	}
}

func TestGatePendingLookup(t *testing.T) {
	g := NewGate()
	_ = g.Request("task-1", "p1", "cmd", "medium")
	p, ok := g.Pending("task-1")
	if !ok || p.ProposalID != "p1" || p.Command != "cmd" {
		t.Fatalf("unexpected pending: %+v ok=%v", p, ok)
	}
	_ = g.Resolve("task-1", "p1", true, "")
	if _, ok := g.Pending("task-1"); ok {
		t.Fatal("pending should be cleared after resolve")
	}
}

// Whoever waits for an approval always wakes up, and a request nobody waits for
// any more refuses a late answer.
func TestGateWaitAlwaysEnds(t *testing.T) {
	cases := []struct {
		name    string
		timeout time.Duration
		end     func(g *Gate, stop context.CancelFunc)
		want    error
	}{
		{"nobody answers", 20 * time.Millisecond, func(*Gate, context.CancelFunc) {}, ErrApprovalTimeout},
		{"the task is stopped", time.Minute, func(_ *Gate, stop context.CancelFunc) { stop() }, context.Canceled},
		{"the request is dropped", time.Minute, func(g *Gate, _ context.CancelFunc) { g.Clear("task-1") }, ErrApprovalWithdrawn},
		{"the request is replaced", time.Minute, func(g *Gate, _ context.CancelFunc) {
			g.Request("task-1", "p2", "id", "low")
		}, ErrApprovalWithdrawn},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := NewGate()
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			answer := g.Request("task-1", "p1", "whoami", "low")
			ended := make(chan error, 1)
			go func() {
				_, err := g.Wait(ctx, "task-1", answer, tc.timeout)
				ended <- err
			}()
			tc.end(g, stop)
			select {
			case err := <-ended:
				if !errors.Is(err, tc.want) {
					t.Fatalf("Wait ended with %v, want %v", err, tc.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Wait is still blocked")
			}
			if err := g.Resolve("task-1", "p1", true, ""); err == nil {
				t.Fatal("an answer that came too late was accepted")
			}
		})
	}
}

// An approval that arrives together with a stop must not run anything.
func TestGateWaitStopWinsOverApproval(t *testing.T) {
	for range 200 {
		g := NewGate()
		ctx, stop := context.WithCancel(context.Background())
		answer := g.Request("task-1", "p1", "whoami", "low")
		if err := g.Resolve("task-1", "p1", true, ""); err != nil {
			t.Fatal(err)
		}
		stop()
		if v, err := g.Wait(ctx, "task-1", answer, time.Minute); err == nil || v.Approved {
			t.Fatalf("a stopped task got the verdict %+v (err=%v)", v, err)
		}
	}
}
