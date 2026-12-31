package executor

import (
	"context"
	"errors"
	"net/netip"
	"slices"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
)

const (
	// approvedEgressTTLSecs is how long an operator's approval of a destination
	// lasts. It starts with the approval and is never extended by its use.
	approvedEgressTTLSecs = 3600
	// maxRuleDescription mirrors the gateway's cap on rule descriptions
	// (gateway/src/ipc/handlers.rs, MAX_TEXT_LEN): a longer one is refused and
	// the rule is not installed. Generated pipelines regularly exceed it.
	maxRuleDescription = 500
	truncationMark     = "...(truncated)"
)

// UnlockEgressTarget opens a temporary gateway rule for every address of target,
// so that a command held in execution.StatusAwaitingEgressApproval can be
// retried and reach it. It is the only place where this program opens egress,
// and it runs only after a yes of the operator, or in their place in auto mode (API
// DecisionService → execution.Store.ResolveEgress). approvedIPs are the addresses that were held; without them the
// name is resolved again. It fails unless at least one address was opened.
func UnlockEgressTarget(pc *gateway.Client, target, command string, approvedIPs ...string) error {
	if pc == nil {
		return apperr.New(apperr.GatewayUnavailable, "gateway client not configured")
	}
	ips := approvedIPs
	if len(ips) == 0 || ips[0] == "" {
		ips = defaultResolver.Resolve(context.Background(), target)
	}
	networks := resolvedNetworks(target, ips)
	if len(networks) == 0 {
		return apperr.New(apperr.TargetUnresolved, "cannot approve egress for %q: it did not resolve to any IP", target)
	}
	var failures []error
	for _, network := range networks {
		if _, _, err := pc.AddTemporaryRule(network, approvedEgressTTLSecs, ruleDescription("egress approved: ", command)); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) == len(networks) {
		return apperr.Wrap(apperr.EgressUnlockFailed, errors.Join(failures...), "gateway rule install failed")
	}
	return nil
}

// IsEgressRange reports whether UnlockEgressTarget would open more than single
// addresses for target. A range is as wide as the command writes it, up to 0.0.0.0/0.
func IsEgressRange(target string, approvedIPs ...string) bool {
	isRange := func(network string) bool {
		prefix, err := netip.ParsePrefix(network)
		return err == nil && !prefix.IsSingleIP()
	}
	return isRange(target) || slices.ContainsFunc(approvedIPs, isRange)
}

// ruleDescription labels the triggering command, truncated on a rune boundary so
// that the result never exceeds maxRuleDescription.
func ruleDescription(label, command string) string {
	text := label + command
	if len(text) <= maxRuleDescription {
		return text
	}
	budget := maxRuleDescription - len(truncationMark)
	kept := 0
	for i := range text {
		if i > budget {
			break
		}
		kept = i
	}
	return text[:kept] + truncationMark
}

// resolvedNetworks turns a target and its resolved IPs into the CIDR list the
// gateway needs: one /32 or /128 per address. An IP literal without a resolution
// falls back to its own prefix; an unresolvable name yields nothing.
func resolvedNetworks(target string, ips []string) []string {
	if len(ips) == 0 {
		ips = []string{target}
	}
	var out []string
	for _, ip := range ips {
		if n := ipNetwork(ip); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// ipNetwork returns the single-address CIDR for an IP, a CIDR unchanged, and ""
// for anything else.
func ipNetwork(target string) string {
	if _, err := netip.ParsePrefix(target); err == nil {
		return target
	}
	addr, err := netip.ParseAddr(target)
	if err != nil {
		return ""
	}
	return netip.PrefixFrom(addr, addr.BitLen()).String()
}
