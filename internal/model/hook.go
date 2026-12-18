package model

import "time"

// HookTarget is a CLI whose hooks call kow.
type HookTarget string

const (
	HookTargetBotmux      HookTarget = "botmux"
	HookTargetClaude      HookTarget = "claude"
	HookTargetCodex       HookTarget = "codex"
	HookTargetAntigravity HookTarget = "antigravity"
	HookTargetCursor      HookTarget = "cursor"
)

// CursorAgentBinary is the command of Cursor's CLI.
const CursorAgentBinary = "cursor-agent"

// Binary is the command that runs the CLI; kow setup leaves out the hooks of a CLI whose command is not installed.
func (t HookTarget) Binary() string {
	switch t {
	case HookTargetAntigravity:
		return LLMCLIAgy
	case HookTargetCursor:
		return CursorAgentBinary
	}
	return string(t)
}

// AsksTrust tells whether the CLI runs a new or changed hook only after the user trusts it.
func (t HookTarget) AsksTrust() bool {
	return t == HookTargetCodex
}

// HookSpec is one hook Kowalski needs in a CLI: on Event, for the tools Matcher names when the event is about a tool,
// run kow with Args.
type HookSpec struct {
	Event   string
	Matcher string
	Args    []string
	Timeout time.Duration
	// FullContent asks botmux to give the hook the whole message instead of a preview.
	FullContent bool
}

const (
	botmuxHookTimeout = 3 * time.Second
	cliHookTimeout    = 10 * time.Second
	// cursorShellTool matches the name of Cursor's shell tool whole, since Cursor reads a matcher as a regular expression.
	cursorShellTool = "^Shell$"
)

// KowalskiHooks returns the hooks Kowalski needs in the CLI. botmux wakes kow run on every message and gives kow the
// messages people send to sessions that are not Claude Code; each coding CLI gives its sessions Kowalski's rules and
// checks every botmux send, and the CLIs whose transcripts kow does not read also record what each send sent.
func KowalskiHooks(target HookTarget) []*HookSpec {
	switch target {
	case HookTargetBotmux:
		wake := []string{"wake"}
		received := []string{"record-received"}
		return []*HookSpec{
			{Event: "outbound.reply", Args: wake, Timeout: botmuxHookTimeout},
			{Event: "outbound.send", Args: wake, Timeout: botmuxHookTimeout},
			{Event: "thread.reply", Args: wake, Timeout: botmuxHookTimeout},
			{Event: "session.exit", Args: wake, Timeout: botmuxHookTimeout},
			{Event: "topic.new", Args: received, Timeout: botmuxHookTimeout, FullContent: true},
			{Event: "thread.reply", Args: received, Timeout: botmuxHookTimeout, FullContent: true},
		}
	case HookTargetClaude:
		return []*HookSpec{
			{Event: "SessionStart", Args: runtimeArgs("session-rules", target), Timeout: cliHookTimeout},
			{Event: "PreToolUse", Matcher: "Bash", Args: runtimeArgs("check-send", target), Timeout: cliHookTimeout},
		}
	case HookTargetCodex:
		return []*HookSpec{
			{Event: "SessionStart", Args: runtimeArgs("session-rules", target), Timeout: cliHookTimeout},
			{Event: "PreToolUse", Matcher: "Bash", Args: runtimeArgs("check-send", target), Timeout: cliHookTimeout},
			{Event: "PostToolUse", Matcher: "Bash", Args: runtimeArgs("record-send", target), Timeout: cliHookTimeout},
		}
	case HookTargetAntigravity:
		return []*HookSpec{
			{Event: "PreInvocation", Args: runtimeArgs("session-rules", target), Timeout: cliHookTimeout},
			{Event: "PreToolUse", Matcher: "run_command", Args: runtimeArgs("check-send", target), Timeout: cliHookTimeout},
			{Event: "PostToolUse", Matcher: "run_command", Args: runtimeArgs("record-send", target), Timeout: cliHookTimeout},
		}
	case HookTargetCursor:
		return []*HookSpec{
			{Event: "sessionStart", Args: runtimeArgs("session-rules", target), Timeout: cliHookTimeout},
			{Event: "preToolUse", Matcher: cursorShellTool, Args: runtimeArgs("check-send", target), Timeout: cliHookTimeout},
			{Event: "postToolUse", Matcher: cursorShellTool, Args: runtimeArgs("record-send", target), Timeout: cliHookTimeout},
		}
	}
	return nil
}

func runtimeArgs(subcommand string, target HookTarget) []string {
	return []string{subcommand, "--runtime", string(target)}
}

// HookFileState is what a CLI's hook file holds of Kowalski's hooks.
type HookFileState struct {
	Path string
	// Current is true when the hooks of this Kowalski home in the file are exactly the ones it needs.
	Current bool
	// Count is the number of hooks of this Kowalski home in the file.
	Count int
	// OtherHomeCount is the number of kow hooks in the file that run with another Kowalski home.
	OtherHomeCount int
	// Untrusted is the number of hooks of this Kowalski home the CLI has not recorded the user's trust for; only Codex
	// asks for trust, and runs no hook the user has not trusted.
	Untrusted int
}
