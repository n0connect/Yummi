package sandboxmcp

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// ToolSpec names the argument field that carries a cataloged tool's network
// target and how to render its structured arguments into a human-readable
// command line for the execution record, approval prompt, and audit trail.
type ToolSpec struct {
	TargetField string
	Render      func(args map[string]any) string
	// Rewritten names the fields that Render always shows, but in other words.
	Rewritten []string
}

var catalog = map[string]ToolSpec{
	"nmap_scan":         {TargetField: "target", Render: renderNmap, Rewritten: []string{"ports"}},
	"whatweb_scan":      {TargetField: "url", Render: renderWhatweb},
	"curl_probe":        {TargetField: "url", Render: renderCurl},
	"gobuster_dir":      {TargetField: "url", Render: renderGobuster},
	"ffuf_fuzz":         {TargetField: "url", Render: renderFfuf},
	"nikto_scan":        {TargetField: "host", Render: renderNikto},
	"amass_enum":        {TargetField: "domain", Render: renderAmass},
	"subfinder_enum":    {TargetField: "domain", Render: renderSubfinder},
	"theharvester_scan": {TargetField: "domain", Render: renderTheharvester},
	"dnsenum_scan":      {TargetField: "domain", Render: renderDnsenum},
	"enum4linux_scan":   {TargetField: "target", Render: renderEnum4linux},
	"onesixtyone_scan":  {TargetField: "target", Render: renderOnesixtyone},
	"wafw00f_scan":      {TargetField: "url", Render: renderWafw00f},
	"wpscan_scan":       {TargetField: "url", Render: renderWpscan},
	"nuclei_scan":       {TargetField: "target", Render: renderNuclei},
	"sqlmap_scan":       {TargetField: "url", Render: renderSqlmap},
	"hydra_bruteforce":  {TargetField: "target", Render: renderHydra},
	"medusa_bruteforce": {TargetField: "target", Render: renderMedusa},
	"dirb_scan":         {TargetField: "url", Render: renderDirb},
	"snmpwalk_enum":     {TargetField: "target", Render: renderSnmpwalk},
	"httpx_probe":       {TargetField: "target", Render: renderHttpx},
	"dnsx_resolve":      {TargetField: "domain", Render: renderDnsx},
	"alterx_mutate":     {TargetField: "domain", Render: renderAlterx},
	"gau_fetch":         {TargetField: "domain", Render: renderGau},
	"katana_crawl":      {TargetField: "url", Render: renderKatana},
	"dalfox_scan":       {TargetField: "url", Render: renderDalfox},
	"checksec_audit":    {TargetField: "", Render: renderChecksec},
	"radare2_disasm":    {TargetField: "", Render: renderRadare2},
	// REA and Burp are both reached by bridging to their own MCP server
	// (rea --mcp; Burp's extension via its bundled stdio<->SSE proxy) —
	// same no-target reasoning as the browser_* verbs below: the gateway's
	// packet-layer policy gates whatever either one dials out to,
	// regardless of which in-sandbox process initiated it.
	"rea_list_tools":      {TargetField: "", Render: func(a map[string]any) string { return renderNameFilter("rea_list_tools", a) }},
	"rea_call_tool":       {TargetField: "", Render: func(a map[string]any) string { return renderCallTool("rea_call_tool", a) }},
	"burp_list_tools":     {TargetField: "", Render: func(a map[string]any) string { return "burp_list_tools" }},
	"burp_call_tool":      {TargetField: "", Render: func(a map[string]any) string { return renderCallTool("burp_call_tool", a) }},
	"consolidate_hosts":   {TargetField: "", Render: renderConsolidate},
	"passive_recon_batch": {TargetField: "domain", Render: renderPassiveReconBatch},
	"arjun_scan":          {TargetField: "url", Render: renderArjun},
	"naabu_scan":          {TargetField: "target", Render: renderNaabu},
	"tlsx_scan":           {TargetField: "target", Render: renderTlsx},
	"cloud_enum_scan":     {TargetField: "keyword", Render: renderCloudEnum},
	"jwt_tool_inspect":    {TargetField: "", Render: renderJwtTool},
	"subzy_scan":          {TargetField: "target", Render: renderSubzy},
	"jsluice_scan":        {TargetField: "url", Render: renderJsluice},
	"graphql_cop_scan":    {TargetField: "url", Render: renderGraphqlCop},
	"corsy_scan":          {TargetField: "url", Render: renderCorsy},
	"screenshot_triage":   {TargetField: "target", Render: renderScreenshotTriage},
	// Terminal-session control verbs (sandbox-mcp/terminal.go). None name a
	// network target — a session's reachability is enforced at the packet
	// layer by the gateway, not per-call here — so all carry TargetField ""
	// (NeedsTarget()=false, processMCP skips the scope check). term_run's
	// render surfaces the actual command so risk classification and the
	// approval prompt operate on what really runs inside the session.
	"term_open":  {TargetField: "", Render: renderTermOpen},
	"term_run":   {TargetField: "", Render: renderTermRun},
	"term_read":  {TargetField: "", Render: renderTermRead},
	"term_wait":  {TargetField: "", Render: renderTermWait},
	"term_keys":  {TargetField: "", Render: renderTermKeys},
	"term_list":  {TargetField: "", Render: renderTermList},
	"term_close": {TargetField: "", Render: renderTermClose},
	// Full-capability browser automation tools (sandbox-mcp/browser.go).
	// browser_open carries TargetField "url" so gateway checks scope before
	// navigation; all other browser verbs operate against the open origin.
	"browser_open":       {TargetField: "url", Render: renderBrowserOpen},
	"browser_snapshot":   {TargetField: "", Render: renderBrowserSnapshot},
	"browser_interact":   {TargetField: "", Render: renderBrowserInteract},
	"browser_eval":       {TargetField: "", Render: renderBrowserEval},
	"browser_screenshot": {TargetField: "", Render: renderBrowserScreenshot},
	"browser_storage":    {TargetField: "", Render: renderBrowserStorage},
	"browser_tabs":       {TargetField: "", Render: renderBrowserTabs},
	"browser_logs":       {TargetField: "", Render: renderBrowserLogs},
	// Research resolves and checks gateway hostname policy INSIDE the sandbox.
	// Neither tool opens a gateway rule; packet policy still gates every dial.
	"web_search": {TargetField: "", Render: func(a map[string]any) string { return fmt.Sprintf("web_search query=%q", a["query"]) }},
	"web_fetch": {TargetField: "", Render: func(a map[string]any) string {
		url, _ := a["url"].(string)
		find, _ := a["find"].(string)
		offset, _ := renderIntField(a, "offset")
		return fmt.Sprintf("web_fetch url=%q offset=%d find=%q", url, offset, find)
	}},
	"browser_session": {TargetField: "", Render: func(a map[string]any) string { return fmt.Sprintf("browser_session action=%v", a["action"]) }},
}

// Target returns the network target named by tool's schema, or ("", false)
// for an unknown tool or a missing/empty target field.
func Target(tool string, args map[string]any) (string, bool) {
	spec, ok := catalog[tool]
	if !ok {
		return "", false
	}
	v, _ := args[spec.TargetField].(string)
	return v, v != ""
}

// NeedsTarget reports whether tool's schema names a network-target field at
// all — false for a tool with TargetField "" (checksec_audit, radare2_disasm,
// consolidate_hosts: pure local file analysis, no network contact). The
// executor's MCP dispatch path (processMCP) uses this to decide whether a
// gateway scope check applies at all, rather than treating "no target field
// in this schema" the same as "the target field is present but empty" —
// those used to collapse to the same (\"\", false) from Target() alone,
// which made every no-target tool fail every real dispatch with "no target
// found in arguments" (or, if that check were skipped, a follow-on gateway
// scope check against a literal empty-string target, which also fails
// fail-closed) — confirmed nothing ever wired around it. Discovered while
// designing consolidate_hosts, whose file-only shape hits the exact same
// gap.
func NeedsTarget(tool string) bool {
	spec, ok := catalog[tool]
	return ok && spec.TargetField != ""
}

// RenderCommand turns args into a human-readable command line. Falls back to
// the bare tool name for an unrecognized tool.
func RenderCommand(tool string, args map[string]any) string {
	spec, ok := catalog[tool]
	if !ok {
		return renderUnknown(tool, args)
	}
	return spec.withOmitted(args)
}

// withOmitted renders args and adds every one that the text leaves out. The server
// accepts more names than a renderer knows, and who approves the call has to read all
// of it.
func (spec ToolSpec) withOmitted(args map[string]any) string {
	shown := spec.Render(args)
	text := shown
	for _, name := range slices.Sorted(maps.Keys(args)) {
		value := args[name]
		if s, ok := value.(string); value == nil || ok && strings.TrimSpace(s) == "" {
			continue
		}
		if !spec.shows(shown, args, name) {
			text += " " + name + "=" + compactJSON(value)
		}
	}
	return text
}

// shows reports whether shown, the rendered args, tells the value of one of them: the
// text has to change without it, and has to hold the value itself.
func (spec ToolSpec) shows(shown string, args map[string]any, name string) bool {
	without := maps.Clone(args)
	delete(without, name)
	if spec.Render(without) == shown {
		return false
	}
	if slices.Contains(spec.Rewritten, name) {
		return true
	}
	var value any
	if json.Unmarshal([]byte(compactJSON(args[name])), &value) != nil {
		return false
	}
	items, isList := value.([]any)
	if !isList {
		items = []any{value}
	}
	return !slices.ContainsFunc(items, func(item any) bool { return !holds(shown, item) })
}

// holds reports whether shown contains one value. A flag has no value of its own:
// that the text changes with it is enough.
func holds(shown string, value any) bool {
	switch v := value.(type) {
	case bool:
		return true
	case string:
		quoted := strconv.Quote(v)
		return strings.Contains(shown, strings.TrimSpace(v)) || strings.Contains(shown, quoted[1:len(quoted)-1])
	default:
		return strings.Contains(shown, compactJSON(v))
	}
}

// compactJSON writes a value the way the server receives it, without the escapes that
// only HTML needs.
func compactJSON(value any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return fmt.Sprintf("%v", value)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// renderUnknown shows a tool that the server has and this catalog does not: all of its
// arguments, because nobody decided which of them matter.
func renderUnknown(tool string, args map[string]any) string {
	if len(args) == 0 {
		return tool
	}
	return tool + " " + compactJSON(args)
}

// Strings returns every text in the arguments of a call, however deep it lies.
func Strings(args map[string]any) []string {
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			out = append(out, v)
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(v)) {
				walk(v[key])
			}
		}
	}
	walk(args)
	return out
}

func renderNmap(a map[string]any) string {
	var parts []string
	if b, _ := a["service_detection"].(bool); b {
		parts = append(parts, "-sV")
	}
	if b, _ := a["default_scripts"].(bool); b {
		parts = append(parts, "-sC")
	}
	if p, _ := a["ports"].(string); p != "" {
		p = strings.TrimSpace(p)
		lowerP := strings.ToLower(p)
		if strings.HasPrefix(lowerP, "top-") {
			parts = append(parts, "--top-ports", strings.TrimPrefix(lowerP, "top-"))
		} else if strings.HasPrefix(lowerP, "top") && len(lowerP) > 3 && lowerP[3] >= '0' && lowerP[3] <= '9' {
			parts = append(parts, "--top-ports", strings.TrimPrefix(lowerP, "top"))
		} else {
			parts = append(parts, "-p", p)
		}
	}
	target, _ := a["target"].(string)
	parts = append(parts, target)
	return renderSaveNote(a, "nmap "+strings.Join(parts, " "))
}

// renderIntField reads a numeric field from a map[string]any tolerant of
// both float64 (the type every JSON number decodes to under `any`, the real
// MCP round-trip's shape) and a native Go int (a literal passed directly in
// tests or other Go-side callers).
func renderIntField(a map[string]any, key string) (int, bool) {
	switch v := a[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	default:
		return 0, false
	}
}

func renderWhatweb(a map[string]any) string {
	url, _ := a["url"].(string)
	s := "whatweb"
	if agg, ok := renderIntField(a, "aggression"); ok && agg > 0 {
		s += fmt.Sprintf(" -a %d", agg)
	}
	return renderSaveNote(a, s+" "+url)
}

func renderCurl(a map[string]any) string {
	var parts []string
	if b, _ := a["headers_only"].(bool); b {
		parts = append(parts, "-I")
	} else {
		parts = append(parts, "-i")
	}
	if b, _ := a["follow_redirects"].(bool); b {
		parts = append(parts, "-L")
	}
	if m, _ := a["method"].(string); m != "" {
		parts = append(parts, "-X", m)
	}
	for _, h := range renderHeaderList(a) {
		parts = append(parts, "-H", h)
	}
	if d, _ := a["data"].(string); d != "" {
		parts = append(parts, "-d", d)
	}
	url, _ := a["url"].(string)
	parts = append(parts, url)
	return renderSaveNote(a, "curl -s "+strings.Join(parts, " "))
}

// renderHeaderList reads args["headers"] as a []string regardless of whether
// it arrived as a native []string (Go-side tests, direct calls) or the
// []any a JSON-decoded map produces (the real MCP round-trip) — mirrors the
// same any-vs-typed tolerance every other renderX function already has for
// map[string]any fields.
func renderHeaderList(a map[string]any) []string {
	return renderStringList(a["headers"])
}

// renderStringList reads a map[string]any field tolerant of both a native
// []string (Go-side tests, direct calls) and the []any a JSON-decoded map
// produces (the real MCP round-trip) — shared by any renderX function that
// takes a list argument.
func renderStringList(v any) []string {
	switch v := v.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func renderGobuster(a map[string]any) string {
	url, _ := a["url"].(string)
	wl, _ := a["wordlist"].(string)
	s := fmt.Sprintf("gobuster dir -u %s -w %s", url, wl)
	if ext, _ := a["extensions"].(string); ext != "" {
		s += " -x " + ext
	}
	return renderSaveNote(a, s)
}

func renderFfuf(a map[string]any) string {
	url, _ := a["url"].(string)
	wl, _ := a["wordlist"].(string)
	s := fmt.Sprintf("ffuf -u %s -w %s -s", url, wl)
	if mc, _ := a["match_codes"].(string); mc != "" {
		s += " -mc " + mc
	}
	if m, _ := a["method"].(string); m != "" {
		s += " -X " + m
	}
	for _, h := range renderHeaderList(a) {
		s += " -H " + h
	}
	if d, _ := a["data"].(string); d != "" {
		s += " -d " + d
	}
	return renderSaveNote(a, s)
}

func renderNikto(a map[string]any) string {
	host, _ := a["host"].(string)
	return renderSaveNote(a, "nikto -h "+host)
}

// renderSaveNote appends a human-readable note to a rendered command line
// when args carries an output_file — mirrors runCapturedToFile's own
// behavior on the sandbox-mcp side (see sandbox-mcp/capture.go) so the
// approval prompt and audit trail show the full picture, not just the
// underlying tool invocation.
func renderSaveNote(a map[string]any, s string) string {
	if f, _ := a["output_file"].(string); f != "" {
		s += "  [saves output to " + f + "]"
	}
	return s
}

func renderAmass(a map[string]any) string {
	domain, _ := a["domain"].(string)
	s := "amass enum -d " + domain
	if b, _ := a["passive"].(bool); b {
		s += " -passive"
	}
	return renderSaveNote(a, s)
}

func renderSubfinder(a map[string]any) string {
	domain, _ := a["domain"].(string)
	return renderSaveNote(a, "subfinder -d "+domain+" -silent")
}

func renderTheharvester(a map[string]any) string {
	domain, _ := a["domain"].(string)
	source, _ := a["source"].(string)
	if source == "" {
		source = "all"
	}
	return renderSaveNote(a, fmt.Sprintf("theHarvester -d %s -b %s", domain, source))
}

func renderDnsenum(a map[string]any) string {
	domain, _ := a["domain"].(string)
	return "dnsenum " + domain
}

func renderEnum4linux(a map[string]any) string {
	target, _ := a["target"].(string)
	return "enum4linux -a " + target
}

func renderOnesixtyone(a map[string]any) string {
	target, _ := a["target"].(string)
	return "onesixtyone " + target
}

func renderWafw00f(a map[string]any) string {
	url, _ := a["url"].(string)
	return "wafw00f " + url
}

func renderWpscan(a map[string]any) string {
	url, _ := a["url"].(string)
	return renderSaveNote(a, "wpscan --url "+url)
}

func renderNuclei(a map[string]any) string {
	target, _ := a["target"].(string)
	var s string
	if strings.HasPrefix(target, "/") {
		s = "nuclei -l " + target + " -c 15 -rate-limit 50 -bulk-size 50 -timeout 5 -retries 1"
	} else {
		s = "nuclei -u " + target
	}
	if tags, _ := a["tags"].(string); tags != "" {
		s += " -tags " + tags
	}
	if severity, _ := a["severity"].(string); severity != "" {
		s += " -severity " + severity
	}
	return renderSaveNote(a, s+" -silent")
}

func renderSqlmap(a map[string]any) string {
	url, _ := a["url"].(string)
	return "sqlmap -u " + url + " --batch"
}

func renderHydra(a map[string]any) string {
	target, _ := a["target"].(string)
	service, _ := a["service"].(string)
	passList, _ := a["pass_list"].(string)
	var parts []string
	if user, _ := a["user"].(string); user != "" {
		parts = append(parts, "-l", user)
	} else if userList, _ := a["user_list"].(string); userList != "" {
		parts = append(parts, "-L", userList)
	}
	parts = append(parts, "-P", passList, target, service)
	return "hydra " + strings.Join(parts, " ")
}

func renderMedusa(a map[string]any) string {
	target, _ := a["target"].(string)
	module, _ := a["module"].(string)
	passList, _ := a["pass_list"].(string)
	parts := []string{"-h", target}
	if user, _ := a["user"].(string); user != "" {
		parts = append(parts, "-u", user)
	} else if userList, _ := a["user_list"].(string); userList != "" {
		parts = append(parts, "-U", userList)
	}
	parts = append(parts, "-P", passList, "-M", module)
	return "medusa " + strings.Join(parts, " ")
}

func renderDirb(a map[string]any) string {
	url, _ := a["url"].(string)
	s := "dirb " + url
	if wl, _ := a["wordlist"].(string); wl != "" {
		s += " " + wl
	}
	return s
}

func renderSnmpwalk(a map[string]any) string {
	target, _ := a["target"].(string)
	community, _ := a["community"].(string)
	if community == "" {
		community = "public"
	}
	s := fmt.Sprintf("snmpwalk -v2c -c %s %s", community, target)
	if oid, _ := a["oid"].(string); oid != "" {
		s += " " + oid
	}
	return s
}

func renderHttpx(a map[string]any) string {
	target, _ := a["target"].(string)
	s := "httpx -u " + target + " -silent -sc -server -ip -cl -location -fr"
	if b, _ := a["title"].(bool); b {
		s += " -title"
	}
	if b, _ := a["tech"].(bool); b {
		s += " -td"
	}
	return renderSaveNote(a, s)
}

func renderDnsx(a map[string]any) string {
	domain, _ := a["domain"].(string)
	return renderSaveNote(a, "dnsx -l "+domain+" -silent -a -resp -cname -ns -mx -retry 2")
}

func renderAlterx(a map[string]any) string {
	domain, _ := a["domain"].(string)
	s := "alterx -l " + domain + " -silent"
	if b, _ := a["enrich"].(bool); b {
		s += " -en"
	}
	return renderSaveNote(a, s)
}

func renderGau(a map[string]any) string {
	domain, _ := a["domain"].(string)
	return renderSaveNote(a, "gau --subs --threads 4 --timeout 10 "+domain)
}

func renderKatana(a map[string]any) string {
	url, _ := a["url"].(string)
	depth, ok := renderIntField(a, "depth")
	if !ok || depth <= 0 {
		depth = 2
	}
	return renderSaveNote(a, fmt.Sprintf("katana -u %s -d %d -jc -silent", url, depth))
}

func renderDalfox(a map[string]any) string {
	url, _ := a["url"].(string)
	return renderSaveNote(a, "dalfox url "+url+" --silence")
}

func renderChecksec(a map[string]any) string {
	file, _ := a["file"].(string)
	return "checksec --file=" + file
}

func renderRadare2(a map[string]any) string {
	file, _ := a["file"].(string)
	cmd, _ := a["command"].(string)
	if cmd == "" {
		cmd = "aaa; afl"
	}
	return fmt.Sprintf("r2 -q -c %q %s", cmd, file)
}

// renderNameFilter and renderCallTool back the REA/Burp MCP bridge tools
// (rea_list_tools, rea_call_tool, burp_call_tool), which all share the same
// generic pass-through shape — see rea.go and burp_bridge.go.
func renderNameFilter(tool string, a map[string]any) string {
	filter, _ := a["name_filter"].(string)
	if filter == "" {
		return tool
	}
	return fmt.Sprintf("%s name_filter=%q", tool, filter)
}

func renderCallTool(tool string, a map[string]any) string {
	name, _ := a["tool_name"].(string)
	return tool + " tool=" + name
}

func renderConsolidate(a map[string]any) string {
	domain, _ := a["domain"].(string)
	output, _ := a["output_file"].(string)
	inputs := renderStringList(a["input_files"])
	s := fmt.Sprintf("consolidate_hosts domain=%s inputs=[%s] -> %s", domain, strings.Join(inputs, ", "), output)
	if b, _ := a["high_confidence_only"].(bool); b {
		s += " (high-confidence only)"
	}
	return s
}

func renderPassiveReconBatch(a map[string]any) string {
	domain, _ := a["domain"].(string)
	outputDir, _ := a["output_dir"].(string)
	sources := renderStringList(a["sources"])
	if len(sources) == 0 {
		sources = passiveReconAllSources
	}
	return fmt.Sprintf("passive_recon_batch domain=%s sources=[%s] -> %s/", domain, strings.Join(sources, ", "), outputDir)
}

// passiveReconAllSources mirrors sandbox-mcp's own default source list
// (passive_recon.go's passiveReconSources) purely for display purposes when
// the caller omitted "sources" — the two are independent copies since this
// package never imports sandbox-mcp's main package.
var passiveReconAllSources = []string{"subfinder", "amass", "theharvester", "gau"}

func renderArjun(a map[string]any) string {
	url, _ := a["url"].(string)
	cmd := "arjun -u " + url
	if m, _ := a["method"].(string); m != "" {
		cmd += " -m " + m
	}
	if w, _ := a["wordlist"].(string); w != "" {
		cmd += " -w " + w
	}
	return renderSaveNote(a, cmd)
}

func renderNaabu(a map[string]any) string {
	target, _ := a["target"].(string)
	cmd := "naabu -host " + target + " -silent"
	if p, _ := a["ports"].(string); p != "" {
		cmd += " -p " + p
	}
	return renderSaveNote(a, cmd)
}

func renderTlsx(a map[string]any) string {
	target, _ := a["target"].(string)
	cmd := "tlsx -u " + target + " -silent"
	if b, _ := a["san"].(bool); b {
		cmd += " -san"
	}
	if b, _ := a["jarm"].(bool); b {
		cmd += " -jarm"
	}
	return renderSaveNote(a, cmd)
}

func renderCloudEnum(a map[string]any) string {
	kw, _ := a["keyword"].(string)
	cmd := "cloud_enum -k " + kw
	if b, _ := a["quick_scan"].(bool); b {
		cmd += " -q"
	}
	return renderSaveNote(a, cmd)
}

func renderJwtTool(a map[string]any) string {
	tok, _ := a["token"].(string)
	cmd := "jwt_tool " + tok
	if m, _ := a["mode"].(string); m != "" {
		cmd += " -M " + m
	}
	return renderSaveNote(a, cmd)
}

func renderSubzy(a map[string]any) string {
	target, _ := a["target"].(string)
	return renderSaveNote(a, "subzy run --target "+target)
}

func renderJsluice(a map[string]any) string {
	url, _ := a["url"].(string)
	mode, _ := a["mode"].(string)
	if mode != "secrets" {
		mode = "urls"
	}
	return renderSaveNote(a, "jsluice "+mode+" "+url)
}

func renderGraphqlCop(a map[string]any) string {
	url, _ := a["url"].(string)
	return renderSaveNote(a, "graphql-cop -t "+url)
}

func renderCorsy(a map[string]any) string {
	url, _ := a["url"].(string)
	return renderSaveNote(a, "corsy -u "+url)
}

func renderScreenshotTriage(a map[string]any) string {
	target, _ := a["target"].(string)
	outDir, _ := a["output_dir"].(string)
	s := "httpx -l " + target + " -ss -system-chrome -sc -title -td -server"
	if outDir != "" {
		s += "  [screenshots saved to " + outDir + "]"
	}
	return s
}

// ---- terminal-session verbs (see sandbox-mcp/terminal.go) ----
//
// These render the control action for the execution record, approval prompt,
// and audit trail. renderTermRun deliberately embeds the raw command so the
// validator's classifyRisk (shell-chaining floor) and the operator's approval
// prompt both see exactly what will execute inside the session.

func renderTermOpen(a map[string]any) string {
	label, _ := a["label"].(string)
	if label == "" {
		label = "(auto)"
	}
	s := "term_open " + label
	cols, okc := renderIntField(a, "cols")
	rows, okr := renderIntField(a, "rows")
	if okc && okr && cols > 0 && rows > 0 {
		s += fmt.Sprintf(" (%dx%d)", cols, rows)
	}
	return s
}

func renderTermRun(a map[string]any) string {
	id, _ := a["id"].(string)
	cmd, _ := a["command"].(string)
	s := fmt.Sprintf("term_run[%s]: %s", id, cmd)
	// wait defaults to true; only annotate the fire-and-return case.
	if w, ok := a["wait"].(bool); ok && !w {
		s += "  (no-wait)"
	}
	return s
}

func renderTermRead(a map[string]any) string {
	id, _ := a["id"].(string)
	if b, _ := a["full"].(bool); b {
		return fmt.Sprintf("term_read[%s] (full scrollback)", id)
	}
	if n, ok := renderIntField(a, "lines"); ok && n > 0 {
		return fmt.Sprintf("term_read[%s] (last %d lines)", id, n)
	}
	return fmt.Sprintf("term_read[%s]", id)
}

func renderTermWait(a map[string]any) string {
	id, _ := a["id"].(string)
	s := fmt.Sprintf("term_wait[%s]", id)
	if p, _ := a["pattern"].(string); p != "" {
		s += " pattern=" + p
	}
	if n, ok := renderIntField(a, "idle_secs"); ok && n > 0 {
		s += fmt.Sprintf(" idle=%ds", n)
	}
	return s
}

func renderTermKeys(a map[string]any) string {
	id, _ := a["id"].(string)
	keys, _ := a["keys"].(string)
	s := fmt.Sprintf("term_keys[%s]: %s", id, keys)
	if b, _ := a["literal"].(bool); b {
		s += "  (literal)"
	}
	if b, _ := a["enter"].(bool); b {
		s += "  +Enter"
	}
	return s
}

func renderTermList(_ map[string]any) string { return "term_list" }

func renderTermClose(a map[string]any) string {
	id, _ := a["id"].(string)
	return fmt.Sprintf("term_close[%s]", id)
}

func renderBrowserOpen(a map[string]any) string {
	u, _ := a["url"].(string)
	return fmt.Sprintf("browser open %s", u)
}

func renderBrowserSnapshot(a map[string]any) string {
	var parts []string
	if io, ok := a["interactive_only"].(bool); ok && !io {
		parts = append(parts, "interactive_only=false")
	}
	if sel, _ := a["selector"].(string); sel != "" {
		parts = append(parts, "selector="+sel)
	}
	if len(parts) > 0 {
		return "browser snapshot " + strings.Join(parts, " ")
	}
	return "browser snapshot"
}

func renderBrowserInteract(a map[string]any) string {
	act, _ := a["action"].(string)
	ref, _ := a["ref"].(string)
	if ref == "" {
		ref, _ = a["element"].(string)
	}
	val, _ := a["value"].(string)
	if val == "" {
		val, _ = a["text"].(string)
	}
	if val == "" {
		val, _ = a["key"].(string)
	}
	if ref == "" {
		ref, _ = a["selector"].(string)
	}
	if ref == "" && a["x"] != nil && a["y"] != nil {
		return fmt.Sprintf("browser %s at (%v, %v)", act, a["x"], a["y"])
	}
	if val != "" && ref != "" {
		return fmt.Sprintf("browser %s %s %q", act, ref, val)
	}
	if val != "" {
		return fmt.Sprintf("browser %s %q", act, val)
	}
	if ref != "" {
		return fmt.Sprintf("browser %s %s", act, ref)
	}
	return fmt.Sprintf("browser %s", act)
}

func renderBrowserEval(a map[string]any) string {
	script, _ := a["script"].(string)
	if script == "" {
		script, _ = a["expression"].(string)
	}
	if script == "" {
		script, _ = a["code"].(string)
	}
	return fmt.Sprintf("browser eval %q", script)
}

func renderBrowserScreenshot(a map[string]any) string {
	out, _ := a["output_file"].(string)
	if out == "" {
		out, _ = a["path"].(string)
	}
	if out != "" {
		return fmt.Sprintf("browser screenshot -> %s", out)
	}
	return "browser screenshot"
}

func renderBrowserStorage(a map[string]any) string {
	act, _ := a["action"].(string)
	if act == "set_cookie" {
		name, _ := a["name"].(string)
		val, _ := a["value"].(string)
		return fmt.Sprintf("browser storage set_cookie %s=%q", name, val)
	}
	path, _ := a["path"].(string)
	if path != "" {
		return fmt.Sprintf("browser storage %s %s", act, path)
	}
	return fmt.Sprintf("browser storage %s", act)
}

func renderBrowserTabs(a map[string]any) string {
	act, _ := a["action"].(string)
	if id, ok := renderIntField(a, "tab_id"); ok {
		return fmt.Sprintf("browser tabs %s %d", act, id)
	}
	return fmt.Sprintf("browser tabs %s", act)
}

func renderBrowserLogs(a map[string]any) string {
	if flt, _ := a["filter"].(string); flt != "" {
		return fmt.Sprintf("browser logs filter=%s", flt)
	}
	return "browser logs"
}
