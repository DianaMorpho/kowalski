package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
)

type answer struct {
	Word string `json:"word"`
	N    int    `json:"n"`
}

const testSchema = `{"type":"object"}`

var (
	agyBaseArgs = []string{
		"--output-format", "json", "--disable-slash-commands",
	}
	claudeIsolationArgs = []string{
		"-p", "--output-format", "json", "--no-session-persistence",
		"--tools", "", "--setting-sources", "", "--strict-mcp-config", "--disable-slash-commands",
	}
	cursorArgs = []string{"--trust", "--print", "--output-format", "json", "--mode", "ask"}
)

const cursorSchemaInstruction = "\n\nReturn ONLY a single valid JSON value matching this JSON Schema. Do not wrap it in markdown code fences or add any explanation:\n"

type cursorCall struct {
	bin   string
	args  []string
	stdin string
}

func cursorRun(stdout string, call *cursorCall) llm.RunFunc {
	return func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
		call.bin, call.args, call.stdin = bin, args, stdin
		return []byte(stdout), nil, nil
	}
}

func cursorResult(result string) string {
	envelope, _ := json.Marshal(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": result})
	return string(envelope)
}

func fixedRun(stdout string, stderr string, err error) llm.RunFunc {
	return func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
		return []byte(stdout), []byte(stderr), err
	}
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return string(data)
}

func exitError(t *testing.T) error {
	t.Helper()
	err := exec.Command("sh", "-c", "exit 1").Run()
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	return err
}

func flagValue(args []string, flag string) string {
	i := slices.Index(args, flag)
	if i < 0 || i+1 >= len(args) {
		return ""
	}
	return args[i+1]
}

func codexArgs(answerPath string, extra ...string) []string {
	args := []string{
		"exec", "--skip-git-repo-check", "--ephemeral", "--sandbox", "read-only",
		"--disable", "hooks", "--disable", "shell_tool", "--color", "never", "--json",
		"--output-last-message", answerPath,
	}
	return append(append(args, extra...), "-")
}

type codexCall struct {
	args   []string
	stdin  string
	schema string
}

func codexRun(answer string, call *codexCall) llm.RunFunc {
	return func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
		call.args, call.stdin = args, stdin
		if path := flagValue(args, "--output-schema"); path != "" {
			schema, err := os.ReadFile(path)
			if err != nil {
				return nil, nil, err
			}
			call.schema = string(schema)
		}
		return nil, nil, os.WriteFile(flagValue(args, "--output-last-message"), []byte(answer), 0o600)
	}
}

func chatBody(content string) string {
	body, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
	})
	return string(body)
}

type chatCall struct {
	path string
	auth string
	body string
}

func chatServer(t *testing.T, status int, response string) (*httptest.Server, <-chan chatCall) {
	t.Helper()
	calls := make(chan chatCall, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls <- chatCall{path: r.URL.Path, auth: r.Header.Get("Authorization"), body: string(body)}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	return server, calls
}

func fixedEnv(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestNew covers:
// - when the provider is empty, returns agy clients with the model and each use's timeout
// - when the provider is claude or codex in any case, returns clients for that cli
// - when the provider is cursor, returns clients that run cursor-agent
// - when the options name an executable, the clients run it in place of the cli's own command
// - when the provider is openai, returns clients that ask the endpoint with the key from the named variable
// - when the provider is openai without a model, returns ErrMissingModel
// - when the provider is unknown, returns ErrUnknownCLI
func TestNew(t *testing.T) {
	binDir := t.TempDir()
	for _, name := range []string{"agy", "claude", "codex", "cursor-agent"} {
		require.NoError(t, os.WriteFile(filepath.Join(binDir, name), []byte("#!/bin/sh\n"), 0o755))
	}

	t.Run("when the provider is empty, returns agy clients with the model and each use's timeout", func(t *testing.T) {
		t.Setenv("PATH", binDir)

		newAsker, err := llm.New(llm.Options{Model: "gemini-4-neon-high"})

		require.NoError(t, err)
		client, ok := newAsker(3*time.Minute, nil).(*llm.Client)
		require.True(t, ok)
		assert.Equal(t, llm.CLIAgy, client.CLI)
		assert.Equal(t, filepath.Join(binDir, "agy"), client.Bin)
		assert.Equal(t, "gemini-4-neon-high", client.Model)
		assert.Equal(t, 3*time.Minute, client.Timeout)
		assert.Equal(t, time.Minute, newAsker(time.Minute, nil).(*llm.Client).Timeout)
	})
	t.Run("when the provider is claude or codex in any case, returns clients for that cli", func(t *testing.T) {
		t.Setenv("PATH", binDir)

		for _, cli := range []llm.CLI{llm.CLIClaude, " CODEX "} {
			newAsker, err := llm.New(llm.Options{CLI: cli})

			require.NoError(t, err)
			client, ok := newAsker(time.Minute, nil).(*llm.Client)
			require.True(t, ok)
			want := llm.CLI(strings.ToLower(strings.TrimSpace(string(cli))))
			assert.Equal(t, want, client.CLI)
			assert.Equal(t, filepath.Join(binDir, string(want)), client.Bin)
		}
	})
	t.Run("when the provider is cursor, returns clients that run cursor-agent", func(t *testing.T) {
		t.Setenv("PATH", binDir)

		newAsker, err := llm.New(llm.Options{CLI: " Cursor ", Model: "auto"})

		require.NoError(t, err)
		client, ok := newAsker(time.Minute, nil).(*llm.Client)
		require.True(t, ok)
		assert.Equal(t, llm.CLICursor, client.CLI)
		assert.Equal(t, filepath.Join(binDir, "cursor-agent"), client.Bin)
		assert.Equal(t, "auto", client.Model)
	})
	t.Run("when the options name an executable, the clients run it in place of the cli's own command", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		wrapper := filepath.Join(t.TempDir(), "cursor-wrapper")
		require.NoError(t, os.WriteFile(wrapper, []byte("#!/bin/sh\n"), 0o755))

		newAsker, err := llm.New(llm.Options{CLI: llm.CLICursor, Bin: wrapper})

		require.NoError(t, err)
		client := newAsker(time.Minute, nil).(*llm.Client)
		assert.Equal(t, llm.CLICursor, client.CLI)
		assert.Equal(t, wrapper, client.Bin)
	})
	t.Run("when the provider is openai, returns clients that ask the endpoint with the key from the named variable", func(t *testing.T) {
		t.Setenv("KOWALSKI_TEST_LLM_KEY", "test-key")
		server, calls := chatServer(t, http.StatusOK, chatBody("hi"))

		newAsker, err := llm.New(llm.Options{CLI: "OpenAI", Model: "gpt-test", BaseURL: server.URL, APIKeyEnv: "KOWALSKI_TEST_LLM_KEY"})

		require.NoError(t, err)
		asker := newAsker(time.Minute, nil)
		client, ok := asker.(*llm.OpenAIClient)
		require.True(t, ok)
		assert.Equal(t, time.Minute, client.Timeout)
		text, err := asker.AskText(context.Background(), "p")
		require.NoError(t, err)
		assert.Equal(t, "hi", text)
		assert.Equal(t, "Bearer test-key", (<-calls).auth)
	})
	t.Run("when the provider is openai without a model, returns ErrMissingModel", func(t *testing.T) {
		_, err := llm.New(llm.Options{CLI: llm.CLIOpenAI})

		assert.ErrorIs(t, err, llm.ErrMissingModel)
	})
	t.Run("when the provider is unknown, returns ErrUnknownCLI", func(t *testing.T) {
		_, err := llm.New(llm.Options{CLI: "gpt"})

		assert.ErrorIs(t, err, llm.ErrUnknownCLI)
	})
}

// TestNewClient covers:
// - when an unknown cli is requested, returns ErrUnknownCLI
// - when the cli name has surrounding spaces or upper case, still resolves it
// - when the cli's command is not on PATH, finds it in ~/.local/bin
// - when an executable is named by its path, runs it, and fails when it does not exist, without looking in ~/.local/bin
// - when an executable is named without a path, looks it up on PATH
func TestNewClient(t *testing.T) {
	t.Run("when an unknown cli is requested, returns ErrUnknownCLI", func(t *testing.T) {
		_, err := llm.NewClient("unknown-cli", "")

		assert.ErrorIs(t, err, llm.ErrUnknownCLI)
	})
	t.Run("when the cli name has surrounding spaces or upper case, still resolves it", func(t *testing.T) {
		dir := t.TempDir()
		bin := filepath.Join(dir, "agy")
		require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755))
		t.Setenv("PATH", dir)

		client, err := llm.NewClient(" AGY ", "")

		require.NoError(t, err)
		assert.Equal(t, llm.CLIAgy, client.CLI)
		assert.Equal(t, bin, client.Bin)
	})
	t.Run("when the cli's command is not on PATH, finds it in ~/.local/bin", func(t *testing.T) {
		home := t.TempDir()
		bin := filepath.Join(home, ".local", "bin", "cursor-agent")
		require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o755))
		require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755))
		t.Setenv("HOME", home)
		t.Setenv("PATH", t.TempDir())

		client, err := llm.NewClient(llm.CLICursor, "")

		require.NoError(t, err)
		assert.Equal(t, bin, client.Bin)
	})
	t.Run("when an executable is named by its path, runs it, and fails when it does not exist, without looking in ~/.local/bin", func(t *testing.T) {
		home := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755))
		t.Setenv("HOME", home)
		wrapper := filepath.Join(t.TempDir(), "claude-wrapper")
		require.NoError(t, os.WriteFile(wrapper, []byte("#!/bin/sh\n"), 0o755))

		client, err := llm.NewClient(llm.CLIClaude, " "+wrapper+" ")
		require.NoError(t, err)
		_, missing := llm.NewClient(llm.CLIClaude, filepath.Join(home, "missing"))

		assert.Equal(t, wrapper, client.Bin)
		assert.Error(t, missing)
	})
	t.Run("when an executable is named without a path, looks it up on PATH", func(t *testing.T) {
		dir := t.TempDir()
		wrapper := filepath.Join(dir, "agy-wrapper")
		require.NoError(t, os.WriteFile(wrapper, []byte("#!/bin/sh\n"), 0o755))
		t.Setenv("PATH", dir)

		client, err := llm.NewClient(llm.CLIAgy, "agy-wrapper")

		require.NoError(t, err)
		assert.Equal(t, wrapper, client.Bin)
	})
}

// TestClientAskAgy covers:
// - when a schema is given, decodes structured_output
// - when no schema is given, decodes response text
// - when the envelope reports status ERROR, returns ErrReportedFailure with the error message
// - when the envelope has an unexpected status, returns ErrBadEnvelope
// - when the command exits non-zero without an envelope, returns ErrCommandFailed with the stderr tail
// - when the context deadline passes, returns ErrTimeout
// - when stdout is not a JSON envelope, returns ErrBadEnvelope
// - when a schema is given but structured_output is missing, returns ErrBadEnvelope
// - when the answer does not match out, returns ErrBadAnswer
// - when called with defaults, passes prompt via -p= and empty stdin
// - when a schema is given, passes --json-schema
// - when a model is given, passes --model
func TestClientAskAgy(t *testing.T) {
	t.Run("when a schema is given, decodes structured_output", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun(readFixture(t, "agy_success_schema.json"), "", nil)}
		var got answer
		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &got))
		assert.Equal(t, answer{Word: "hello", N: 3}, got)
	})
	t.Run("when no schema is given, decodes response text", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun(readFixture(t, "agy_success_text.json"), "", nil)}
		var got answer
		require.NoError(t, c.Ask(context.Background(), "p", nil, &got))
		assert.Equal(t, answer{Word: "hello", N: 3}, got)
	})
	t.Run("when the envelope reports status ERROR, returns ErrReportedFailure with the error message", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun(readFixture(t, "agy_error.json"), "error: bad model", exitError(t))}
		err := c.Ask(context.Background(), "p", nil, &answer{})
		require.ErrorIs(t, err, llm.ErrReportedFailure)
		assert.Contains(t, err.Error(), "nosuchmodel")
	})
	t.Run("when the envelope has an unexpected status, returns ErrBadEnvelope", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun(`{"status":"PENDING"}`, "", nil)}
		err := c.Ask(context.Background(), "p", nil, &answer{})
		assert.ErrorIs(t, err, llm.ErrBadEnvelope)
	})
	t.Run("when the command exits non-zero without an envelope, returns ErrCommandFailed with the stderr tail", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun("", "boom: bad flag", exitError(t))}
		err := c.Ask(context.Background(), "p", nil, &answer{})
		require.ErrorIs(t, err, llm.ErrCommandFailed)
		assert.Contains(t, err.Error(), "boom: bad flag")
	})
	t.Run("when the context deadline passes, returns ErrTimeout", func(t *testing.T) {
		c := &llm.Client{Timeout: 10 * time.Millisecond, Run: func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			<-ctx.Done()
			return nil, nil, ctx.Err()
		}}
		err := c.Ask(context.Background(), "p", nil, &answer{})
		assert.True(t, errors.Is(err, llm.ErrTimeout))
	})
	t.Run("when stdout is not a JSON envelope, returns ErrBadEnvelope", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun("not json", "", nil)}
		err := c.Ask(context.Background(), "p", nil, &answer{})
		assert.ErrorIs(t, err, llm.ErrBadEnvelope)
	})
	t.Run("when a schema is given but structured_output is missing, returns ErrBadEnvelope", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun(readFixture(t, "agy_success_text.json"), "", nil)}
		err := c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{})
		assert.ErrorIs(t, err, llm.ErrBadEnvelope)
	})
	t.Run("when the answer does not match out, returns ErrBadAnswer", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun(readFixture(t, "agy_success_schema.json"), "", nil)}
		var got []string
		err := c.Ask(context.Background(), "p", json.RawMessage(testSchema), &got)
		assert.ErrorIs(t, err, llm.ErrBadAnswer)
	})

	var gotArgs []string
	var gotStdin string
	recordCall := func() llm.RunFunc {
		return func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			gotArgs, gotStdin = args, stdin
			return []byte(readFixture(t, "agy_success_schema.json")), nil, nil
		}
	}
	t.Run("when called with defaults, passes prompt via -p= and empty stdin", func(t *testing.T) {
		c := &llm.Client{Run: recordCall()}
		require.NoError(t, c.Ask(context.Background(), "--leading-dash prompt", nil, &answer{}))
		assert.Equal(t, append(append([]string{}, agyBaseArgs...), "-p=--leading-dash prompt"), gotArgs)
		assert.Empty(t, gotStdin)
	})
	t.Run("when a schema is given, passes --json-schema", func(t *testing.T) {
		c := &llm.Client{Run: recordCall()}
		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{}))
		assert.Equal(t, append(append([]string{}, agyBaseArgs...), "--json-schema", testSchema, "-p=p"), gotArgs)
	})
	t.Run("when a model is given, passes --model", func(t *testing.T) {
		c := &llm.Client{Model: "gemini-4-neon-high", Run: recordCall()}
		require.NoError(t, c.Ask(context.Background(), "p", nil, &answer{}))
		assert.Equal(t, append(append([]string{}, agyBaseArgs...), "--model", "gemini-4-neon-high", "-p=p"), gotArgs)
	})
}

// TestClientAskClaude covers:
// - when a schema is given, decodes structured_output
// - when no schema is given, decodes result text
// - when the envelope says is_error, returns ErrReportedFailure with the message
// - when the prompt is sent, passes it on stdin with isolation flags
// - when a schema and model are given, passes --json-schema and --model
func TestClientAskClaude(t *testing.T) {
	t.Run("when a schema is given, decodes structured_output", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLIClaude, Run: fixedRun(readFixture(t, "success_schema.json"), "", nil)}
		var got answer
		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &got))
		assert.Equal(t, answer{Word: "hello", N: 3}, got)
	})
	t.Run("when no schema is given, decodes result text", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLIClaude, Run: fixedRun(readFixture(t, "success_text.json"), "", nil)}
		var got answer
		require.NoError(t, c.Ask(context.Background(), "p", nil, &got))
		assert.Equal(t, answer{Word: "hello", N: 3}, got)
	})
	t.Run("when the envelope says is_error, returns ErrReportedFailure with the message", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLIClaude, Run: fixedRun(readFixture(t, "is_error.json"), "", exitError(t))}
		err := c.Ask(context.Background(), "p", nil, &answer{})
		require.ErrorIs(t, err, llm.ErrReportedFailure)
		assert.Contains(t, err.Error(), "selected model")
	})
	t.Run("when the prompt is sent, passes it on stdin with isolation flags", func(t *testing.T) {
		var gotArgs []string
		var gotStdin string
		c := &llm.Client{CLI: llm.CLIClaude, Run: func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			gotArgs, gotStdin = args, stdin
			return []byte(readFixture(t, "success_text.json")), nil, nil
		}}
		require.NoError(t, c.Ask(context.Background(), "long prompt", nil, &answer{}))
		assert.Equal(t, claudeIsolationArgs, gotArgs)
		assert.Equal(t, "long prompt", gotStdin)
	})
	t.Run("when a schema and model are given, passes --json-schema and --model", func(t *testing.T) {
		var gotArgs []string
		c := &llm.Client{CLI: llm.CLIClaude, Model: "haiku", Run: func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			gotArgs = args
			return []byte(readFixture(t, "success_schema.json")), nil, nil
		}}
		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{}))
		assert.Equal(t, append(append([]string{}, claudeIsolationArgs...), "--json-schema", testSchema, "--model", "haiku"), gotArgs)
	})
}

// TestClientAskCursor covers:
// - when a schema is given, sends the prompt on stdin with the instruction to answer only JSON that fits the schema, and decodes the result
// - when the model wraps the JSON in a code fence, takes the JSON out of it
// - when no schema is given, sends the prompt alone and decodes the result text
// - when called, runs the client's executable in ask mode, printing a JSON envelope, and passes --model only when the client has a model
// - when the envelope says is_error or a subtype other than success, returns ErrReportedFailure with the result
// - when a schema is given but the result is empty, returns ErrBadEnvelope
// - when the result is not the JSON out expects, returns ErrBadAnswer
// - when the command exits non-zero without an envelope, returns ErrCommandFailed with the stderr tail
func TestClientAskCursor(t *testing.T) {
	t.Run("when a schema is given, sends the prompt on stdin with the instruction to answer only JSON that fits the schema, and decodes the result", func(t *testing.T) {
		call := &cursorCall{}
		c := &llm.Client{CLI: llm.CLICursor, Run: cursorRun(readFixture(t, "cursor_success_usage.json"), call)}
		var got answer

		require.NoError(t, c.Ask(context.Background(), "grade this", json.RawMessage(testSchema), &got))

		assert.Equal(t, answer{Word: "hello", N: 3}, got)
		assert.Equal(t, "grade this"+cursorSchemaInstruction+testSchema, call.stdin)
		assert.NotContains(t, call.args, "--json-schema")
	})
	t.Run("when the model wraps the JSON in a code fence, takes the JSON out of it", func(t *testing.T) {
		for _, result := range []string{
			"```json\n{\"word\":\"hi\",\"n\":1}\n```",
			"```\n{\"word\":\"hi\",\"n\":1}\n```",
			"  ```{\"word\":\"hi\",\"n\":1}```\n",
			"{\"word\":\"hi\",\"n\":1}",
		} {
			c := &llm.Client{CLI: llm.CLICursor, Run: fixedRun(cursorResult(result), "", nil)}
			var got answer

			require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &got), result)

			assert.Equal(t, answer{Word: "hi", N: 1}, got, result)
		}
		c := &llm.Client{CLI: llm.CLICursor, Run: fixedRun(readFixture(t, "cursor_success_fenced.json"), "", nil)}
		var got answer
		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &got))
		assert.Equal(t, answer{Word: "hello", N: 3}, got)
	})
	t.Run("when no schema is given, sends the prompt alone and decodes the result text", func(t *testing.T) {
		call := &cursorCall{}
		c := &llm.Client{CLI: llm.CLICursor, Run: cursorRun(cursorResult("# proj\nbody"), call)}

		text, err := c.AskText(context.Background(), "write the notes")

		require.NoError(t, err)
		assert.Equal(t, "# proj\nbody", text)
		assert.Equal(t, "write the notes", call.stdin)
	})
	t.Run("when called, runs the client's executable in ask mode, printing a JSON envelope, and passes --model only when the client has a model", func(t *testing.T) {
		plain, withModel := &cursorCall{}, &cursorCall{}
		c := &llm.Client{CLI: llm.CLICursor, Bin: "/opt/cursor-wrapper", Run: cursorRun(cursorResult("ok"), plain)}
		modelClient := &llm.Client{CLI: llm.CLICursor, Model: "sonnet-4", Run: cursorRun(cursorResult("ok"), withModel)}

		_, err := c.AskText(context.Background(), "p")
		require.NoError(t, err)
		_, err = modelClient.AskText(context.Background(), "p")
		require.NoError(t, err)

		assert.Equal(t, "/opt/cursor-wrapper", plain.bin)
		assert.Equal(t, cursorArgs, plain.args)
		assert.Equal(t, append(append([]string{}, cursorArgs...), "--model", "sonnet-4"), withModel.args)
	})
	t.Run("when the envelope says is_error or a subtype other than success, returns ErrReportedFailure with the result", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICursor, Run: fixedRun(readFixture(t, "cursor_error.json"), "", exitError(t))}
		err := c.Ask(context.Background(), "p", nil, &answer{})
		require.ErrorIs(t, err, llm.ErrReportedFailure)
		assert.Contains(t, err.Error(), "Model not available")

		subtype := &llm.Client{CLI: llm.CLICursor, Run: fixedRun(`{"type":"result","subtype":"error_max_turns","is_error":false,"result":""}`, "", nil)}
		_, err = subtype.AskText(context.Background(), "p")
		require.ErrorIs(t, err, llm.ErrReportedFailure)
		assert.Contains(t, err.Error(), "error_max_turns")
	})
	t.Run("when a schema is given but the result is empty, returns ErrBadEnvelope", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICursor, Run: fixedRun(cursorResult("  "), "", nil)}

		assert.ErrorIs(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{}), llm.ErrBadEnvelope)
	})
	t.Run("when the result is not the JSON out expects, returns ErrBadAnswer", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICursor, Run: fixedRun(cursorResult("Here is the JSON: {}"), "", nil)}

		assert.ErrorIs(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{}), llm.ErrBadAnswer)
	})
	t.Run("when the command exits non-zero without an envelope, returns ErrCommandFailed with the stderr tail", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICursor, Run: fixedRun("", "Error: not logged in", exitError(t))}

		err := c.Ask(context.Background(), "p", nil, &answer{})

		require.ErrorIs(t, err, llm.ErrCommandFailed)
		assert.Contains(t, err.Error(), "not logged in")
	})
}

// TestClientAskText covers:
// - when agy succeeds, returns response text without --json-schema
// - when agy fails, returns ErrReportedFailure
// - when claude succeeds, returns result text without --json-schema
func TestClientAskText(t *testing.T) {
	t.Run("when agy succeeds, returns response text without --json-schema", func(t *testing.T) {
		var gotArgs []string
		c := &llm.Client{Run: func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			gotArgs = args
			return []byte(`{"status":"SUCCESS","response":"<h1>proj</h1>"}`), nil, nil
		}}

		text, err := c.AskText(context.Background(), "p")

		require.NoError(t, err)
		assert.Equal(t, "<h1>proj</h1>", text)
		assert.NotContains(t, gotArgs, "--json-schema")
	})
	t.Run("when agy fails, returns ErrReportedFailure", func(t *testing.T) {
		c := &llm.Client{Run: fixedRun(readFixture(t, "agy_error.json"), "", exitError(t))}

		_, err := c.AskText(context.Background(), "p")

		assert.ErrorIs(t, err, llm.ErrReportedFailure)
	})
	t.Run("when claude succeeds, returns result text without --json-schema", func(t *testing.T) {
		var gotArgs []string
		c := &llm.Client{CLI: llm.CLIClaude, Run: func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			gotArgs = args
			return []byte(`{"type":"result","is_error":false,"result":"# proj\nbody"}`), nil, nil
		}}

		text, err := c.AskText(context.Background(), "p")

		require.NoError(t, err)
		assert.Equal(t, "# proj\nbody", text)
		assert.NotContains(t, gotArgs, "--json-schema")
	})
}

// TestClientWithTimeout covers:
// - when called, returns a copy with the timeout and the same cli, bin, model and run, and leaves the client as it was
// - when a copy's call runs past its timeout, returns ErrTimeout
func TestClientWithTimeout(t *testing.T) {
	t.Run("when called, returns a copy with the timeout and the same cli, bin, model and run, and leaves the client as it was", func(t *testing.T) {
		var gotArgs []string
		base := &llm.Client{CLI: llm.CLIAgy, Bin: "agy", Model: "gemini-4-neon-high", Timeout: time.Minute, Run: func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			gotArgs = args
			return []byte(`{"status":"SUCCESS","response":"ok"}`), nil, nil
		}}

		clone := base.WithTimeout(10 * time.Minute)

		assert.Equal(t, 10*time.Minute, clone.Timeout)
		assert.Equal(t, llm.CLIAgy, clone.CLI)
		assert.Equal(t, "agy", clone.Bin)
		assert.Equal(t, time.Minute, base.Timeout)
		_, err := clone.AskText(context.Background(), "p")
		require.NoError(t, err)
		assert.Contains(t, gotArgs, "gemini-4-neon-high")
	})
	t.Run("when a copy's call runs past its timeout, returns ErrTimeout", func(t *testing.T) {
		base := &llm.Client{Timeout: time.Hour, Run: func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			<-ctx.Done()
			return nil, nil, ctx.Err()
		}}

		_, err := base.WithTimeout(10*time.Millisecond).AskText(context.Background(), "p")

		assert.ErrorIs(t, err, llm.ErrTimeout)
	})
}

// TestClientAskCodex covers:
// - when a schema is given, writes it to the --output-schema file and decodes the last message
// - when no schema is given, decodes the last message text
// - when called, passes the prompt on stdin with one-shot flags
// - when a model is given, passes --model
// - when the call ends, removes the schema and last message files
// - when the command exits non-zero, returns ErrCommandFailed with the stderr tail
// - when the last message file is missing, returns ErrBadEnvelope
// - when the last message is empty, returns ErrBadEnvelope
// - when the last message does not match out, returns ErrBadAnswer
// - when the context deadline passes, returns ErrTimeout
func TestClientAskCodex(t *testing.T) {
	t.Run("when a schema is given, writes it to the --output-schema file and decodes the last message", func(t *testing.T) {
		var call codexCall
		c := &llm.Client{CLI: llm.CLICodex, Run: codexRun(`{"word":"hello","n":3}`, &call)}
		var got answer

		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &got))

		assert.Equal(t, answer{Word: "hello", N: 3}, got)
		assert.Equal(t, testSchema, call.schema)
	})
	t.Run("when no schema is given, decodes the last message text", func(t *testing.T) {
		var call codexCall
		c := &llm.Client{CLI: llm.CLICodex, Run: codexRun("{\"word\":\"hello\",\"n\":3}\n", &call)}
		var got answer

		require.NoError(t, c.Ask(context.Background(), "p", nil, &got))

		assert.Equal(t, answer{Word: "hello", N: 3}, got)
		assert.NotContains(t, call.args, "--output-schema")
	})
	t.Run("when called, passes the prompt on stdin with one-shot flags", func(t *testing.T) {
		var call codexCall
		c := &llm.Client{CLI: llm.CLICodex, Run: codexRun("ok", &call)}

		_, err := c.AskText(context.Background(), "--leading-dash prompt")

		require.NoError(t, err)
		assert.Equal(t, codexArgs(flagValue(call.args, "--output-last-message")), call.args)
		assert.Equal(t, "--leading-dash prompt", call.stdin)
	})
	t.Run("when a model is given, passes --model", func(t *testing.T) {
		var call codexCall
		c := &llm.Client{CLI: llm.CLICodex, Model: "gpt-test", Run: codexRun(`{"word":"hello","n":3}`, &call)}

		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{}))

		want := codexArgs(flagValue(call.args, "--output-last-message"),
			"--output-schema", flagValue(call.args, "--output-schema"), "--model", "gpt-test")
		assert.Equal(t, want, call.args)
	})
	t.Run("when the call ends, removes the schema and last message files", func(t *testing.T) {
		var call codexCall
		c := &llm.Client{CLI: llm.CLICodex, Run: codexRun(`{"word":"hello","n":3}`, &call)}

		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{}))

		assert.NoFileExists(t, flagValue(call.args, "--output-schema"))
		assert.NoFileExists(t, flagValue(call.args, "--output-last-message"))
	})
	t.Run("when the command exits non-zero, returns ErrCommandFailed with the stderr tail", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICodex, Run: fixedRun("", "ERROR: unexpected status 401 Unauthorized", exitError(t))}

		_, err := c.AskText(context.Background(), "p")

		require.ErrorIs(t, err, llm.ErrCommandFailed)
		assert.Contains(t, err.Error(), "401 Unauthorized")
	})
	t.Run("when the last message file is missing, returns ErrBadEnvelope", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICodex, Run: fixedRun("", "", nil)}

		_, err := c.AskText(context.Background(), "p")

		assert.ErrorIs(t, err, llm.ErrBadEnvelope)
	})
	t.Run("when the last message is empty, returns ErrBadEnvelope", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICodex, Run: codexRun(" \n", &codexCall{})}

		_, err := c.AskText(context.Background(), "p")

		assert.ErrorIs(t, err, llm.ErrBadEnvelope)
	})
	t.Run("when the last message does not match out, returns ErrBadAnswer", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICodex, Run: codexRun("not json", &codexCall{})}

		err := c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{})

		assert.ErrorIs(t, err, llm.ErrBadAnswer)
	})
	t.Run("when the context deadline passes, returns ErrTimeout", func(t *testing.T) {
		c := &llm.Client{CLI: llm.CLICodex, Timeout: 10 * time.Millisecond, Run: func(ctx context.Context, bin string, args []string, stdin string) ([]byte, []byte, error) {
			<-ctx.Done()
			return nil, nil, ctx.Err()
		}}

		_, err := c.AskText(context.Background(), "p")

		assert.ErrorIs(t, err, llm.ErrTimeout)
	})
}

// TestOpenAIClient covers:
// - when a schema is given, posts the model, the prompt and a strict json_schema response_format with the bearer key, and decodes the content
// - when asked for text, posts no response_format and returns the content
// - when the base url ends with a slash, posts to chat/completions under it
// - when no base url or key variable is set, posts to the default base url with the key from OPENAI_API_KEY
// - when the endpoint returns a non-2xx status, returns ErrRequestFailed with the status and body
// - when the key variable is empty, returns ErrMissingAPIKey naming the variable and no key value
// - when the content does not match out, returns ErrBadAnswer
// - when the response has no choices, returns ErrBadEnvelope
// - when the call runs past its timeout, returns ErrTimeout
func TestOpenAIClient(t *testing.T) {
	env := fixedEnv(map[string]string{"TEST_LLM_KEY": "test-key"})

	t.Run("when a schema is given, posts the model, the prompt and a strict json_schema response_format with the bearer key, and decodes the content", func(t *testing.T) {
		server, calls := chatServer(t, http.StatusOK, chatBody(`{"word":"hello","n":3}`))
		c := &llm.OpenAIClient{BaseURL: server.URL + "/v1", Model: "gpt-test", APIKeyEnv: "TEST_LLM_KEY", Getenv: env, HTTPClient: server.Client()}
		var got answer

		require.NoError(t, c.Ask(context.Background(), "p", json.RawMessage(testSchema), &got))

		assert.Equal(t, answer{Word: "hello", N: 3}, got)
		call := <-calls
		assert.Equal(t, "/v1/chat/completions", call.path)
		assert.Equal(t, "Bearer test-key", call.auth)
		assert.JSONEq(t, `{
			"model": "gpt-test",
			"messages": [{"role": "user", "content": "p"}],
			"response_format": {"type": "json_schema", "json_schema": {"name": "answer", "schema": {"type": "object"}, "strict": true}}
		}`, call.body)
	})
	t.Run("when asked for text, posts no response_format and returns the content", func(t *testing.T) {
		server, calls := chatServer(t, http.StatusOK, chatBody("# proj\nbody"))
		c := &llm.OpenAIClient{BaseURL: server.URL, Model: "gpt-test", APIKeyEnv: "TEST_LLM_KEY", Getenv: env, HTTPClient: server.Client()}

		text, err := c.AskText(context.Background(), "p")

		require.NoError(t, err)
		assert.Equal(t, "# proj\nbody", text)
		assert.JSONEq(t, `{"model": "gpt-test", "messages": [{"role": "user", "content": "p"}]}`, (<-calls).body)
	})
	t.Run("when the base url ends with a slash, posts to chat/completions under it", func(t *testing.T) {
		server, calls := chatServer(t, http.StatusOK, chatBody("ok"))
		c := &llm.OpenAIClient{BaseURL: server.URL + "/v1/", Model: "gpt-test", APIKeyEnv: "TEST_LLM_KEY", Getenv: env, HTTPClient: server.Client()}

		_, err := c.AskText(context.Background(), "p")

		require.NoError(t, err)
		assert.Equal(t, "/v1/chat/completions", (<-calls).path)
	})
	t.Run("when no base url or key variable is set, posts to the default base url with the key from OPENAI_API_KEY", func(t *testing.T) {
		var gotURL, gotAuth string
		transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			gotURL, gotAuth = r.URL.String(), r.Header.Get("Authorization")
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(chatBody("ok")))}, nil
		})
		c := &llm.OpenAIClient{Model: "gpt-test", Getenv: fixedEnv(map[string]string{"OPENAI_API_KEY": "default-key"}), HTTPClient: &http.Client{Transport: transport}}

		_, err := c.AskText(context.Background(), "p")

		require.NoError(t, err)
		assert.Equal(t, llm.DefaultOpenAIBaseURL+"/chat/completions", gotURL)
		assert.Equal(t, "Bearer default-key", gotAuth)
	})
	t.Run("when the endpoint returns a non-2xx status, returns ErrRequestFailed with the status and body", func(t *testing.T) {
		server, _ := chatServer(t, http.StatusTooManyRequests, `{"error":{"message":"rate limited"}}`)
		c := &llm.OpenAIClient{BaseURL: server.URL, Model: "gpt-test", APIKeyEnv: "TEST_LLM_KEY", Getenv: env, HTTPClient: server.Client()}

		_, err := c.AskText(context.Background(), "p")

		require.ErrorIs(t, err, llm.ErrRequestFailed)
		assert.Contains(t, err.Error(), "429")
		assert.Contains(t, err.Error(), "rate limited")
		assert.NotContains(t, err.Error(), "test-key")
	})
	t.Run("when the key variable is empty, returns ErrMissingAPIKey naming the variable and no key value", func(t *testing.T) {
		c := &llm.OpenAIClient{Model: "gpt-test", APIKeyEnv: "MISSING_LLM_KEY", Getenv: fixedEnv(map[string]string{"OPENAI_API_KEY": "sk-should-not-leak"})}

		_, err := c.AskText(context.Background(), "p")

		require.ErrorIs(t, err, llm.ErrMissingAPIKey)
		assert.Contains(t, err.Error(), "MISSING_LLM_KEY")
		assert.NotContains(t, err.Error(), "sk-should-not-leak")
	})
	t.Run("when the content does not match out, returns ErrBadAnswer", func(t *testing.T) {
		server, _ := chatServer(t, http.StatusOK, chatBody("not json"))
		c := &llm.OpenAIClient{BaseURL: server.URL, Model: "gpt-test", APIKeyEnv: "TEST_LLM_KEY", Getenv: env, HTTPClient: server.Client()}

		err := c.Ask(context.Background(), "p", json.RawMessage(testSchema), &answer{})

		assert.ErrorIs(t, err, llm.ErrBadAnswer)
	})
	t.Run("when the response has no choices, returns ErrBadEnvelope", func(t *testing.T) {
		server, _ := chatServer(t, http.StatusOK, `{"choices":[]}`)
		c := &llm.OpenAIClient{BaseURL: server.URL, Model: "gpt-test", APIKeyEnv: "TEST_LLM_KEY", Getenv: env, HTTPClient: server.Client()}

		_, err := c.AskText(context.Background(), "p")

		assert.ErrorIs(t, err, llm.ErrBadEnvelope)
	})
	t.Run("when the call runs past its timeout, returns ErrTimeout", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-release
		}))
		t.Cleanup(server.Close)
		t.Cleanup(func() { close(release) })
		c := &llm.OpenAIClient{BaseURL: server.URL, Model: "gpt-test", APIKeyEnv: "TEST_LLM_KEY", Getenv: env, HTTPClient: server.Client()}

		_, err := c.WithTimeout(10*time.Millisecond).AskText(context.Background(), "p")

		assert.ErrorIs(t, err, llm.ErrTimeout)
	})
}
