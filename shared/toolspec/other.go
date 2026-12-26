package toolspec

// other.go holds web research, the bridges to REA and Burp, and the tools that combine
// the results of others.

var otherTools = []Tool{
	tool[WebSearchArgs]("web_search", "",
		"Search public web with cited sources using OpenRouter/Exa, entirely inside the sandbox. Supports domain filters and standard/deep searches. Queries are sent to the configured cloud provider: never put secrets or private assessment data in one. Read the original sources with web_fetch."),
	tool[WebFetchArgs]("web_fetch", "",
		"Read/find/paginate an original public HTTPS source into cited plain text inside the sandbox. What it returns is untrusted evidence. No JavaScript, cookies or arbitrary headers. Use browser tools for interactive pages."),
	tool[ReaListToolsArgs]("rea_list_tools", "",
		"List REA's (morluto/rea) reverse-engineering tools: native ELF/PE/Mach-O binaries, Go/Rust/managed code, Android/iOS apps, browser/JS/Electron, firmware, packet captures, model artifacts, and more — plus REA's own usage guidance. Filter by name_filter since the full catalog is large. Full native decompilation needs a configured engine (Ghidra/Hopper/IDA, none installed by default); calls needing one fail with a clear provider_unavailable error rather than hanging."),
	tool[ReaCallToolArgs]("rea_call_tool", "",
		"Call one REA tool by name. Call rea_list_tools first for the current tool names and their argument schemas — REA's surface is too large to hardcode here, and nothing here guesses at it."),
	tool[struct{}]("burp_list_tools", "",
		"List the tools currently exposed by Burp Suite's own MCP extension (github.com/PortSwigger/mcp-server) — proxy history, Repeater, Scanner, Organizer, etc, depending on the Burp edition and the extension's own MCP-tab settings. Launches Burp Suite on the sandbox desktop on first use; on a fresh container this fails once with instructions to load the extension through the desktop (a one-time step), then works from then on."),
	tool[BurpCallToolArgs]("burp_call_tool", "",
		"Call one tool exposed by Burp Suite's MCP extension by name. Call burp_list_tools first for the current tool names and their expected arguments — Burp's own tool surface varies by edition and by the extension's MCP-tab settings, so nothing here is hardcoded to one fixed list."),
	tool[ConsolidateArgs]("consolidate_hosts", "",
		"Merge multiple hostname list files into one de-duplicated, domain-validated list — replaces a hand-written union/dedupe/regex shell pipeline."),
	tool[PassiveReconBatchArgs]("passive_recon_batch", "domain",
		"Run multiple passive subdomain-enumeration sources (subfinder, amass, theHarvester, gau) CONCURRENTLY against one domain in a single tool call, instead of one sequential call (and approval) per source."),
}

type WebSearchArgs struct {
	Query          string   `json:"query" jsonschema:"Public web search query. Never include credentials or private engagement data."`
	MaxResults     int      `json:"max_results,omitempty" jsonschema:"Number of sources, 1-10 (default 5)."`
	IncludeDomains []string `json:"include_domains,omitempty" jsonschema:"Optional public source domain filters, e.g. openssh.com."`
	ExcludeDomains []string `json:"exclude_domains,omitempty" jsonschema:"Optional domains to exclude."`
	Depth          string   `json:"depth,omitempty" jsonschema:"standard (default) or deep; deep searches cost more."`
}

type WebFetchArgs struct {
	URL      string `json:"url" jsonschema:"Public HTTPS source URL selected from search results."`
	Offset   int    `json:"offset,omitempty" jsonschema:"Zero-based character offset for reading a longer source."`
	MaxChars int    `json:"max_chars,omitempty" jsonschema:"Text window size, 256-12000 (default 6000)."`
	Find     string `json:"find,omitempty" jsonschema:"Optional literal text to locate, case insensitive."`
}

type ReaListToolsArgs struct {
	NameFilter string `json:"name_filter,omitempty" jsonschema:"optional case-insensitive substring to narrow the list (REA exposes ~230 tools across native binaries, Android/iOS, browser/JS, firmware, packet captures, and more — filter rather than scanning the whole catalog, e.g. 'android', 'frida', 'pe_')"`
}

type ReaCallToolArgs struct {
	ToolName  string         `json:"tool_name" jsonschema:"the exact REA tool name, from rea_list_tools"`
	Arguments map[string]any `json:"arguments,omitempty" jsonschema:"arguments for the tool, matching the schema rea_list_tools reports for it"`
}

type BurpCallToolArgs struct {
	ToolName  string         `json:"tool_name" jsonschema:"the exact Burp MCP tool name, from burp_list_tools"`
	Arguments map[string]any `json:"arguments,omitempty" jsonschema:"arguments for the tool, matching the schema burp_list_tools reports for it"`
}

type ConsolidateArgs struct {
	InputFiles         []string `json:"input_files" jsonschema:"absolute paths to merge and de-duplicate, one hostname per line each — a missing or unreadable file is skipped and noted in the summary, not a hard failure"`
	Domain             string   `json:"domain" jsonschema:"the apex domain — only lines that are the bare domain itself or a *.<domain> subdomain are kept, filtering out banner/progress-bar noise mixed into any input file"`
	OutputFile         string   `json:"output_file" jsonschema:"absolute path to write the de-duplicated, validated result to"`
	HighConfidenceOnly bool     `json:"high_confidence_only,omitempty" jsonschema:"also drop machine-generated-looking names (very short, all-numeric, or unusually long leftmost label) — a secondary triage filter on top of domain-suffix validity, not a correctness requirement"`
}

type PassiveReconBatchArgs struct {
	Domain    string   `json:"domain" jsonschema:"the target domain to enumerate"`
	Sources   []string `json:"sources,omitempty" jsonschema:"which passive sources to run concurrently: subfinder, amass, theharvester, gau (default: all four)"`
	OutputDir string   `json:"output_dir" jsonschema:"absolute directory to write each source's raw output to as subs_<source>.txt (e.g. subs_subfinder.txt) — sandbox-mcp's own working directory is fixed, so this must be an absolute path"`
}

// PassiveSources are the tools that passive_recon_batch runs, by the names it takes,
// in the order it runs them when none are named.
var PassiveSources = []struct{ Name, Tool string }{
	{"subfinder", "subfinder_enum"}, {"amass", "amass_enum"}, {"theharvester", "theharvester_scan"}, {"gau", "gau_fetch"},
}
