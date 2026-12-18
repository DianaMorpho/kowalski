package dal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/google/renameio/v2"
)

// NodeState is cursors.json in the state folder of a kow node: how far the node read each session of its machine,
// and the results of commands it has yet to give its hub.
type NodeState struct {
	Sessions    map[string]*NodeSessionCursor `json:"sessions"`
	PendingAcks []*NodeAck                    `json:"pendingAcks,omitempty"`
}

type NodeSessionCursor struct {
	Offset      int64     `json:"offset"`
	InboxOffset int64     `json:"inboxOffset,omitempty"`
	Title       string    `json:"title,omitempty"`
	FinalSynced bool      `json:"finalSynced,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt,omitzero"`
	// LastInputAt is the time of the last input the node took from botmux's preview of the session.
	LastInputAt time.Time `json:"lastInputAt,omitzero"`
	// TokenReadActivityAt and TokenReadWorking are the read of the session's tokens the node last reported; TokenRead is
	// false when it reported none.
	TokenRead           bool      `json:"tokenRead,omitempty"`
	TokenReadActivityAt time.Time `json:"tokenReadActivityAt,omitzero"`
	TokenReadWorking    bool      `json:"tokenReadWorking,omitempty"`
}

type NodeAck struct {
	CommandID int64  `json:"commandId"`
	OK        bool   `json:"ok"`
	Acted     bool   `json:"acted"`
	Error     string `json:"error,omitempty"`
}

type NodeStateDao struct {
	Path string
}

// Read returns nil when the node has stored no state yet.
func (d *NodeStateDao) Read() (*NodeState, error) {
	data, err := os.ReadFile(d.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	var state NodeState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Path, err)
	}
	return &state, nil
}

// Write replaces the file at once, so a node stopped while it writes keeps the state it had.
func (d *NodeStateDao) Write(state *NodeState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", d.Path, err)
	}
	if err := os.MkdirAll(filepath.Dir(d.Path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(d.Path), err)
	}
	if err := renameio.WriteFile(d.Path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", d.Path, err)
	}
	return nil
}
