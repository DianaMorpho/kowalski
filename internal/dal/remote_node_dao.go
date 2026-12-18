package dal

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RemoteNodeDao struct{}

// SaveNode stores the node, keeping when it was first stored.
func (d *RemoteNodeDao) SaveNode(ctx context.Context, db *gorm.DB, data *RemoteNode) error {
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "node_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"hostname", "botmux_version", "bot_apps_json", "last_seen_at", "last_error", "gmt_modified"}),
	}).Create(data).Error
}

// SaveNodeError keeps why the node's last report failed; it changes nothing of a node never stored.
func (d *RemoteNodeDao) SaveNodeError(ctx context.Context, db *gorm.DB, nodeID, errorText string) error {
	return db.WithContext(ctx).Model(&RemoteNode{}).Where("node_id = ?", nodeID).Update("last_error", errorText).Error
}

// GetNode returns nil when there is no such node.
func (d *RemoteNodeDao) GetNode(ctx context.Context, db *gorm.DB, nodeID string) (*RemoteNode, error) {
	var data RemoteNode
	err := db.WithContext(ctx).Where("node_id = ?", nodeID).Take(&data).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &data, err
}

func (d *RemoteNodeDao) ListNodes(ctx context.Context, db *gorm.DB) ([]*RemoteNode, error) {
	var list []*RemoteNode
	err := db.WithContext(ctx).Order("node_id").Find(&list).Error
	return list, err
}

// SaveSessions stores the sessions, replacing the stored report of each.
func (d *RemoteNodeDao) SaveSessions(ctx context.Context, db *gorm.DB, list []*RemoteSession) error {
	if len(list) == 0 {
		return nil
	}
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "session_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"node_id", "session_json", "updated_at"}),
	}).CreateInBatches(list, 100).Error
}

func (d *RemoteNodeDao) DeleteSessions(ctx context.Context, db *gorm.DB, nodeID string, sessionIDs []string) error {
	if len(sessionIDs) == 0 {
		return nil
	}
	return db.WithContext(ctx).Where("node_id = ? AND session_id IN ?", nodeID, sessionIDs).Delete(&RemoteSession{}).Error
}

func (d *RemoteNodeDao) ListSessions(ctx context.Context, db *gorm.DB, nodeIDs []string) ([]*RemoteSession, error) {
	list := []*RemoteSession{}
	if len(nodeIDs) == 0 {
		return list, nil
	}
	err := db.WithContext(ctx).Where("node_id IN ?", nodeIDs).Order("node_id, session_id").Find(&list).Error
	return list, err
}

// GetSession returns nil when no node reported the session.
func (d *RemoteNodeDao) GetSession(ctx context.Context, db *gorm.DB, sessionID string) (*RemoteSession, error) {
	var data RemoteSession
	err := db.WithContext(ctx).Where("session_id = ?", sessionID).Take(&data).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &data, err
}

type nodeSessionCount struct {
	NodeID string
	Count  int
}

// CountSessions maps a node id to the number of sessions it reported.
func (d *RemoteNodeDao) CountSessions(ctx context.Context, db *gorm.DB) (map[string]int, error) {
	var rows []nodeSessionCount
	err := db.WithContext(ctx).Model(&RemoteSession{}).Select("node_id, COUNT(*) AS count").Group("node_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.NodeID] = row.Count
	}
	return counts, nil
}

type RemoteNodeCommandDao struct{}

func (d *RemoteNodeCommandDao) Create(ctx context.Context, db *gorm.DB, data *RemoteNodeCommand) error {
	return db.WithContext(ctx).Create(data).Error
}

// FindPending returns the pending command of the kind for the session, nil when there is none.
func (d *RemoteNodeCommandDao) FindPending(ctx context.Context, db *gorm.DB, nodeID, kind, sessionID, pending string) (*RemoteNodeCommand, error) {
	var data RemoteNodeCommand
	err := db.WithContext(ctx).Where("node_id = ? AND kind = ? AND session_id = ? AND status = ?", nodeID, kind, sessionID, pending).
		Order("id").Take(&data).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &data, err
}

// Get returns nil when there is no such command.
func (d *RemoteNodeCommandDao) Get(ctx context.Context, db *gorm.DB, id int64) (*RemoteNodeCommand, error) {
	var data RemoteNodeCommand
	err := db.WithContext(ctx).Where("id = ?", id).Take(&data).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &data, err
}

func (d *RemoteNodeCommandDao) ListByStatus(ctx context.Context, db *gorm.DB, nodeID, status string) ([]*RemoteNodeCommand, error) {
	list := []*RemoteNodeCommand{}
	err := db.WithContext(ctx).Where("node_id = ? AND status = ?", nodeID, status).Order("id").Find(&list).Error
	return list, err
}

// Complete stores the result of a command that is still pending, and says whether it was.
func (d *RemoteNodeCommandDao) Complete(ctx context.Context, db *gorm.DB, data *RemoteNodeCommand, pending string) (bool, error) {
	result := db.WithContext(ctx).Model(&RemoteNodeCommand{}).Where("id = ? AND status = ?", data.ID, pending).Updates(map[string]any{
		"status":       data.Status,
		"acted":        data.Acted,
		"error_text":   data.ErrorText,
		"gmt_modified": data.GmtModified,
		"completed_at": data.CompletedAt,
	})
	return result.RowsAffected == 1, result.Error
}
