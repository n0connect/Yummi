package apperr

import "net/http"

// The registry. Add a code where it belongs, never rename or reuse an ID.
var (
	// Unclassified marks an error that reached a boundary without a code. Seeing
	// it in the log is a bug in this program: give the failure path its own code.
	Unclassified = define("OR-GEN-001", http.StatusInternalServerError, Failed, "An unexpected error occurred. The log has the details.")
	EncodeFailed = define("OR-GEN-002", http.StatusInternalServerError, Failed, "Data could not be prepared for storage or sending.")

	// Requests.
	BodyInvalid         = define("OR-REQ-001", http.StatusBadRequest, Refused, "The request body is not valid.")
	SessionIDInvalid    = define("OR-REQ-002", http.StatusBadRequest, Refused, "The session id is not valid.")
	TaskIDInvalid       = define("OR-REQ-003", http.StatusBadRequest, Refused, "The task id is not valid.")
	ExecutionIDInvalid  = define("OR-REQ-004", http.StatusBadRequest, Refused, "The execution id is not valid.")
	ProposalIDInvalid   = define("OR-REQ-005", http.StatusBadRequest, Refused, "The proposal id is not valid.")
	TerminalIDInvalid   = define("OR-REQ-006", http.StatusBadRequest, Refused, "The terminal id is not valid.")
	DelegationIDInvalid = define("OR-REQ-007", http.StatusBadRequest, Refused, "The delegation id is not valid.")
	RuleIDInvalid       = define("OR-REQ-008", http.StatusBadRequest, Refused, "The rule id is not valid.")
	TurnIDInvalid       = define("OR-REQ-009", http.StatusBadRequest, Refused, "The turn id is not valid.")
	LimitInvalid        = define("OR-REQ-010", http.StatusBadRequest, Refused, "The requested number of entries is not valid.")
	FieldRequired       = define("OR-REQ-011", http.StatusBadRequest, Refused, "A required field is missing.")
	FieldTooLong        = define("OR-REQ-012", http.StatusBadRequest, Refused, "A field is too long.")
	FieldInvalid        = define("OR-REQ-013", http.StatusBadRequest, Refused, "A field has a value that is not allowed.")
	FileInvalid         = define("OR-REQ-014", http.StatusBadRequest, Refused, "The file or its name is not valid.")

	// Access.
	OperatorDenied = define("OR-ACC-001", http.StatusForbidden, Refused, "Only the local operator may use this API.")
	OriginDenied   = define("OR-ACC-002", http.StatusForbidden, Refused, "Requests from other websites are not accepted.")

	// Storage.
	StoreOpen   = define("OR-DB-001", http.StatusInternalServerError, Failed, "The database could not be opened.")
	StoreSchema = define("OR-DB-002", http.StatusInternalServerError, Failed, "The database could not be prepared.")
	StoreRead   = define("OR-DB-003", http.StatusInternalServerError, Failed, "Stored data could not be read.")
	StoreWrite  = define("OR-DB-004", http.StatusInternalServerError, Failed, "The change could not be saved.")
	StoreBackup = define("OR-DB-006", http.StatusInternalServerError, Failed, "The database could not be backed up before its update. Check the free disk space.")
	StoreTooNew = define("OR-DB-007", http.StatusInternalServerError, Failed, "The database was written by a newer release. Update Yummi to open it.")
	RowCorrupt  = define("OR-DB-005", http.StatusInternalServerError, Degraded, "A damaged database entry was skipped.")

	// Sessions.
	SessionNotFound = define("OR-SES-001", http.StatusNotFound, Refused, "This session does not exist.")
	AuditLost       = define("OR-SES-002", http.StatusInternalServerError, Degraded, "An event could not be written to the session's audit log.")

	// Executions.
	ExecutionUnavailable    = define("OR-EXE-001", http.StatusServiceUnavailable, Failed, "Commands cannot be run at the moment.")
	ExecutionNotFound       = define("OR-EXE-002", http.StatusNotFound, Refused, "This execution does not exist.")
	ExecutionFinished       = define("OR-EXE-003", http.StatusConflict, Refused, "This execution has already ended.")
	ExecutionNotAwaitEgress = define("OR-EXE-004", http.StatusConflict, Refused, "This execution is not waiting for a network approval.")
	ExecutionNotAwaitThreat = define("OR-EXE-005", http.StatusConflict, Refused, "This execution is not waiting for a content approval.")
	ExecutionWaitTimeout    = define("OR-EXE-006", http.StatusGatewayTimeout, Failed, "The command did not finish in time.")
	CommandMissing          = define("OR-EXE-007", http.StatusBadRequest, Refused, "There is no command to run.")
	CommandFailed           = define("OR-EXE-008", http.StatusBadGateway, Refused, "The command ended with an error.")
	CommandCanceled         = define("OR-EXE-009", http.StatusConflict, Refused, "The command was canceled.")
	ExecutionNotCanceled    = define("OR-EXE-010", http.StatusInternalServerError, Failed, "The execution could not be canceled.")
	EgressNotResolved       = define("OR-EXE-011", http.StatusInternalServerError, Failed, "The network approval could not be applied.")
	ThreatNotResolved       = define("OR-EXE-012", http.StatusInternalServerError, Failed, "The content approval could not be applied.")
	ToolArgsInvalid         = define("OR-EXE-013", http.StatusBadRequest, Refused, "The arguments of the tool are not valid.")
	ToolTargetMissing       = define("OR-EXE-014", http.StatusBadRequest, Refused, "The tool needs a target and none was given.")

	// Gateway.
	GatewayUnavailable     = define("OR-GTW-001", http.StatusServiceUnavailable, Failed, "The gateway cannot be reached. Check that its container is running.")
	GatewayProtocol        = define("OR-GTW-002", http.StatusBadGateway, Failed, "The gateway answered in an unexpected way. It may be a different version.")
	GatewayRefused         = define("OR-GTW-003", http.StatusBadGateway, Refused, "The gateway refused the request.")
	OutOfScope             = define("OR-GTW-004", http.StatusForbidden, Refused, "The target is not in scope.")
	EgressApprovalNeeded   = define("OR-GTW-005", http.StatusConflict, Refused, "The target needs a network approval first.")
	ScopeCheckUnavailable  = define("OR-GTW-006", http.StatusServiceUnavailable, Failed, "The scope of the target could not be checked, so nothing was run.")
	EgressUnlockFailed     = define("OR-GTW-007", http.StatusBadGateway, Failed, "The approved target could not be opened.")
	EgressModeNotChanged   = define("OR-GTW-008", http.StatusBadGateway, Failed, "The egress mode could not be changed.")
	RuleNotAdded           = define("OR-GTW-009", http.StatusBadGateway, Failed, "The rule could not be added.")
	RuleNotRemoved         = define("OR-GTW-010", http.StatusBadGateway, Failed, "The rule could not be removed.")
	HostnameRuleNotAdded   = define("OR-GTW-011", http.StatusBadGateway, Failed, "The hostname rule could not be added.")
	HostnameRuleNotRemoved = define("OR-GTW-012", http.StatusBadGateway, Failed, "The hostname rule could not be removed.")
	TargetUnresolved       = define("OR-GTW-013", http.StatusBadGateway, Refused, "The name of the target could not be resolved to an address.")
	EgressRangeRefused     = define("OR-GTW-014", http.StatusForbidden, Refused, "Auto mode opens single addresses only and no network range. Name the hosts one by one.")

	// Sandbox.
	SandboxUnavailable   = define("OR-SBX-001", http.StatusServiceUnavailable, Failed, "The sandbox cannot be reached. Check that its container is running.")
	SandboxExecFailed    = define("OR-SBX-002", http.StatusBadGateway, Failed, "The command could not be started in the sandbox.")
	SandboxUploadFailed  = define("OR-SBX-003", http.StatusBadGateway, Failed, "The file could not be copied to the sandbox.")
	TerminalUnavailable  = define("OR-SBX-004", http.StatusBadGateway, Failed, "The sandbox terminals are not available.")
	TerminalFailed       = define("OR-SBX-005", http.StatusBadGateway, Failed, "The terminal request failed.")
	SandboxToolFailed    = define("OR-SBX-006", http.StatusBadGateway, Failed, "The sandbox tool could not be run.")
	SandboxToolsOffline  = define("OR-SBX-007", http.StatusBadGateway, Failed, "The connection to the sandbox tools was lost.")
	WebSearchNotSwitched = define("OR-SBX-008", http.StatusInternalServerError, Failed, "Web research could not be switched.")
	DesktopUnavailable   = define("OR-SBX-009", http.StatusServiceUnavailable, Failed, "The sandbox desktop is not available.")

	// Agent.
	AgentUnavailable      = define("OR-AGT-001", http.StatusServiceUnavailable, Failed, "The agent is not available. Check the model settings.")
	TaskNotFound          = define("OR-AGT-002", http.StatusNotFound, Refused, "This task does not exist.")
	TaskStateConflict     = define("OR-AGT-003", http.StatusConflict, Refused, "The task is in a state that does not allow this.")
	ApprovalNotPending    = define("OR-AGT-004", http.StatusNotFound, Refused, "There is no approval waiting. It may have been answered already.")
	ApprovalModeInvalid   = define("OR-AGT-005", http.StatusBadRequest, Refused, "Unknown approval mode. Use auto or ask_permission.")
	PlanningFailed        = define("OR-AGT-006", http.StatusBadGateway, Failed, "No plan could be made for this goal.")
	GoalMissing           = define("OR-AGT-007", http.StatusBadRequest, Refused, "A task needs a goal.")
	DelegationNotFound    = define("OR-AGT-008", http.StatusNotFound, Refused, "This delegation does not exist.")
	DelegationFinished    = define("OR-AGT-009", http.StatusConflict, Refused, "This delegation has already ended.")
	DelegationUnavailable = define("OR-AGT-010", http.StatusServiceUnavailable, Failed, "Specialist agents are not available.")
	AgentReplyInvalid     = define("OR-AGT-012", http.StatusBadGateway, Failed, "The model's answer could not be understood.")
	ChatTurnFailed        = define("OR-AGT-014", http.StatusBadGateway, Failed, "The message could not be answered.")
	TurnInProgress        = define("OR-AGT-015", http.StatusConflict, Refused, "The previous message is still being answered.")
	TaskNotStopped        = define("OR-AGT-016", http.StatusNotFound, Refused, "The task could not be stopped.")
	TaskNotStarted        = define("OR-AGT-017", http.StatusConflict, Refused, "The task could not be started.")
	ApprovalUnanswered    = define("OR-AGT-018", http.StatusConflict, Refused, "Nobody answered the approval in time.")
	ContextExhausted      = define("OR-AGT-019", http.StatusBadGateway, Failed, "The task no longer fits into the context window of the model. Start a new task with a narrower goal.")

	// Proposals.
	ProposalsUnavailable = define("OR-PRP-001", http.StatusServiceUnavailable, Failed, "Proposals are not available.")
	ProposalNotFound     = define("OR-PRP-002", http.StatusNotFound, Refused, "This proposal does not exist or has expired. Ask for it again.")

	// Decisions.
	DecisionIDInvalid       = define("OR-DEC-001", http.StatusBadRequest, Refused, "The decision ID is not valid.")
	DecisionNotFound        = define("OR-DEC-002", http.StatusNotFound, Refused, "This decision does not exist or has expired.")
	DecisionAlreadyResolved = define("OR-DEC-003", http.StatusConflict, Refused, "This decision has already been answered.")
	DecisionSessionMismatch = define("OR-DEC-004", http.StatusForbidden, Refused, "This decision belongs to a different session.")
	DecisionChoiceInvalid   = define("OR-DEC-005", http.StatusBadRequest, Refused, "The selected decision choice is not valid.")

	// Models.
	ModelNotConfigured  = define("OR-LLM-001", http.StatusServiceUnavailable, Failed, "No model is configured. Run make conf.")
	ModelUnreachable    = define("OR-LLM-002", http.StatusBadGateway, Failed, "The model server cannot be reached. Check that it is running.")
	ModelRejected       = define("OR-LLM-003", http.StatusBadGateway, Failed, "The model server rejected the request. Check the model name and the API key.")
	ModelReplyInvalid   = define("OR-LLM-004", http.StatusBadGateway, Failed, "The model server sent an unusable answer.")
	ModelRequestInvalid = define("OR-LLM-005", http.StatusInternalServerError, Failed, "The request to the model could not be built.")
	ModelPaused         = define("OR-LLM-006", http.StatusServiceUnavailable, Failed, "The model failed repeatedly and is paused for a moment.")

	// Knowledge.
	KnowledgeUnavailable = define("OR-KNW-001", http.StatusServiceUnavailable, Failed, "The knowledge store is not available.")
	NoteNotFound         = define("OR-KNW-002", http.StatusNotFound, Refused, "This note does not exist.")
	MemoryFull           = define("OR-KNW-003", http.StatusConflict, Refused, "The memory of this session is full. Delete a note first.")
	NoteInvalid          = define("OR-KNW-004", http.StatusBadRequest, Refused, "The note is not valid.")
	ScopeRuleInvalid     = define("OR-KNW-005", http.StatusBadRequest, Refused, "The scope rule is not valid.")
	ScopeRuleNotFound    = define("OR-KNW-006", http.StatusNotFound, Refused, "This scope rule does not exist.")
	EmbeddingLost        = define("OR-KNW-007", http.StatusInternalServerError, Degraded, "An entry could not be prepared for semantic search.")
	ReportFailed         = define("OR-KNW-008", http.StatusInternalServerError, Failed, "The report could not be created.")

	// Skills.
	CuratorUnavailable   = define("OR-SKL-001", http.StatusServiceUnavailable, Failed, "Learned skills are not available.")
	PendingSkillNotFound = define("OR-SKL-002", http.StatusNotFound, Refused, "This skill draft does not exist.")
	PendingSkillConflict = define("OR-SKL-003", http.StatusConflict, Refused, "This skill draft was already decided.")
	SkillInvalid         = define("OR-SKL-004", http.StatusConflict, Refused, "The skill is not valid.")
	SkillThreat          = define("OR-SKL-005", http.StatusConflict, Refused, "The skill contains text that looks like an attack on the model.")
	SkillNotActivated    = define("OR-SKL-006", http.StatusInternalServerError, Failed, "The skill could not be activated.")
	SkillSkipped         = define("OR-SKL-007", http.StatusInternalServerError, Degraded, "A skill file could not be loaded and was skipped.")
	TrajectoryEmpty      = define("OR-SKL-008", http.StatusBadRequest, Refused, "There is nothing to learn a skill from.")
	SkillDraftFailed     = define("OR-SKL-009", http.StatusBadGateway, Degraded, "No skill could be drafted from this task.")

	// Startup and configuration.
	PersonaInvalid       = define("OR-CFG-001", http.StatusInternalServerError, Failed, "A persona file is missing or not valid.")
	PeerPolicyInvalid    = define("OR-CFG-002", http.StatusInternalServerError, Failed, "The list of allowed operator addresses is not valid.")
	TLSMaterial          = define("OR-CFG-003", http.StatusInternalServerError, Failed, "The certificates for the gateway connection could not be prepared.")
	ServerFailed         = define("OR-CFG-004", http.StatusInternalServerError, Failed, "The API server stopped.")
	PolicyListenerFailed = define("OR-CFG-005", http.StatusInternalServerError, Failed, "The policy listener of the sandbox could not be opened.")
	ShutdownIncomplete   = define("OR-CFG-006", http.StatusInternalServerError, Degraded, "The server did not stop cleanly.")
	RoleRouteTooLong     = define("OR-CFG-007", http.StatusInternalServerError, Failed, "The routing text of a specialist role is too long.")
	RoleSkillUnknown     = define("OR-CFG-008", http.StatusInternalServerError, Failed, "A specialist role names a skill that does not exist.")

	// Docker broker (a program of its own, cmd/docker-proxy).
	BrokerConfigInvalid = define("OR-BRK-001", http.StatusInternalServerError, Failed, "The configuration of the Docker broker is not valid.")
	BrokerDenied        = define("OR-BRK-002", http.StatusForbidden, Refused, "This Docker operation is not permitted.")
	BrokerUpstream      = define("OR-BRK-003", http.StatusBadGateway, Failed, "The Docker engine did not answer as expected.")
	BrokerFull          = define("OR-BRK-004", http.StatusTooManyRequests, Refused, "Too many commands are running in the sandbox.")

	// Host MCP client (dormant: no production code imports it).
	HostMCPFailed = define("OR-MCP-001", http.StatusBadGateway, Failed, "The connection to the MCP server failed.")
)
