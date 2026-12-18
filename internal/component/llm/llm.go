package llm

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type CLI string

const (
	CLIAgy    CLI = "agy"
	CLIClaude CLI = "claude"
	CLICodex  CLI = "codex"
	CLICursor CLI = "cursor"
	CLIOpenAI CLI = "openai"

	DefaultCLI = CLIAgy
)

var (
	ErrUnknownCLI      = errors.New("unknown llm cli")
	ErrTimeout         = errors.New("llm call timed out")
	ErrCommandFailed   = errors.New("llm command failed")
	ErrReportedFailure = errors.New("llm reported an error")
	ErrBadEnvelope     = errors.New("llm output is not a valid result envelope")
	ErrBadAnswer       = errors.New("llm answer does not match the expected JSON")
	ErrRequestFailed   = errors.New("llm request failed")
	ErrMissingModel    = errors.New("llm model is not set")
	ErrMissingAPIKey   = errors.New("llm api key is not set")
)

const (
	stderrTailBytes       = 500
	sessionVariablePrefix = "BOTMUX_"
	agyStatusSuccess      = "SUCCESS"
	agyStatusError        = "ERROR"
	cursorAgentBinary     = "cursor-agent"
	cursorSubtypeSuccess  = "success"
	codeFence             = "```"
	// cursorSchemaInstruction asks cursor-agent, which has no flag for a JSON schema, for an answer the schema fits.
	cursorSchemaInstruction = "\n\nReturn ONLY a single valid JSON value matching this JSON Schema. Do not wrap it in markdown code fences or add any explanation:\n"
)

type RunFunc func(ctx context.Context, bin string, args []string, stdin string) (stdout, stderr []byte, err error)

type Options struct {
	CLI CLI
	// Bin is the executable to run as the CLI, such as a wrapper script; empty finds the CLI's own command.
	Bin       string
	Model     string
	BaseURL   string
	APIKeyEnv string
}

type Client struct {
	CLI     CLI
	Bin     string
	Model   string
	Timeout time.Duration
	Run     RunFunc
	// Observer learns of each call once it ended; nil tells no one.
	Observer CallObserver
}

type Asker interface {
	Ask(ctx context.Context, prompt string, schema json.RawMessage, out any) error
}

type TextAsker interface {
	AskText(ctx context.Context, prompt string) (string, error)
}

type TimedAsker interface {
	Asker
	TextAsker
}

type parsedEnvelope struct {
	isError          bool
	errorMessage     string
	text             string
	structuredOutput json.RawMessage
	// usage is nil when the LLM reported none.
	usage *Usage
}

type agyEnvelope struct {
	Status           string          `json:"status"`
	Response         string          `json:"response"`
	Error            string          `json:"error"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	Usage            *agyUsage       `json:"usage"`
}

// cursorEnvelope is what cursor-agent --print --output-format json prints: the answer as the result, and the usage.
type cursorEnvelope struct {
	Subtype string       `json:"subtype"`
	IsError bool         `json:"is_error"`
	Result  string       `json:"result"`
	Usage   *cursorUsage `json:"usage"`
}

type claudeEnvelope struct {
	IsError          bool                         `json:"is_error"`
	Result           string                       `json:"result"`
	StructuredOutput json.RawMessage              `json:"structured_output"`
	Usage            *claudeUsage                 `json:"usage"`
	TotalCostUSD     float64                      `json:"total_cost_usd"`
	ModelUsage       map[string]*claudeModelUsage `json:"modelUsage"`
}

// Factory gives each use its own client, with its own timeout and its own observer of the calls.
type Factory func(timeout time.Duration, observer CallObserver) TimedAsker

// New validates the options and returns the factory of their clients.
func New(options Options) (Factory, error) {
	if normalizeCLI(options.CLI) == CLIOpenAI {
		if options.Model == "" {
			return nil, fmt.Errorf("%w: the %s provider needs a model", ErrMissingModel, CLIOpenAI)
		}
		client := &OpenAIClient{BaseURL: options.BaseURL, Model: options.Model, APIKeyEnv: options.APIKeyEnv}
		return func(timeout time.Duration, observer CallObserver) TimedAsker {
			clone := client.WithTimeout(timeout)
			clone.Observer = observer
			return clone
		}, nil
	}
	client, err := NewClient(options.CLI, options.Bin)
	if err != nil {
		return nil, err
	}
	client.Model = options.Model
	return func(timeout time.Duration, observer CallObserver) TimedAsker {
		clone := client.WithTimeout(timeout)
		clone.Observer = observer
		return clone
	}, nil
}

func normalizeCLI(cli CLI) CLI {
	return cmp.Or(CLI(strings.ToLower(strings.TrimSpace(string(cli)))), DefaultCLI)
}

// NewClient returns a client of the CLI that runs bin, or the CLI's own command when bin is empty.
func NewClient(cli CLI, bin string) (*Client, error) {
	cli = normalizeCLI(cli)
	switch cli {
	case CLIAgy, CLIClaude, CLICodex, CLICursor:
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownCLI, cli)
	}
	path, err := findBinary(cmp.Or(strings.TrimSpace(bin), cli.binary()))
	if err != nil {
		return nil, err
	}
	return &Client{CLI: cli, Bin: path, Timeout: 2 * time.Minute, Run: runCommand}, nil
}

// binary is the command that runs the CLI, which is its name except for Cursor's.
func (cli CLI) binary() string {
	if cli == CLICursor {
		return cursorAgentBinary
	}
	return string(cli)
}

// findBinary looks the name up on PATH, which takes a path as it is, and else in ~/.local/bin, where a service such as
// launchd does not look.
func findBinary(name string) (string, error) {
	bin, err := exec.LookPath(name)
	if err == nil {
		return bin, nil
	}
	if strings.ContainsRune(name, filepath.Separator) {
		return "", fmt.Errorf("find %s binary: %w", name, err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find %s binary: %w", name, err)
	}
	bin = filepath.Join(home, ".local", "bin", name)
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("find %s binary: %w", name, err)
	}
	return bin, nil
}

// WithTimeout returns a copy of the client whose calls time out after the timeout, so each use can have its own timeout.
func (c *Client) WithTimeout(timeout time.Duration) *Client {
	clone := *c
	clone.Timeout = timeout
	return &clone
}

func (c *Client) Ask(ctx context.Context, prompt string, schema json.RawMessage, out any) error {
	call := startCall(c.Observer, c.cli(), c.Model, prompt)
	env, err := c.call(ctx, prompt, schema)
	if err == nil {
		err = decodeEnvelope(env, schema, out)
	}
	call.end(ctx, env, err)
	return err
}

func decodeEnvelope(env *parsedEnvelope, schema json.RawMessage, out any) error {
	answer := []byte(env.text)
	if len(schema) > 0 {
		if len(env.structuredOutput) == 0 || bytes.Equal(env.structuredOutput, []byte("null")) {
			return fmt.Errorf("%w: structured_output is missing", ErrBadEnvelope)
		}
		answer = env.structuredOutput
	}
	return decodeAnswer(answer, out)
}

func decodeAnswer(answer []byte, out any) error {
	if err := json.Unmarshal(answer, out); err != nil {
		return fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	return nil
}

func (c *Client) AskText(ctx context.Context, prompt string) (string, error) {
	call := startCall(c.Observer, c.cli(), c.Model, prompt)
	env, err := c.call(ctx, prompt, nil)
	call.end(ctx, env, err)
	if err != nil {
		return "", err
	}
	return env.text, nil
}

func (c *Client) cli() CLI {
	if c.CLI == "" {
		return DefaultCLI
	}
	return c.CLI
}

// call returns the envelope it could read also when the call failed, for the usage it reports.
func (c *Client) call(ctx context.Context, prompt string, schema json.RawMessage) (*parsedEnvelope, error) {
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	cli := c.cli()
	if cli == CLICodex {
		return c.callCodex(ctx, prompt, schema)
	}
	args, stdin, err := buildInvocation(cli, c.Model, prompt, schema)
	if err != nil {
		return nil, err
	}
	stdout, stderr, runErr := c.run(ctx, args, stdin)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%w after %s", ErrTimeout, c.Timeout)
	}
	env, envErr := parseEnvelope(cli, stdout)
	if envErr == nil && env.isError {
		return env, fmt.Errorf("%w: %s", ErrReportedFailure, env.errorMessage)
	}
	if runErr != nil {
		return env, fmt.Errorf("%w: %v: %s", ErrCommandFailed, runErr, tail(stderr, stderrTailBytes))
	}
	if envErr != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadEnvelope, envErr)
	}
	return env, nil
}

func (c *Client) callCodex(ctx context.Context, prompt string, schema json.RawMessage) (*parsedEnvelope, error) {
	dir, err := os.MkdirTemp("", "kowalski-codex-")
	if err != nil {
		return nil, fmt.Errorf("create codex work dir: %w", err)
	}
	defer os.RemoveAll(dir)
	answerPath := filepath.Join(dir, "answer.txt")
	schemaPath := ""
	if len(schema) > 0 {
		schemaPath = filepath.Join(dir, "schema.json")
		if err := os.WriteFile(schemaPath, schema, 0o600); err != nil {
			return nil, fmt.Errorf("write codex output schema: %w", err)
		}
	}
	stdout, stderr, runErr := c.run(ctx, buildCodexArgs(c.Model, schemaPath, answerPath), prompt)
	env := &parsedEnvelope{usage: parseCodexUsage(stdout)}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return env, fmt.Errorf("%w after %s", ErrTimeout, c.Timeout)
	}
	if runErr != nil {
		return env, fmt.Errorf("%w: %v: %s", ErrCommandFailed, runErr, tail(stderr, stderrTailBytes))
	}
	answer, err := os.ReadFile(answerPath)
	if err != nil {
		return env, fmt.Errorf("%w: read last message: %v", ErrBadEnvelope, err)
	}
	env.text = strings.TrimSpace(string(answer))
	if env.text == "" {
		return env, fmt.Errorf("%w: last message is empty", ErrBadEnvelope)
	}
	if schemaPath != "" {
		env.structuredOutput = json.RawMessage(env.text)
	}
	return env, nil
}

// parseCodexUsage adds up the usage of the turns codex exec --json printed, and returns nil when it printed none.
func parseCodexUsage(stdout []byte) *Usage {
	var usage *Usage
	for line := range bytes.Lines(stdout) {
		var event codexEvent
		if json.Unmarshal(line, &event) != nil || event.Type != codexTurnCompleted || event.Usage == nil {
			continue
		}
		if usage == nil {
			usage = &Usage{}
		}
		usage.InputTokens += max(0, event.Usage.InputTokens-event.Usage.CachedInputTokens)
		usage.CacheReadTokens += event.Usage.CachedInputTokens
		usage.OutputTokens += event.Usage.OutputTokens
	}
	return usage
}

func (c *Client) run(ctx context.Context, args []string, stdin string) ([]byte, []byte, error) {
	run := c.Run
	if run == nil {
		run = runCommand
	}
	return run(ctx, c.Bin, args, stdin)
}

func buildInvocation(cli CLI, model, prompt string, schema json.RawMessage) ([]string, string, error) {
	switch cli {
	case CLIAgy:
		return buildAgyArgs(model, prompt, schema), "", nil
	case CLIClaude:
		return buildClaudeArgs(model, schema), prompt, nil
	case CLICursor:
		return buildCursorArgs(model), cursorPrompt(prompt, schema), nil
	default:
		return nil, "", fmt.Errorf("%w: %q", ErrUnknownCLI, cli)
	}
}

func buildAgyArgs(model, prompt string, schema json.RawMessage) []string {
	args := []string{
		"--output-format", "json",
		"--disable-slash-commands",
	}
	if len(schema) > 0 {
		args = append(args, "--json-schema", string(schema))
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, "-p="+prompt)
}

func buildClaudeArgs(model string, schema json.RawMessage) []string {
	args := []string{
		"-p",
		"--output-format", "json",
		"--no-session-persistence",
		"--tools", "",
		"--setting-sources", "",
		"--strict-mcp-config",
		"--disable-slash-commands",
	}
	if len(schema) > 0 {
		args = append(args, "--json-schema", string(schema))
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}

// buildCursorArgs asks cursor-agent for one answer in ask mode, which reads but changes nothing, in the workspace it
// trusts without asking.
func buildCursorArgs(model string) []string {
	args := []string{"--trust", "--print", "--output-format", "json", "--mode", "ask"}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}

func cursorPrompt(prompt string, schema json.RawMessage) string {
	if len(schema) == 0 {
		return prompt
	}
	return prompt + cursorSchemaInstruction + string(schema)
}

func buildCodexArgs(model, schemaPath, answerPath string) []string {
	args := []string{
		"exec",
		"--skip-git-repo-check",
		"--ephemeral",
		"--sandbox", "read-only",
		"--disable", "hooks",
		"--disable", "shell_tool",
		"--color", "never",
		"--json",
		"--output-last-message", answerPath,
	}
	if schemaPath != "" {
		args = append(args, "--output-schema", schemaPath)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, "-")
}

func parseEnvelope(cli CLI, stdout []byte) (*parsedEnvelope, error) {
	switch cli {
	case CLIAgy:
		var env agyEnvelope
		if err := json.Unmarshal(stdout, &env); err != nil {
			return nil, err
		}
		if env.Status == agyStatusError || env.Error != "" {
			return &parsedEnvelope{isError: true, errorMessage: env.Error, usage: env.Usage.toUsage()}, nil
		}
		if env.Status != agyStatusSuccess {
			return nil, fmt.Errorf("unexpected status %q", env.Status)
		}
		return &parsedEnvelope{text: env.Response, structuredOutput: env.StructuredOutput, usage: env.Usage.toUsage()}, nil
	case CLIClaude:
		var env claudeEnvelope
		if err := json.Unmarshal(stdout, &env); err != nil {
			return nil, err
		}
		return &parsedEnvelope{
			isError:          env.IsError,
			errorMessage:     env.Result,
			text:             env.Result,
			structuredOutput: env.StructuredOutput,
			usage:            env.Usage.toUsage(env.TotalCostUSD, env.ModelUsage),
		}, nil
	case CLICursor:
		var env cursorEnvelope
		if err := json.Unmarshal(stdout, &env); err != nil {
			return nil, err
		}
		if env.IsError || (env.Subtype != "" && env.Subtype != cursorSubtypeSuccess) {
			return &parsedEnvelope{isError: true, errorMessage: cmp.Or(env.Result, env.Subtype), usage: env.Usage.toUsage()}, nil
		}
		return &parsedEnvelope{text: env.Result, structuredOutput: json.RawMessage(stripCodeFence(env.Result)), usage: env.Usage.toUsage()}, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownCLI, cli)
	}
}

// stripCodeFence takes the answer out of the markdown code fence a model may wrap it in although asked not to.
func stripCodeFence(text string) string {
	text = strings.TrimSpace(text)
	body, fenced := strings.CutPrefix(text, codeFence)
	if !fenced {
		return text
	}
	body, closed := strings.CutSuffix(body, codeFence)
	if !closed {
		return text
	}
	// The first line names the language, such as json, unless the answer starts on it.
	if newline := strings.IndexByte(body, '\n'); newline >= 0 && !strings.ContainsAny(body[:newline], "{[\"") {
		body = body[newline+1:]
	}
	return strings.TrimSpace(body)
}

func runCommand(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = os.TempDir()
	cmd.Env = xslices.Reject(os.Environ(), func(variable string) bool { return strings.HasPrefix(variable, sessionVariablePrefix) })
	cmd.Stdin = bytes.NewBufferString(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func tail(b []byte, n int) string {
	b = bytes.TrimSpace(b)
	return string(b[max(0, len(b)-n):])
}
