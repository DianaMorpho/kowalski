package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// TestMigrationRequestNewConfig covers:
// - when there is no old config, names the notes vault of the new home and its folder as the Obsidian vault
// - when the old config has values, keeps them but not its notes vault or its Obsidian vault name
// - when the request gives the notes vault, its Obsidian name and the dashboard port, takes them
func TestMigrationRequestNewConfig(t *testing.T) {
	t.Run("when there is no old config, names the notes vault of the new home and its folder as the Obsidian vault", func(t *testing.T) {
		config := (&model.MigrationRequest{}).NewConfig(nil, "/new")

		assert.Equal(t, &model.Config{NotesDir: "/new/notes", ObsidianVault: "notes"}, config)
	})
	t.Run("when the old config has values, keeps them but not its notes vault or its Obsidian vault name", func(t *testing.T) {
		old := &model.Config{
			UserOpenID: "ou_user", UrgentBotAppID: "cli_bot", LLMCLI: model.LLMCLICodex, NotesInterval: 2 * time.Hour,
			NotesDir: "/old/notes", ObsidianVault: "old", DashboardPort: 8421,
		}

		config := (&model.MigrationRequest{}).NewConfig(old, "/new")

		assert.Equal(t, &model.Config{
			UserOpenID: "ou_user", UrgentBotAppID: "cli_bot", LLMCLI: model.LLMCLICodex, NotesInterval: 2 * time.Hour,
			NotesDir: "/new/notes", ObsidianVault: "notes", DashboardPort: 8421,
		}, config)
		assert.Equal(t, "/old/notes", old.NotesDir)
	})
	t.Run("when the request gives the notes vault, its Obsidian name and the dashboard port, takes them", func(t *testing.T) {
		request := &model.MigrationRequest{NotesDir: "/vaults/work", ObsidianVault: "Work", DashboardPort: 9000}

		config := request.NewConfig(&model.Config{DashboardPort: 8421}, "/new")

		assert.Equal(t, &model.Config{NotesDir: "/vaults/work", ObsidianVault: "Work", DashboardPort: 9000}, config)
	})
}
