---
name: snmp-enum
description: Senior SNMP community string discovery, SNMPv3 user enumeration, and targeted MIB hierarchy analysis (processes, software, network topology).
metadata:
    origin: builtin
    source: persona/v0.1/skills/snmp-enum/SKILL.md
    tools: onesixtyone, snmpwalk, snmp-check
    triggers: snmp, onesixtyone, snmpwalk, snmp-check, community string, mib, snmpv3, hrswrun
    version: 3.0.0
---
Perform targeted SNMP reconnaissance and MIB enumeration with senior systems engineering rigor and zero wasted execution cycles.

1. TWO-STEP RECONNAISSANCE GATING:
   SNMP runs over UDP port 161. Never run generic tree-walking without a confirmed community string:
   - Step 1 (Community String Discovery):
     Probe default and common strings using `onesixtyone`:
     `onesixtyone -c /usr/share/seclists/Discovery/SNMP/snmp.txt <target_ip>`
     Default candidates: `public`, `private`, `manager`, `internal`, `community`.
     If `onesixtyone` receives no response, stop immediately — do not guess blind walks.
   - Step 2 (MIB Hierarchy Targeted Walk):
     Once a valid community string is confirmed, proceed directly to targeted OID queries.
     A device responding to the default string "public" is itself a finding (RFC 1157 default credential).

2. TARGETED HIGH-SIGNAL MIB OBJECT IDENTIFIERS (OIDs):
   Avoid walking the entire enterprise MIB space blindly (which can dump megabytes of redundant data). Query specific high-signal OID trees directly:
   - System Description & Host Identity:
     `snmpwalk -v2c -c <community> <target_ip> 1.3.6.1.2.1.1`
     Discloses exact OS kernel version, device hardware model, sysContact, and uptime.
   - Running Processes & Command-Line Arguments:
     `snmpwalk -v2c -c <community> <target_ip> 1.3.6.1.2.1.25.4.2.1.2` (hrSWRunName)
     `snmpwalk -v2c -c <community> <target_ip> 1.3.6.1.2.1.25.4.2.1.4` (hrSWRunParameters - reveals plaintext credentials in process arguments)
   - Installed Software Inventory:
     `snmpwalk -v2c -c <community> <target_ip> 1.3.6.1.2.1.25.6.3.1.2` (hrSWInstalledName - enumerates unpatched local software packages)
   - Network Interfaces & Internal IP Topology:
     `snmpwalk -v2c -c <community> <target_ip> 1.3.6.1.2.1.4.20.1.1` (ipAdEntAddr - discovers secondary internal network subnets)
   - Storage Units & Mounted Filesystems:
     `snmpwalk -v2c -c <community> <target_ip> 1.3.6.1.2.1.25.2.3.1.3` (hrStorageDescr)

3. SNMPV3 SECURITY EVALUATION:
   When SNMPv1/v2c are disabled, audit SNMPv3 security levels:
   - Security Levels:
     • `noAuthNoPriv`: No authentication or encryption.
     • `authNoPriv`: Authentication via MD5/SHA, communication in plaintext.
     • `authPriv`: Authentication via MD5/SHA, encryption via DES/AES.
   - Username Enumeration:
     Probe candidate usernames with `snmpwalk -v3 -u <user> -l noAuthNoPriv <target_ip>`.
     An error response containing `Unknown user name` confirms valid user enumeration.

4. STRUCTURED EVIDENCE COLLECTION:
   - Record identified community string, SNMP version, host operating system, and internal IP subnets.
   - Document plaintext credentials discovered within process command-line arguments.

## Sources

- persona:snmp-enum-v3
