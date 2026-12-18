package hubclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	// SyncTimeout is how long a report may take, with the hub storing what it got.
	SyncTimeout     = 30 * time.Second
	shortTimeout    = 10 * time.Second
	errorBodyBytes  = 500
	healthPath      = "/api/node/health"
	syncPath        = "/api/node/sync"
	ackPathTemplate = "/api/node/commands/%d/ack"
)

var (
	ErrBadHubURL    = errors.New("the hub URL must be an http or https URL")
	ErrUnauthorized = errors.New("the hub refused the node token; copy the token kow node token prints on the hub")
)

// Client talks to the node API of the kow run a node reports to.
type Client struct {
	BaseURL *url.URL
	Token   string
	HTTP    *http.Client
}

func New(hubURL, token string) (*Client, error) {
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(hubURL), "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("%w: %q", ErrBadHubURL, hubURL)
	}
	return &Client{BaseURL: base, Token: token, HTTP: &http.Client{}}, nil
}

func (c *Client) Health(ctx context.Context) error {
	return c.call(ctx, http.MethodGet, healthPath, nil, nil, shortTimeout)
}

func (c *Client) Sync(ctx context.Context, report *model.NodeReport) (*model.NodeSyncAnswer, error) {
	var answer syncAnswer
	if err := c.call(ctx, http.MethodPost, syncPath, toSyncRequest(report), &answer, SyncTimeout); err != nil {
		return nil, err
	}
	return &model.NodeSyncAnswer{
		SyncedMessages: answer.SyncedMessages,
		Commands: xslices.Map(answer.Commands, func(command commandJSON) *model.NodeCommand {
			return &model.NodeCommand{
				ID:        command.ID,
				NodeID:    report.NodeID,
				Kind:      model.NodeCommandKind(command.Kind),
				SessionID: command.SessionID,
				Status:    model.NodeCommandPending,
			}
		}),
	}, nil
}

// Ack returns model.ErrNodeCommandFinished when the hub already has the command's result.
func (c *Client) Ack(ctx context.Context, commandID int64, result *model.NodeCommandResult) error {
	body := ackRequest{NodeID: result.NodeID, OK: result.OK, Acted: result.Acted, Error: result.Error}
	err := c.call(ctx, http.MethodPost, fmt.Sprintf(ackPathTemplate, commandID), body, nil, shortTimeout)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusConflict {
		return fmt.Errorf("%w: %w", model.ErrNodeCommandFinished, err)
	}
	return err
}

type statusError struct {
	code int
	body string
}

func (e *statusError) Error() string {
	return "the hub answered " + strconv.Itoa(e.code) + prefixed(e.body)
}

func (c *Client) call(ctx context.Context, method, path string, body, out any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request to the hub: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.BaseURL.JoinPath(path).String(), reader)
	if err != nil {
		return fmt.Errorf("build request to the hub: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if response.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(response.Body, errorBodyBytes))
		return fmt.Errorf("%s %s: %w", method, path, &statusError{code: response.StatusCode, body: strings.TrimSpace(string(data))})
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return fmt.Errorf("read answer of %s %s: %w", method, path, err)
	}
	return nil
}

func prefixed(detail string) string {
	if detail == "" {
		return ""
	}
	return ": " + detail
}

// The request and answer bodies below are the node API's, which the hub's node server reads and writes.

type syncRequest struct {
	NodeID               string                       `json:"nodeId"`
	Hostname             string                       `json:"hostname"`
	BotmuxVersion        string                       `json:"botmuxVersion"`
	UnreachableBotAppIDs []string                     `json:"unreachableBotAppIds"`
	Sessions             []*sessionJSON               `json:"sessions"`
	Messages             map[string]*model.Transcript `json:"messages"`
}

type sessionJSON struct {
	ID               string      `json:"id"`
	CLI              string      `json:"cli"`
	BotAppID         string      `json:"botAppId"`
	BotName          string      `json:"botName"`
	ChatID           string      `json:"chatId"`
	ChatType         string      `json:"chatType"`
	ThreadID         string      `json:"threadId,omitempty"`
	RootMessageID    string      `json:"rootMessageId,omitempty"`
	HeadlessID       string      `json:"headlessId,omitempty"`
	Title            string      `json:"title,omitempty"`
	Link             string      `json:"link,omitempty"`
	WorkingDirectory string      `json:"workingDirectory"`
	Liveness         string      `json:"liveness"`
	Closed           bool        `json:"closed"`
	LastActivityAt   time.Time   `json:"lastActivityAt,omitzero"`
	Task             model.Task  `json:"task"`
	SpawnedAt        time.Time   `json:"spawnedAt,omitzero"`
	TokenUsage       *tokensJSON `json:"tokenUsage,omitempty"`
}

type tokensJSON struct {
	Model             string            `json:"model"`
	InputTokens       int64             `json:"inputTokens"`
	OutputTokens      int64             `json:"outputTokens"`
	CacheReadTokens   int64             `json:"cacheReadTokens"`
	CacheCreateTokens int64             `json:"cacheCreateTokens"`
	Turns             int64             `json:"turns"`
	Models            []modelTokensJSON `json:"models,omitempty"`
}

type modelTokensJSON struct {
	Model             string `json:"model"`
	InputTokens       int64  `json:"inputTokens"`
	OutputTokens      int64  `json:"outputTokens"`
	CacheReadTokens   int64  `json:"cacheReadTokens"`
	CacheCreateTokens int64  `json:"cacheCreateTokens"`
}

type syncAnswer struct {
	OK             bool          `json:"ok"`
	SyncedMessages int           `json:"syncedMessages"`
	Commands       []commandJSON `json:"commands"`
}

type commandJSON struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	SessionID string `json:"sessionId"`
}

type ackRequest struct {
	NodeID string `json:"nodeId"`
	OK     bool   `json:"ok"`
	Acted  bool   `json:"acted"`
	Error  string `json:"error"`
}

func toSyncRequest(report *model.NodeReport) *syncRequest {
	return &syncRequest{
		NodeID:               report.NodeID,
		Hostname:             report.Hostname,
		BotmuxVersion:        report.BotmuxVersion,
		UnreachableBotAppIDs: append([]string{}, report.UnreachableBotAppIDs...),
		Sessions:             xslices.Map(report.Sessions, toSessionJSON),
		Messages:             report.Transcripts,
	}
}

func toSessionJSON(session *model.Session) *sessionJSON {
	return &sessionJSON{
		ID:               session.ID,
		CLI:              session.CLI,
		BotAppID:         session.BotAppID,
		BotName:          session.BotName,
		ChatID:           session.ChatID,
		ChatType:         session.ChatType,
		ThreadID:         session.ThreadID,
		RootMessageID:    session.RootMessageID,
		HeadlessID:       session.HeadlessID,
		Title:            session.Title,
		Link:             session.Link,
		WorkingDirectory: session.WorkingDirectory,
		Liveness:         session.Liveness,
		Closed:           session.Closed,
		LastActivityAt:   session.LastActivityAt,
		Task:             session.Task,
		SpawnedAt:        session.SpawnedAt,
		TokenUsage:       toTokensJSON(session.TokenUsage),
	}
}

func toTokensJSON(usage *model.SessionTokenUsage) *tokensJSON {
	if usage == nil {
		return nil
	}
	tokens := &tokensJSON{
		Model:             usage.Model,
		InputTokens:       usage.Totals.Input,
		OutputTokens:      usage.Totals.Output,
		CacheReadTokens:   usage.Totals.CacheRead,
		CacheCreateTokens: usage.Totals.CacheCreate,
		Turns:             usage.Turns,
	}
	for _, count := range usage.ByModel {
		tokens.Models = append(tokens.Models, modelTokensJSON{
			Model:             count.Model,
			InputTokens:       count.Tokens.Input,
			OutputTokens:      count.Tokens.Output,
			CacheReadTokens:   count.Tokens.CacheRead,
			CacheCreateTokens: count.Tokens.CacheCreate,
		})
	}
	return tokens
}
