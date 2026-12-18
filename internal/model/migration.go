package model

import (
	"cmp"
	"path/filepath"
)

// MigrationRequest says how kow migrate copies another Kowalski home into this one. NotesDir, ObsidianVault and
// DashboardPort are empty when the user did not give them.
type MigrationRequest struct {
	DryRun        bool
	Force         bool
	NotesDir      string
	ObsidianVault string
	DashboardPort int
}

// NewConfig is the config of the new home: what the old config.json sets and this kow still reads, the notes vault
// and the dashboard port of the request, and the notes vault of the new home spelled out so config.json shows it.
// The notes vault of the old home is not kept, so the two homes never write the same notes.
func (r *MigrationRequest) NewConfig(old *Config, home string) *Config {
	config := &Config{}
	if old != nil {
		*config = *old
	}
	config.NotesDir = cmp.Or(r.NotesDir, (&Config{}).NotesPath(home))
	config.ObsidianVault = cmp.Or(r.ObsidianVault, filepath.Base(config.NotesDir))
	config.DashboardPort = cmp.Or(r.DashboardPort, config.DashboardPort)
	return config
}

// HomeCounts counts what a Kowalski home keeps.
type HomeCounts struct {
	Directions int64
	// DirectionsWithoutNotes have no notes file yet; their notes start with the messages after the time the notes
	// cover, unless the user imports notes kept elsewhere.
	DirectionsWithoutNotes int64
	Sessions               int64
	Messages               int64
	PendingItems           int64
	// DoneItems are the decision items the user handled or closed.
	DoneItems int64
}

type MigrationReport struct {
	FromHome string
	Home     string
	DryRun   bool
	Counts   *HomeCounts
	// Config is what config.json of the new home says.
	Config        *Config
	NotesDir      string
	ObsidianVault string
	// Steps lists what kow migrate did, or would do with DryRun, in order.
	Steps []string
}
