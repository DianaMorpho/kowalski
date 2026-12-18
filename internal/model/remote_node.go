package model

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	// NodeOnlineWindow is how long after its last report a node counts as online.
	NodeOnlineWindow = 2 * time.Minute
	// RemoteSessionMaxAge is how long the sessions of a node that stopped reporting stay listed.
	RemoteSessionMaxAge = 24 * time.Hour

	maxNodeIDLength    = 64
	maxSessionIDLength = 128
	// previewMessagePrefix starts the id of a message Kowalski took from botmux's preview of a session's last input.
	previewMessagePrefix = "preview:"
)

var (
	ErrBadNodeID            = errors.New("node id must be 1 to 64 letters, digits, dots, underscores or dashes")
	ErrBadRemoteSession     = errors.New("a reported session needs an id of at most 128 characters")
	ErrForeignTranscript    = errors.New("the report has messages of a session it does not list")
	ErrNodeCommandOfOther   = errors.New("the command belongs to another node")
	ErrUnknownNodeCommand   = errors.New("unknown node command, use close_session or resume_session")
	ErrNodeCommandFinished  = errors.New("the command already finished")
	ErrNodeCommandNotRunYet = errors.New("the node has not run the command yet")

	nodeIDRegexp = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// ValidateNodeID checks the name a node reports under.
func ValidateNodeID(id string) error {
	if id == "" || len(id) > maxNodeIDLength || !nodeIDRegexp.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrBadNodeID, id)
	}
	return nil
}

// IsRemote says whether the session runs on another machine, whose kow node reports it; Kowalski reads nothing of it
// from this machine's disk or botmux.
func (s *Session) IsRemote() bool {
	return s.NodeID != ""
}

// NodeBot is a bot whose botmux runs on a node.
type NodeBot struct {
	AppID string
	Name  string
	// Reachable is false when the node's botmux could not reach the bot's daemon.
	Reachable bool
}

// RemoteNode is another machine whose kow node reports the sessions its botmux runs to this kow.
type RemoteNode struct {
	ID            string
	Hostname      string
	BotmuxVersion string
	Bots          []NodeBot
	LastSeenAt    time.Time
	// LastError is why this kow failed to take the node's last report, empty when it took it.
	LastError string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (n *RemoteNode) Online(now time.Time) bool {
	return now.Sub(n.LastSeenAt) <= NodeOnlineWindow
}

// Listed says whether the node's sessions count among the sessions: a node that stopped reporting a day ago is gone.
func (n *RemoteNode) Listed(now time.Time) bool {
	return now.Sub(n.LastSeenAt) <= RemoteSessionMaxAge
}

func (n *RemoteNode) UnreachableBotAppIDs() []string {
	unreachable := xslices.Filter(n.Bots, func(bot NodeBot) bool { return !bot.Reachable })
	return xslices.Map(unreachable, func(bot NodeBot) string { return bot.AppID })
}

// NodeStatus is a node with the sessions it reported, as kow node ls and the dashboard show it.
type NodeStatus struct {
	Node     *RemoteNode
	Online   bool
	Sessions int
}

// NodeReport is what a kow node saw of its machine's botmux in one round: the sessions, with the tokens of those it
// read, and the messages each session wrote since the node's last report this kow took.
type NodeReport struct {
	NodeID               string
	Hostname             string
	BotmuxVersion        string
	UnreachableBotAppIDs []string
	Sessions             []*Session
	// Transcripts holds the new messages by session id.
	Transcripts map[string]*Transcript
}

// Validate checks the node id, the sessions, and that each transcript is of a session the report lists.
func (r *NodeReport) Validate() error {
	if err := ValidateNodeID(r.NodeID); err != nil {
		return err
	}
	for _, session := range r.Sessions {
		if session == nil || session.ID == "" || len(session.ID) > maxSessionIDLength {
			return ErrBadRemoteSession
		}
	}
	for sessionID := range r.Transcripts {
		if !slices.ContainsFunc(r.Sessions, func(session *Session) bool { return session.ID == sessionID }) {
			return fmt.Errorf("%w: %q", ErrForeignTranscript, sessionID)
		}
	}
	return nil
}

// AssignToNode makes the sessions of a valid report the node's, keeping the first of sessions listed twice, and each
// transcript's messages the messages of its session.
func (r *NodeReport) AssignToNode() {
	seen := map[string]bool{}
	r.Sessions = xslices.Filter(r.Sessions, func(session *Session) bool {
		first := !seen[session.ID]
		seen[session.ID] = true
		return first
	})
	for _, session := range r.Sessions {
		session.NodeID = r.NodeID
	}
	for sessionID, transcript := range r.Transcripts {
		if transcript == nil {
			delete(r.Transcripts, sessionID)
			continue
		}
		transcript.AssignSession(sessionID)
	}
}

// Node returns the node as the report shows it, seen at now.
func (r *NodeReport) Node(now time.Time) *RemoteNode {
	bots := []NodeBot{}
	for _, session := range r.Sessions {
		if session.BotAppID == "" || slices.ContainsFunc(bots, func(bot NodeBot) bool { return bot.AppID == session.BotAppID }) {
			continue
		}
		bots = append(bots, NodeBot{AppID: session.BotAppID, Name: session.BotName, Reachable: true})
	}
	for _, appID := range r.UnreachableBotAppIDs {
		if !slices.ContainsFunc(bots, func(bot NodeBot) bool { return bot.AppID == appID }) {
			bots = append(bots, NodeBot{AppID: appID})
		}
	}
	return &RemoteNode{
		ID:            r.NodeID,
		Hostname:      r.Hostname,
		BotmuxVersion: r.BotmuxVersion,
		Bots:          bots,
		LastSeenAt:    now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

// DroppedSessionIDs returns the ids of the stored sessions of the node the report no longer lists, which botmux no
// longer has; the sessions of a bot the node could not reach stay, since the node could not see them.
func (r *NodeReport) DroppedSessionIDs(stored []*Session) []string {
	dropped := xslices.Filter(stored, func(session *Session) bool {
		return !slices.Contains(r.UnreachableBotAppIDs, session.BotAppID) &&
			!slices.ContainsFunc(r.Sessions, func(reported *Session) bool { return reported.ID == session.ID })
	})
	return xslices.Map(dropped, func(session *Session) string { return session.ID })
}

// MergeSessions lists the sessions of this machine, then those of the nodes this machine does not list itself.
func MergeSessions(local, remote []*Session) []*Session {
	merged := append([]*Session{}, local...)
	for _, session := range remote {
		if !slices.ContainsFunc(local, func(own *Session) bool { return own.ID == session.ID }) {
			merged = append(merged, session)
		}
	}
	return merged
}

// NodeSyncResult is what this kow did with a node's report, and the commands the node is to run.
type NodeSyncResult struct {
	SyncedMessages int
	ClaimedThreads []*ManagedThread
	Commands       []*NodeCommand
}

type NodeCommandKind string

const (
	NodeCommandCloseSession  NodeCommandKind = "close_session"
	NodeCommandResumeSession NodeCommandKind = "resume_session"
)

func (k NodeCommandKind) Valid() bool {
	return k == NodeCommandCloseSession || k == NodeCommandResumeSession
}

type NodeCommandStatus string

const (
	NodeCommandPending NodeCommandStatus = "pending"
	NodeCommandDone    NodeCommandStatus = "done"
	NodeCommandFailed  NodeCommandStatus = "failed"
)

// NodeCommand is what this kow asks a node to do with a session of the node's botmux, which the node runs on its next
// report and acknowledges.
type NodeCommand struct {
	ID        int64
	NodeID    string
	Kind      NodeCommandKind
	SessionID string
	Status    NodeCommandStatus
	// Acted is what botmux answered: true when it closed or resumed the session, false when it had nothing to do.
	Acted       bool
	Error       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	CompletedAt time.Time
}

func NewNodeCommand(nodeID string, kind NodeCommandKind, sessionID string, now time.Time) (*NodeCommand, error) {
	if err := ValidateNodeID(nodeID); err != nil {
		return nil, err
	}
	if !kind.Valid() {
		return nil, fmt.Errorf("%w: %q", ErrUnknownNodeCommand, kind)
	}
	if !IsFullSessionID(sessionID) {
		return nil, fmt.Errorf("%w: %q", ErrBadSessionID, sessionID)
	}
	return &NodeCommand{NodeID: nodeID, Kind: kind, SessionID: sessionID, Status: NodeCommandPending, CreatedAt: now, UpdatedAt: now}, nil
}

// NodeCommandResult is how a node says it ran a command.
type NodeCommandResult struct {
	NodeID string
	OK     bool
	Acted  bool
	Error  string
}

// Complete takes the node's result; only the node the command belongs to can give it, and only once.
func (c *NodeCommand) Complete(result *NodeCommandResult, now time.Time) error {
	if result.NodeID != c.NodeID {
		return fmt.Errorf("%w: command %d is of node %q", ErrNodeCommandOfOther, c.ID, c.NodeID)
	}
	if c.Status != NodeCommandPending {
		return fmt.Errorf("%w: command %d is %s", ErrNodeCommandFinished, c.ID, c.Status)
	}
	c.Status = NodeCommandDone
	if !result.OK {
		c.Status = NodeCommandFailed
	}
	c.Acted = result.OK && result.Acted
	c.Error = result.Error
	c.UpdatedAt, c.CompletedAt = now, now
	return nil
}

// Outcome is what botmux did on the node, once the node ran the command.
func (c *NodeCommand) Outcome() (bool, error) {
	switch c.Status {
	case NodeCommandDone:
		return c.Acted, nil
	case NodeCommandFailed:
		return false, fmt.Errorf("%w: node %s: %s %s: %s", ErrBotmuxCallFailed, c.NodeID, c.Kind, c.SessionID, c.Error)
	}
	return false, fmt.Errorf("%w: node %s has not run %s of session %s, which waits for its next report", ErrNodeCommandNotRunYet, c.NodeID, c.Kind, c.SessionID)
}

// SessionInput is the last message botmux saw come into a session, as botmux previews it.
type SessionInput struct {
	Text    string
	At      time.Time
	FromBot bool
}

// PreviewMessageID names the message of the input by its session and time, so the same input read again is the same
// message.
func (in *SessionInput) PreviewMessageID(sessionID string) string {
	return fmt.Sprintf("%s%s:%d", previewMessagePrefix, sessionID, in.At.UnixMilli())
}

// NodeSessionCursor is how far a kow node read one session of its machine: the cursor of its transcript or of
// botmux's record of its sends with the inbox, the time of the last input it took from botmux's preview, and the read
// of its tokens it last reported.
type NodeSessionCursor struct {
	Transcript  *TranscriptCursor
	LastInputAt time.Time
	TokenRead   *TokenRead
}

// NodeAck is a command a node ran whose result it has yet to give this kow.
type NodeAck struct {
	CommandID int64
	Result    *NodeCommandResult
}

// NodeState is what a kow node keeps between rounds: its cursors by session id, and the results it still has to
// give.
type NodeState struct {
	Cursors     map[string]*NodeSessionCursor
	PendingAcks []*NodeAck
}

func NewNodeState() *NodeState {
	return &NodeState{Cursors: map[string]*NodeSessionCursor{}, PendingAcks: []*NodeAck{}}
}

// Cursor returns the session's cursor, a new one when the node never read the session, and says whether it is new.
func (s *NodeState) Cursor(sessionID string) (*NodeSessionCursor, bool) {
	if cursor, found := s.Cursors[sessionID]; found {
		return cursor, false
	}
	return &NodeSessionCursor{Transcript: NewTranscriptCursor(sessionID)}, true
}

// Clone copies the state, so a round changes the copy and keeps the state as it was until the hub took the report.
func (s *NodeState) Clone() *NodeState {
	clone := NewNodeState()
	for sessionID, cursor := range s.Cursors {
		copied := *cursor
		if cursor.Transcript != nil {
			transcript := *cursor.Transcript
			copied.Transcript = &transcript
		}
		if cursor.TokenRead != nil {
			read := *cursor.TokenRead
			copied.TokenRead = &read
		}
		clone.Cursors[sessionID] = &copied
	}
	clone.PendingAcks = append(clone.PendingAcks, s.PendingAcks...)
	return clone
}

// HasPendingAck says whether the node ran the command and has yet to give its result.
func (s *NodeState) HasPendingAck(commandID int64) bool {
	return slices.ContainsFunc(s.PendingAcks, func(ack *NodeAck) bool { return ack.CommandID == commandID })
}

// KeepSessions drops the cursors of the sessions botmux no longer lists.
func (s *NodeState) KeepSessions(sessions []*Session) {
	for sessionID := range s.Cursors {
		if !slices.ContainsFunc(sessions, func(session *Session) bool { return session.ID == sessionID }) {
			delete(s.Cursors, sessionID)
		}
	}
}

// NodeSyncAnswer is what this kow answers a node's report with.
type NodeSyncAnswer struct {
	SyncedMessages int
	Commands       []*NodeCommand
}

// NodeRound is what one round of a kow node did.
type NodeRound struct {
	Sessions       int
	SentMessages   int
	SyncedMessages int
	TokenReads     int
	Commands       []*NodeCommand
	// Errors are the failures that did not stop the round, such as a session it could not read.
	Errors []error
}

// ObservedSession is what botmux shows of one session on its own.
type ObservedSession struct {
	TokenUsage *SessionTokenUsage
	LastInput  *SessionInput
}
