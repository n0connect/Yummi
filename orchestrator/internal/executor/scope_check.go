package executor

import (
	"context"
	"log/slog"
	"net/netip"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/dnsresolve"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/scope"
)

// Egress and hostname verdicts, as the gateway sends them.
const (
	verdictAllow         = "allow"
	verdictBlock         = "block"
	verdictNeedsApproval = "needs_approval"
)

// defaultResolver maps hostname targets to IPs via Cloudflare DNS — shared by
// checkTargetScope and UnlockEgressTarget so both resolve a name the same way
// the sandbox does. Stateless; safe for concurrent use.
var defaultResolver = dnsresolve.New()

// ErrOutOfScope marks a command's target as rejected by gateway's scope
// policy. The returned error also carries a "GATEWAY_BLOCKED:" prefix in its
// message — that prefix is the stable marker agent/verify.go checks for to
// distinguish a scope rejection from a generic execution failure when only
// the error string (not the Go error value) survives into the execution
// record. errors.Is(err, ErrOutOfScope) is the correct check in Go code that
// still has the typed error.
var ErrOutOfScope = apperr.New(apperr.OutOfScope, "target not in scope")

// ErrEgressApprovalRequired marks a command whose target the gateway placed in
// the "needs_approval" egress verdict (Ask mode, no permit yet). The command is
// held until an operator decides. Distinct from ErrOutOfScope (a hard block);
// fail-closed either way.
var ErrEgressApprovalRequired = execution.ErrEgressApprovalRequired

// hostForScope reduces a URL-shaped target to its host; anything else is returned
// unchanged. Shell commands already come out of scope.ExtractTargets as hosts; MCP tool
// arguments can still be full URLs. A URL without a clear host is an error: the tool
// could connect to another host than the one that was checked.
func hostForScope(target string) (string, error) {
	if !strings.Contains(target, "://") {
		return target, nil
	}
	host := scope.URLHost(target)
	if host == "" {
		return "", apperr.Wrap(apperr.OutOfScope, ErrOutOfScope, "GATEWAY_BLOCKED: the URL %q names no clear host", target)
	}
	return host, nil
}

// checkTargetScope asks the gateway whether target may be reached. nil means
// that the packet filter already lets it through. approvedIPs are the addresses
// an operator approved for this execution; without them the name is resolved
// here. purpose is what the target is needed for, for the gateway's audit chain.
//
// Shared by the multi-target shell path and the single-target MCP path, so both
// go through one gateway decision.
func checkTargetScope(ctx context.Context, pc *gateway.Client, target string, approvedIPs []string, purpose string) error {
	if pc == nil {
		return apperr.New(apperr.ScopeCheckUnavailable, "gateway scope check unavailable: client not configured")
	}
	// MCP catalog tools pass URL-shaped targets (http://host:port/path). The
	// gateway scopes by host only, so reduce the URL to its host first.
	target, err := hostForScope(target)
	if err != nil {
		return err
	}

	// Loopback destinations are local to the sandbox's own network namespace and
	// never pass the gateway's FORWARD chain.
	if isLoopbackTarget(target) {
		return nil
	}

	// Name-level gate, BEFORE resolution: a hostname the policy blocks (e.g.
	// *.facebook.com) is refused without ever being resolved. IP targets carry
	// no name, so they skip this.
	if isHostnameTarget(target) {
		verdict, err := pc.CheckHostname(target)
		if err != nil {
			return apperr.Wrap(apperr.ScopeCheckUnavailable, err, "gateway hostname check unavailable")
		}
		if verdict == verdictBlock {
			return apperr.Wrap(apperr.OutOfScope, ErrOutOfScope, "GATEWAY_BLOCKED: hostname %q is blocked by policy", target)
		}
	}

	// The gateway only understands IPs, so a name is resolved through the same
	// upstream the sandbox uses. An IP literal passes through unchanged; an
	// unresolvable name yields none and is decided by the egress mode alone.
	ips := approvedIPs
	if len(ips) == 0 {
		ips = defaultResolver.Resolve(ctx, target)
	}
	return checkAddresses(target, ips, func(addr string) (string, error) {
		return pc.CheckEgressFor(addr, ruleDescription("run: ", purpose))
	})
}

// checkAddresses asks for a verdict on every address target may resolve to. One
// address says nothing about the others: a name can point to an approved host
// and to one that is out of scope.
//
//   - An address that needs an approval holds the command, whatever the others say.
//   - With an allowed address the command runs. Nothing is opened for the blocked
//     ones; the packet filter keeps dropping them.
//   - Otherwise the target is out of scope.
func checkAddresses(target string, ips []string, verdictOf func(addr string) (string, error)) error {
	addrs := ips
	if len(addrs) == 0 {
		addrs = []string{target}
	}
	var held []string
	allowed := false
	for _, addr := range addrs {
		verdict, err := verdictOf(addr)
		if err != nil {
			return apperr.Wrap(apperr.ScopeCheckUnavailable, err, "gateway scope check unavailable")
		}
		switch verdict {
		case verdictAllow:
			allowed = true
		case verdictNeedsApproval:
			held = append(held, addr)
		case verdictBlock:
		default:
			// A verdict this program does not know is not a permission.
			return apperr.Wrap(apperr.OutOfScope, ErrOutOfScope, "GATEWAY_BLOCKED: target %q got unknown egress verdict %q", target, verdict)
		}
	}
	switch {
	case len(held) > 0 && len(ips) == 0:
		return execution.EgressApprovalRequiredError{Target: target}
	case len(held) > 0:
		return execution.EgressApprovalRequiredError{Target: target, IPs: held}
	case allowed:
		return nil
	default:
		slog.Info("target refused by scope", "target", target, "addresses", addrs)
		return apperr.Wrap(apperr.OutOfScope, ErrOutOfScope, "GATEWAY_BLOCKED: target %q is not in scope", target)
	}
}

// isLoopbackTarget reports whether target is a local loopback address
// (127.0.0.0/8, localhost, ::1) that resides strictly within the sandbox
// container and never egresses through the gateway.
func isLoopbackTarget(target string) bool {
	host := strings.ToLower(strings.TrimSpace(target))
	if host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

// isHostnameTarget reports whether target is a hostname (not an IP literal or
// CIDR) — i.e. something the gateway's name-level hostname policy applies to.
func isHostnameTarget(target string) bool {
	if _, err := netip.ParseAddr(target); err == nil {
		return false
	}
	if _, err := netip.ParsePrefix(target); err == nil {
		return false
	}
	return true
}
