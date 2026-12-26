package toolspec

import (
	"cmp"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// scan.go holds the tools that run one program: their arguments and the command line
// these mean.

var scanTools = []Tool{
	program[NmapArgs]("nmap_scan", "target",
		"Scan a target with nmap for open ports and services. Prefer this over run_command for nmap."),
	program[WhatwebArgs]("whatweb_scan", "url",
		"Fingerprint a web target with whatweb. Prefer this over run_command for whatweb."),
	program[CurlArgs]("curl_probe", "url",
		"Fetch a URL with curl to inspect headers/response for recon. Prefer this over run_command for curl."),
	program[GobusterArgs]("gobuster_dir", "url",
		"Enumerate web content with gobuster dir mode. Prefer this over run_command for gobuster."),
	program[FfufArgs]("ffuf_fuzz", "url",
		"Fuzz a URL path, or a POST body or parameter, with ffuf. Prefer this over run_command for ffuf."),
	program[NiktoArgs]("nikto_scan", "host",
		"Scan a web host with nikto for known issues. Prefer this over run_command for nikto."),
	program[AmassArgs]("amass_enum", "domain",
		"Enumerate subdomains for a domain with amass."),
	program[SubfinderArgs]("subfinder_enum", "domain",
		"Enumerate subdomains for a domain with subfinder."),
	program[TheharvesterArgs]("theharvester_scan", "domain",
		"Harvest emails, hosts, and subdomains for a domain with theHarvester."),
	program[DnsenumArgs]("dnsenum_scan", "domain",
		"Enumerate DNS records for a domain with dnsenum."),
	program[Enum4linuxArgs]("enum4linux_scan", "target",
		"Enumerate SMB/Windows/Samba information on a target with enum4linux."),
	program[OnesixtyoneArgs]("onesixtyone_scan", "target",
		"Probe a target for SNMP with onesixtyone."),
	program[Wafw00fArgs]("wafw00f_scan", "url",
		"Fingerprint a web application firewall on a URL with wafw00f."),
	program[WpscanArgs]("wpscan_scan", "url",
		"Scan a WordPress site for known vulnerabilities with wpscan."),
	program[NucleiArgs]("nuclei_scan", "target",
		"Scan a target with nuclei's vulnerability templates."),
	program[SqlmapArgs]("sqlmap_scan", "url",
		"Test a URL for SQL injection with sqlmap (non-interactive batch mode)."),
	program[HydraArgs]("hydra_bruteforce", "target",
		"Brute-force credentials against a network service with hydra."),
	program[MedusaArgs]("medusa_bruteforce", "target",
		"Brute-force credentials against a network service with medusa."),
	program[DirbArgs]("dirb_scan", "url",
		"Enumerate web content with dirb."),
	program[SnmpwalkArgs]("snmpwalk_enum", "target",
		"Enumerate SNMP MIB data on a target with snmpwalk once a community string is known — pair with onesixtyone_scan, which finds the community string first."),
	program[HttpxArgs]("httpx_probe", "target",
		"Probe a URL or host for HTTP status, title, technology stack, and web server with httpx."),
	program[DnsxArgs]("dnsx_resolve", "domain",
		"Resolve domain and hostnames for A and CNAME records with dnsx."),
	program[AlterxArgs]("alterx_mutate", "domain",
		"Generate subdomain mutations and permutations with alterx."),
	program[GauArgs]("gau_fetch", "domain",
		"Fetch historical and indexed URLs for a domain from Wayback, AlienVault, and CommonCrawl with gau."),
	program[DalfoxArgs]("dalfox_scan", "url",
		"Scan a URL's query parameters for reflected and DOM-based XSS with dalfox."),
	program[KatanaArgs]("katana_crawl", "url",
		"Crawl web applications, extract endpoints, and scrape JavaScript links with katana."),
	program[ChecksecArgs]("checksec_audit", "",
		"Audit binary security mitigations (RELRO, Stack Canary, NX, PIE) with checksec."),
	program[Radare2Args]("radare2_disasm", "",
		"Analyze and disassemble binaries non-interactively with radare2 (r2)."),
	program[ArjunArgs]("arjun_scan", "url",
		"Discover hidden HTTP parameters for a URL with arjun."),
	program[NaabuArgs]("naabu_scan", "target",
		"Fast port discovery on a target host or IP with naabu."),
	program[TlsxArgs]("tlsx_scan", "target",
		"Probe TLS/SSL certificates, extract SAN hostnames, and calculate JARM fingerprints with tlsx."),
	program[CloudEnumArgs]("cloud_enum_scan", "keyword",
		"Enumerate multi-cloud assets in AWS S3, Azure Blob Storage, and Google Cloud Storage with cloud_enum."),
	program[JwtToolArgs]("jwt_tool_inspect", "",
		"Analyze, tamper, and audit JSON Web Tokens (JWT) with jwt_tool."),
	program[SubzyArgs]("subzy_scan", "target",
		"Check a domain or target list for subdomain takeover vulnerabilities with subzy."),
	program[JsluiceArgs]("jsluice_scan", "url",
		"Extract URLs, endpoints, and secrets from JavaScript files with jsluice."),
	program[GraphqlCopArgs]("graphql_cop_scan", "url",
		"Audit GraphQL endpoints for security flaws, introspection, and misconfigurations with graphql-cop."),
	program[CorsyArgs]("corsy_scan", "url",
		"Analyze and detect CORS misconfigurations on a URL with corsy."),
	program[ScreenshotTriageArgs]("screenshot_triage", "target",
		"Screenshot a list of resolved hosts/URLs with headless Chrome (via httpx) for fast visual bug-bounty triage, alongside the same status/title/tech summary httpx_probe gives."),
}

// topPorts is how models ask for the N most common ports.
var topPorts = regexp.MustCompile(`(?i)^top-?(\d+)$`)

// amassBinary is amass itself. Kali's wrapper in /usr/bin first downloads a dataset with
// sudo, which the sandbox user does not have, and fails without it.
const amassBinary = "/usr/lib/amass/amass"

type NmapArgs struct {
	Target           string `json:"target" jsonschema:"IP address, hostname, or CIDR range to scan"`
	Ports            string `json:"ports,omitempty" jsonschema:"optional port range or list, e.g. 1-1000 or 80,443"`
	ServiceDetection bool   `json:"service_detection,omitempty" jsonschema:"pass -sV for service/version detection"`
	DefaultScripts   bool   `json:"default_scripts,omitempty" jsonschema:"pass -sC to run nmap's default script set"`
	OutputFile       string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a NmapArgs) build(b *builder) {
	target := b.needWord("target", a.Target)
	b.run("nmap")
	b.addIf(a.ServiceDetection, "-sV")
	b.addIf(a.DefaultScripts, "-sC")
	if ports := strings.TrimSpace(a.Ports); ports != "" {
		if top := topPorts.FindStringSubmatch(ports); top != nil {
			b.add("--top-ports", top[1])
		} else {
			b.add("-p", ports)
		}
	}
	b.add(target)
	b.cmd.SaveTo = a.OutputFile
}

type WhatwebArgs struct {
	URL        string `json:"url" jsonschema:"the target URL"`
	Aggression int    `json:"aggression,omitempty" jsonschema:"optional -a aggression level 1-4 (whatweb's own default is 1; 3 is the common thorough-but-not-noisy choice for a senior recon pass)"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a WhatwebArgs) build(b *builder) {
	b.run("whatweb")
	b.addIf(a.Aggression > 0, "-a", strconv.Itoa(a.Aggression))
	b.add(b.needWord("url", a.URL))
	b.cmd.SaveTo = a.OutputFile
}

type CurlArgs struct {
	URL             string   `json:"url" jsonschema:"the target URL"`
	HeadersOnly     bool     `json:"headers_only,omitempty" jsonschema:"pass -I to fetch headers only, no body"`
	FollowRedirects bool     `json:"follow_redirects,omitempty" jsonschema:"pass -L to follow redirects"`
	Method          string   `json:"method,omitempty" jsonschema:"optional HTTP method, e.g. POST, PUT, DELETE, PATCH (default: GET, or the method curl infers from -d)"`
	Data            string   `json:"data,omitempty" jsonschema:"optional request body to send with -d, e.g. a JSON payload for a POST/GraphQL request"`
	Headers         []string `json:"headers,omitempty" jsonschema:"optional list of request headers, each as 'Name: Value', e.g. 'X-Forwarded-For: 127.0.0.1' for an access-control bypass test or 'Content-Type: application/json' for a JSON body"`
	OutputFile      string   `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a CurlArgs) build(b *builder) {
	url := b.needWord("url", a.URL)
	b.run("curl", "-s")
	b.addIf(a.HeadersOnly, "-I")
	b.addIf(!a.HeadersOnly, "-i")
	b.addIf(a.FollowRedirects, "-L")
	b.option("-X", "method", a.Method)
	b.headers(a.Headers)
	b.addIf(a.Data != "", "-d", a.Data)
	b.add(url)
	b.cmd.SaveTo = a.OutputFile
}

type GobusterArgs struct {
	URL        string `json:"url" jsonschema:"the target URL to enumerate"`
	Wordlist   string `json:"wordlist" jsonschema:"wordlist filename under /wordlists, e.g. common.txt"`
	Extensions string `json:"extensions,omitempty" jsonschema:"optional comma-separated extensions, e.g. php,txt,html"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a GobusterArgs) build(b *builder) {
	b.run("gobuster", "dir", "-u", b.need("url", a.URL), "-w", b.list(a.Wordlist))
	b.addIf(a.Extensions != "", "-x", a.Extensions)
	b.cmd.SaveTo = a.OutputFile
}

type FfufArgs struct {
	URL        string   `json:"url" jsonschema:"the target URL; FUZZ is appended automatically if neither the URL nor data has it"`
	Wordlist   string   `json:"wordlist" jsonschema:"wordlist filename under /wordlists, e.g. common.txt"`
	MatchCodes string   `json:"match_codes,omitempty" jsonschema:"optional comma-separated status codes to keep, e.g. 200,204,301,302,307,401,403 — without this ffuf shows every response, which is usually too noisy to read"`
	Method     string   `json:"method,omitempty" jsonschema:"optional HTTP method, e.g. POST for fuzzing body/JSON parameters (default: GET)"`
	Data       string   `json:"data,omitempty" jsonschema:"optional request body for a POST fuzz — may itself contain the literal word FUZZ to fuzz a body/JSON field instead of the URL, e.g. '{\"FUZZ\":\"test\"}'"`
	Headers    []string `json:"headers,omitempty" jsonschema:"optional list of request headers, each as 'Name: Value', e.g. 'Content-Type: application/json' when fuzzing a JSON body"`
	OutputFile string   `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a FfufArgs) build(b *builder) {
	url := b.need("url", a.URL)
	// A body that carries the keyword is what gets fuzzed, not the path.
	if !strings.Contains(url, "FUZZ") && !strings.Contains(a.Data, "FUZZ") {
		url = strings.TrimRight(url, "/") + "/FUZZ"
	}
	b.run("ffuf", "-u", url, "-w", b.list(a.Wordlist), "-s")
	b.option("-mc", "match_codes", a.MatchCodes)
	b.option("-X", "method", a.Method)
	b.headers(a.Headers)
	b.addIf(a.Data != "", "-d", a.Data)
	b.cmd.SaveTo = a.OutputFile
}

type NiktoArgs struct {
	Host       string `json:"host" jsonschema:"the target host or URL"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a NiktoArgs) build(b *builder) {
	b.run("nikto", "-h", b.need("host", a.Host))
	b.cmd.SaveTo = a.OutputFile
}

type AmassArgs struct {
	Domain     string `json:"domain" jsonschema:"the target domain to enumerate"`
	Passive    bool   `json:"passive,omitempty" jsonschema:"pass -passive for passive-only enumeration (no direct target contact)"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, e.g. /home/pentester/work/<domain>/subs_amass.txt, for a later step to use as file input"`
}

func (a AmassArgs) build(b *builder) {
	b.run(amassBinary, "enum", "-d", b.need("domain", a.Domain))
	b.addIf(a.Passive, "-passive")
	b.cmd.SaveTo = a.OutputFile
}

type SubfinderArgs struct {
	Domain     string `json:"domain" jsonschema:"the target domain to enumerate subdomains for"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, e.g. /home/pentester/work/<domain>/subs_subfinder.txt, for a later step to use as file input"`
}

func (a SubfinderArgs) build(b *builder) {
	b.run("subfinder", "-d", b.need("domain", a.Domain), "-silent")
	b.cmd.SaveTo = a.OutputFile
}

type TheharvesterArgs struct {
	Domain     string `json:"domain" jsonschema:"the target domain to harvest emails/hosts for"`
	Source     string `json:"source,omitempty" jsonschema:"data source, e.g. google, bing, or all (default: all)"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, e.g. /home/pentester/work/<domain>/theharvester.txt, for a later step to use as file input"`
}

func (a TheharvesterArgs) build(b *builder) {
	b.run("theHarvester", "-d", b.need("domain", a.Domain), "-b", cmp.Or(a.Source, "all"))
	b.cmd.SaveTo = a.OutputFile
}

type DnsenumArgs struct {
	Domain string `json:"domain" jsonschema:"the target domain to enumerate DNS records for"`
}

func (a DnsenumArgs) build(b *builder) {
	b.run("dnsenum", b.needWord("domain", a.Domain))
}

type Enum4linuxArgs struct {
	Target string `json:"target" jsonschema:"the target host to enumerate (SMB/Windows/Samba)"`
}

func (a Enum4linuxArgs) build(b *builder) {
	b.run("enum4linux", "-a", b.needWord("target", a.Target))
}

type OnesixtyoneArgs struct {
	Target string `json:"target" jsonschema:"the target host to probe for SNMP"`
}

func (a OnesixtyoneArgs) build(b *builder) {
	b.run("onesixtyone", b.needWord("target", a.Target))
}

type Wafw00fArgs struct {
	URL string `json:"url" jsonschema:"the target URL to fingerprint for a web application firewall"`
}

func (a Wafw00fArgs) build(b *builder) {
	b.run("wafw00f", b.needWord("url", a.URL))
}

type WpscanArgs struct {
	URL        string `json:"url" jsonschema:"the target WordPress site URL"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a WpscanArgs) build(b *builder) {
	b.run("wpscan", "--url", b.need("url", a.URL))
	b.cmd.Env = []string{"HOME=/tmp"} // it needs a writable place for its database
	b.cmd.SaveTo = a.OutputFile
}

type NucleiArgs struct {
	Target     string `json:"target" jsonschema:"the target URL or host to scan, OR an absolute path to a file of many targets (one per line) for a bulk scan — sandbox-mcp's own working directory is fixed at /home/pentester, so a relative file path here won't resolve"`
	Tags       string `json:"tags,omitempty" jsonschema:"comma-separated nuclei template tags to scope the scan, e.g. 'takeover' or 'cve,exposure' — omit to run nuclei's full default template set, which is thorough but slow, especially in bulk mode"`
	Severity   string `json:"severity,omitempty" jsonschema:"optional comma-separated severity filter, e.g. 'low,medium,high,critical' — narrows a tag-scoped scan to only the findings worth immediate attention"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a NucleiArgs) build(b *builder) {
	target := b.need("target", a.Target)
	if strings.HasPrefix(target, "/") {
		b.run("nuclei", "-l", target, "-c", "15", "-rate-limit", "50", "-bulk-size", "50", "-timeout", "5", "-retries", "1")
	} else {
		b.run("nuclei", "-u", b.word("target", target))
	}
	b.option("-tags", "tags", a.Tags)
	b.option("-severity", "severity", a.Severity)
	b.add("-silent")
	b.cmd.SaveTo = a.OutputFile
}

type SqlmapArgs struct {
	URL string `json:"url" jsonschema:"the target URL to test for SQL injection (include query parameters)"`
}

func (a SqlmapArgs) build(b *builder) {
	b.run("sqlmap", "-u", b.need("url", a.URL), "--batch")
}

type HydraArgs struct {
	Target   string `json:"target" jsonschema:"the target host to brute-force"`
	Service  string `json:"service" jsonschema:"the service to attack, e.g. ssh, ftp, http-post-form"`
	User     string `json:"user,omitempty" jsonschema:"a single username to try (mutually exclusive with user_list)"`
	UserList string `json:"user_list,omitempty" jsonschema:"wordlist filename under /wordlists for usernames (mutually exclusive with user)"`
	PassList string `json:"pass_list" jsonschema:"wordlist filename under /wordlists for passwords"`
}

func (a HydraArgs) build(b *builder) {
	target, service := b.needWord("target", a.Target), b.needWord("service", a.Service)
	b.run("hydra")
	b.users("-l", a.User, "-L", a.UserList)
	b.add("-P", b.list(a.PassList), target, service)
}

type MedusaArgs struct {
	Target   string `json:"target" jsonschema:"the target host to brute-force"`
	Module   string `json:"module" jsonschema:"the medusa module to use, e.g. ssh, ftp"`
	User     string `json:"user,omitempty" jsonschema:"a single username to try (mutually exclusive with user_list)"`
	UserList string `json:"user_list,omitempty" jsonschema:"wordlist filename under /wordlists for usernames (mutually exclusive with user)"`
	PassList string `json:"pass_list" jsonschema:"wordlist filename under /wordlists for passwords"`
}

func (a MedusaArgs) build(b *builder) {
	b.run("medusa", "-h", b.need("target", a.Target))
	b.users("-u", a.User, "-U", a.UserList)
	b.add("-P", b.list(a.PassList), "-M", b.need("module", a.Module))
}

type SnmpwalkArgs struct {
	Target    string `json:"target" jsonschema:"the target host to enumerate via SNMP"`
	Community string `json:"community,omitempty" jsonschema:"SNMP community string (default: public)"`
	OID       string `json:"oid,omitempty" jsonschema:"optional OID subtree to walk (default: walks the whole MIB-II tree)"`
}

func (a SnmpwalkArgs) build(b *builder) {
	b.run("snmpwalk", "-v2c", "-c", cmp.Or(a.Community, "public"), b.needWord("target", a.Target))
	if oid := strings.TrimSpace(a.OID); oid != "" {
		b.add(b.word("oid", oid))
	}
}

type DirbArgs struct {
	URL      string `json:"url" jsonschema:"the target URL to enumerate"`
	Wordlist string `json:"wordlist,omitempty" jsonschema:"wordlist filename under /wordlists (default: dirb's own common.txt if omitted)"`
}

func (a DirbArgs) build(b *builder) {
	b.run("dirb", b.needWord("url", a.URL))
	if a.Wordlist != "" {
		b.add(b.list(a.Wordlist))
	}
}

type HttpxArgs struct {
	Target     string `json:"target" jsonschema:"the target URL, host, or an absolute path to a file of hosts (one per line) to probe with httpx"`
	Title      bool   `json:"title,omitempty" jsonschema:"extract page title"`
	Tech       bool   `json:"tech,omitempty" jsonschema:"detect technologies"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a HttpxArgs) build(b *builder) {
	b.run("httpx", "-u", b.need("target", a.Target), "-silent", "-sc", "-server", "-ip", "-cl", "-location", "-fr")
	b.addIf(a.Title, "-title")
	b.addIf(a.Tech, "-td")
	b.cmd.SaveTo = a.OutputFile
}

type DnsxArgs struct {
	Domain     string `json:"domain" jsonschema:"the target domain, host, or an absolute path to a file of hosts (one per line) to resolve"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a DnsxArgs) build(b *builder) {
	b.run("dnsx", "-l", b.needWord("domain", a.Domain), "-silent", "-a", "-resp", "-cname", "-ns", "-mx", "-retry", "2")
	b.cmd.SaveTo = a.OutputFile
}

type AlterxArgs struct {
	Domain     string `json:"domain" jsonschema:"the seed domain name, or an absolute path to a file of seed hostnames (one per line), for mutation"`
	Enrich     bool   `json:"enrich,omitempty" jsonschema:"pass -en to extract additional words from the seed input itself, producing more realistic permutations"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a AlterxArgs) build(b *builder) {
	b.run("alterx", "-l", b.needWord("domain", a.Domain), "-silent")
	b.addIf(a.Enrich, "-en")
	b.cmd.SaveTo = a.OutputFile
}

type DalfoxArgs struct {
	URL        string `json:"url" jsonschema:"the target URL (with a query parameter) to scan for reflected/DOM XSS"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a DalfoxArgs) build(b *builder) {
	b.run("dalfox", "url", b.needWord("url", a.URL), "--silence", "--no-color")
	b.cmd.SaveTo = a.OutputFile
}

type GauArgs struct {
	Domain     string `json:"domain" jsonschema:"the target domain to fetch historical URLs for"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a GauArgs) build(b *builder) {
	b.run("gau", "--subs", "--threads", "4", "--timeout", "10", b.needWord("domain", a.Domain))
	b.cmd.SaveTo = a.OutputFile
}

type KatanaArgs struct {
	URL        string `json:"url" jsonschema:"the target URL to crawl with katana"`
	Depth      int    `json:"depth,omitempty" jsonschema:"optional crawl depth (default: 2; a wider surface may warrant 3)"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step (e.g. filtering for .js URLs) to use as file input"`
}

func (a KatanaArgs) build(b *builder) {
	depth := a.Depth
	if depth <= 0 {
		depth = 2
	}
	b.run("katana", "-u", b.need("url", a.URL), "-d", strconv.Itoa(depth), "-jc", "-silent")
	b.cmd.SaveTo = a.OutputFile
}

type ChecksecArgs struct {
	File string `json:"file" jsonschema:"the binary file path to audit protections for"`
}

func (a ChecksecArgs) build(b *builder) {
	b.run("checksec", "--file="+b.need("file", a.File))
}

type Radare2Args struct {
	File    string `json:"file" jsonschema:"the binary file path to analyze with radare2"`
	Command string `json:"command,omitempty" jsonschema:"the radare2 commands to execute (e.g. 'aaa; afl' or 'aaa; s main; pdf')"`
}

func (a Radare2Args) build(b *builder) {
	b.run("r2", "-q", "-c", cmp.Or(strings.TrimSpace(a.Command), "aaa; afl"), b.needWord("file", a.File))
}

type ArjunArgs struct {
	URL        string `json:"url" jsonschema:"the target URL to discover query/body parameters for"`
	Method     string `json:"method,omitempty" jsonschema:"HTTP method to test: GET, POST, or JSON (default: GET)"`
	Wordlist   string `json:"wordlist,omitempty" jsonschema:"optional custom parameter wordlist name under /wordlists"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a ArjunArgs) build(b *builder) {
	b.run("arjun", "-u", b.need("url", a.URL))
	b.option("-m", "method", a.Method)
	if a.Wordlist != "" {
		b.add("-w", b.list(a.Wordlist))
	}
	b.cmd.SaveTo = a.OutputFile
}

type NaabuArgs struct {
	Target     string `json:"target" jsonschema:"the target host or IP to scan for open ports"`
	Ports      string `json:"ports,omitempty" jsonschema:"port range or list, e.g. 80,443 or top-100 or 1-1000"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a NaabuArgs) build(b *builder) {
	b.run("naabu", "-host", b.need("target", a.Target), "-silent")
	b.option("-p", "ports", a.Ports)
	b.cmd.SaveTo = a.OutputFile
}

type TlsxArgs struct {
	Target     string `json:"target" jsonschema:"the target host or URL to probe for TLS/SSL information"`
	SAN        bool   `json:"san,omitempty" jsonschema:"pass -san to extract Subject Alternative Names from the certificate"`
	Jarm       bool   `json:"jarm,omitempty" jsonschema:"pass -jarm to compute the JARM fingerprint"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a TlsxArgs) build(b *builder) {
	b.run("tlsx", "-u", b.need("target", a.Target), "-silent")
	b.addIf(a.SAN, "-san")
	b.addIf(a.Jarm, "-jarm")
	b.cmd.SaveTo = a.OutputFile
}

type CloudEnumArgs struct {
	Keyword    string `json:"keyword" jsonschema:"keyword or company/brand name to search for across AWS, Azure, and GCP"`
	QuickScan  bool   `json:"quick_scan,omitempty" jsonschema:"pass -q to run quick scan with second-level mutations disabled"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a CloudEnumArgs) build(b *builder) {
	b.run("cloud_enum", "-k", b.needWord("keyword", a.Keyword))
	b.addIf(a.QuickScan, "-q")
	b.cmd.SaveTo = a.OutputFile
}

type JwtToolArgs struct {
	Token      string `json:"token" jsonschema:"the raw JWT token string to inspect and test"`
	Mode       string `json:"mode,omitempty" jsonschema:"test mode (e.g. 'at' for All Tests / tampering, 't' for tamper, 'b' for dictionary brute-force)"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a JwtToolArgs) build(b *builder) {
	b.run("jwt_tool", b.needWord("token", a.Token))
	b.option("-M", "mode", a.Mode)
	b.cmd.SaveTo = a.OutputFile
}

type SubzyArgs struct {
	Target     string `json:"target" jsonschema:"the target domain or path to a targets list file"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a SubzyArgs) build(b *builder) {
	b.run("subzy", "run", "--target", b.need("target", a.Target))
	b.cmd.SaveTo = a.OutputFile
}

type JsluiceArgs struct {
	URL        string `json:"url" jsonschema:"the target JavaScript file URL or local file path"`
	Mode       string `json:"mode,omitempty" jsonschema:"extraction mode: 'urls' (extract paths and endpoints) or 'secrets' (extract API keys and tokens). Default is 'urls'"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a JsluiceArgs) build(b *builder) {
	mode := "urls"
	if strings.TrimSpace(a.Mode) == "secrets" {
		mode = "secrets"
	}
	b.run("jsluice", mode, b.needWord("url", a.URL))
	b.cmd.SaveTo = a.OutputFile
}

type GraphqlCopArgs struct {
	URL        string `json:"url" jsonschema:"the target GraphQL endpoint URL (e.g. https://example.com/graphql)"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a GraphqlCopArgs) build(b *builder) {
	b.run("graphql-cop", "-t", b.needWord("url", a.URL))
	b.cmd.SaveTo = a.OutputFile
}

type CorsyArgs struct {
	URL        string `json:"url" jsonschema:"the target URL to analyze for CORS misconfigurations"`
	OutputFile string `json:"output_file,omitempty" jsonschema:"optional absolute path to also save this tool's raw output to, for a later step to use as file input; not relative to a shell command's 'cd'"`
}

func (a CorsyArgs) build(b *builder) {
	b.run("corsy", "-u", b.need("url", a.URL))
	b.cmd.SaveTo = a.OutputFile
}

type ScreenshotTriageArgs struct {
	Target    string `json:"target" jsonschema:"absolute path to a file of URLs or hosts (one per line) to screenshot — e.g. osint-enum's resolved_hosts.txt or httpx_probe's own output_file"`
	OutputDir string `json:"output_dir" jsonschema:"absolute directory under /home/pentester/work/ to save screenshots into"`
}

func (a ScreenshotTriageArgs) build(b *builder) {
	target, dir := b.need("target", a.Target), b.need("output_dir", a.OutputDir)
	if !path.IsAbs(target) {
		b.fail("target %q must be an absolute path to a file of hosts (one per line)", target)
	}
	// The sandbox's own chromium: the gateway would refuse to download another.
	b.cmd.FillDir = path.Clean(dir)
	b.run("httpx", "-l", target, "-silent", "-ss", "-system-chrome", "-srd", b.cmd.FillDir,
		"-sc", "-title", "-td", "-server", "-fr")
}
