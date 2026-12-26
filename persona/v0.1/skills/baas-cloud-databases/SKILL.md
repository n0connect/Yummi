---
name: baas-cloud-databases
description: Backend-as-a-Service (BaaS) and embedded cloud datastore security assessment covering PocketBase, Appwrite, Parse Server, and Directus. Focuses on collection-level API rule bypasses, unauthenticated schema enumeration, admin token leaks, and client-side database boundary testing.
metadata:
    origin: builtin
    source: persona/v0.1/skills/baas-cloud-databases/SKILL.md
    tools: curl, python3
    triggers: baas, pocketbase, appwrite, parse server, directus, serverless database, client database
    version: 3.1.0
---
Backend-as-a-Service (BaaS) architectures (PocketBase, Appwrite, Parse Server, Directus) expose
database tables and file storage directly to client-side applications through auto-generated REST APIs.
Vulnerabilities arise when collection API rules, schema definitions, or admin interfaces are left default.

1. POCKETBASE API & COLLECTION RULE TESTING:
   PocketBase exposes SQLite collections at `/api/collections/<name>/records`:
   - Schema & Health Discovery:
     curl -s "https://target/api/health"
     curl -s "https://target/api/collections?page=1&perPage=50"
   - Unauthenticated Collection Access:
     Test common collection names without authorization headers:
     `curl -s "https://target/api/collections/users/records"`
     `curl -s "https://target/api/collections/settings/records"`
     If rows return, the collection List/View rule is set to `@request.auth.id != ""` (or left empty for public access).
   - Admin UI Exposure:
     Check `/api/admins` and `/_/` (default admin panel path).

2. APPWRITE PROJECT & DATABASE SECURITY:
   Appwrite endpoints operate under `/v1/database/collections`:
   - Client Header Configuration:
     Appwrite requires `X-Appwrite-Project: <PROJECT_ID>`. Extract project ID from client JavaScript.
   - Document Read Permissions:
     `curl -s -H "X-Appwrite-Project: PROJECT_ID" "https://target/v1/databases/<databaseId>/collections/<collectionId>/documents"`
     Check if Document Security is disabled, allowing any user with the project ID to query all documents.
   - Storage Bucket File Permissions:
     `curl -s -H "X-Appwrite-Project: PROJECT_ID" "https://target/v1/storage/buckets/<bucketId>/files"`

3. PARSE SERVER OBJECT & ROLE AUDITING:
   Parse Server endpoints operate under `/parse/classes/<ClassName>`:
   - Client Key & App ID extraction:
     Inspect client headers: `X-Parse-Application-Id`, `X-Parse-REST-API-Key`, `X-Parse-Master-Key`.
   - Master Key Leakage:
     If `X-Parse-Master-Key` is exposed in client bundles, all ACLs and Class-Level Permissions (CLPs) are bypassed!
   - Class-Level Permissions (CLP) Probe:
     `curl -s -H "X-Parse-Application-Id: APP_ID" "https://target/parse/classes/_User"`
     If user profiles and password hashes/tokens return, the CLP public read rule is enabled.

4. DIRECTUS DATA ENGINE AUDIT:
   Directus REST endpoints: `/items/<collection_name>`
   - Public Role Permissions:
     `curl -s "https://target/items/users"`
     `curl -s "https://target/items/system_settings"`
   - Server Information Leakage:
     `curl -s "https://target/server/info"`
     (Discloses Directus version, underlying database type, and active storage adapters).

5. VERIFICATION & REMEDIATION DISCIPLINE:
   - Document exact collection names, exposed document attributes, and missing access rules.
   - Never modify, delete, or create rogue records in production collections during testing.

## Working method

- Query database roots and collection endpoints with shallow/limit parameters to evaluate access cleanly.
- Audit Supabase PostgREST schemas for tables lacking Row Level Security policies (`ENABLE ROW LEVEL SECURITY`).
- Inspect client JavaScript bundles for leaked administrative service role keys vs anon public keys.
- Test cloud storage buckets for unauthenticated public read/write permissions safely.
- Exercise strict non-destructive restraint: never write or modify records on production customer collections.
- For Firebase, Firestore and Supabase RLS see firebase-security and supabase-security; take project URLs and anon keys from client bundles, then probe each collection with anon and authenticated tokens.

## Sources

- https://pocketbase.io/docs/
- https://appwrite.io/docs/
- https://parseplatform.org/
