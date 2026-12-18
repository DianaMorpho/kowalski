package model

import "time"

// LLMSettings is what the LLM config says, without the API key itself.
type LLMSettings struct {
	CLI       string
	Model     string
	BaseURL   string
	APIKeyEnv string
	// APIKeySet says whether the variable APIKeyEnv names holds a value.
	APIKeySet bool
}

// BotmuxStatus is how the last botmux observe went.
type BotmuxStatus struct {
	Reachable            bool
	Sessions             int
	UnreachableBotAppIDs []string
	Err                  error
}

// Health is how the kow run serving the dashboard is doing.
type Health struct {
	Home      string
	PID       int
	StartedAt time.Time
	// DecisionRound and NotesRound are the newest rounds of each kind, nil until one finished.
	DecisionRound *RoundReport
	NotesRound    *RoundReport
	NotesInterval time.Duration
	LLM           LLMSettings
	NotesDir      string
	ObsidianVault string
	Botmux        BotmuxStatus
	// Nodes are the kow nodes on other machines that reported to this kow.
	Nodes    []*NodeStatus
	NodesErr error
}
