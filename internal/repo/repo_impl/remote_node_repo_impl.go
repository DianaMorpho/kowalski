package repo_impl

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type RemoteNodeRepoImpl struct {
	DB            *gorm.DB
	RemoteNodeDao *dal.RemoteNodeDao
}

func (impl *RemoteNodeRepoImpl) SaveReport(ctx context.Context, node *model.RemoteNode, sessions []*model.Session, droppedSessionIDs []string) error {
	nodeData, err := RemoteNodeDO(node)
	if err != nil {
		return err
	}
	sessionData, err := xslices.TryMap(sessions, func(session *model.Session) (*dal.RemoteSession, error) {
		return RemoteSessionDO(session, node.LastSeenAt)
	})
	if err != nil {
		return err
	}
	err = impl.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := impl.RemoteNodeDao.SaveNode(ctx, tx, nodeData); err != nil {
			return fmt.Errorf("store node: %w", err)
		}
		if err := impl.RemoteNodeDao.SaveSessions(ctx, tx, sessionData); err != nil {
			return fmt.Errorf("store sessions: %w", err)
		}
		if err := impl.RemoteNodeDao.DeleteSessions(ctx, tx, node.ID, droppedSessionIDs); err != nil {
			return fmt.Errorf("delete sessions botmux no longer has: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("save report of node %s: %w", node.ID, err)
	}
	return nil
}

func (impl *RemoteNodeRepoImpl) SaveError(ctx context.Context, nodeID string, err error) error {
	text := ""
	if err != nil {
		text = err.Error()
	}
	if err := impl.RemoteNodeDao.SaveNodeError(ctx, impl.DB, nodeID, text); err != nil {
		return fmt.Errorf("store error of node %s: %w", nodeID, err)
	}
	return nil
}

func (impl *RemoteNodeRepoImpl) ListNodes(ctx context.Context) ([]*model.RemoteNode, error) {
	list, err := impl.RemoteNodeDao.ListNodes(ctx, impl.DB)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	return xslices.TryMap(list, RemoteNode)
}

func (impl *RemoteNodeRepoImpl) ListSessions(ctx context.Context, nodeIDs ...string) ([]*model.Session, error) {
	list, err := impl.RemoteNodeDao.ListSessions(ctx, impl.DB, nodeIDs)
	if err != nil {
		return nil, fmt.Errorf("list sessions of nodes: %w", err)
	}
	return xslices.TryMap(list, RemoteSession)
}

func (impl *RemoteNodeRepoImpl) FindSessionNode(ctx context.Context, sessionID string) (string, error) {
	data, err := impl.RemoteNodeDao.GetSession(ctx, impl.DB, sessionID)
	if err != nil {
		return "", fmt.Errorf("find node of session %s: %w", sessionID, err)
	}
	if data == nil {
		return "", fmt.Errorf("node of session %s: %w", sessionID, model.ErrNotFound)
	}
	return data.NodeID, nil
}

func (impl *RemoteNodeRepoImpl) CountSessions(ctx context.Context) (map[string]int, error) {
	counts, err := impl.RemoteNodeDao.CountSessions(ctx, impl.DB)
	if err != nil {
		return nil, fmt.Errorf("count sessions of nodes: %w", err)
	}
	return counts, nil
}

type NodeCommandRepoImpl struct {
	DB                   *gorm.DB
	RemoteNodeCommandDao *dal.RemoteNodeCommandDao
}

func (impl *NodeCommandRepoImpl) Enqueue(ctx context.Context, command *model.NodeCommand) (*model.NodeCommand, error) {
	var stored *dal.RemoteNodeCommand
	err := impl.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) (err error) {
		stored, err = impl.RemoteNodeCommandDao.FindPending(ctx, tx, command.NodeID, string(command.Kind), command.SessionID, string(model.NodeCommandPending))
		if err != nil || stored != nil {
			return err
		}
		stored = NodeCommandDO(command)
		return impl.RemoteNodeCommandDao.Create(ctx, tx, stored)
	})
	if err != nil {
		return nil, fmt.Errorf("queue %s of session %s for node %s: %w", command.Kind, command.SessionID, command.NodeID, err)
	}
	return NodeCommand(stored), nil
}

func (impl *NodeCommandRepoImpl) Get(ctx context.Context, id int64) (*model.NodeCommand, error) {
	data, err := impl.RemoteNodeCommandDao.Get(ctx, impl.DB, id)
	if err != nil {
		return nil, fmt.Errorf("get node command %d: %w", id, err)
	}
	if data == nil {
		return nil, fmt.Errorf("node command %d: %w", id, model.ErrNotFound)
	}
	return NodeCommand(data), nil
}

func (impl *NodeCommandRepoImpl) ListPending(ctx context.Context, nodeID string) ([]*model.NodeCommand, error) {
	list, err := impl.RemoteNodeCommandDao.ListByStatus(ctx, impl.DB, nodeID, string(model.NodeCommandPending))
	if err != nil {
		return nil, fmt.Errorf("list pending commands of node %s: %w", nodeID, err)
	}
	return xslices.Map(list, NodeCommand), nil
}

func (impl *NodeCommandRepoImpl) Complete(ctx context.Context, command *model.NodeCommand) error {
	stored, err := impl.RemoteNodeCommandDao.Complete(ctx, impl.DB, NodeCommandDO(command), string(model.NodeCommandPending))
	if err != nil {
		return fmt.Errorf("complete node command %d: %w", command.ID, err)
	}
	if !stored {
		return fmt.Errorf("%w: command %d", model.ErrNodeCommandFinished, command.ID)
	}
	return nil
}

type NodeStateRepoImpl struct {
	NodeStateDao *dal.NodeStateDao
}

func (impl *NodeStateRepoImpl) Load() (*model.NodeState, error) {
	data, err := impl.NodeStateDao.Read()
	if err != nil {
		return nil, err
	}
	if data == nil {
		return model.NewNodeState(), nil
	}
	return NodeState(data), nil
}

func (impl *NodeStateRepoImpl) Save(state *model.NodeState) error {
	return impl.NodeStateDao.Write(NodeStateDO(state))
}

// remoteSessionJSON is a session as remote_sessions stores it.
type remoteSessionJSON struct {
	ID                string     `json:"id"`
	CLI               string     `json:"cli,omitempty"`
	BotAppID          string     `json:"botAppId,omitempty"`
	BotName           string     `json:"botName,omitempty"`
	ChatID            string     `json:"chatId,omitempty"`
	ChatType          string     `json:"chatType,omitempty"`
	ThreadID          string     `json:"threadId,omitempty"`
	RootMessageID     string     `json:"rootMessageId,omitempty"`
	HeadlessID        string     `json:"headlessId,omitempty"`
	StartedInKowalski bool       `json:"startedInKowalski,omitempty"`
	Title             string     `json:"title,omitempty"`
	Link              string     `json:"link,omitempty"`
	WorkingDirectory  string     `json:"workingDirectory,omitempty"`
	Liveness          string     `json:"liveness,omitempty"`
	Closed            bool       `json:"closed,omitempty"`
	LastActivityAt    time.Time  `json:"lastActivityAt,omitzero"`
	Task              model.Task `json:"task"`
	SpawnedAt         time.Time  `json:"spawnedAt,omitzero"`
}

func RemoteSessionDO(session *model.Session, updatedAt time.Time) (*dal.RemoteSession, error) {
	data, err := json.Marshal(remoteSessionJSON{
		ID:                session.ID,
		CLI:               session.CLI,
		BotAppID:          session.BotAppID,
		BotName:           session.BotName,
		ChatID:            session.ChatID,
		ChatType:          session.ChatType,
		ThreadID:          session.ThreadID,
		RootMessageID:     session.RootMessageID,
		HeadlessID:        session.HeadlessID,
		StartedInKowalski: session.StartedInKowalski,
		Title:             session.Title,
		Link:              session.Link,
		WorkingDirectory:  session.WorkingDirectory,
		Liveness:          session.Liveness,
		Closed:            session.Closed,
		LastActivityAt:    session.LastActivityAt.UTC(),
		Task:              session.Task,
		SpawnedAt:         session.SpawnedAt.UTC(),
	})
	if err != nil {
		return nil, fmt.Errorf("encode session %s: %w", session.ID, err)
	}
	return &dal.RemoteSession{SessionID: session.ID, NodeID: session.NodeID, SessionJSON: string(data), UpdatedAt: updatedAt.UTC()}, nil
}

func RemoteSession(data *dal.RemoteSession) (*model.Session, error) {
	var stored remoteSessionJSON
	if err := json.Unmarshal([]byte(data.SessionJSON), &stored); err != nil {
		return nil, fmt.Errorf("decode session %s of node %s: %w", data.SessionID, data.NodeID, err)
	}
	return &model.Session{
		ID:                data.SessionID,
		CLI:               stored.CLI,
		BotAppID:          stored.BotAppID,
		BotName:           stored.BotName,
		ChatID:            stored.ChatID,
		ChatType:          stored.ChatType,
		ThreadID:          stored.ThreadID,
		RootMessageID:     stored.RootMessageID,
		HeadlessID:        stored.HeadlessID,
		StartedInKowalski: stored.StartedInKowalski,
		Title:             stored.Title,
		Link:              stored.Link,
		WorkingDirectory:  stored.WorkingDirectory,
		Liveness:          stored.Liveness,
		Closed:            stored.Closed,
		LastActivityAt:    stored.LastActivityAt,
		Task:              stored.Task,
		SpawnedAt:         stored.SpawnedAt,
		NodeID:            data.NodeID,
	}, nil
}

type nodeBotJSON struct {
	AppID     string `json:"appId"`
	Name      string `json:"name,omitempty"`
	Reachable bool   `json:"reachable"`
}

func RemoteNodeDO(node *model.RemoteNode) (*dal.RemoteNode, error) {
	bots, err := json.Marshal(xslices.Map(node.Bots, func(bot model.NodeBot) nodeBotJSON {
		return nodeBotJSON{AppID: bot.AppID, Name: bot.Name, Reachable: bot.Reachable}
	}))
	if err != nil {
		return nil, fmt.Errorf("encode bots of node %s: %w", node.ID, err)
	}
	return &dal.RemoteNode{
		NodeID:        node.ID,
		Hostname:      node.Hostname,
		BotmuxVersion: node.BotmuxVersion,
		BotAppsJSON:   string(bots),
		LastSeenAt:    node.LastSeenAt.UTC(),
		LastError:     node.LastError,
		GmtCreated:    node.CreatedAt.UTC(),
		GmtModified:   node.UpdatedAt.UTC(),
	}, nil
}

func RemoteNode(data *dal.RemoteNode) (*model.RemoteNode, error) {
	var bots []nodeBotJSON
	if err := json.Unmarshal([]byte(data.BotAppsJSON), &bots); err != nil {
		return nil, fmt.Errorf("decode bots of node %s: %w", data.NodeID, err)
	}
	return &model.RemoteNode{
		ID:            data.NodeID,
		Hostname:      data.Hostname,
		BotmuxVersion: data.BotmuxVersion,
		Bots: xslices.Map(bots, func(bot nodeBotJSON) model.NodeBot {
			return model.NodeBot{AppID: bot.AppID, Name: bot.Name, Reachable: bot.Reachable}
		}),
		LastSeenAt: data.LastSeenAt,
		LastError:  data.LastError,
		CreatedAt:  data.GmtCreated,
		UpdatedAt:  data.GmtModified,
	}, nil
}

func NodeCommandDO(command *model.NodeCommand) *dal.RemoteNodeCommand {
	data := &dal.RemoteNodeCommand{
		ID:          command.ID,
		NodeID:      command.NodeID,
		Kind:        string(command.Kind),
		SessionID:   command.SessionID,
		Status:      string(command.Status),
		Acted:       command.Acted,
		ErrorText:   command.Error,
		GmtCreated:  command.CreatedAt.UTC(),
		GmtModified: command.UpdatedAt.UTC(),
	}
	if !command.CompletedAt.IsZero() {
		completedAt := command.CompletedAt.UTC()
		data.CompletedAt = &completedAt
	}
	return data
}

func NodeCommand(data *dal.RemoteNodeCommand) *model.NodeCommand {
	command := &model.NodeCommand{
		ID:        data.ID,
		NodeID:    data.NodeID,
		Kind:      model.NodeCommandKind(data.Kind),
		SessionID: data.SessionID,
		Status:    model.NodeCommandStatus(data.Status),
		Acted:     data.Acted,
		Error:     data.ErrorText,
		CreatedAt: data.GmtCreated,
		UpdatedAt: data.GmtModified,
	}
	if data.CompletedAt != nil {
		command.CompletedAt = *data.CompletedAt
	}
	return command
}

func NodeStateDO(state *model.NodeState) *dal.NodeState {
	data := &dal.NodeState{Sessions: map[string]*dal.NodeSessionCursor{}}
	for sessionID, cursor := range state.Cursors {
		stored := &dal.NodeSessionCursor{LastInputAt: cursor.LastInputAt.UTC()}
		if transcript := cursor.Transcript; transcript != nil {
			stored.Offset, stored.InboxOffset, stored.Title = transcript.Offset, transcript.InboxOffset, transcript.Title
			stored.FinalSynced, stored.UpdatedAt = transcript.FinalSynced, transcript.UpdatedAt.UTC()
		}
		if read := cursor.TokenRead; read != nil {
			stored.TokenRead, stored.TokenReadActivityAt, stored.TokenReadWorking = true, read.ActivityAt.UTC(), read.Working
		}
		data.Sessions[sessionID] = stored
	}
	data.PendingAcks = xslices.Map(state.PendingAcks, func(ack *model.NodeAck) *dal.NodeAck {
		return &dal.NodeAck{CommandID: ack.CommandID, OK: ack.Result.OK, Acted: ack.Result.Acted, Error: ack.Result.Error}
	})
	return data
}

func NodeState(data *dal.NodeState) *model.NodeState {
	state := model.NewNodeState()
	for sessionID, stored := range data.Sessions {
		if stored == nil {
			continue
		}
		cursor := &model.NodeSessionCursor{
			Transcript: &model.TranscriptCursor{
				SessionID:   sessionID,
				Offset:      stored.Offset,
				InboxOffset: stored.InboxOffset,
				Title:       stored.Title,
				FinalSynced: stored.FinalSynced,
				UpdatedAt:   stored.UpdatedAt,
			},
			LastInputAt: stored.LastInputAt,
		}
		if stored.TokenRead {
			cursor.TokenRead = &model.TokenRead{ActivityAt: stored.TokenReadActivityAt, Working: stored.TokenReadWorking}
		}
		state.Cursors[sessionID] = cursor
	}
	for _, ack := range data.PendingAcks {
		state.PendingAcks = append(state.PendingAcks, &model.NodeAck{
			CommandID: ack.CommandID,
			Result:    &model.NodeCommandResult{OK: ack.OK, Acted: ack.Acted, Error: ack.Error},
		})
	}
	return state
}
