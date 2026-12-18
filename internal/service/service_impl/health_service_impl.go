package service_impl

import (
	"cmp"
	"context"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
	"github.com/DianaMorpho/kowalski/internal/service"
)

type HealthServiceImpl struct {
	RoundRepo     repo.RoundRepo
	SessionLister SessionLister
	Config        *model.Config
	Home          string
	PID           int
	StartedAt     time.Time
	LookupEnv     func(name string) (string, bool)
	// NodeService lists the kow nodes on other machines; nil lists none.
	NodeService service.NodeService
}

func (impl *HealthServiceImpl) Health(ctx context.Context) *model.Health {
	sessions, unreachableBotAppIDs, err := impl.SessionLister.List(ctx)
	health := &model.Health{
		Home:          impl.Home,
		PID:           impl.PID,
		StartedAt:     impl.StartedAt,
		DecisionRound: impl.RoundRepo.Latest(model.RoundKindDecisions),
		NotesRound:    impl.RoundRepo.Latest(model.RoundKindNotes),
		NotesInterval: impl.Config.NotesInterval,
		LLM:           impl.llmSettings(),
		NotesDir:      impl.Config.NotesPath(impl.Home),
		ObsidianVault: impl.Config.ObsidianVaultName(impl.Home),
		Botmux: model.BotmuxStatus{
			Reachable:            err == nil,
			Sessions:             len(sessions),
			UnreachableBotAppIDs: unreachableBotAppIDs,
			Err:                  err,
		},
		Nodes: []*model.NodeStatus{},
	}
	if impl.NodeService != nil {
		nodes, err := impl.NodeService.ListNodes(ctx)
		if nodes != nil {
			health.Nodes = nodes
		}
		health.NodesErr = err
	}
	return health
}

// llmSettings names the variable that holds the API key of openai and says whether it is set, never what it holds.
func (impl *HealthServiceImpl) llmSettings() model.LLMSettings {
	settings := model.LLMSettings{CLI: impl.Config.LLMCLI, Model: impl.Config.LLMModel}
	if impl.Config.LLMCLI != model.LLMCLIOpenAI {
		return settings
	}
	settings.BaseURL = cmp.Or(impl.Config.LLMBaseURL, llm.DefaultOpenAIBaseURL)
	settings.APIKeyEnv = cmp.Or(impl.Config.LLMAPIKeyEnv, llm.DefaultOpenAIAPIKeyEnv)
	value, found := impl.LookupEnv(settings.APIKeyEnv)
	settings.APIKeySet = found && value != ""
	return settings
}
