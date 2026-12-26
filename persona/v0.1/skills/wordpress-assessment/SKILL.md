---
name: wordpress-assessment
description: Senior WordPress security assessment — plugin/theme CVE identification, XML-RPC amplification triage, user enumeration, and config file recovery.
metadata:
    origin: builtin
    source: persona/v0.1/skills/wordpress-assessment/SKILL.md
    tools: wpscan, curl
    triggers: wordpress, wp-admin, wp-content, wpscan, wp-login, wp-json
    version: 3.0.0
---
Perform targeted WordPress security analysis with senior offensive engineering rigor and zero wasted execution cycles.

1. PRE-CONDITION GATE (Fingerprint WordPress First):
   - Only reach for WordPress tooling once web fingerprinting confirms WordPress markers:
     Check for `/wp-login.php`, `wp-content/` in page source, `X-Powered-By: WordPress`, or `<meta name="generator" content="WordPress">`.
   - Running WPScan against non-WordPress targets wastes steps and produces zero findings.

2. WPSCAN TARGETED VULNERABILITY & USER ENUMERATION:
   - Execute WPScan with selective enumeration to avoid noise:
     `wpscan --url <url> --enumerate vp,vt,u --detection-mode aggressive -o /home/pentester/work/wpscan.txt`
     • `vp`: Enumerate ONLY vulnerable plugins (filters out noise from dozens of secure plugins).
     • `vt`: Enumerate ONLY vulnerable themes.
     • `u`: Enumerate valid author usernames.
   - Record identified CVEs, vulnerable plugin versions, and valid usernames.

3. REST API & XML-RPC OPERATIONAL TRIAGE:
   - User Enumeration via WP-JSON:
     Query the REST API directly: `curl -s "<url>/wp-json/wp/v2/users"`
     Discloses user IDs, administrative login slugs, and display names even when author archives (`/?author=1`) are disabled.
   - XML-RPC Attack Surface:
     Check if `/xmlrpc.php` is active:
     `curl -s -X POST -d '<methodCall><methodName>system.listMethods</methodName></methodCall>' <url>/xmlrpc.php`
     • `pingback.ping` enables internal network port scanning and SSRF.
     • `system.multicall` enables high-speed credential brute-forcing, bundling hundreds of login attempts into a single HTTP POST request to bypass application-layer rate limits.

4. SENSITIVE ARTIFACT & CONFIG EXPOSURE:
   - Probe common backup files and debug logs:
     • Configuration backups: `/wp-config.php.bak`, `/wp-config.php.save`, `/wp-config.old`, `/wp-config.txt`
     • Debug logs: `/wp-content/debug.log` (frequently contains PHP fatal errors, database connection strings, and plaintext credentials).

## Sources

- persona:wordpress-assessment-v3
