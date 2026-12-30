package knowledge

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/scope"
)

// How much one output may add to the graph.
const (
	maxPortsPerOutput = 100
	maxHitsPerOutput  = 20
	maxURLsPerOutput  = 25
)

var (
	nmapHostRe           = regexp.MustCompile(`^Nmap scan report for (\S+)(?: \(([^)\s]+)\))?`)
	nmapPortRe           = regexp.MustCompile(`^(\d{1,5})/(tcp|udp)\s+open\s+(\S+)(?:\s+(.*))?$`)
	nucleiHitRe          = regexp.MustCompile(`(?m)^\[([a-zA-Z0-9._:-]+)\]\s+\[([^\]]+)\]\s+\[(info|low|medium|high|critical)\]\s+(\S+)`)
	httpURLHitRe         = regexp.MustCompile(`https?://[a-zA-Z0-9._-]+(?::\d{1,5})?(?:/[^\s"'<>\[\]]*)?`)
	sandboxControlPrefix = netip.MustParsePrefix("172.20.0.0/24")
)

// isLocalSandboxAddress reports whether host refers to the sandbox's own
// loopback or Yummi's internal Docker control subnet (172.20.0.0/24) so
// self-introspection never pollutes the engagement's Attack Graph.
func isLocalSandboxAddress(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || h == "localhost.localdomain" {
		return true
	}
	addr, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	return addr.IsLoopback() || addr.IsUnspecified() || sandboxControlPrefix.Contains(addr)
}

// toolOutput is one output on its way into the graph.
type toolOutput struct {
	store     *Store
	sessionID string
	source    string
	text      string
	rules     []ScopeRule // of the program
	hosts     []string    // the hosts that the command names
	onlyHost  string      // the one host it can be about, "" when there are several
}

// IngestToolOutput reads what nmap, nuclei and the web recon tools found into the live
// Attack Graph and, for ports, into the ASM assets tree.
//
// A target writes a good part of every output. So an output is read only in the format
// of the program that printed it, and a web page fetched with curl adds nothing, whatever
// it looks like. Agent terminals are left out: their shell may run on the target itself.
func (s *Store) IngestToolOutput(ctx context.Context, sessionID, command, output, source string) {
	if s == nil || sessionID == "" || strings.TrimSpace(output) == "" {
		return
	}
	var ingest func(*toolOutput, context.Context)
	switch scope.OutputProgram(command) {
	case "nmap":
		ingest = (*toolOutput).nmapPorts
	case "nuclei":
		ingest = (*toolOutput).nucleiHits
	case "httpx", "whatweb", "gobuster", "ffuf", "katana":
		ingest = (*toolOutput).endpoints
	default:
		return
	}
	if source == "" {
		source = "agent"
	}
	rules, err := s.ListScopeRules(ctx, sessionID)
	if err != nil {
		logging.Failure("tool output not read: no scope rules", err, "session", sessionID)
		return
	}
	out := &toolOutput{store: s, sessionID: sessionID, source: source, text: output, rules: rules}
	out.hosts = slices.DeleteFunc(scope.Hosts(command), isLocalSandboxAddress)
	if targets := scope.ExtractTargets(command); len(out.hosts) == 1 && !slices.ContainsFunc(targets, isNetwork) {
		out.onlyHost = out.hosts[0]
	}
	for _, host := range out.hosts {
		out.addHost(ctx, host)
	}
	ingest(out, ctx)
}

func isNetwork(target string) bool { return strings.Contains(target, "/") }

// nmapPorts files each open port under the host whose report it stands in. Output
// without a report line, such as that of grep, counts only when the command had one host.
func (o *toolOutput) nmapPorts(ctx context.Context) {
	host, ports := o.onlyHost, 0
	assets := map[string]string{} // host to the ID of its asset
	for line := range strings.Lines(o.text) {
		line = strings.TrimRight(line, "\r\n")
		if m := nmapHostRe.FindStringSubmatch(line); m != nil {
			host = o.reported(m[1], m[2])
			continue
		}
		m := nmapPortRe.FindStringSubmatch(line)
		if m == nil || isLocalSandboxAddress(host) {
			continue
		}
		if ports++; ports > maxPortsPerOutput {
			return
		}
		port := m[1] + "/" + m[2]
		label := port + " " + m[3]
		if banner := strings.TrimSpace(m[4]); banner != "" {
			label += " (" + banner + ")"
		}
		portKey := "port:" + host + ":" + port
		o.addHost(ctx, host)
		o.addNode(ctx, GraphNode{CanonicalKey: portKey, Kind: "port", Label: label, ScopeStatus: scopeStatusOf(o.rules, host)})
		o.addEdge(ctx, hostKey(host), "exposes_port", portKey)
		o.addPortAsset(ctx, assets, host, label)
	}
}

// reported returns the host of an nmap report line, which reads "address" or "name
// (address)". A name that the command does not use comes from the target's reverse DNS.
func (o *toolOutput) reported(name, address string) string {
	if host := scope.Host(name); address == "" || slices.Contains(o.hosts, host) {
		return host
	}
	return scope.Host(address)
}

func (o *toolOutput) addPortAsset(ctx context.Context, assets map[string]string, host, label string) {
	if assets[host] == "" {
		asset, err := o.store.SaveAsset(ctx, AssetNode{SessionID: o.sessionID, Type: AssetIP, Value: host})
		if err != nil {
			logging.Failure("host asset not saved", err, "session", o.sessionID)
			return
		}
		assets[host] = asset.ID
	}
	_, err := o.store.SaveAsset(ctx, AssetNode{SessionID: o.sessionID, ParentID: assets[host], Type: AssetPort, Value: label})
	logging.Failure("port asset not saved", err, "session", o.sessionID)
}

func (o *toolOutput) nucleiHits(ctx context.Context) {
	engaged := o.engagedHosts()
	for _, m := range nucleiHitRe.FindAllStringSubmatch(o.text, maxHitsPerOutput) {
		template, severity, hit := m[1], m[3], m[4]
		host := scope.Host(hit)
		if !engaged(host) {
			continue
		}
		key := "vuln:" + strings.ToLower(template) + ":" + strings.ToLower(hit)
		o.addHost(ctx, host)
		o.addNode(ctx, GraphNode{
			CanonicalKey: key, Kind: "vulnerability", Label: fmt.Sprintf("[%s] %s on %s", severity, template, hit),
		})
		o.addEdge(ctx, hostKey(host), "has_vuln", key)
	}
}

func (o *toolOutput) endpoints(ctx context.Context) {
	engaged := o.engagedHosts()
	seen := map[string]bool{}
	for _, found := range httpURLHitRe.FindAllString(o.text, maxURLsPerOutput) {
		u, err := url.Parse(strings.TrimRight(found, ".,;:)"))
		if err != nil {
			continue
		}
		host := scope.Host(u.Hostname())
		endpoint := u.Scheme + "://" + u.Host + u.EscapedPath() // decoded, it could hold a new line
		if seen[endpoint] || !engaged(host) {
			continue
		}
		seen[endpoint] = true
		key := "endpoint:" + strings.ToLower(endpoint)
		o.addHost(ctx, host)
		o.addNode(ctx, GraphNode{CanonicalKey: key, Kind: "endpoint", Label: endpoint})
		o.addEdge(ctx, hostKey(host), "serves_endpoint", key)
	}
}

// engagedHosts tells which hosts belong to the engagement: those that the command
// names, that the graph holds already, all below them, and what the program's scope
// rules include. What the rules exclude never does. A page also mentions CDNs and login
// providers of other companies, and those must not become leads.
func (o *toolOutput) engagedHosts() func(host string) bool {
	known := slices.Clone(o.hosts)
	for _, n := range o.store.ListGraphNodes(o.sessionID, "host", "") {
		known = append(known, strings.TrimPrefix(n.CanonicalKey, hostKey("")))
	}
	excluded := func(host string) bool { return scopeStatusOf(o.rules, host) == scopeOut }
	known = slices.DeleteFunc(known, excluded)
	return func(host string) bool {
		if isLocalSandboxAddress(host) || excluded(host) {
			return false
		}
		included := ClassifyScope(o.rules, host).MatchedRule != "" // in scope by default is not enough
		return included || slices.ContainsFunc(known, func(k string) bool { return host == k || strings.HasSuffix(host, "."+k) })
	}
}

func hostKey(host string) string { return "host:" + host }

func (o *toolOutput) addHost(ctx context.Context, host string) {
	o.addNode(ctx, GraphNode{CanonicalKey: hostKey(host), Kind: "host", Label: host})
}

// addNode logs a node that is refused, because of a threat scan hit for example. The
// command itself has succeeded.
func (o *toolOutput) addNode(ctx context.Context, n GraphNode) {
	n.SessionID, n.Source = o.sessionID, o.source
	logging.Failure("graph node not stored", o.store.UpsertNode(ctx, n), "session", o.sessionID)
}

func (o *toolOutput) addEdge(ctx context.Context, from, relation, to string) {
	logging.Failure("graph edge not stored", o.store.UpsertEdge(ctx, GraphEdge{
		SessionID: o.sessionID, SrcKey: from, Relation: relation, DstKey: to, Source: o.source,
	}), "session", o.sessionID)
}
