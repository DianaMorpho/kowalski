package facade

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

// fakeConfigService resolves the flags by filling the empty LLM CLI with agy.
type fakeConfigService struct {
	flags []*model.Config
	err   error
}

func (s *fakeConfigService) Resolve(ctx context.Context, flags *model.Config) (*model.Config, error) {
	s.flags = append(s.flags, flags)
	if s.err != nil {
		return nil, s.err
	}
	resolved := *flags
	if resolved.LLMCLI == "" {
		resolved.LLMCLI = model.LLMCLIAgy
	}
	return &resolved, nil
}

type fakeSetupService struct {
	report   *model.SetupReport
	err      error
	requests []*model.SetupRequest
	resets   []bool
}

func (s *fakeSetupService) Plan(ctx context.Context, request *model.SetupRequest) *model.SetupReport {
	s.requests = append(s.requests, request)
	return s.report
}

func (s *fakeSetupService) Install(ctx context.Context, request *model.SetupRequest) (*model.SetupReport, error) {
	s.requests = append(s.requests, request)
	return s.report, s.err
}

func (s *fakeSetupService) Inspect(ctx context.Context, request *model.SetupRequest) *model.SetupReport {
	s.requests = append(s.requests, request)
	return s.report
}

func (s *fakeSetupService) Reset(ctx context.Context, purge bool) (*model.SetupReport, error) {
	s.resets = append(s.resets, purge)
	return s.report, s.err
}

func newSetupReport(statuses ...model.SetupStatus) *model.SetupReport {
	report := &model.SetupReport{}
	for i, status := range statuses {
		report.Add(model.SetupStepHooks, string(rune('a'+i)), status, "detail", "fix")
	}
	return report
}

// TestSetupFacadePlan covers:
// - when planning, resolves the config from the input and asks for the service unless --no-service is given
// - when --no-service is given, asks for no service
// - when the config can not be resolved, returns the error without planning
// - when every item is ok or skipped, the view is ready and lists the items with the home
// - when an item is pending or blocked, the view is not ready
func TestSetupFacadePlan(t *testing.T) {
	ctx := context.Background()

	t.Run("when planning, resolves the config from the input and asks for the service unless --no-service is given", func(t *testing.T) {
		configService, setupService := &fakeConfigService{}, &fakeSetupService{report: newSetupReport()}
		f := &facade.SetupFacade{Home: "/kow", ConfigService: configService, SetupService: setupService}

		_, err := f.Plan(ctx, &facade.SetupInput{Config: facade.ConfigInput{UserOpenID: " ou_user ", NotesDir: "/vault"}})

		require.NoError(t, err)
		require.Len(t, setupService.requests, 1)
		assert.Equal(t, &model.SetupRequest{
			Config:  &model.Config{UserOpenID: "ou_user", NotesDir: "/vault", LLMCLI: model.LLMCLIAgy},
			Service: true,
		}, setupService.requests[0])
	})
	t.Run("when --no-service is given, asks for no service", func(t *testing.T) {
		setupService := &fakeSetupService{report: newSetupReport()}
		f := &facade.SetupFacade{ConfigService: &fakeConfigService{}, SetupService: setupService}

		_, err := f.Plan(ctx, &facade.SetupInput{NoService: true})

		require.NoError(t, err)
		assert.False(t, setupService.requests[0].Service)
	})
	t.Run("when the config can not be resolved, returns the error without planning", func(t *testing.T) {
		resolveErr := errors.New("config.json: unknown field")
		setupService := &fakeSetupService{report: newSetupReport()}
		f := &facade.SetupFacade{ConfigService: &fakeConfigService{err: resolveErr}, SetupService: setupService}

		_, err := f.Plan(ctx, &facade.SetupInput{})

		assert.ErrorIs(t, err, resolveErr)
		assert.Empty(t, setupService.requests)
	})
	t.Run("when every item is ok or skipped, the view is ready and lists the items with the home", func(t *testing.T) {
		f := &facade.SetupFacade{Home: "/kow", ConfigService: &fakeConfigService{}, SetupService: &fakeSetupService{report: newSetupReport(model.SetupOK, model.SetupSkipped)}}

		view, err := f.Plan(ctx, &facade.SetupInput{})

		require.NoError(t, err)
		assert.Equal(t, &facade.SetupReportView{
			Home: "/kow",
			Items: []*facade.SetupItemView{
				{Step: "hooks", Name: "a", Status: "ok", Detail: "detail", Fix: "fix"},
				{Step: "hooks", Name: "b", Status: "skipped", Detail: "detail", Fix: "fix"},
			},
			Ready: true,
		}, view)
	})
	t.Run("when an item is pending or blocked, the view is not ready", func(t *testing.T) {
		for _, status := range []model.SetupStatus{model.SetupPending, model.SetupBlocked} {
			f := &facade.SetupFacade{ConfigService: &fakeConfigService{}, SetupService: &fakeSetupService{report: newSetupReport(model.SetupOK, status)}}

			view, err := f.Plan(ctx, &facade.SetupInput{})

			require.NoError(t, err)
			assert.False(t, view.Ready, status)
		}
	})
}

// TestSetupFacadeInstall covers:
// - when install stops before a step, the view keeps the changes and the step
// - when install fails, returns the error
func TestSetupFacadeInstall(t *testing.T) {
	ctx := context.Background()

	t.Run("when install stops before a step, the view keeps the changes and the step", func(t *testing.T) {
		report := newSetupReport(model.SetupBlocked)
		report.Changes, report.StoppedBefore = []string{"wrote config.json"}, model.SetupStepHooks
		setupService := &fakeSetupService{report: report}
		f := &facade.SetupFacade{ConfigService: &fakeConfigService{}, SetupService: setupService}

		view, err := f.Install(ctx, &facade.SetupInput{})

		require.NoError(t, err)
		assert.Equal(t, []string{"wrote config.json"}, view.Changes)
		assert.Equal(t, "hooks", view.StoppedBefore)
		assert.False(t, view.Ready)
		assert.True(t, setupService.requests[0].Service)
	})
	t.Run("when install fails, returns the error", func(t *testing.T) {
		installErr := errors.New("disk full")
		f := &facade.SetupFacade{ConfigService: &fakeConfigService{}, SetupService: &fakeSetupService{err: installErr}}

		_, err := f.Install(ctx, &facade.SetupInput{})

		assert.ErrorIs(t, err, installErr)
	})
}

// TestSetupFacadeInspect covers:
// - when inspecting, resolves the config and returns the view of the report
func TestSetupFacadeInspect(t *testing.T) {
	t.Run("when inspecting, resolves the config and returns the view of the report", func(t *testing.T) {
		setupService := &fakeSetupService{report: newSetupReport(model.SetupOK)}
		f := &facade.SetupFacade{Home: "/kow", ConfigService: &fakeConfigService{}, SetupService: setupService}

		view, err := f.Inspect(context.Background(), &facade.SetupInput{Config: facade.ConfigInput{UserOpenID: "ou_user"}})

		require.NoError(t, err)
		assert.True(t, view.Ready)
		assert.Equal(t, "ou_user", setupService.requests[0].Config.UserOpenID)
	})
}

// TestSetupFacadeReset covers:
// - when reset is not confirmed, returns an error and does not reset
// - when reset is confirmed, resets with purge as given and returns the changes
// - when reset fails part way, returns the view of what it changed with the error
func TestSetupFacadeReset(t *testing.T) {
	ctx := context.Background()

	t.Run("when reset is not confirmed, returns an error and does not reset", func(t *testing.T) {
		setupService := &fakeSetupService{report: newSetupReport()}
		f := &facade.SetupFacade{ConfigService: &fakeConfigService{}, SetupService: setupService}

		view, err := f.Reset(ctx, true, false)

		assert.ErrorContains(t, err, "--yes")
		assert.Nil(t, view)
		assert.Empty(t, setupService.resets)
	})
	t.Run("when reset is confirmed, resets with purge as given and returns the changes", func(t *testing.T) {
		report := &model.SetupReport{Changes: []string{"removed 2 claude hooks", "deleted the Kowalski home"}}
		setupService := &fakeSetupService{report: report}
		f := &facade.SetupFacade{Home: "/kow", ConfigService: &fakeConfigService{}, SetupService: setupService}

		view, err := f.Reset(ctx, true, true)

		require.NoError(t, err)
		assert.Equal(t, []bool{true}, setupService.resets)
		assert.Equal(t, report.Changes, view.Changes)
		assert.Equal(t, "/kow", view.Home)
	})
	t.Run("when reset fails part way, returns the view of what it changed with the error", func(t *testing.T) {
		resetErr := errors.New("settings.json is not valid JSON")
		report := &model.SetupReport{Changes: []string{"removed 6 botmux hooks"}}
		f := &facade.SetupFacade{ConfigService: &fakeConfigService{}, SetupService: &fakeSetupService{report: report, err: resetErr}}

		view, err := f.Reset(ctx, false, true)

		assert.ErrorIs(t, err, resetErr)
		require.NotNil(t, view)
		assert.Equal(t, []string{"removed 6 botmux hooks"}, view.Changes)
	})
}

// TestConfigFacadeResolve covers:
// - when the input has values, trims them, lowercases the LLM CLI and passes the notes interval
// - when the config can not be resolved, returns the error
func TestConfigFacadeResolve(t *testing.T) {
	ctx := context.Background()

	t.Run("when the input has values, trims them, lowercases the LLM CLI and passes the notes interval", func(t *testing.T) {
		configService := &fakeConfigService{}
		f := &facade.ConfigFacade{ConfigService: configService}

		config, err := f.Resolve(ctx, &facade.ConfigInput{
			UserOpenID:         " ou_user ",
			UrgentBotAppID:     " cli_bot ",
			UrgentBotmuxNotify: new(true),
			LLMCLI:             " Claude ",
			NotesInterval:      30 * time.Minute,
			NotesDir:           "\t/vault\n",
			ObsidianVault:      " work ",
			DashboardPort:      8421,
			MessageLinkCmd:     " chat-links --as user\n",
		})

		require.NoError(t, err)
		want := &model.Config{
			UserOpenID:         "ou_user",
			UrgentBotAppID:     "cli_bot",
			UrgentBotmuxNotify: new(true),
			LLMCLI:             model.LLMCLIClaude,
			NotesInterval:      30 * time.Minute,
			NotesDir:           "/vault",
			ObsidianVault:      "work",
			DashboardPort:      8421,
			MessageLinkCmd:     "chat-links --as user",
		}
		assert.Equal(t, []*model.Config{want}, configService.flags)
		assert.Equal(t, want, config)
	})
	t.Run("when the config can not be resolved, returns the error", func(t *testing.T) {
		resolveErr := errors.New("unknown LLM CLI")
		f := &facade.ConfigFacade{ConfigService: &fakeConfigService{err: resolveErr}}

		_, err := f.Resolve(ctx, &facade.ConfigInput{})

		assert.ErrorIs(t, err, resolveErr)
	})
}
