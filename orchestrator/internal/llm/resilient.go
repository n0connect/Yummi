package llm

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/sony/gobreaker/v2"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// ChatFunc is the minimal chat backend shape the agent loop depends on. Both
// *Client.Chat and another Resilient satisfy it, so backends compose.
type ChatFunc func(ctx context.Context, system, user string) (string, error)

// cancelledErr wraps a caller-context cancellation so gobreaker treats it as
// successful (not a backend health signal) while Chat returns the raw error.
type cancelledErr struct{ err error }

func (e cancelledErr) Error() string { return e.err.Error() }
func (e cancelledErr) Unwrap() error { return e.err }

// Resilient wraps a primary chat backend with a gobreaker circuit breaker,
// exponential EMA latency tracking, and an OPTIONAL fallback backend used while
// the breaker is open or on an immediate primary failure.
type Resilient struct {
	primary  ChatFunc
	fallback ChatFunc // nil → no downgrade; breaker fails fast + health-tracks only

	primaryName  string
	fallbackName string

	cb *gobreaker.CircuitBreaker[string]

	mu           sync.Mutex
	emaLatencyMs float64
	samples      int
	lastErr      string
}

// ResilientStatus is a point-in-time snapshot for the health / monitoring
// surface (e.g. the orchestrator system-status endpoint).
type ResilientStatus struct {
	PrimaryModel  string  `json:"primary_model"`
	FallbackModel string  `json:"fallback_model,omitempty"`
	CircuitOpen   bool    `json:"circuit_open"`
	ConsecFails   int     `json:"consecutive_failures"`
	EMALatencyMs  float64 `json:"ema_latency_ms"`
	LastError     string  `json:"last_error,omitempty"`
}

// NewResilient builds a breaker around primary. fallback may be nil (no
// downgrade). threshold ≤ 0 defaults to 3; cooldown ≤ 0 defaults to 60s.
func NewResilient(primary, fallback ChatFunc, primaryName, fallbackName string, threshold int, cooldown time.Duration) *Resilient {
	if threshold <= 0 {
		threshold = 3
	}
	if cooldown <= 0 {
		cooldown = 60 * time.Second
	}
	cb := gobreaker.NewCircuitBreaker[string](gobreaker.Settings{
		Name:        primaryName,
		MaxRequests: 1, // single half-open probe after cooldown (prevents thundering herd)
		Timeout:     cooldown,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return int(counts.ConsecutiveFailures) >= threshold
		},
		IsSuccessful: func(err error) bool {
			if err == nil {
				return true
			}
			var ce cancelledErr
			return errors.As(err, &ce)
		},
	})
	return &Resilient{
		primary:      primary,
		fallback:     fallback,
		primaryName:  primaryName,
		fallbackName: fallbackName,
		cb:           cb,
	}
}

// Chat routes a request through the circuit breaker. While open (or saturated
// in half-open) it serves from fallback (if any). Caller context cancellation
// is never counted as a failure and never downgraded.
func (r *Resilient) Chat(ctx context.Context, system, user string) (string, error) {
	out, err := r.cb.Execute(func() (string, error) {
		start := time.Now()
		res, callErr := r.primary(ctx, system, user)
		elapsed := time.Since(start)
		if callErr != nil {
			if ctx.Err() != nil {
				return res, cancelledErr{err: callErr}
			}
			r.mu.Lock()
			r.lastErr = callErr.Error()
			r.mu.Unlock()
			return "", callErr
		}
		r.mu.Lock()
		r.updateEMALocked(elapsed)
		r.mu.Unlock()
		return res, nil
	})
	if err == nil {
		return out, nil
	}

	var ce cancelledErr
	if errors.As(err, &ce) {
		return out, ce.err
	}
	if r.fallback != nil {
		return r.fallback(ctx, system, user)
	}
	if errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests) {
		return "", apperr.New(apperr.ModelPaused, "llm circuit open (primary %q unhealthy): %s", r.primaryName, r.snapshotErr())
	}
	return "", err
}

// updateEMALocked folds a new latency sample into the exponential moving average.
// Caller holds r.mu.
func (r *Resilient) updateEMALocked(d time.Duration) {
	ms := float64(d.Microseconds()) / 1000.0
	const alpha = 0.3
	if r.samples == 0 {
		r.emaLatencyMs = ms
	} else {
		r.emaLatencyMs = alpha*ms + (1-alpha)*r.emaLatencyMs
	}
	r.samples++
}

func (r *Resilient) snapshotErr() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastErr
}

// Status returns a snapshot for monitoring.
func (r *Resilient) Status() ResilientStatus {
	r.mu.Lock()
	ema, lastErr := r.emaLatencyMs, r.lastErr
	r.mu.Unlock()
	return ResilientStatus{
		PrimaryModel:  r.primaryName,
		FallbackModel: r.fallbackName,
		CircuitOpen:   r.cb.State() == gobreaker.StateOpen,
		ConsecFails:   int(r.cb.Counts().ConsecutiveFailures),
		EMALatencyMs:  ema,
		LastError:     lastErr,
	}
}
