package llm

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	DefaultOpenAIBaseURL   = "https://api.openai.com/v1"
	DefaultOpenAIAPIKeyEnv = "OPENAI_API_KEY"

	errorBodyBytes = 500
)

type OpenAIClient struct {
	BaseURL    string
	Model      string
	APIKeyEnv  string
	Timeout    time.Duration
	HTTPClient *http.Client
	Getenv     func(string) string
	// Observer learns of each call once it ended; nil tells no one.
	Observer CallObserver
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type       string           `json:"type"`
	JSONSchema jsonSchemaFormat `json:"json_schema"`
}

type jsonSchemaFormat struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
	Strict bool            `json:"strict"`
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Usage *openAIUsage `json:"usage"`
}

func (c *OpenAIClient) WithTimeout(timeout time.Duration) *OpenAIClient {
	clone := *c
	clone.Timeout = timeout
	return &clone
}

func (c *OpenAIClient) Ask(ctx context.Context, prompt string, schema json.RawMessage, out any) error {
	call := startCall(c.Observer, CLIOpenAI, c.Model, prompt)
	env, err := c.call(ctx, prompt, schema)
	if err == nil {
		err = decodeAnswer([]byte(env.text), out)
	}
	call.end(ctx, env, err)
	return err
}

func (c *OpenAIClient) AskText(ctx context.Context, prompt string) (string, error) {
	call := startCall(c.Observer, CLIOpenAI, c.Model, prompt)
	env, err := c.call(ctx, prompt, nil)
	call.end(ctx, env, err)
	if err != nil {
		return "", err
	}
	return env.text, nil
}

// call returns the answer's content and usage; it returns the usage also when the answer has no content.
func (c *OpenAIClient) call(ctx context.Context, prompt string, schema json.RawMessage) (*parsedEnvelope, error) {
	keyEnv := cmp.Or(c.APIKeyEnv, DefaultOpenAIAPIKeyEnv)
	getenv := c.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	key := strings.TrimSpace(getenv(keyEnv))
	if key == "" {
		return nil, fmt.Errorf("%w: environment variable %s is empty", ErrMissingAPIKey, keyEnv)
	}
	body, err := json.Marshal(newChatRequest(c.Model, prompt, schema))
	if err != nil {
		return nil, fmt.Errorf("encode chat request: %w", err)
	}
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	url := strings.TrimRight(cmp.Or(c.BaseURL, DefaultOpenAIBaseURL), "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRequestFailed, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, c.requestError(ctx, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, c.requestError(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%w: status %d: %s", ErrRequestFailed, resp.StatusCode, head(respBody, errorBodyBytes))
	}
	var parsed chatResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadEnvelope, err)
	}
	env := &parsedEnvelope{usage: parsed.Usage.toUsage(parsed.Model)}
	if len(parsed.Choices) == 0 {
		return env, fmt.Errorf("%w: no choices", ErrBadEnvelope)
	}
	env.text = parsed.Choices[0].Message.Content
	return env, nil
}

func (c *OpenAIClient) requestError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w after %s", ErrTimeout, c.Timeout)
	}
	return fmt.Errorf("%w: %v", ErrRequestFailed, err)
}

func newChatRequest(model, prompt string, schema json.RawMessage) chatRequest {
	req := chatRequest{Model: model, Messages: []chatMessage{{Role: "user", Content: prompt}}}
	if len(schema) > 0 {
		req.ResponseFormat = &responseFormat{
			Type:       "json_schema",
			JSONSchema: jsonSchemaFormat{Name: "answer", Schema: schema, Strict: true},
		}
	}
	return req
}

func head(b []byte, n int) string {
	b = bytes.TrimSpace(b)
	return string(b[:min(len(b), n)])
}
