# Changelog

> Historical release/commit history. For current behavior and commands, use the [documentation index](docs/README.md).

## [2.0.0](https://github.com/n0connect/Yummi/compare/v1.1.1...v2.0.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* /ws/terminal and GET /api/v1/operator/briefing are gone.
* **agent:** YUMMI_AGENT_BACKEND has no effect any more and can be removed from .yummi.conf. Stored tasks still load.

### Features

* **agent:** add outcome-aware loop guard, read_output, evidence verdicts, attack graph, and scoped specialists ([94fc096](https://github.com/n0connect/Yummi/commit/94fc0961da462a72cff9c615add6629ddf824263))
* **agent:** an approval can be answered after a restart ([7840fa9](https://github.com/n0connect/Yummi/commit/7840fa942250d4629a6f7870b354737a8c271726))
* **agent:** summarize a long task before its context window is full ([946cd02](https://github.com/n0connect/Yummi/commit/946cd0240625f6e520ea95068149422a82483df8))
* **api:** add unified Decision service, routes, and decision.changed events ([156e5ac](https://github.com/n0connect/Yummi/commit/156e5ac2d24b4c40b181a055cdfb96d860cba954))
* **api:** generate OpenAPI 3.1 contract with huma and UI types with openapi-typescript ([af17ab5](https://github.com/n0connect/Yummi/commit/af17ab51ae1c7a9df85e5f341cd0a6f3cce750f2))
* **api:** preserve SGR styling in agent terminal display while stripping hostile escapes ([854f8ee](https://github.com/n0connect/Yummi/commit/854f8eeb6208fb241386d42629405a5ca2eb1d75))
* **chat:** single eino-ext OpenAI client and native conductor tool calling ([5d6c5a2](https://github.com/n0connect/Yummi/commit/5d6c5a27dab06c302c5ae5d66b44cd434989eb36))
* **conductor:** forward operator decision rejections to model history and audit log ([c461dbc](https://github.com/n0connect/Yummi/commit/c461dbc520fd3d6ca1fc51aaf1449db9500540c2))
* **decisions:** surface all matched threat rule names on output_release cards ([fff1554](https://github.com/n0connect/Yummi/commit/fff1554ebec966320c83a98a3e13b1cea54ccd2f))
* **handoff:** give a specialist a brief with goal, known and expected ([0a5e517](https://github.com/n0connect/Yummi/commit/0a5e517c354358737ada4254df17346cd90b12d4))
* **handoff:** report every outcome in one result format ([c6584db](https://github.com/n0connect/Yummi/commit/c6584db350341d76510f5f2fa99fd901728d50aa))
* **memory:** show the age and writer of recalled notes and findings ([2412740](https://github.com/n0connect/Yummi/commit/2412740130efa3a1a9681ae7627392f731878548))
* **persona:** teach the model to use REA and Burp reliably ([bef9bae](https://github.com/n0connect/Yummi/commit/bef9bae2442427b7d11ad4e87bc8885bec40fb11))
* **sandbox:** bridge REA and Burp Suite MCP servers into the sandbox ([dc1ee67](https://github.com/n0connect/Yummi/commit/dc1ee67fe628cc8a67f37d557d7a203c39c49410))
* **sandbox:** supervisord desktop, html-to-markdown, AXTree, ReverseProxy, structured term_list, hardened images ([1965129](https://github.com/n0connect/Yummi/commit/1965129944ea7388a853724b2318271ddc280001))
* **skillcurator:** draft from the patterns a task proved ([6ec181b](https://github.com/n0connect/Yummi/commit/6ec181ba9723f275ceb4b77ea04288a1e1c2c5e7))
* **skillcurator:** write approved drafts as SKILL.md ([4e97185](https://github.com/n0connect/Yummi/commit/4e971854ae6514ad83531c76b129df19cf08656e))
* **skill:** load skills in the Agent Skills SKILL.md format ([7fcd667](https://github.com/n0connect/Yummi/commit/7fcd667d9ed0766e67af82b81d33f2ae4105a8fb))
* **skills:** move the working method of the specialist roles into their skills ([aa32aff](https://github.com/n0connect/Yummi/commit/aa32aff7274d2a9f7bb2d7aef2563bbbfa010a71))
* **subagents:** show a routing text of at most 80 characters per role ([4ca70ed](https://github.com/n0connect/Yummi/commit/4ca70edde0c29af2b4df86b448908313d3ef30f0))
* **ui:** add prev/next navigation and accurate position counter to DecisionCard ([05e5e4c](https://github.com/n0connect/Yummi/commit/05e5e4cbde45cf1e82588e4504a29b5191418fa8))
* **ui:** group the pages under Agent, Terminal, Trace and System ([aac0a11](https://github.com/n0connect/Yummi/commit/aac0a113af17feb6d681617e698512a254a93418))
* **ui:** one input, one look on every page ([6b281d7](https://github.com/n0connect/Yummi/commit/6b281d7f3a0a040a92b446cc7e6adfdb8e00610e))
* **ui:** put the chat controls on one line below the input, with one running indicator ([0b0e716](https://github.com/n0connect/Yummi/commit/0b0e7160614bb0daccfbb12a86773a61342097ab))
* **ui:** render assistant markdown via react-markdown and remark-gfm ([c3f496f](https://github.com/n0connect/Yummi/commit/c3f496f488caefba87dc8f3115f97a88385c1f35))
* **ui:** render read-only agent terminals via xterm ([009378a](https://github.com/n0connect/Yummi/commit/009378ac1d43666a22943caac8074bf4efd65654))
* **ui:** replace the trust strip with one status dot that opens on a problem ([83b17d8](https://github.com/n0connect/Yummi/commit/83b17d8c395785906fbb26bb9162e81f1b63cfbc))
* **ui:** show passing notes as a toast instead of chat messages ([380771a](https://github.com/n0connect/Yummi/commit/380771a47565e8779cf2966a86fbc6f05f6681e0))
* **ui:** show the model's token count and what auto mode still asks ([6cc0860](https://github.com/n0connect/Yummi/commit/6cc08606e2295793f0dbf09851901cd1f8230f4b))


### Bug Fixes

* **agent,ui:** deduplicate ASM assets, brake zero-progress loops, and show candidate verdict badges ([3d9bc44](https://github.com/n0connect/Yummi/commit/3d9bc44ec36350ad3e3b5a8ebcc689991a0b6f52))
* **agent:** cancel an execution that nobody waits for any more ([702cbd4](https://github.com/n0connect/Yummi/commit/702cbd4daf67c08b40ebd4266df29c426d319f1d))
* **agent:** close returning specialists and scope paused chat answers to top-level tasks ([5c532fe](https://github.com/n0connect/Yummi/commit/5c532fe53dd0d6ff0547a8667130b6e905ad783d))
* **agent:** decide a model retry by the HTTP status, not by the error text ([c8b131c](https://github.com/n0connect/Yummi/commit/c8b131c82cc27a99b95dad759581c55e0a0b494a))
* **agent:** end every approval wait with a verdict, a stop or a timeout ([5407664](https://github.com/n0connect/Yummi/commit/5407664680976239e9dfd8fcc7dffc099f10b8ef))
* **agent:** give every limit one home and honour a raised command timeout ([0bdb33d](https://github.com/n0connect/Yummi/commit/0bdb33d52a71130e95aeddc5451f623721bc3756))
* **agent:** identify step-budget pauses by PauseKind instead of question prefix ([b0e8783](https://github.com/n0connect/Yummi/commit/b0e87839978a7560829de7dbda9b510ecbbb7728))
* **agent:** infer PauseStepBudget for legacy paused tasks on DB load only ([607edb5](https://github.com/n0connect/Yummi/commit/607edb535f9543ecafe4b0f9a05b13c27d92a6c9))
* **agent:** let a parent resume the specialist it delegated ([897a12c](https://github.com/n0connect/Yummi/commit/897a12c072b3660cf81fe8d63d493b0d3eda15cc))
* **agent:** only the operator's own words become standing guidance ([29759f5](https://github.com/n0connect/Yummi/commit/29759f56b9cd5774ba477a74b0ff63b43b13a4ab))
* **agent:** persist step_budget updates, cap proactive compaction, filter sandbox graph noise, and normalize wordlist paths ([b66fbb1](https://github.com/n0connect/Yummi/commit/b66fbb17518cbb7380780de18e8eae32056653c5))
* **agent:** preserve specialist evidence and work summary on budget exhaustion or timeout ([d9a4f46](https://github.com/n0connect/Yummi/commit/d9a4f46ad9c70899db7192535c56cb700b4baa31))
* **agent:** stop on budget pause only when entire answer is stop words ([bcb921e](https://github.com/n0connect/Yummi/commit/bcb921e507c6821cebf923fb92c2b1ddab115a53))
* **agent:** the operator's guidance outlives the conversation it was said in ([5caa3b9](https://github.com/n0connect/Yummi/commit/5caa3b9a3e89c14ebbba9f6c914298d7d0d6427b))
* **agent:** the operator's limits hold for later runs and for specialists ([7beb142](https://github.com/n0connect/Yummi/commit/7beb142382b554b13195106ea36c69d386177d6d))
* **api/terminals:** stop filtering the operator's view for sentinels ([943a42f](https://github.com/n0connect/Yummi/commit/943a42f1f2abec048b66576975da132e146a142c))
* **approval:** enforce auto-mode proposal gating on server ([0414364](https://github.com/n0connect/Yummi/commit/041436446c1526449b551a6ab183c4d16634a9a2))
* **build:** never take the sandbox tool set from a public registry ([0ef9460](https://github.com/n0connect/Yummi/commit/0ef94607608426ba38c7adb2161f51cae630d8c6))
* **ci:** pass Dockerfiles individually to Hadolint and fix sandbox heredoc syntax ([1f6f334](https://github.com/n0connect/Yummi/commit/1f6f33408faa980e1b5032a88b7077ac0a6535f9))
* **ci:** pin hadolint/hadolint:v2.19.0 for heredoc-safe Dockerfile linting ([b6d2a5f](https://github.com/n0connect/Yummi/commit/b6d2a5fdcf15780680079afd676f7fb36505a0f0))
* **ci:** repair Linux test build, ShellCheck, weekly eval, and Docker build caching ([05e304d](https://github.com/n0connect/Yummi/commit/05e304d2dbac623f5c7938aa280b5ed1591cdaf2))
* **conductor:** do not let the model invent command results in a chat ([74e222b](https://github.com/n0connect/Yummi/commit/74e222b8f2a8c6caa08f9aae734b99db55a0e13a))
* **conductor:** refuse pipelines the safe-pipeline check cannot read ([3f47207](https://github.com/n0connect/Yummi/commit/3f472070617238bdceac090b839f92784ba66edb))
* **decisions:** assign unique PauseID per pause and reject stale answers with OR-DEC-003 ([210ae0b](https://github.com/n0connect/Yummi/commit/210ae0bbf59471d89dc3e446670c172e43c5c0c2))
* **decisions:** require session_id on POST /api/v1/decisions/{id} ([4915bc6](https://github.com/n0connect/Yummi/commit/4915bc699077e5a6f4b665912f507360b91446c4))
* **deps:** drop the vulnerable orjson from the brain ([200dc8b](https://github.com/n0connect/Yummi/commit/200dc8b2c2d3ba7a890bb31cb4e68be2cd1f1f9c))
* **deps:** raise certifi and PyJWT past their critical advisories ([870e15a](https://github.com/n0connect/Yummi/commit/870e15aefa63cc9160cba3f6c3f8d9212268e5b6))
* **docker-proxy:** copy internal/modeltext into image build context ([50b179b](https://github.com/n0connect/Yummi/commit/50b179b14f4c9e97b1fe85551302680d1aae7d51))
* **docker:** copy internal/security/threatscan in Dockerfile.docker-proxy ([8a67fb1](https://github.com/n0connect/Yummi/commit/8a67fb14e57ad745736d0bb4af33fde4615c8822))
* **doctor:** never open all egress for the canary, always restore the mode ([80b166a](https://github.com/n0connect/Yummi/commit/80b166a8ff48266604d925dc29956db5bc88f13d))
* **eino:** count the step budget over the whole task ([e12ea24](https://github.com/n0connect/Yummi/commit/e12ea24710f53eb66ce8f1b1820430009ad6e89f))
* **eino:** read the approval mode under its lock ([d77b0b9](https://github.com/n0connect/Yummi/commit/d77b0b9894d3bc742f0d92563561f7b320de66da))
* **eino:** send the OpenRouter attribution as request headers ([920a004](https://github.com/n0connect/Yummi/commit/920a0046ab8768dc65686800eacbe78476d07bce))
* **gateway:** derive kernel rules from policy and add error and log modules ([9b4d68b](https://github.com/n0connect/Yummi/commit/9b4d68b54b7b18300ed485c44bea02203d097c60))
* **gateway:** filter the sandbox even when its interface is renamed ([8ae4380](https://github.com/n0connect/Yummi/commit/8ae4380e71bfdb2d55c2cf0170e2eca42ecd5313))
* **gateway:** raise the crates with open security advisories ([6669a82](https://github.com/n0connect/Yummi/commit/6669a8209be1295eeddf95f4831e75f1f201ec86))
* **handoff:** keep a specialist's text from forging result fields ([2bfb389](https://github.com/n0connect/Yummi/commit/2bfb3892238d026c7d741e4526576e9c0d6e572b))
* **knowledge:** close the remaining gaps in credential scrubbing ([528920f](https://github.com/n0connect/Yummi/commit/528920feb2f7f8638d3a0c409236527e536439dd))
* **knowledge:** drop commands whose piped password cannot be followed ([13b656e](https://github.com/n0connect/Yummi/commit/13b656e81a9d04dc15001ddfab2e7a4083550498))
* **knowledge:** drop groups, substitutions and files that feed a password ([82c63fb](https://github.com/n0connect/Yummi/commit/82c63fb674dfe195cd426444f04eded8cdc831a7))
* **knowledge:** keep commands whose quotes are only data ([b19e6cc](https://github.com/n0connect/Yummi/commit/b19e6cce49b0fbd54bccee2e3911333c3d483669))
* **knowledge:** keep credentials out of procedural memory ([b7e6bf8](https://github.com/n0connect/Yummi/commit/b7e6bf8d50610f5ce58bd82cf5b03ea84342e52a))
* **knowledge:** keep findings of different hosts and of the operator apart ([b67e62e](https://github.com/n0connect/Yummi/commit/b67e62e98c0f0c2ded431668b2f8bd636bdebfbf))
* **knowledge:** read only real scanner output into the attack graph ([f572ffd](https://github.com/n0connect/Yummi/commit/f572ffdc7ac6856b743fe9b0591c1bb786872819))
* **knowledge:** read open quotes both ways before keeping a command ([3648420](https://github.com/n0connect/Yummi/commit/36484206fb39396a541ae91b7eb0ebb373bebdea))
* **knowledge:** recall findings of other sessions for one public host only ([451a276](https://github.com/n0connect/Yummi/commit/451a276ca80011033e2e887e0e95ccb8b093e4d8))
* **knowledge:** remove every target from remembered commands ([4bcb3da](https://github.com/n0connect/Yummi/commit/4bcb3da088c4c3c7aee3a7ebc84ac20fa04666f1))
* **memory:** tell retrieval which commands and tools the task already used ([bcf7d81](https://github.com/n0connect/Yummi/commit/bcf7d81fe1fc8e21501ff6adf6a924a1a0530fea))
* **models:** resolve provider context window and stop fabricating default in UI ([3bd227b](https://github.com/n0connect/Yummi/commit/3bd227b6382ca3a855c34d7eff41541c846a44cf))
* **orchestrator:** open egress only on approval, add error and log modules ([449d0a3](https://github.com/n0connect/Yummi/commit/449d0a3dfb2f699d11fe150072dbe1ffaf461263))
* **orchestrator:** raise go-sqlite3 to a fixed SQLite ([25a68fb](https://github.com/n0connect/Yummi/commit/25a68fbae848d1025de6d8e200a41a82f58d3ac5))
* **persona:** no role and playbook counts in the prompts ([a331a46](https://github.com/n0connect/Yummi/commit/a331a4601a5cc4b5e61063462446eb466339fa09))
* **qa:** recognize exact source citations with prose punctuation ([0806454](https://github.com/n0connect/Yummi/commit/08064540c5278f23fc149b6bd9a6cae613fa780a))
* **sandbox-mcp:** report failed browser actions, add error and log modules ([2ce3d86](https://github.com/n0connect/Yummi/commit/2ce3d862b803096c7edf1b2c147cf640c39cb32a))
* **sandbox/terminals:** learn a command's end from the shell, not markers ([a3aa5ab](https://github.com/n0connect/Yummi/commit/a3aa5abc5b14bdd77b08a6492051fd25ff5105b7))
* **sandbox:** remove unsupported Xtigervnc -fg flag and scope dbus with dbus-run-session ([dc52b97](https://github.com/n0connect/Yummi/commit/dc52b976a967743afd60a6d66781e4d31f6a966d))
* **scope:** find the target in every command handed to a shell ([497de30](https://github.com/n0connect/Yummi/commit/497de30e9f6ae42d4c33a08abb18ef072cfc1056))
* **scope:** give no host for a URL that clients read differently ([0ee9a54](https://github.com/n0connect/Yummi/commit/0ee9a548d4233f07d0f67f45be7644278898d179))
* **scope:** read the host of a URL in one place, by its authority ([61fcbe4](https://github.com/n0connect/Yummi/commit/61fcbe40592862d0b788fafe93c9e4be6de42f2e))
* **scope:** recognise a host in the spellings that clients accept ([843cf74](https://github.com/n0connect/Yummi/commit/843cf74e045b5d67b181e27c533aaba649c32858))
* **scope:** take the host of a /dev/tcp redirection for a target ([ae91682](https://github.com/n0connect/Yummi/commit/ae91682253b423f55b59f433983b131d7d87abc0))
* **security:** allow only known severities in a finding ([0603f7a](https://github.com/n0connect/Yummi/commit/0603f7a4edcbd3d3eeafdfde4cafeaf7312a25f2))
* **security:** bind MCP approvals and verify control boundaries ([05b8ab6](https://github.com/n0connect/Yummi/commit/05b8ab6ff62a77fc5c362e10004ceb7a869cdc9f))
* **security:** clear 5 Dependabot alerts in brain's Python lockfile ([98fb85c](https://github.com/n0connect/Yummi/commit/98fb85cb6fa84b99a78a06aef368b46fe2b15b35))
* **security:** enforce fail-closed boundaries, isolate docker proxy, and fix browser behaviors ([f725410](https://github.com/n0connect/Yummi/commit/f72541004ed9650ace83a13c04afa04fdbde2f9a))
* **security:** harden gateway nftables, sandbox secret isolation, validator, and brain guards ([7d38f87](https://github.com/n0connect/Yummi/commit/7d38f8795046db050e7309c192df1391cda6c630))
* **security:** never hide a command behind the terminal markers ([3dacb08](https://github.com/n0connect/Yummi/commit/3dacb089f1f1065f57bc1c7b7ed90ef92c894447))
* **security:** scope-check browser_tabs' new-tab navigation ([cec7b88](https://github.com/n0connect/Yummi/commit/cec7b88f92e03781342ec6afa415a8067745e397))
* **security:** show and judge a tool call by the arguments that run ([61e2f52](https://github.com/n0connect/Yummi/commit/61e2f528515eeb24630838ba83e398246cfd68cf))
* **security:** show every argument of a tool call before approval ([1c22641](https://github.com/n0connect/Yummi/commit/1c22641db0ce2058e020de66c387aa49d4e9a965))
* **security:** verify nodejs/REA fetches via apt signatures, not curl|bash ([20a6c64](https://github.com/n0connect/Yummi/commit/20a6c64c5ea19873d482e7ffc66494861250cf7d))
* **shellcmd:** close four gaps around nested shells and syntax errors ([9187f1a](https://github.com/n0connect/Yummi/commit/9187f1a3bec957d73d175a389e7ead3b672d3ab3))
* **shellcmd:** let one question decide what may reach a shell ([bf719b4](https://github.com/n0connect/Yummi/commit/bf719b4ba4b7437d039b433e7a2a653e4328ed5f))
* **shellcmd:** read text of other languages by what a name may contain ([ce9f734](https://github.com/n0connect/Yummi/commit/ce9f73474bef473a05209f86653cdeef9b5f67ab))
* **shellcmd:** search what any program writes for a shell ([3f71327](https://github.com/n0connect/Yummi/commit/3f713275ee67b5a0b29781998429b82e849780d8))
* **skill:** match triggers on whole-word boundaries instead of substrings ([c79472e](https://github.com/n0connect/Yummi/commit/c79472ed5226dc6ffcc496b877d5e8847ffdd3ef))
* **skills:** read a backslash in single quotes as a shell does ([ef70156](https://github.com/n0connect/Yummi/commit/ef701560f069072fff32e7fc5194622fd92f5410))
* **skills:** redact quoted secrets with escapes or an open quote ([2bc6269](https://github.com/n0connect/Yummi/commit/2bc626978d53e06e38bbab725d254791cd7c7e3f))
* **store:** a database backup is private and does not outlive its use ([aeb9801](https://github.com/n0connect/Yummi/commit/aeb98011b1351aa7acc8f9d2fefe9706cb3fe792))
* **subagents:** leave out only the faulty role instead of failing the load ([9619c28](https://github.com/n0connect/Yummi/commit/9619c286415c8f8e51616bc6340b25344353c859))
* **subagents:** refuse an unknown skill name and attach the unused skills ([f5b1183](https://github.com/n0connect/Yummi/commit/f5b1183f1abca40378b90244d20e281674d8a572))
* **tasks:** render threat output approvals with preview and distinct actions ([9779469](https://github.com/n0connect/Yummi/commit/9779469dc1fe915f361159768636e71be2817af4))
* **terminal:** capture tmux colors only for UI term_read and strip SGR 8 conceal ([eb94152](https://github.com/n0connect/Yummi/commit/eb941522c8ba9eb7e0b3897ff9cc689cb04d9725))
* **terminals:** make the watch-only view follow, pause and report honestly ([86f1810](https://github.com/n0connect/Yummi/commit/86f1810e72087c85b5829aaeb7beae8c5c00453c))
* the logs of the UI and the brain hide the same credentials as the others ([1a26f6f](https://github.com/n0connect/Yummi/commit/1a26f6fbe12e070d158244d97e4daeca9fe4364b))
* **threat:** center output preview on matched rule and show rule and truncation notice ([cf527ea](https://github.com/n0connect/Yummi/commit/cf527eac9b9acf3103030c4a298c103e41d2f233))
* **ui/terminals:** make the Terminals tab purely watch-only ([e728335](https://github.com/n0connect/Yummi/commit/e72833541d275385415d9aeb2f6fc6b4c3ab8bdd))
* **ui:** add the Turkish texts of two role error codes ([8acadf0](https://github.com/n0connect/Yummi/commit/8acadf05e3f31f383cf782249e64742d64758f93))
* **ui:** align session rail padding, right-align context meter, and theme desktop standby overlay ([cd06af6](https://github.com/n0connect/Yummi/commit/cd06af6ccfcb7f34543bed93fe70c16fe1f107df))
* **ui:** auto-title fresh sessions after reload and align TaskTracker card padding ([dbb777a](https://github.com/n0connect/Yummi/commit/dbb777ae6b42bbfebd1f8f37c3a1d1b4c1946d19))
* **ui:** dock the sandbox preview in the line below the input ([893e252](https://github.com/n0connect/Yummi/commit/893e252c10fb6c59b1862bf3dab1a014decbcebf))
* **ui:** guard replacement DecisionCard approval buttons against double-clicks ([f258d46](https://github.com/n0connect/Yummi/commit/f258d46f1726c9142892422b0c598934da21f2b4))
* **ui:** ignore mutable last prompt line when computing terminal top drop ([efe0d65](https://github.com/n0connect/Yummi/commit/efe0d65b2549f7e6aaacdcdeab8da49d456b7705))
* **ui:** isolate jsdom origin from live localhost:3000 in vitest ([2d27d1a](https://github.com/n0connect/Yummi/commit/2d27d1ad4353b8d968176638ddf22e0f1f05ac62))
* **ui:** keep local TanStack Query polling active when browser reports offline ([dcae442](https://github.com/n0connect/Yummi/commit/dcae442905f09072047db50426fb3d484f1b7998))
* **ui:** keep the agent thread at its end while commands run ([2b1a486](https://github.com/n0connect/Yummi/commit/2b1a486637e7ebd30f1fca9b67a935e538cdac42))
* **ui:** keep the line breaks of a reply ([3976da8](https://github.com/n0connect/Yummi/commit/3976da86f1829c20c5729c773916c28a302de63d))
* **ui:** one row for the menu, one place for a new chat ([4e94115](https://github.com/n0connect/Yummi/commit/4e9411590f030330921edbb6667deec801aa3bc7))
* **ui:** preserve agent terminal scroll position when follow is off ([2bab217](https://github.com/n0connect/Yummi/commit/2bab217fb2bd2a4a7253f714c47f6549f5f23bba))
* **ui:** remove noise and a wrong count from the chat screen ([1ed7f9f](https://github.com/n0connect/Yummi/commit/1ed7f9f7ef7e092acae6254ca74d973d197c69b5))
* **ui:** remove WebLinksAddon from agent terminals and share xterm theme ([b82191a](https://github.com/n0connect/Yummi/commit/b82191a722f88cbd87305b6adb49cc42599b55e3))
* **ui:** render streaming replies with the same Markdown renderer ([5ed2a54](https://github.com/n0connect/Yummi/commit/5ed2a5474d89b7dbfb15e93ec7837499218f2d0c))
* **ui:** soften starter prompt hover state and show active model in context bar ([13d5ad7](https://github.com/n0connect/Yummi/commit/13d5ad79cbd160e78faf622f8e71978f0a30cf9a))
* **ui:** the top bar as in the readme screenshot ([4f05558](https://github.com/n0connect/Yummi/commit/4f05558b0212c0263f34627e78ed5f9e59a945b6))


### Code Refactoring

* **agent:** remove the graph engine and keep Eino as the only one ([3db430c](https://github.com/n0connect/Yummi/commit/3db430cfba44ccf92d6ca75f8e80505e5cdc7ef9))
* remove the Bash tab and everything that served it ([8fdf4a1](https://github.com/n0connect/Yummi/commit/8fdf4a1f92f3ec57646821876aae35a407361311))

## [Unreleased]

### Breaking Changes

* **agent:** the graph engine is gone and Eino is the only agent engine. `YUMMI_AGENT_BACKEND` no longer has an effect and can be removed from `.yummi.conf`. Stored tasks still load.
* **ui,api:** the Bash tab is gone, together with `/ws/terminal` and `GET /api/v1/operator/briefing`. The Desktop tab has a terminal in the same sandbox.
* **ui/terminals:** the tab is watch only. The button that ended a session is gone; `DELETE /api/v1/agent-terminals/{id}` still does it.

### Bug Fixes

* **ui/terminals:** following pauses when the operator scrolls up, so new output no longer pulls the view down
* **sandbox/terminals:** `term_run` types only the command. Its end is reported by the shell instead of by marker lines, which programs that read the keyboard swallowed, REPLs answered with syntax errors and caught shells passed on to the target
* **sandbox/terminals:** `term_run` returns when a program wants input, instead of at the timeout
* **sandbox/terminals:** agent sessions start without the greeting banner, and their first command no longer shows twice
* **api/terminals:** a session that could not be closed is reported as an error instead of as closed

## [1.1.1b](https://github.com/n0connect/Yummi/compare/v1.1.0...v1.1.1b) (2026-10-14)

Beta release. See [release notes](docs/releases/v1.1.1b.md) for verification
scope, upgrade instructions and known model limitations.

### Features

* **agent:** enforce execution-history provenance boundary preventing model plan forgery and receipt overwrites (`Store.ReplaceModelPlan`)
* **browser,proxy:** implement in-sandbox HTTP/HTTPS and WebSocket connection proxy (`browser_proxy.go`) enforcing gateway hostname scope on Chromium traffic
* **browser:** add 9 production-grade browser automation tools (`browser_open`, `browser_snapshot`, `browser_interact`, `browser_eval`, `browser_screenshot`, `browser_storage`, `browser_tabs`, `browser_logs`, `browser_session`) with deep DOM snapshots and dialog handling
* **ui:** add operator-controlled web search toggle button (`btn-web-search`) with optimistic rollbacks and bilingual i18n
* **ui:** add cited research source cards (`ResearchSources.tsx`) with SHA-256 hashes, URLs, and retrieval timestamps
* **webresearch:** add controlled sandboxed web research tools (`web_search`, `web_fetch`) with HTML text conversion, script/style stripping, and `UNTRUSTED_WEB_CONTENT` tagging

### Bug Fixes

* **ui:** keep operator approvals, gateway decisions and additional-step controls above the composer; update conversations without page reload
* **ui:** balance Trace cards with keyboard-accessible inner scrolling and visible loading/error states
* **terminal:** detach only the disconnected operator tmux client, preserving the shared shell and other clients
* **ci:** run sandbox-MCP tests in isolated Kali Docker and include UI lint in the Docker quality target
* **browser:** resolve proxy body read panic on HTTP/S error responses and expand accessibility tree with semantic tags (`li`, `td`, `th`, `blockquote`, `code`)
* **sandbox-mcp:** keep persistent Docker transport alive across execution contexts to preserve browser pages and refs
* **qa:** add edge-case QC suite, browser research live validation, and UI verification scripts

## [1.1.0](https://github.com/n0connect/Yummi/compare/v1.0.1...v1.1.0) (2026-10-10)


### Features

* **agent,skills:** integrate 13 elite red-team skills and 5 specialist subagents ([8072768](https://github.com/n0connect/Yummi/commit/807276853846ff489fcf045abffb6b014018b487))
* **agent,skills:** integrate 13 elite red-team skills and 7 specialist subagents from third-party repos ([47a798d](https://github.com/n0connect/Yummi/commit/47a798d500bee1b918b9f7b3da37c00b0715c3c2))
* **agent:** add 12 elite red-team skills and 6 specialist subagents ([bc12050](https://github.com/n0connect/Yummi/commit/bc12050b13d0ddc31dd40d879d14222e202a8d3b))
* **agent:** add 5 red-team skills, 4 subagents, and upgrade legacy skills ([b384e06](https://github.com/n0connect/Yummi/commit/b384e069709b5e2efcdeb5c600dfb35a056a2de3))
* **agent:** add 7 advanced red-team skills and 4 specialist subagents ([555b005](https://github.com/n0connect/Yummi/commit/555b005b478401d1145aac9b0256e2207ba28f1b))
* **agent:** add 7 enterprise red-team skills and 4 specialist subagents ([d3fed98](https://github.com/n0connect/Yummi/commit/d3fed98775e27174cdeaad874004c70e1401bf5b))
* **agent:** add 9 elite red-team skills, 7 specialist subagents, and upgrade catalog to v3.0.0 ([63b49d5](https://github.com/n0connect/Yummi/commit/63b49d559143bb68133ea43b053c9cafdd9d43c1))
* **agent:** add advanced red-team skills and specialist subagents for xxe, nosql, pivoting, windows privesc, container breakout, and cors ([13b901c](https://github.com/n0connect/Yummi/commit/13b901ccd348d3feb15b0844fc91fb9005a711c3))
* **agent:** integrate battle-tested red-team skills and specialist subagents from industry research ([d6302ca](https://github.com/n0connect/Yummi/commit/d6302cabe0b723df0597fb5f95204cd1a4ceb381))
* **agent:** local-model full-capability parity for the graph backend ([fd4eae9](https://github.com/n0connect/Yummi/commit/fd4eae9b13db710a271bdb48671e410b9af8957d))
* **agent:** operator-approved step budget, report_progress tool, route-level loop guard ([f1aff7e](https://github.com/n0connect/Yummi/commit/f1aff7e5441e68bb0f3209de903d38961ae5ea0b))
* **agent:** task brief, playbook push, and overflow recovery ([88d9c6e](https://github.com/n0connect/Yummi/commit/88d9c6e0b2e597ef00a13a68ff387ae5531db37a))
* **api:** read-only watch endpoints for agent-owned sandbox terminals ([3f063db](https://github.com/n0connect/Yummi/commit/3f063db4a2db28576c5be42641b721aa509db0df))
* **api:** skill usage stats and operator close for agent terminals ([de4a969](https://github.com/n0connect/Yummi/commit/de4a9696feb716ac9c160739583d0d8f1d98e132))
* **brain:** grow the skill library from brain-driven tasks too ([ea21e22](https://github.com/n0connect/Yummi/commit/ea21e22cff4491b792c8affc54040736b92a5006))
* **conf:** collapse make conf to the fewest questions that need a human ([3565795](https://github.com/n0connect/Yummi/commit/3565795b124d7954005af091a5af3c6aed0a84e8))
* **desktop:** host-to-sandbox file sharing, drag-and-drop onto the Desktop ([2f2ce24](https://github.com/n0connect/Yummi/commit/2f2ce24af39458c69feaeea44a22d1c392d267ff))
* **gateway:** implement 4 egress modes (block all, block except active rules, allow all, ask) ([81e80f9](https://github.com/n0connect/Yummi/commit/81e80f9361a41c8b9b1322f02f914b841a00b2fb))
* **persona:** expose pwnbox workbench inventory and specialist swarm to connected models ([8911a3f](https://github.com/n0connect/Yummi/commit/8911a3f43bb97e01bbefefbe06ee851a49fc547f))
* **ui:** add archive access button to sidebar and unselect target launcher modes by default ([c9560b7](https://github.com/n0connect/Yummi/commit/c9560b7775410f9fed2625693fbbea33467bf307))
* **ui:** add dedicated persistent TaskSummaryMessage card and retain findings on reload ([98a1c0d](https://github.com/n0connect/Yummi/commit/98a1c0d0412826621a1cc80b1ed70504251faf21))
* **ui:** add pin, export, archive, and delete action buttons to session rail cards ([783f16c](https://github.com/n0connect/Yummi/commit/783f16c57e7b14cd6081bb994ba3a0a8e201257f))
* **ui:** agent terminal page, rail push layout, nav grouping, speaker dividers ([be4940f](https://github.com/n0connect/Yummi/commit/be4940f242738b59bead164166a7b57441df722a))
* **ui:** default desktop tab to locked standby with eye-off overlay and click-to-activate ([9b4bc44](https://github.com/n0connect/Yummi/commit/9b4bc440c75a2fd4210aae4fa8981f7040bf3120))
* **ui:** refine workspace aesthetics, add auto-growing textarea and drag-and-drop file upload ([b9d1a69](https://github.com/n0connect/Yummi/commit/b9d1a691ec3da8196a2828fea30bcfe1b931391a))
* **ui:** show skill suggestions, rejected memory, and terminal close ([c7484bd](https://github.com/n0connect/Yummi/commit/c7484bdaa64f2e5aa545aec33575bdf6e5962f53))


### Bug Fixes

* **agent:** carry forward evidence digest across an Eino resume pause ([e5ac57d](https://github.com/n0connect/Yummi/commit/e5ac57d4da8e3a3ce8841fe7cf83b6ede45151ef))
* **api:** route operator replies to a paused task as its answer ([410fa0f](https://github.com/n0connect/Yummi/commit/410fa0f2f6e36d051f66074aa5ab013e1ea4049c))
* **build:** build only lab-target in lab-target-up recipe ([03e294b](https://github.com/n0connect/Yummi/commit/03e294b0c193ddf0cf0384661bd11739ca166811))
* **build:** skip local Ollama daemon and model check when cloud model backend is configured ([930cf64](https://github.com/n0connect/Yummi/commit/930cf6438b62d33b9434c90df99811d5e5b58f61))
* **chat:** remove hardcoded 120-message truncation and expand session query limits ([cdd8977](https://github.com/n0connect/Yummi/commit/cdd8977f8300027e7b48402c73d1145a5f7aea7c))
* **ci:** bump Go toolchain to 1.27.2, fixing the govulncheck failure ([ea10fe8](https://github.com/n0connect/Yummi/commit/ea10fe8f36b1cb0a709baf88f5ed2e68638c9135))
* **conductor:** reduce false-positive critical risk badges on read-only info commands ([79cd88a](https://github.com/n0connect/Yummi/commit/79cd88aa17a060027a71eeb500616b2be22892a2))
* **eino:** cap max_tokens against metered cloud providers ([6a54655](https://github.com/n0connect/Yummi/commit/6a54655083d9d8f1e9284558ed35074b70544abb))
* **executor:** scope-check URL-shaped MCP targets by host ([837a05a](https://github.com/n0connect/Yummi/commit/837a05ab7462d2f97ed4ce8635e87091877b0f2e))
* **lab-target:** give a reverse shell a route home, teach the agent its own IP ([519f52d](https://github.com/n0connect/Yummi/commit/519f52d4b64ee4e07c82fe33a044529db236b7de))
* **makefile:** add container daemon auto-bootstrap and robust error handling ([9b5db6f](https://github.com/n0connect/Yummi/commit/9b5db6f2f4c9f9faa51449c4e47e619bf70544af))
* resolve clippy derivable_impls on EgressMode and update version badge in README ([e80d607](https://github.com/n0connect/Yummi/commit/e80d6076b2e2b0f3c081c9b59fe32c43f5e91f6f))
* **sandbox-mcp:** format terminal_test.go with gofmt ([0c8e60d](https://github.com/n0connect/Yummi/commit/0c8e60d3aec66682f94c511e3894eb0562b7e909))
* **sandbox,lab:** build-safe desktop launchers, certipy alias, tun guard, lab RCE chain ([e9513cf](https://github.com/n0connect/Yummi/commit/e9513cfbc6644131b64abd7bb8b4dd43c713a94d))
* **sandbox:** fix bash motd banner alignment and suppress kali login notice ([732402e](https://github.com/n0connect/Yummi/commit/732402ec2e187085fae8e9287fb315a7d1b16cc9))
* **security:** exclude metasploit from known_c2_framework pattern ([1d5b75c](https://github.com/n0connect/Yummi/commit/1d5b75cc5b9cd01a3caea8454dee45da54a016fd))
* **terminal:** preserve spaces and special characters in term_keys ([8b2009a](https://github.com/n0connect/Yummi/commit/8b2009a21f4ca15afa21b08a6b478e7e9721cb10))
* **terminal:** preserve wrapped lines with tmux -J and prevent key name hijacking in commands ([4cd5904](https://github.com/n0connect/Yummi/commit/4cd59040d3c3a56360beb49f492771c61fb5542e))
* **terminal:** warn instead of silently garbling on a missed Enter ([f494c01](https://github.com/n0connect/Yummi/commit/f494c0174c96002a6d669587ac49154c2873551e))
* **ui:** add @types/node for vite.config.ts's Node globals ([bb9e980](https://github.com/n0connect/Yummi/commit/bb9e98000f6ea80a1715137d34ce12f804e69fbd))
* **ui:** align session rail layout and restore chat header symmetry ([8a3381f](https://github.com/n0connect/Yummi/commit/8a3381f29168904094e51383aa4fa761d070c167))
* **ui:** expand desktop hidden card to fill viewport and remove activate button ([2a1207b](https://github.com/n0connect/Yummi/commit/2a1207bd598b0eba36722d6dbf54ffe09fdffa46))
* **ui:** expand session rail width and fix search input overflow and glow styling ([8906f51](https://github.com/n0connect/Yummi/commit/8906f517709e8e3cf4ed4aa297d72d029e074fb3))
* **ui:** export full session, not just chat messages; fix rail width and persistence ([b52026f](https://github.com/n0connect/Yummi/commit/b52026f6ae943216995d8525f9e2f20f42b2a6e1))
* **ui:** hydrate tasks as task cards instead of user messages ([824b17c](https://github.com/n0connect/Yummi/commit/824b17caeac85e61b8d4373618e9fb592e82dcda))
* **ui:** preserve execution bubbles across tab navigation and fix timestamp alignment ([0c5bccd](https://github.com/n0connect/Yummi/commit/0c5bccd338617da6e87923c5175eb2715a52c16f))
* **ui:** respect .yummi.conf build language and set en as fallback ([3122838](https://github.com/n0connect/Yummi/commit/312283886a6628968a40bda4590b52d3f29b32dd))
* **ui:** show task goals and summaries when the thread is loaded ([a1e9e52](https://github.com/n0connect/Yummi/commit/a1e9e529ce34ad24c3cebdb06e7178949801c7e9))


### Performance Improvements

* **build:** implement incremental native and container builds in Makefile ([95ec95e](https://github.com/n0connect/Yummi/commit/95ec95e6a55c06705eae1b00ad70dc730fa856bf))

## [v1.0.1b] (2026-10-05)

### Features

* **gateway/egress-modes:** expanded runtime egress policy to 4 discrete modes: `block_all` (fail-closed, drops all outbound traffic), `block_all_except_rules` (default-drop, permits traffic matching active rules or configured scope), `allow_all` (blanket external egress), and `ask_every_time` (interactive operator sign-off per destination IP/hostname), with fail-closed reset to `block_all` on restart
* **ui/task-summary:** persistent `TaskSummaryMessage` completion cards in the chat timeline rendering status pills (`✓ COMPLETED`, `✕ FAILED`, `◼ STOPPED`), steps budget metrics, executive summary prose, structured findings with automatic CTF/pentest flag detection (`FlagChip` with 1-click copy interaction), CVE tagging, and direct `Trace ›` navigation
* **ui/desktop:** on-demand click-to-activate placeholder with eye icon for the XFCE/noVNC graphical desktop (`/desktop`), reducing idle RAM/VRAM consumption and automatically resetting to dormant on tab switch
* **ui/terminals:** introduced dedicated 8th tab (`/agent-terminals`) providing a live watch-only monitor and session inspector for background tmux sessions driven by the agent
* **ui/workspace:** expanded operator workspace from 7 to 8 tabs (`[AGENT] [TERMINALS] [TRACE] | [BASH] [DESKTOP] [LOGS] [GATEWAY] [HEALTH]`) with statusbar grouping
* **ui/chat-input:** bounded auto-expanding multiline chat input with Shift+Enter multiline support, Enter to send, and clean drag-and-drop file attachment
* **agent/steering:** mid-task operator guidance allowing chat messages during active runs to queue directly onto `Task.PendingGuidance` and inject `[OPERATOR GUIDANCE]` into the subsequent turn
* **sandbox/pwnbox:** transformed the unified Kali execution sandbox into **Yummi Pwnbox** (`yummi-pwnbox` hostname, tactical prompt, custom MOTD banner, and branded desktop wallpaper)
* **arsenal/metasploit:** integrated full `metasploit-framework` (`msfconsole`, `msfvenom`, meterpreter stagers/handlers) with desktop GUI launcher and build-time verification
* **arsenal/windows:** integrated `nishang` PowerShell framework with home and Desktop shortcuts, plus `kerbrute` in recontools for rapid Kerberos user enum and spraying
* **vpn/lab:** integrated `openvpn` with auto-created `/dev/net/tun` for HackTheBox, TryHackMe, Proving Grounds, and client lab `.ovpn` files, routed via gateway nftables rules
* **payloads/revshell:** built-in `/usr/local/bin/revshell [PORT]` auto-detecting `tun0`/`eth0` and outputting copy-paste payloads for 8+ languages
* **wordlists/shortcuts:** exported `$ROCKYOU`, `$COMMON_TXT`, `$BIG_TXT`, `$MEDIUM_TXT`, `$USERNAMES`, `$PASSWORDS_TOP` in `.bashrc`
* **mcp/sandbox:** expanded sandbox-resident MCP tool suite to **54 registered tools** across 4 tiers:
  - 6 individually-typed tools (`nmap_scan`, `whatweb_scan`, `curl_probe`, `gobuster_dir`, `ffuf_fuzz`, `nikto_scan`)
  - 39 cataloged pentest tools including modern bug bounty & recon tools (`httpx_probe`, `dnsx_resolve`, `alterx_mutate`, `gau_fetch`, `katana_crawl`, `dalfox_scan`, `naabu_scan`, `tlsx_scan`, `arjun_scan`, `cloud_enum_scan`, `jwt_tool_inspect`, `subzy_scan`, `jsluice_scan`, `graphql_cop_scan`, `corsy_scan`, `screenshot_triage`, `feroxbuster_scan`, `commix_scan`, `whois_query`, etc.)
  - 2 pure-Go recon utilities (`consolidate_hosts`, `passive_recon_batch`) with zero external subprocess overhead
  - 7 persistent tmux terminal session verbs (`term_open`, `term_run`, `term_read`, `term_wait`, `term_keys`, `term_list`, `term_close`)
* **terminal/tmux:** agent-driven persistent tmux terminal sessions over MCP, enabling multi-terminal workflows, background listeners, interactive CLI prompts (`sqlmap`, `msfconsole`, `gdb`), and streaming commands inside the sandbox
* **scope/program:** program scope rules management (`program_scope_rules` table) supporting glob/wildcard patterns, in-scope/out-of-scope classification, and automated filtering of out-of-scope findings during pentest report generation
* **reporting:** multi-format security report export supporting HackerOne Markdown, Bugcrowd VRT, Executive Summary, and structured JSON
* **ui/trace:** comprehensive Trace tab expansion with Attack Surface Management (ASM) Asset Tree, Findings drawer, Program Scope rules editor, and Proxy Bridge panel
* **proxy:** proxy traffic ingestion bridge for Burp Suite, Caido, and Mitmproxy HTTP flows, populating the asset map directly from intercepted traffic
* **ui/theme:** light and dark mode theme engine with runtime toggle, persistent preferences, and CSS custom property tokens
* **ui/assistant:** live command execution rationale rendering in the Assistant panel and task execution history
* **sandbox/unification:** unified single hardened Kali sandbox container sharing the runtime between agent `docker exec`, operator Bash terminal (`tmux`), and desktop GUI (`noVNC`/XFCE), running unprivileged as UID 1000
* **eval/lab:** two-stage exploitation target lab (`lab-target/`, `198.51.100.10`) featuring Apache 2.4.49 path traversal RCE (CVE-2021-41773) chained with GTFOBins SUID privilege escalation (`make lab-target-up` / `make lab-target-down`)
* **agent/eino:** per-task auto-approval toggle (`AutoApproveNonCritical`), `UnknownToolsHandler` self-recovery for hallucinated tool names, non-fatal `TOOL_TIMEOUT` recovery, and real-time step activity instrumentation (`RecordActivity`)

### Bug Fixes & Hardening

* **ui/hydration:** fixed chat history hydration in `AssistantPanel.tsx` ensuring `task_summary` messages retain structured findings, step counts, and flags across page refreshes and session switching
* **ui/accordion:** implemented controlled React state on execution details accordion (`ExecutionMessage`) to prevent collapse flickers and blank states during running and finished transitions
* **sandbox/init:** enabled container `init: true` to eliminate zombie process accumulation from repeated `docker exec` sessions
* **terminal/race:** resolved sentinel write races in `term_run` via unified multiline writes (`sendLines`)
* **terminal/concurrency:** added per-session mutex locking (`sync.Map`) to serialize concurrent typing collisions on the same terminal
* **terminal/reconnect:** implemented single-flight reconnection logic in `sandboxmcp.Client` to prevent cascading connection drops and process leaks
* **terminal/idempotency:** ensured `term_open` is idempotent to handle transient network retries without failing existing sessions

## 1.0.0 (2026-08-16)


### Features

* add agent approval mode toggle, remove header pulse dot ([ba71af2](https://github.com/n0connect/Yummi/commit/ba71af2665daddef6b4cf643c1426f51eaf96af9))
* add semantic retrieval and safe auto-skill-creation ([673193a](https://github.com/n0connect/Yummi/commit/673193ad55ae421761c4abeddcc17d0d3528b952))
* **agent/eino:** 5 control tools reusing the graph engine's security primitives ([ea9bf1e](https://github.com/n0connect/Yummi/commit/ea9bf1ea59851a9dc4de9a3fc8cf6c8463b3b48e))
* **agent/eino:** add search_pentest_tools + run_pentest_tool generic dispatch ([6e0777f](https://github.com/n0connect/Yummi/commit/6e0777fb8c80f42c1bedffce5c9073f39447a9b3))
* **agent/eino:** EinoRunner satisfying agent.TaskRunner ([3af2829](https://github.com/n0connect/Yummi/commit/3af2829164a7b916385696316515e2925cea3ef6))
* **agent/eino:** generic pentestTool with nmap_scan wired ([691ed8b](https://github.com/n0connect/Yummi/commit/691ed8b53bd982006ec8fe7f974efbc99f9d616f))
* **agent/eino:** Ollama-backed ChatModel constructor ([c42ea2d](https://github.com/n0connect/Yummi/commit/c42ea2d37f31c517f62966c905213c58c3f8937e))
* **agent/eino:** wire all six pentest tools + instruction update ([14eb3e9](https://github.com/n0connect/Yummi/commit/14eb3e9191f5b66574cd681371ca1308fd4faf0b))
* **agent/eino:** wire search_pentest_tools/run_pentest_tool + 3-tier instruction ([bff8101](https://github.com/n0connect/Yummi/commit/bff81013358e8bf976216ac37dc80a54f38279dc))
* **agent:** activity event model + store persistence + pub/sub ([5130ef1](https://github.com/n0connect/Yummi/commit/5130ef1a505f6f358c89c3d6052498f9bfd82d14))
* **agent:** add MCPExecer interface + StoreMCPExecer ([49c7dbb](https://github.com/n0connect/Yummi/commit/49c7dbb3506b547a9ee774e714cf425b67e4fd2b))
* **agent:** emit legible activity events from the graph ([38829ac](https://github.com/n0connect/Yummi/commit/38829ac086feef5a86376253384ae5abe767a7de))
* **agent:** inject MEMORY block into step prompt via retrieval ([f1701cc](https://github.com/n0connect/Yummi/commit/f1701cc6a415444445b12ca29c17f3ca61d799d4))
* **agent:** nest sub-agent activity under parent task ([fc8ad3e](https://github.com/n0connect/Yummi/commit/fc8ad3e07cfe78db5d0cd4ce11980aa40a81d558))
* **agent:** parallel HANDOFF fan-out to multiple sub-agents ([0ac46ed](https://github.com/n0connect/Yummi/commit/0ac46ed96e288a7f93d7d0f153f6993e41adc772))
* **agent:** record structured findings to knowledge (graceful contract) ([e81cd31](https://github.com/n0connect/Yummi/commit/e81cd31b382a882748e92286afcabba77ceb2c83))
* **agent:** REMEMBER action persists code maps to knowledge context ([7b97b6f](https://github.com/n0connect/Yummi/commit/7b97b6f2c05c0551bebf6303f463dd3838e713b2))
* **agent:** skills injection + real sub-agent handoff (HANDOFF tag/node, depth-1) ([7d79a46](https://github.com/n0connect/Yummi/commit/7d79a46e137f73214d75e28fe5782d2831ff20e5))
* **agent:** tag gateway scope rejections as COMMAND_BLOCKED at execution time, not pre-execution ([b987e77](https://github.com/n0connect/Yummi/commit/b987e7794ca4cdcc897d7f406c702bfa0cfdae34))
* **api:** broadcast agent.activity over the events websocket ([82de782](https://github.com/n0connect/Yummi/commit/82de7822b6b2a807dc00f1cc4acbaa646e7a641e))
* **api:** read endpoints for activity, tactics, context, skills, roles ([a52f16a](https://github.com/n0connect/Yummi/commit/a52f16af51bca2ca0431697884da64c185fd4520))
* **ci:** sandbox-mcp coverage, cargo clippy, and vulnerability scanning ([8878139](https://github.com/n0connect/Yummi/commit/8878139f54cfce92e052efb571ef6567ee1ed349))
* **cli:** introduce Terminal UI and re-architect Makefile dependencies/logging ([e2f9960](https://github.com/n0connect/Yummi/commit/e2f9960b99ff06dba5b57686176a96c28608b5e1))
* **conductor:** remove scope-decision logic from Validator — gateway is now the sole authority ([77d0af5](https://github.com/n0connect/Yummi/commit/77d0af5fe9c0fb0a1cb7fef07c1df5aa60a6ef09))
* **conductor:** TierOverrides for custom Ollama models ([b0efd54](https://github.com/n0connect/Yummi/commit/b0efd543f5849feb295f33bad508bd0fa54ea160))
* **config,retention:** custom-model overrides + opt-in data retention ([f112a2a](https://github.com/n0connect/Yummi/commit/f112a2a9001590e7b25301895661abd063a350bb))
* **desktop:** add the Tauri desktop shell and make the UI environment-aware ([d1ce8cb](https://github.com/n0connect/Yummi/commit/d1ce8cbb0d06098eadcf6d4e6e143821ec2c6331))
* **doctor:** add trust-boundary canary check ([6f29dde](https://github.com/n0connect/Yummi/commit/6f29dde413ba5db08956c3eda0c6a20e7e67bfad))
* **eino:** full agent/memory/skill/sub-agent parity with graph backend ([563e5d4](https://github.com/n0connect/Yummi/commit/563e5d40b8155fcc4c918f076a229f23c7801437))
* **execution:** add MCPTool/MCPArgs to Record and Store.EnqueueMCP ([c40c58e](https://github.com/n0connect/Yummi/commit/c40c58e3aaf0f9536f9d7234b5fb3ce5b6ed873a))
* **execution:** hold threat-flagged assistant output for operator approval ([5f54aad](https://github.com/n0connect/Yummi/commit/5f54aad7b168dda6245a4476e825b840670ef8e8))
* **executor:** dispatch MCP-tagged execution records through sandboxmcp ([5d6d87e](https://github.com/n0connect/Yummi/commit/5d6d87e812e820c293725fdab08187c0f9d1ff12))
* **executor:** record target-scrubbed procedural tactics on execution ([05df233](https://github.com/n0connect/Yummi/commit/05df2332639c837240b28da1a5d2589384375b34))
* expose fingerprint-masking config read-only in the gateway management UI ([de5076f](https://github.com/n0connect/Yummi/commit/de5076f388b45dccd5f3ba23383dbfca5e57f66d))
* **gateway:** add ListRules/GetAuditLog/AddManualRule IPC protocol variants (stub dispatch) ([905fcc8](https://github.com/n0connect/Yummi/commit/905fcc81d5fe9db236ca989a876bc191984d0916))
* **gateway:** add operator-controlled egress mode (block/allow/ask) with check_egress verdict and nftables blanket-accept ([679ba26](https://github.com/n0connect/Yummi/commit/679ba26dcab3330681008bd02d966f5d75195a32))
* **gateway:** add ttl_normalize and mac_randomization to NetworkConfig ([8bdeded](https://github.com/n0connect/Yummi/commit/8bdededacd9b838b052ea8454a98445808d6307e))
* **gateway:** add unconditional safety floor blocking loopback/multicast/link-local/unspecified ([f16233e](https://github.com/n0connect/Yummi/commit/f16233e94b23f7f2fe98086b8790cd61279d4f6b))
* **gateway:** audit rule_added/rule_removed lifecycle events, add recent_rows tail read ([0910fe1](https://github.com/n0connect/Yummi/commit/0910fe128c943739246988262beead5a80931c65))
* **gateway:** deny-all default, Cloudflare hostname resolution, scope-check audit ([0055dcd](https://github.com/n0connect/Yummi/commit/0055dcd5033e268df2347d5aea261ddcb3b4b08d))
* **gateway:** deny-all default, Cloudflare hostname resolution, scope-check audit ([d3b4757](https://github.com/n0connect/Yummi/commit/d3b4757cba2b173dba588c00d0d6c56aef4a37e5))
* **gateway:** hostname allow/block scope policy with wildcards ([9da618e](https://github.com/n0connect/Yummi/commit/9da618e24935e71e831a5294d711d38f3ea61dfa))
* **gateway:** normalize sandbox-originated packet TTL when configured ([ac2f82f](https://github.com/n0connect/Yummi/commit/ac2f82f616bc7e1681227cbe55d6b3bfe8f821a6))
* **gateway:** randomize egress interface MAC at startup when configured (best-effort) ([fce8f86](https://github.com/n0connect/Yummi/commit/fce8f860beafaf7eb1d216b5b18ce67d1a76bf77))
* **gateway:** tag PolicyRule with source (config/agent/manual), add list_rules + add_manual_allow ([3e349f7](https://github.com/n0connect/Yummi/commit/3e349f7e71b372b034ebd37258a35c8e5403b004))
* **gateway:** wire ListRules/GetAuditLog/AddManualRule IPC handlers, audit all rule lifecycle events ([a097adb](https://github.com/n0connect/Yummi/commit/a097adbaf7c7c06b2b5f2a689a1e4d55a6d57962))
* implement docker socket hardening, ipv6 egress support, TOCTOU IP-pinning, and ThreatScan approvals ([c6f81de](https://github.com/n0connect/Yummi/commit/c6f81de46be8c7b72284107fc96982cc49bf317f))
* implement persistent memory, subagents, and remove UI mocks ([6684a6f](https://github.com/n0connect/Yummi/commit/6684a6f789a9d897c5733bb634b8087b58865991))
* **knowledge:** leaf store for targets + findings with provenance ([257e799](https://github.com/n0connect/Yummi/commit/257e79948829e55dd65032cdda70ce2f6425ab1f))
* **knowledge:** RetrievalStrategy interface + StructuredRetrieval ([73e7898](https://github.com/n0connect/Yummi/commit/73e7898195e5aea9a612fd5459b269e4b9f3ae22))
* **knowledge:** target-scrubbed procedural memory with dedup ([3ac970d](https://github.com/n0connect/Yummi/commit/3ac970dea2a6f873d75dd30f8cff2d7a353ca51d))
* mature agentic runtime capabilities ([9ac3aa6](https://github.com/n0connect/Yummi/commit/9ac3aa68e87bfc821c53d89fd6ba317139f56571))
* **ops:** container resource limits and config plumbing for custom models/retention ([a798348](https://github.com/n0connect/Yummi/commit/a7983485d0c10a8c7f66782f28b0c209b99b8883))
* **orchestrator:** add gateway.Client.ListRules/GetAuditLog/AddManualRule ([ca72bb0](https://github.com/n0connect/Yummi/commit/ca72bb055dc24395015df446f873b463d4ba8bb1))
* **orchestrator:** add REST handlers for gateway rule management and audit log ([d0b2c5b](https://github.com/n0connect/Yummi/commit/d0b2c5b1179a58a8c9e813b079745de434d68722))
* **orchestrator:** add sandboxmcp client + per-tool target/render catalog ([3e92ee3](https://github.com/n0connect/Yummi/commit/3e92ee3d306a6533db7c36a63064b2413b9b39e3))
* **orchestrator:** broadcast gateway.rules_changed on rule snapshot diff ([57d47be](https://github.com/n0connect/Yummi/commit/57d47bea54b2c4b38b4d8872cb9a497c05e900b2))
* **orchestrator:** egress-mode client/REST + RunScopedCommand verdict routing (allow/block/needs_approval) ([78c4d18](https://github.com/n0connect/Yummi/commit/78c4d1819910260a54e451e7cd410d4ed7e1a1b1))
* **orchestrator:** extract executor.RunScopedCommand as the single gateway-scope-checked exec path ([79837be](https://github.com/n0connect/Yummi/commit/79837be542550cab8c8718d7780ffbde4b09f44d))
* **orchestrator:** mirror gateway's new IPC wire types (RuleView, AuditRowView) ([c5abd37](https://github.com/n0connect/Yummi/commit/c5abd373f6be1a074c8542362ae950cddeb5dc02))
* **orchestrator:** register gateway REST routes, forward gateway.status over /ws/events ([548f27e](https://github.com/n0connect/Yummi/commit/548f27e445104bd2d9477abf7942003b2fbae92d))
* **orchestrator:** select agent backend via YUMMI_AGENT_BACKEND ([9585c6f](https://github.com/n0connect/Yummi/commit/9585c6f9f1fd952a473667950a8e89aa4adc5987))
* **orchestrator:** wire gateway client into health.Aggregator for rule-change broadcasting ([15af5f2](https://github.com/n0connect/Yummi/commit/15af5f22e73890bbe34f44813dea9eed67f9afe7))
* **orchestrator:** wire sandboxmcp client into executor and the Eino backend ([26e3505](https://github.com/n0connect/Yummi/commit/26e35056886e9ad4172b79e80436d47794afe860))
* persistent chat history, egress ask round-trip, sub-agent approval routing ([4d231be](https://github.com/n0connect/Yummi/commit/4d231becd96abb9a106eb63a7bd9d9c0c3b32eec))
* persistent chat history, egress ask round-trip, sub-agent approval routing ([ce16ea7](https://github.com/n0connect/Yummi/commit/ce16ea75dcc5975480729d46f8879fe0532a7d16))
* **persona:** expand sub-agent roster to 6 roles, add routing hints ([63fabb5](https://github.com/n0connect/Yummi/commit/63fabb595779dada4208ec4429fb971978f0061f))
* **release:** automated versioning via release-please + SECURITY.md ([5a87cef](https://github.com/n0connect/Yummi/commit/5a87cefb1bd538e59493dde5dec295e3c44dcc45))
* runtime hostname allow/block editing + gateway-tab UI panel ([1ecc470](https://github.com/n0connect/Yummi/commit/1ecc470a3612d8a05dcb499ebfd962246be89150))
* runtime hostname allow/block editing + gateway-tab UI panel ([da7e1b2](https://github.com/n0connect/Yummi/commit/da7e1b2c70d21094da2cd1c67ac3a1fba942c40f))
* **sandbox-mcp:** add amass, subfinder, theharvester, dnsenum, enum4linux, onesixtyone, wafw00f, wpscan, nuclei, sqlmap, hydra, medusa, dirb ([a548400](https://github.com/n0connect/Yummi/commit/a5484004cd4fa34469a0ee525739087873619b56))
* **sandbox-mcp:** add snmpwalk_enum to the pentest tool catalog ([ecd7f47](https://github.com/n0connect/Yummi/commit/ecd7f47c118d9c600b6c8917beeb5c54127c8d9a))
* **sandbox-mcp:** add whatweb, curl, gobuster, ffuf, nikto tools ([40598a5](https://github.com/n0connect/Yummi/commit/40598a5d2344acd5c22e180a5331c7b27413eeb8))
* **sandbox-mcp:** scaffold standalone MCP server module with nmap_scan ([5f58640](https://github.com/n0connect/Yummi/commit/5f58640960180a31f621e08bacfc9ac745671700))
* **sandboxmcp:** add Client.ListTools for the search-then-dispatch pattern ([9107e97](https://github.com/n0connect/Yummi/commit/9107e978a406ad7a13268c4114de436a7f057812))
* **sandboxmcp:** extend catalog with target/render for the 13 new tools ([50e8ae7](https://github.com/n0connect/Yummi/commit/50e8ae7ee68b8bc43f08db51ca0c8fcde29dfeea))
* **security:** add destructive-command risk floor, override auto mode ([927be6d](https://github.com/n0connect/Yummi/commit/927be6d91f8288d2508c12d363eb338387e4520e))
* **security:** architectural fitness tests, ANSI stripping, output cap, vuln scan ([5d1cde3](https://github.com/n0connect/Yummi/commit/5d1cde37d6fb49ce931a0c77c0141bd3d2d88306))
* **security:** content-layer threat scanning, LLM resilience, WS backoff ([da382d0](https://github.com/n0connect/Yummi/commit/da382d08a7160f8e1c44c621311fdd276ac559c4))
* semantic retrieval + safe auto-skill-creation ([e23757c](https://github.com/n0connect/Yummi/commit/e23757c16557ef80ec9469f1eaecdb011bed0013))
* **skillcurator:** dedup drafts against live registry and pending queue ([7ae8faf](https://github.com/n0connect/Yummi/commit/7ae8fafc66aa1052e8799de6569e4bcbae781d1f))
* **skill:** declarative capability modules (load/select/render), 3 skills ([a29628b](https://github.com/n0connect/Yummi/commit/a29628b7e934f8a87fb7e1350cf4ac9527992ad6))
* **tui:** complete the LLM↔Agent control surface + framed console ([bcfb496](https://github.com/n0connect/Yummi/commit/bcfb496ade10bd7a9af47ee6dd66d134c228f555))
* **tui:** interactive egress-approval holds, matching web's gateway Ask mode UI ([91a146c](https://github.com/n0connect/Yummi/commit/91a146cf8cbd28e71592acb41050c579c408e08d))
* **tui:** rewrite into a working operator console (correct API + live activity) ([1b53726](https://github.com/n0connect/Yummi/commit/1b5372672c156a5a35050c1b07e65bd3da0528db))
* **ui:** activity event types + websocket dispatch ([021b934](https://github.com/n0connect/Yummi/commit/021b9346a5198a31d78ad681cd5b55e21e315891))
* **ui:** add egress-mode selector (block/allow/ask) to the GATEWAY tab ([26394fa](https://github.com/n0connect/Yummi/commit/26394fadcaf180f6c524da151bd10e5cfdc79141))
* **ui:** add GATEWAY tab with rule management and audit log viewer ([093b078](https://github.com/n0connect/Yummi/commit/093b0781d79d90897e704be09d8f95008267d2a7))
* **ui:** build-time TR/EN internationalization ([e7b8c80](https://github.com/n0connect/Yummi/commit/e7b8c8024097f990ef3b02a11487fd23076f107b))
* **ui:** inline agent activity timeline (memory/skill/finding/handoff chips) ([7f30a05](https://github.com/n0connect/Yummi/commit/7f30a050b9c2adc31fa0bad7a6b74ff2e3313853))
* **ui:** TRACE tab — live activity trace + browsable world model ([2888667](https://github.com/n0connect/Yummi/commit/2888667b20f80d95c096590a5e96fa0f5364cf0c))
* wire knowledge store through orchestrator startup ([ef50ac3](https://github.com/n0connect/Yummi/commit/ef50ac36fc6ab4bd1e36d08dbe8116b8488ac830))
* wire skills + sub-agents (recon, web) through orchestrator startup ([c91e161](https://github.com/n0connect/Yummi/commit/c91e1611a2a9e9c44319515d25327628e3500228))


### Bug Fixes

* **agent/eino:** CreateAndPlan reaches Planned status, run_command surfaces its approval gate on the Task, docker-compose passes YUMMI_AGENT_BACKEND through ([93abe59](https://github.com/n0connect/Yummi/commit/93abe59d0a6137b8e25f06b93d0705932f049124))
* **agent/eino:** strip rationale/risk_level before the MCP call ([2ab5001](https://github.com/n0connect/Yummi/commit/2ab5001af2f1b90527b482577dee7fcc3f6a07e9))
* **agent:** aborted long-running commands also left their plan step frozen ([dc56e18](https://github.com/n0connect/Yummi/commit/dc56e189310ab1a8236a90bf72726b0b75fb697a))
* **agent:** ask_operator resume was a dead end — operator's answer never reached the model ([257c2e0](https://github.com/n0connect/Yummi/commit/257c2e0ba81faae572d6205b421c5f24ffed8728))
* **agent:** break the command-loop reinforcement in LLM↔agent comms ([ab645f2](https://github.com/n0connect/Yummi/commit/ab645f2c1f9d2002c15cb945264de389b0dd38df))
* **agent:** finished tasks could report findings from a tool that never completed ([ef8c77a](https://github.com/n0connect/Yummi/commit/ef8c77aabaa0d0857223370b18c6ee03cacc49d2))
* **agent:** plan-step tracking degrades gracefully, warn against unexecuted findings ([637af1e](https://github.com/n0connect/Yummi/commit/637af1ececf2d95908fb233f6038bb6f8344394c))
* **agent:** sanitize model-authored text before it reaches any client ([c10a527](https://github.com/n0connect/Yummi/commit/c10a527104cf5064db776643b15a7c266b342d23))
* **agent:** Store.Get aliased Task.Plan's backing array with in-place mutators ([bde8556](https://github.com/n0connect/Yummi/commit/bde855643043960766838dca9be13b8f9daf2537))
* **ci:** resolve golangci-lint v1/v2 config mismatch and 4 real ESLint errors ([9763672](https://github.com/n0connect/Yummi/commit/976367232c114d582ea13789a0f66c73a80c0b71))
* **conductor:** strip hidden reasoning and protocol tags from chat-visible text ([038af18](https://github.com/n0connect/Yummi/commit/038af18f2a3bc7f7883e13ef5ae9196d8e0fd085))
* **conductor:** wire up dropped persona character block, fix shell-word risk regex ([53a6cbc](https://github.com/n0connect/Yummi/commit/53a6cbcc0ce03a901a6621dd75f109561ff8c1ad))
* **conductor:** wire up dropped persona character block, fix shell-word risk regex ([98948c6](https://github.com/n0connect/Yummi/commit/98948c6e24ed483f5f8bc6949f51896314362185))
* correct three setup/behavior bugs found while writing docs/ ([6148cb4](https://github.com/n0connect/Yummi/commit/6148cb43bbf7d4925f355337f7b7b155d419017f))
* **deps:** resolve x/text, goldmark, and chi/v5 vulnerabilities ([8a717c4](https://github.com/n0connect/Yummi/commit/8a717c40dfec34169e0eec7b777adfbcb87923dd))
* **executor:** surface stderr on a failed MCP tool call ([7bb7652](https://github.com/n0connect/Yummi/commit/7bb765279ee91e94c3930122b82c316ef20a1d18))
* gateway Block-mode airtightness, risk-classification quoting, sub-agent mode propagation, content-layer scan gaps ([c9c6603](https://github.com/n0connect/Yummi/commit/c9c6603984580c9a9555aaf892d612a0829f5b8c))
* **gateway:** apply configured Unix socket permissions on the IPC listener ([1033007](https://github.com/n0connect/Yummi/commit/1033007fcf0040f22dc94ca410300e5c128d1090))
* **gateway:** bump anyhow to patch RUSTSEC-2026-0190 ([dde3836](https://github.com/n0connect/Yummi/commit/dde38366024cf9ac5551a44fed0d76264879b75b))
* **gateway:** check conn.Close error in test helper (pre-existing lint) ([b4ca8ee](https://github.com/n0connect/Yummi/commit/b4ca8ee96e7f3920b3742eb8dcf537042ad5d813))
* **gateway:** make Block egress mode airtight, remove dead observe_only config ([703731c](https://github.com/n0connect/Yummi/commit/703731c2cf967e46675c7178ed156e8917568d9a))
* **gateway:** manual allow rules were completely inert against a broader block ([9fca4f3](https://github.com/n0connect/Yummi/commit/9fca4f31919e37c7fdcb50b813825f00c7cfa1cb))
* **gateway:** non-IP targets (hostnames) get a mode-level egress verdict instead of an 'invalid IP' error ([8317c6d](https://github.com/n0connect/Yummi/commit/8317c6deeed0c3f0f26fcf159242f5bd3cce0d99))
* **knowledge:** semantic retrieval no longer pads results with irrelevant noise ([1d5f908](https://github.com/n0connect/Yummi/commit/1d5f908e94f4c42e2407747e77332f32ba6e84b6))
* **knowledge:** semantic retrieval now respects outcome, not just similarity ([f29a4cf](https://github.com/n0connect/Yummi/commit/f29a4cf8b10697eaf335caaaeefa3dd90c078c9f))
* makefile build issue ([29f094a](https://github.com/n0connect/Yummi/commit/29f094a100ad03c42f73ea606aada35f7fe8a4d7))
* **makefile:** unset VITE_YUMMI_LANG for _test-ui ([6e4cbc5](https://github.com/n0connect/Yummi/commit/6e4cbc52cef8f1314f778a63ca998245c93df978))
* nginx name conflicts ([b241926](https://github.com/n0connect/Yummi/commit/b241926f8ebf83ec85efb7630ae70e8db33f0a11))
* **orchestrator:** bump Docker builder to golang:1.25-bookworm ([477b52b](https://github.com/n0connect/Yummi/commit/477b52b7d1eac678980e01aa7edb82118b3b6b49))
* **orchestrator:** correct risk-classification quoting, propagate approval mode to sub-agents, scan tactics and handoff summaries, fix buildState race ([8274995](https://github.com/n0connect/Yummi/commit/8274995c6fa9e7a2b0e5b40781d5ae237deb712a))
* **orchestrator:** docker health check honors DOCKER_HOST after socket-proxy hardening ([3e51b1e](https://github.com/n0connect/Yummi/commit/3e51b1ec5755838f0a52178f9e3b5144fc9486ed))
* **orchestrator:** route direct-exec API through executor.RunScopedCommand, fixing missing nftables unlock ([ccaa032](https://github.com/n0connect/Yummi/commit/ccaa0324c45b505f87c57d9c1837231e6e1ae7ab))
* **persona:** egress is gateway-decided per operator mode — stop model over-refusing/misreporting as 'no permission' ([e87fae1](https://github.com/n0connect/Yummi/commit/e87fae1884ef4208b25e3772e49fc1ffcca4bb04))
* **release:** target main explicitly, not the repo's default branch ([5d962ee](https://github.com/n0connect/Yummi/commit/5d962ee06ba6361e38352a45dffe8667eea51814))
* relocate approval-mode UI, audit hardcoded config, rename stale n0/n1/p* refs ([4ab98ff](https://github.com/n0connect/Yummi/commit/4ab98fff80579a9e64ef3c3faf118ff281543819))
* **sandbox-mcp:** bump Go toolchain to 1.26.6, patches stdlib CVEs ([7a62e09](https://github.com/n0connect/Yummi/commit/7a62e0999d300d069287605f74dfa52666333997))
* **sandbox-mcp:** wpscan_scan was completely non-functional in production ([a97c5c2](https://github.com/n0connect/Yummi/commit/a97c5c293fc870ec77bd067dc8680c1baf35da43))
* scan skill Name for threat patterns, close skill-approval TOCTOU race ([7748924](https://github.com/n0connect/Yummi/commit/774892440e4626c432f7dc239ab32c7ec3120d91))
* scan skill Name for threat patterns, close skill-approval TOCTOU race ([fded616](https://github.com/n0connect/Yummi/commit/fded61681a4b64469055cea9f38e4eae83ed0400))
* **skill:** add json tags so /skills returns lowercase keys for the UI ([a2c254c](https://github.com/n0connect/Yummi/commit/a2c254c972b354552c233b7487f11e227f6bc4a7))
* tighten docker-proxy permissions and IPv6 default-block parity ([3262339](https://github.com/n0connect/Yummi/commit/3262339e83551df6d2540a7e12c30b753f76f1f6))
* **tui,web:** chat-history load bug, gateway/skills TUI parity, sub-agent step budget ([a51fa18](https://github.com/n0connect/Yummi/commit/a51fa188fe12df88fa54271f876d143151b5abbc))
* **tui:** close behavior gaps vs web UI and fix input/viewport bugs ([2f72a2b](https://github.com/n0connect/Yummi/commit/2f72a2b6d6c51dcc2cd58ca060d2fb1f2c0feef0))
* **tui:** close behavior gaps vs web UI and fix input/viewport bugs ([dba86d0](https://github.com/n0connect/Yummi/commit/dba86d033005a94a1432f2c7ac24e469752a523b))
* **tui:** stop terminal escape-sequence injection from tool output ([bd57391](https://github.com/n0connect/Yummi/commit/bd5739184cf002eff29e3ab6db92ed8700da721b))
* **ui:** make execution output a real expand/collapse and split the running cue ([67a931e](https://github.com/n0connect/Yummi/commit/67a931ea3a531d3296e1934d3fbbf6d6ff0e3f97))
* **ui:** stop cross-session data leaks and sanitize model text client-side ([92b8df6](https://github.com/n0connect/Yummi/commit/92b8df6cc53756146725a6ab23596a1ee3bf15b9))
* **web:** SessionRail dialog and toggle button no longer share an aria-label ([8b39bbe](https://github.com/n0connect/Yummi/commit/8b39bbecf52e811b2ab3ffb1abd4f6c7e354782e))
