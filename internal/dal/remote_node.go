package dal

import "time"

// RemoteNode is another machine whose kow node reports its botmux sessions to this kow.
type RemoteNode struct {
	NodeID        string `gorm:"primaryKey"`
	Hostname      string `gorm:"not null;default:''"`
	BotmuxVersion string `gorm:"not null;default:''"`
	// BotAppsJSON lists the node's bots as JSON.
	BotAppsJSON string `gorm:"column:bot_apps_json;not null;default:'[]'"`
	LastSeenAt  time.Time
	LastError   string `gorm:"not null;default:''"`
	GmtCreated  time.Time
	GmtModified time.Time
}

func (RemoteNode) TableName() string {
	return "remote_nodes"
}

// RemoteSession is the last report of one session a node's botmux runs.
type RemoteSession struct {
	SessionID string `gorm:"primaryKey"`
	NodeID    string `gorm:"not null;index"`
	// SessionJSON is the session as JSON, without its tokens.
	SessionJSON string `gorm:"column:session_json;not null"`
	UpdatedAt   time.Time
}

func (RemoteSession) TableName() string {
	return "remote_sessions"
}

// RemoteNodeCommand is a command for a node's botmux, which the node runs on its next report.
type RemoteNodeCommand struct {
	ID          int64  `gorm:"primaryKey"`
	NodeID      string `gorm:"not null;index"`
	Kind        string `gorm:"not null"`
	SessionID   string `gorm:"not null"`
	Status      string `gorm:"not null;index"`
	Acted       bool   `gorm:"not null;default:false"`
	ErrorText   string `gorm:"not null;default:''"`
	GmtCreated  time.Time
	GmtModified time.Time
	CompletedAt *time.Time
}

func (RemoteNodeCommand) TableName() string {
	return "remote_node_commands"
}
