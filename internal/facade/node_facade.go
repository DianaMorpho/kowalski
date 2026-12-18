package facade

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/service"
)

var errBadCommandID = errors.New("command id is not a number")

// NodeSyncInput is the body of POST /api/node/sync: what a kow node saw of its machine's botmux in one round.
type NodeSyncInput struct {
	NodeID               string                       `json:"nodeId"`
	Hostname             string                       `json:"hostname"`
	BotmuxVersion        string                       `json:"botmuxVersion"`
	UnreachableBotAppIDs []string                     `json:"unreachableBotAppIds"`
	Sessions             []*NodeSessionInput          `json:"sessions"`
	Messages             map[string]*model.Transcript `json:"messages"`
}

type NodeSessionInput struct {
	ID               string           `json:"id"`
	CLI              string           `json:"cli"`
	BotAppID         string           `json:"botAppId"`
	BotName          string           `json:"botName"`
	ChatID           string           `json:"chatId"`
	ChatType         string           `json:"chatType"`
	ThreadID         string           `json:"threadId"`
	RootMessageID    string           `json:"rootMessageId"`
	HeadlessID       string           `json:"headlessId"`
	Title            string           `json:"title"`
	Link             string           `json:"link"`
	WorkingDirectory string           `json:"workingDirectory"`
	Liveness         string           `json:"liveness"`
	Closed           bool             `json:"closed"`
	LastActivityAt   time.Time        `json:"lastActivityAt"`
	Task             model.Task       `json:"task"`
	SpawnedAt        time.Time        `json:"spawnedAt"`
	TokenUsage       *NodeTokensInput `json:"tokenUsage"`
}

// NodeTokensInput is what botmux counts a session used since it began, in botmux's own words.
type NodeTokensInput struct {
	Model             string                 `json:"model"`
	InputTokens       int64                  `json:"inputTokens"`
	OutputTokens      int64                  `json:"outputTokens"`
	CacheReadTokens   int64                  `json:"cacheReadTokens"`
	CacheCreateTokens int64                  `json:"cacheCreateTokens"`
	Turns             int64                  `json:"turns"`
	Models            []NodeModelTokensInput `json:"models"`
}

type NodeModelTokensInput struct {
	Model             string `json:"model"`
	InputTokens       int64  `json:"inputTokens"`
	OutputTokens      int64  `json:"outputTokens"`
	CacheReadTokens   int64  `json:"cacheReadTokens"`
	CacheCreateTokens int64  `json:"cacheCreateTokens"`
}

type NodeCommandView struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	SessionID string `json:"sessionId"`
}

type NodeSyncView struct {
	OK             bool               `json:"ok"`
	SyncedMessages int                `json:"syncedMessages"`
	ClaimedTasks   int                `json:"claimedTasks"`
	Commands       []*NodeCommandView `json:"commands"`
}

// NodeAckInput is the body of POST /api/node/commands/{id}/ack.
type NodeAckInput struct {
	NodeID string `json:"nodeId"`
	OK     bool   `json:"ok"`
	Acted  bool   `json:"acted"`
	Error  string `json:"error"`
}

type NodeAckView struct {
	OK      bool             `json:"ok"`
	Command *NodeCommandView `json:"command"`
	Status  string           `json:"status"`
	Acted   bool             `json:"acted"`
}

type NodeView struct {
	NodeID        string    `json:"nodeId"`
	Hostname      string    `json:"hostname"`
	BotmuxVersion string    `json:"botmuxVersion,omitempty"`
	Online        bool      `json:"online"`
	LastSeenAt    time.Time `json:"lastSeenAt"`
	LastError     string    `json:"lastError,omitempty"`
	SessionCount  int       `json:"sessionCount"`
	BotNames      []string  `json:"botNames"`
}

type NodeFacade struct {
	NodeService service.NodeService
}

func (f *NodeFacade) Sync(ctx context.Context, input *NodeSyncInput) (*NodeSyncView, error) {
	result, err := f.NodeService.Sync(ctx, input.report())
	if err != nil {
		return nil, err
	}
	return &NodeSyncView{
		OK:             true,
		SyncedMessages: result.SyncedMessages,
		ClaimedTasks:   len(result.ClaimedThreads),
		Commands:       xslices.Map(result.Commands, toNodeCommandView),
	}, nil
}

func (f *NodeFacade) AckCommand(ctx context.Context, commandID string, input *NodeAckInput) (*NodeAckView, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(commandID), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", errBadCommandID, commandID)
	}
	command, err := f.NodeService.AckCommand(ctx, id, &model.NodeCommandResult{
		NodeID: strings.TrimSpace(input.NodeID),
		OK:     input.OK,
		Acted:  input.Acted,
		Error:  input.Error,
	})
	if err != nil {
		return nil, err
	}
	return &NodeAckView{OK: true, Command: toNodeCommandView(command), Status: string(command.Status), Acted: command.Acted}, nil
}

func (f *NodeFacade) ListNodes(ctx context.Context) ([]*NodeView, error) {
	nodes, err := f.NodeService.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	return xslices.Map(nodes, ToNodeView), nil
}

func ToNodeView(status *model.NodeStatus) *NodeView {
	node := status.Node
	return &NodeView{
		NodeID:        node.ID,
		Hostname:      node.Hostname,
		BotmuxVersion: node.BotmuxVersion,
		Online:        status.Online,
		LastSeenAt:    node.LastSeenAt,
		LastError:     node.LastError,
		SessionCount:  status.Sessions,
		BotNames: xslices.FilterMap(node.Bots, func(bot model.NodeBot) (string, bool) {
			return bot.Name, bot.Name != ""
		}),
	}
}

func toNodeCommandView(command *model.NodeCommand) *NodeCommandView {
	return &NodeCommandView{ID: command.ID, Kind: string(command.Kind), SessionID: command.SessionID}
}

func (input *NodeSyncInput) report() *model.NodeReport {
	return &model.NodeReport{
		NodeID:               strings.TrimSpace(input.NodeID),
		Hostname:             strings.TrimSpace(input.Hostname),
		BotmuxVersion:        strings.TrimSpace(input.BotmuxVersion),
		UnreachableBotAppIDs: append([]string{}, input.UnreachableBotAppIDs...),
		Sessions:             xslices.Map(input.Sessions, (*NodeSessionInput).session),
		Transcripts:          maps.Clone(input.Messages),
	}
}

// session keeps a session the input left out as nil, which the report refuses.
func (input *NodeSessionInput) session() *model.Session {
	if input == nil {
		return nil
	}
	return &model.Session{
		ID:               strings.TrimSpace(input.ID),
		CLI:              input.CLI,
		BotAppID:         input.BotAppID,
		BotName:          input.BotName,
		ChatID:           input.ChatID,
		ChatType:         input.ChatType,
		ThreadID:         input.ThreadID,
		RootMessageID:    input.RootMessageID,
		HeadlessID:       input.HeadlessID,
		Title:            input.Title,
		Link:             input.Link,
		WorkingDirectory: input.WorkingDirectory,
		Liveness:         input.Liveness,
		Closed:           input.Closed,
		LastActivityAt:   input.LastActivityAt,
		Task:             input.Task,
		SpawnedAt:        input.SpawnedAt,
		TokenUsage:       input.TokenUsage.usage(),
	}
}

func (input *NodeTokensInput) usage() *model.SessionTokenUsage {
	if input == nil {
		return nil
	}
	usage := &model.SessionTokenUsage{
		Model:  input.Model,
		Totals: model.TokenCounts{Input: input.InputTokens, Output: input.OutputTokens, CacheRead: input.CacheReadTokens, CacheCreate: input.CacheCreateTokens},
		Turns:  input.Turns,
	}
	for _, count := range input.Models {
		usage.ByModel = append(usage.ByModel, model.ModelTokens{
			Model:  count.Model,
			Tokens: model.TokenCounts{Input: count.InputTokens, Output: count.OutputTokens, CacheRead: count.CacheReadTokens, CacheCreate: count.CacheCreateTokens},
		})
	}
	return usage
}

// NodeRoundView is what one round of a kow node did.
type NodeRoundView struct {
	Sessions       int                     `json:"sessions"`
	SentMessages   int                     `json:"sentMessages"`
	SyncedMessages int                     `json:"syncedMessages"`
	TokenReads     int                     `json:"tokenReads"`
	Commands       []*NodeCommandResultRow `json:"commands"`
	Errors         []string                `json:"errors"`
	Summary        string                  `json:"summary"`
}

type NodeCommandResultRow struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	SessionID string `json:"sessionId"`
	Status    string `json:"status"`
	Acted     bool   `json:"acted"`
	Error     string `json:"error,omitempty"`
}

type NodeAgentFacade struct {
	NodeAgentService service.NodeAgentService
}

func (f *NodeAgentFacade) CheckHub(ctx context.Context) error {
	return f.NodeAgentService.CheckHub(ctx)
}

// RunRound returns what the round did also when it failed, such as the sessions it read before the hub refused the
// report.
func (f *NodeAgentFacade) RunRound(ctx context.Context) (*NodeRoundView, error) {
	round, err := f.NodeAgentService.RunRound(ctx)
	if round == nil {
		return nil, err
	}
	view := &NodeRoundView{
		Sessions:       round.Sessions,
		SentMessages:   round.SentMessages,
		SyncedMessages: round.SyncedMessages,
		TokenReads:     round.TokenReads,
		Commands: xslices.Map(round.Commands, func(command *model.NodeCommand) *NodeCommandResultRow {
			return &NodeCommandResultRow{
				ID: command.ID, Kind: string(command.Kind), SessionID: command.SessionID, Status: string(command.Status), Acted: command.Acted, Error: command.Error,
			}
		}),
		Errors: xslices.Map(round.Errors, func(err error) string { return err.Error() }),
	}
	view.Summary = fmt.Sprintf("node round: %d sessions, %d messages sent, %d new on the hub, %d token reads, %d commands, %d errors",
		view.Sessions, view.SentMessages, view.SyncedMessages, view.TokenReads, len(view.Commands), len(view.Errors))
	return view, err
}
