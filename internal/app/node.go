package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/component/hubclient"
	"github.com/DianaMorpho/kowalski/internal/component/nodeauth"
	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const (
	nodeStateFileName = "cursors.json"
	defaultNodeDir    = ".kowalski-node"
)

// NodeOptions is how kow node reaches its hub.
type NodeOptions struct {
	HubURL    string
	NodeID    string
	TokenFile string
	// StateDir keeps cursors.json; empty means ~/.kowalski-node.
	StateDir string
}

// NodeTokenStore is the node token of home, which the nodes on other machines show the node API.
func NodeTokenStore(home string) nodeauth.Store {
	return nodeauth.Store{Dir: home}
}

// DefaultNodeStateDir is where kow node keeps its state when --state-dir is not given.
func DefaultNodeStateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, defaultNodeDir), nil
}

// botmuxVersionOnce asks botmux its version once per process: a node that runs for days reports it every round.
func botmuxVersionOnce() func(ctx context.Context) string {
	var once sync.Once
	var version string
	return func(ctx context.Context) string {
		once.Do(func() { version = botmux.Version(ctx) })
		return version
	}
}

// NewNodeAgent builds the kow node of this machine. It opens no database: its state is cursors.json in the state
// folder, and it reads the inbox of the Kowalski home of this machine when the hooks of one write there.
func NewNodeAgent(options NodeOptions) (*facade.NodeAgentFacade, error) {
	if err := model.ValidateNodeID(options.NodeID); err != nil {
		return nil, err
	}
	token, err := nodeauth.ReadTokenFile(options.TokenFile)
	if err != nil {
		return nil, err
	}
	hub, err := hubclient.New(options.HubURL, token)
	if err != nil {
		return nil, err
	}
	stateDir := options.StateDir
	if stateDir == "" {
		if stateDir, err = DefaultNodeStateDir(); err != nil {
			return nil, err
		}
	}
	lister, err := botmux.NewSessionLister()
	if err != nil {
		return nil, err
	}
	turnSendReader, err := botmux.NewTurnSendReader()
	if err != nil {
		return nil, err
	}
	home, err := Home()
	if err != nil {
		return nil, err
	}
	hostname, _ := os.Hostname()
	return &facade.NodeAgentFacade{NodeAgentService: &service_impl.NodeAgentServiceImpl{
		NodeID:           options.NodeID,
		Hostname:         hostname,
		SessionLister:    lister,
		SessionObserver:  botmux.NewSessionTokenReader(),
		TranscriptReader: botmux.TranscriptReader{},
		TurnSendReader:   turnSendReader,
		InboxRepo:        newInboxRepo(home),
		ContentFiles:     botmux.ContentFileReader{},
		Recycler:         botmux.NewSessionRecycler(),
		Hub:              hub,
		StateRepo:        &repo_impl.NodeStateRepoImpl{NodeStateDao: &dal.NodeStateDao{Path: filepath.Join(stateDir, nodeStateFileName)}},
		BotmuxVersion:    botmuxVersionOnce(),
		Now:              time.Now,
	}}, nil
}
