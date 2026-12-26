package conductor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"

	"github.com/n0connect/yummi/orchestrator/internal/llm"
)

// ToolCallingBackend is an optional capability implemented by backends (such as
// *llm.OpenAIClient) that expose an Eino ToolCallingChatModel for native tool
// calling instead of JSON-in-prose prompting.
type ToolCallingBackend interface {
	ChatModel(ctx context.Context) (model.ToolCallingChatModel, error)
}

type proposalArg struct {
	ID               string `json:"id,omitempty" jsonschema_description:"Short unique proposal ID like p1, p2"`
	Command          string `json:"command" jsonschema_description:"Exact shell command to execute inside the Kali sandbox"`
	Rationale        string `json:"rationale,omitempty" jsonschema_description:"Brief reason why this command should be run"`
	RiskLevel        string `json:"risk_level" jsonschema_description:"Risk classification: low, medium, high, or critical"`
	RequiresApproval bool   `json:"requires_approval,omitempty" jsonschema_description:"Whether explicit operator approval is recommended"`
	TargetTool       string `json:"target_tool,omitempty" jsonschema_description:"Primary binary or tool name (e.g. nmap, ffuf, curl)"`
}

type suggestCommandArgs struct {
	Message   string        `json:"message,omitempty" jsonschema_description:"Brief explanation for the operator in their language"`
	Proposals []proposalArg `json:"proposals" jsonschema_description:"One or more sandbox commands to propose for execution"`
}

type startTaskArgs struct {
	Message  string `json:"message,omitempty" jsonschema_description:"One-line plan summary in the operator's language"`
	TaskGoal string `json:"task_goal" jsonschema_description:"Clear goal for the autonomous agent; preserve multi-part requests as numbered items 1) ... 2) ... without dropping any part"`
}

type askClarificationArgs struct {
	Message string `json:"message" jsonschema_description:"Clarifying question for the operator in their language"`
}

type declineArgs struct {
	Message string `json:"message" jsonschema_description:"Clear refusal reason in the operator's language"`
}

func allowOtherFields(_ string, _ reflect.Type, _ reflect.StructTag, s *jsonschema.Schema) {
	s.AdditionalProperties = nil
}

func mustConductorToolInfo[T any](name, desc string) *schema.ToolInfo {
	info, err := utils.GoStruct2ToolInfo[T](name, desc, utils.WithSchemaModifier(allowOtherFields))
	if err != nil {
		panic(fmt.Sprintf("conductor tool %s: %v", name, err))
	}
	return info
}

var (
	conductorToolsOnce sync.Once
	conductorToolsList []*schema.ToolInfo
)

func conductorToolInfos() []*schema.ToolInfo {
	conductorToolsOnce.Do(func() {
		conductorToolsList = []*schema.ToolInfo{
			mustConductorToolInfo[suggestCommandArgs](
				"suggest_command",
				"Propose one or more exact commands to run inside the Kali sandbox for a single-step request.",
			),
			mustConductorToolInfo[startTaskArgs](
				"start_task",
				"Launch the autonomous multi-step pentest agent when the request needs multiple commands, reconnaissance, or domain assessment.",
			),
			mustConductorToolInfo[askClarificationArgs](
				"ask_clarification",
				"Ask the operator for missing target or clarification details before acting.",
			),
			mustConductorToolInfo[declineArgs](
				"decline",
				"Refuse a request that violates safety boundaries or rules of engagement.",
			),
		}
	})
	return conductorToolsList
}

// isToolsUnsupportedError detects upstream servers/models that reject the
// OpenAI tools parameter so the engine can fall back to the JSON prompt path.
func isToolsUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{
		"does not support tools",
		"tool use is not supported",
		"tools are not supported",
		"unsupported parameter: 'tools'",
		"unsupported parameter: \"tools\"",
		"function calling is not supported",
		"no endpoints found that support tool use",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func historyToEinoMessages(system string, history []llm.Message) []*schema.Message {
	msgs := make([]*schema.Message, 0, len(history)+1)
	msgs = append(msgs, schema.SystemMessage(system))
	for _, m := range history {
		switch m.Role {
		case "assistant":
			content := m.Content
			// Unwrap legacy JSON-formatted assistant turns so a native
			// tool-calling model sees natural prose instead of mimicking JSON.
			if parsed, ok := parseStructuredResponse(content); ok && strings.TrimSpace(parsed.Message) != "" {
				content = parsed.Message
			}
			msgs = append(msgs, schema.AssistantMessage(content, nil))
		case "system":
			msgs = append(msgs, schema.SystemMessage(m.Content))
		default:
			msgs = append(msgs, schema.UserMessage(m.Content))
		}
	}
	return msgs
}

func (e *Engine) chatWithNativeTools(
	ctx context.Context,
	tb ToolCallingBackend,
	sessionID, turnID string,
	history []llm.Message,
	operatorTurn bool,
) (ChatResponse, bool, error) {
	cm, err := tb.ChatModel(ctx)
	if err != nil {
		return ChatResponse{}, false, err
	}
	bound, err := cm.WithTools(conductorToolInfos())
	if err != nil {
		return ChatResponse{}, false, err
	}

	system := e.buildToolSystemPrompt()
	sr, err := bound.Stream(ctx, historyToEinoMessages(system, history))
	if err != nil {
		if isToolsUnsupportedError(err) {
			return ChatResponse{}, false, nil
		}
		return ChatResponse{}, true, err
	}
	defer sr.Close()

	var chunks []*schema.Message
	var usage llm.Usage
	for {
		chunk, recvErr := sr.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		if recvErr != nil {
			e.publishStream(sessionID, turnID, "", true)
			if isToolsUnsupportedError(recvErr) {
				return ChatResponse{}, false, nil
			}
			return ChatResponse{}, true, recvErr
		}
		if chunk == nil {
			continue
		}
		chunks = append(chunks, chunk)
		if chunk.ResponseMeta != nil && chunk.ResponseMeta.Usage != nil {
			u := chunk.ResponseMeta.Usage
			if u.PromptTokens > 0 || u.CompletionTokens > 0 {
				usage = llm.Usage{InputTokens: u.PromptTokens, OutputTokens: u.CompletionTokens}
			}
		}
		if chunk.Content != "" {
			e.publishStream(sessionID, turnID, chunk.Content, false)
		}
	}
	e.publishStream(sessionID, turnID, "", true)

	if len(chunks) == 0 {
		return ChatResponse{}, true, fmt.Errorf("conductor tool stream: empty response")
	}
	merged, err := schema.ConcatMessages(chunks)
	if err != nil {
		return ChatResponse{}, true, err
	}

	lastUser := ""
	if len(history) > 0 {
		lastUser = history[len(history)-1].Content
	}
	resp := decodeToolMessage(merged, lastUser, operatorTurn)
	resp = e.validator.ValidateChatResponse(resp)
	if usage != (llm.Usage{}) {
		resp.Usage = &usage
	}
	return resp, true, nil
}

func decodeToolMessage(msg *schema.Message, lastUser string, operatorTurn bool) ChatResponse {
	prose := strings.TrimSpace(sanitizeVisibleModelText(msg.Content))
	if resp, ok := decodeToolCalls(msg.ToolCalls, prose); ok {
		return resp
	}

	// If a model still emitted the legacy JSON shape as text, honor it cleanly.
	if parsed, ok := parseStructuredResponse(prose); ok {
		if operatorTurn && len(parsed.Proposals) == 0 && inventsCommandResult(parsed.Message) {
			return noCommandRan(lastUser)
		}
		return parsed
	}

	if operatorTurn && inventsCommandResult(prose) {
		return noCommandRan(lastUser)
	}
	return ChatResponse{
		Intent:     "explain",
		Message:    prose,
		Confidence: 0.85,
	}
}

func decodeToolCalls(calls []schema.ToolCall, prose string) (ChatResponse, bool) {
	if len(calls) == 0 {
		return ChatResponse{}, false
	}
	var proposals []Proposal
	var toolMsg string
	for _, tc := range calls {
		switch tc.Function.Name {
		case "suggest_command":
			msg, added := decodeSuggestCommandCall(tc.Function.Arguments, len(proposals))
			if toolMsg == "" && msg != "" {
				toolMsg = msg
			}
			proposals = append(proposals, added...)
		case "start_task":
			if resp, ok := decodeStartTaskCall(tc.Function.Arguments, prose); ok {
				return resp, true
			}
		case "ask_clarification":
			if resp, ok := decodeSimpleIntentCall(tc.Function.Arguments, "ask_clarification", 0.7, prose); ok {
				return resp, true
			}
		case "decline":
			if resp, ok := decodeSimpleIntentCall(tc.Function.Arguments, "decline", 1.0, prose); ok {
				return resp, true
			}
		}
	}
	if len(proposals) == 0 {
		return ChatResponse{}, false
	}
	return ChatResponse{
		Intent:     "suggest_command",
		Message:    firstNonEmptyStr(toolMsg, prose),
		Proposals:  proposals,
		Confidence: 0.9,
	}, true
}

func decodeSuggestCommandCall(rawArgs string, existingCount int) (string, []Proposal) {
	var args suggestCommandArgs
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return "", nil
	}
	var out []Proposal
	for _, p := range args.Proposals {
		if strings.TrimSpace(p.Command) == "" {
			continue
		}
		id := strings.TrimSpace(p.ID)
		if id == "" {
			id = fmt.Sprintf("p%d", existingCount+len(out)+1)
		}
		out = append(out, Proposal{
			ID:               id,
			Command:          p.Command,
			Rationale:        p.Rationale,
			RiskLevel:        p.RiskLevel,
			RequiresApproval: p.RequiresApproval,
			TargetTool:       p.TargetTool,
		})
	}
	return strings.TrimSpace(args.Message), out
}

func decodeStartTaskCall(rawArgs, prose string) (ChatResponse, bool) {
	var args startTaskArgs
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil || strings.TrimSpace(args.TaskGoal) == "" {
		return ChatResponse{}, false
	}
	return ChatResponse{
		Intent:     "start_task",
		Message:    firstNonEmptyStr(strings.TrimSpace(args.Message), prose),
		TaskGoal:   strings.TrimSpace(args.TaskGoal),
		Confidence: 0.9,
	}, true
}

func decodeSimpleIntentCall(rawArgs, intent string, confidence float64, prose string) (ChatResponse, bool) {
	var args declineArgs
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return ChatResponse{}, false
	}
	return ChatResponse{
		Intent:     intent,
		Message:    firstNonEmptyStr(strings.TrimSpace(args.Message), prose),
		Confidence: confidence,
	}, true
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
