package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

// TestConfigServiceImplResolve covers:
// - when the flags, the environment and config.json all set a field, takes the flag, then the environment, then config.json, then the default
// - when config.json turns botmux notifications on and the environment turns them off, they are off
// - when there is no config.json, takes the environment and the defaults
// - when the environment can not be read, returns its error
// - when config.json can not be read, returns its error
// - when the resolved config is not valid, returns the validation error
func TestConfigServiceImplResolve(t *testing.T) {
	ctx := context.Background()
	stored := &model.Config{
		UserOpenID:     "ou_file",
		UrgentBotAppID: "cli_file",
		NotesDir:       "/vault_file",
		LLMCLI:         model.LLMCLIClaude,
	}

	t.Run("when the flags, the environment and config.json all set a field, takes the flag, then the environment, then config.json, then the default", func(t *testing.T) {
		impl := &service_impl.ConfigServiceImpl{
			ConfigRepo: &fakeConfigRepo{stored: stored},
			EnvReader:  &fakeEnvConfigReader{config: &model.Config{UserOpenID: "ou_env", UrgentBotAppID: "cli_env"}},
		}

		config, err := impl.Resolve(ctx, &model.Config{UserOpenID: "ou_flag"})

		require.NoError(t, err)
		assert.Equal(t, &model.Config{
			UserOpenID:     "ou_flag",
			UrgentBotAppID: "cli_env",
			NotesDir:       "/vault_file",
			LLMCLI:         model.LLMCLIClaude,
			NotesInterval:  time.Hour,
		}, config)
	})
	t.Run("when config.json turns botmux notifications on and the environment turns them off, they are off", func(t *testing.T) {
		impl := &service_impl.ConfigServiceImpl{
			ConfigRepo: &fakeConfigRepo{stored: &model.Config{UrgentBotmuxNotify: new(true)}},
			EnvReader:  &fakeEnvConfigReader{config: &model.Config{UrgentBotmuxNotify: new(false)}},
		}

		config, err := impl.Resolve(ctx, &model.Config{})

		require.NoError(t, err)
		assert.False(t, config.UrgentBotmuxNotifyOn())
	})
	t.Run("when there is no config.json, takes the environment and the defaults", func(t *testing.T) {
		impl := &service_impl.ConfigServiceImpl{
			ConfigRepo: &fakeConfigRepo{},
			EnvReader:  &fakeEnvConfigReader{config: &model.Config{UserOpenID: "ou_env", NotesInterval: 2 * time.Hour}},
		}

		config, err := impl.Resolve(ctx, &model.Config{})

		require.NoError(t, err)
		assert.Equal(t, &model.Config{UserOpenID: "ou_env", LLMCLI: model.LLMCLIAgy, NotesInterval: 2 * time.Hour}, config)
	})
	t.Run("when the environment can not be read, returns its error", func(t *testing.T) {
		envErr := errors.New("KOWALSKI_NOTES_INTERVAL: bad duration")
		impl := &service_impl.ConfigServiceImpl{ConfigRepo: &fakeConfigRepo{}, EnvReader: &fakeEnvConfigReader{err: envErr}}

		_, err := impl.Resolve(ctx, &model.Config{})

		assert.ErrorIs(t, err, envErr)
	})
	t.Run("when config.json can not be read, returns its error", func(t *testing.T) {
		fileErr := errors.New("config.json: unknown field")
		impl := &service_impl.ConfigServiceImpl{ConfigRepo: &fakeConfigRepo{getErr: fileErr}, EnvReader: &fakeEnvConfigReader{}}

		_, err := impl.Resolve(ctx, &model.Config{})

		assert.ErrorIs(t, err, fileErr)
	})
	t.Run("when the resolved config is not valid, returns the validation error", func(t *testing.T) {
		impl := &service_impl.ConfigServiceImpl{ConfigRepo: &fakeConfigRepo{stored: stored}, EnvReader: &fakeEnvConfigReader{}}

		_, err := impl.Resolve(ctx, &model.Config{LLMCLI: "gpt"})

		assert.ErrorIs(t, err, model.ErrUnknownLLMCLI)
	})
}
