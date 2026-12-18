package facade

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	RuntimeClaude      = "claude"
	RuntimeCodex       = "codex"
	RuntimeAntigravity = "antigravity"
	RuntimeCursor      = "cursor"

	blockExitCode        = 2
	claudeShellTool      = "Bash"
	claudeSessionStart   = "SessionStart"
	antigravityShellTool = "run_command"
	antigravityDeny      = "deny"
	cursorShellTool      = "Shell"
	cursorDeny           = "deny"
)

var ErrUnknownRuntime = errors.New("unknown runtime")

// HookOutput is what a hook command prints and the code it exits with. Printing nothing leaves the CLI to go on as it would
// without the hook.
type HookOutput struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

type shellCall struct {
	ID               string
	Command          string
	Output           string
	WorkingDirectory string
	Failed           bool
}

// hookProtocol reads what a CLI gives its hooks and writes the answers it understands. Codex speaks the Claude Code protocol
// for the hooks Kowalski uses.
type hookProtocol interface {
	readShellCall(input []byte) (*shellCall, error)
	block(reason string) *HookOutput
	giveRules(input []byte, rules string) (*HookOutput, error)
}

func protocolFor(runtime string) (hookProtocol, error) {
	switch runtime {
	case RuntimeClaude, RuntimeCodex:
		return claudeHookProtocol{}, nil
	case RuntimeAntigravity:
		return antigravityHookProtocol{}, nil
	case RuntimeCursor:
		return cursorHookProtocol{}, nil
	default:
		return nil, fmt.Errorf("%w %q, want %s, %s, %s or %s", ErrUnknownRuntime, runtime, RuntimeClaude, RuntimeCodex, RuntimeAntigravity, RuntimeCursor)
	}
}

type claudeHookProtocol struct{}

type claudeToolCall struct {
	ToolName  string `json:"tool_name"`
	ToolUseID string `json:"tool_use_id"`
	Cwd       string `json:"cwd"`
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
}

type claudeHookEvent struct {
	HookEventName string `json:"hook_event_name"`
}

type claudeSessionStartOutput struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

func (claudeHookProtocol) readShellCall(input []byte) (*shellCall, error) {
	var call claudeToolCall
	if err := json.Unmarshal(input, &call); err != nil {
		return nil, fmt.Errorf("decode tool call: %w", err)
	}
	if call.ToolName != claudeShellTool {
		return &shellCall{}, nil
	}
	return &shellCall{ID: call.ToolUseID, Command: call.ToolInput.Command, Output: readClaudeToolOutput(call.ToolResponse), WorkingDirectory: call.Cwd}, nil
}

// readClaudeToolOutput reads Codex's tool response, the command's output as a string, and Claude Code's, an object with stdout.
func readClaudeToolOutput(response json.RawMessage) string {
	var output string
	if json.Unmarshal(response, &output) == nil {
		return output
	}
	var result struct {
		Stdout string `json:"stdout"`
	}
	_ = json.Unmarshal(response, &result)
	return result.Stdout
}

func (claudeHookProtocol) block(reason string) *HookOutput {
	return &HookOutput{Stderr: reason, ExitCode: blockExitCode}
}

// giveRules answers only Claude Code's SessionStart. Cursor runs the hooks of Claude Code's settings.json as well, under
// its own event names, and gives the session what they print; its own hook gives a Cursor session the rules once.
func (claudeHookProtocol) giveRules(input []byte, rules string) (*HookOutput, error) {
	var event claudeHookEvent
	_ = json.Unmarshal(input, &event)
	if rules == "" || (event.HookEventName != "" && event.HookEventName != claudeSessionStart) {
		return &HookOutput{}, nil
	}
	var output claudeSessionStartOutput
	output.HookSpecificOutput.HookEventName = claudeSessionStart
	output.HookSpecificOutput.AdditionalContext = rules
	return encodeHookOutput(output)
}

type antigravityHookProtocol struct{}

type antigravityToolCall struct {
	Cwd      string `json:"cwd"`
	Error    string `json:"error"`
	ToolCall struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Args struct {
			CommandLine string `json:"CommandLine"`
		} `json:"args"`
	} `json:"toolCall"`
}

type antigravityDecision struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

type antigravityInvocation struct {
	InvocationNum int `json:"invocationNum"`
}

type antigravitySystemMessage struct {
	SystemMessage string `json:"systemMessage"`
}

type antigravityStep struct {
	SystemMessage antigravitySystemMessage `json:"systemMessage"`
}

type antigravityInjection struct {
	InjectSteps []antigravityStep `json:"injectSteps"`
}

func (antigravityHookProtocol) readShellCall(input []byte) (*shellCall, error) {
	var call antigravityToolCall
	if err := json.Unmarshal(input, &call); err != nil {
		return nil, fmt.Errorf("decode tool call: %w", err)
	}
	if call.ToolCall.Name != antigravityShellTool {
		return &shellCall{}, nil
	}
	return &shellCall{ID: call.ToolCall.ID, Command: call.ToolCall.Args.CommandLine, WorkingDirectory: call.Cwd, Failed: call.Error != ""}, nil
}

// block answers with a deny decision. To let a call go on the hook prints nothing: Antigravity reads an empty decision as deny.
func (antigravityHookProtocol) block(reason string) *HookOutput {
	output, _ := encodeHookOutput(antigravityDecision{Decision: antigravityDeny, Reason: reason})
	return output
}

// giveRules injects the rules before the first model call of every turn, because a compaction drops what SessionStart
// injected and Antigravity runs no hook after one.
func (antigravityHookProtocol) giveRules(input []byte, rules string) (*HookOutput, error) {
	var invocation antigravityInvocation
	if err := json.Unmarshal(input, &invocation); err != nil {
		return nil, fmt.Errorf("decode invocation: %w", err)
	}
	if rules == "" || invocation.InvocationNum != 0 {
		return &HookOutput{}, nil
	}
	return encodeHookOutput(antigravityInjection{InjectSteps: []antigravityStep{{SystemMessage: antigravitySystemMessage{SystemMessage: rules}}}})
}

// cursorHookProtocol speaks the protocol of Cursor's hooks.json: a decision or the context to add, as JSON on stdout.
type cursorHookProtocol struct{}

type cursorToolCall struct {
	ToolName       string   `json:"tool_name"`
	ToolUseID      string   `json:"tool_use_id"`
	Cwd            string   `json:"cwd"`
	WorkspaceRoots []string `json:"workspace_roots"`
	ToolInput      struct {
		Command string `json:"command"`
		Cwd     string `json:"cwd"`
	} `json:"tool_input"`
	ToolOutput string `json:"tool_output"`
}

// cursorShellOutput is what the shell tool gave, which Cursor hands its postToolUse hook as JSON in a string.
type cursorShellOutput struct {
	Output   string `json:"output"`
	ExitCode int    `json:"exitCode"`
}

type cursorDecision struct {
	Permission   string `json:"permission"`
	UserMessage  string `json:"user_message"`
	AgentMessage string `json:"agent_message"`
}

type cursorContext struct {
	AdditionalContext string `json:"additional_context"`
}

// readShellCall takes the command's directory, else the workspace's, as the one the command ran in.
func (cursorHookProtocol) readShellCall(input []byte) (*shellCall, error) {
	var call cursorToolCall
	if err := json.Unmarshal(input, &call); err != nil {
		return nil, fmt.Errorf("decode tool call: %w", err)
	}
	if call.ToolName != cursorShellTool {
		return &shellCall{}, nil
	}
	shell := &shellCall{ID: call.ToolUseID, Command: call.ToolInput.Command, Output: call.ToolOutput}
	var output cursorShellOutput
	if json.Unmarshal([]byte(call.ToolOutput), &output) == nil {
		shell.Output, shell.Failed = output.Output, output.ExitCode != 0
	}
	shell.WorkingDirectory = cmp.Or(append([]string{call.ToolInput.Cwd, call.Cwd}, call.WorkspaceRoots...)...)
	return shell, nil
}

// block denies the call; Cursor shows the session the user message as why the call did not run.
func (cursorHookProtocol) block(reason string) *HookOutput {
	output, _ := encodeHookOutput(cursorDecision{Permission: cursorDeny, UserMessage: reason, AgentMessage: reason})
	return output
}

func (cursorHookProtocol) giveRules(input []byte, rules string) (*HookOutput, error) {
	if rules == "" {
		return &HookOutput{}, nil
	}
	return encodeHookOutput(cursorContext{AdditionalContext: rules})
}

func encodeHookOutput(output any) (*HookOutput, error) {
	encoded, err := json.Marshal(output)
	if err != nil {
		return nil, fmt.Errorf("encode hook output: %w", err)
	}
	return &HookOutput{Stdout: string(encoded) + "\n"}, nil
}
