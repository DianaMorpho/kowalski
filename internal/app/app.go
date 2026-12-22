package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/component/backendcmd"
	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/component/envconfig"
	"github.com/DianaMorpho/kowalski/internal/component/eventbus"
	"github.com/DianaMorpho/kowalski/internal/component/graderules"
	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/component/localnotes"
	"github.com/DianaMorpho/kowalski/internal/component/messagelink"
	"github.com/DianaMorpho/kowalski/internal/component/notify"
	"github.com/DianaMorpho/kowalski/internal/component/wakesignal"
	"github.com/DianaMorpho/kowalski/internal/component/worklogcmd"
	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo/repo_impl"
	"github.com/DianaMorpho/kowalski/internal/service/service_impl"
)

const (
	databaseFileName     = "kowalski.db"
	configFileName       = "config.json"
	runLogFileName       = "run.log"
	gradeRulesFileName   = "grade_rules.json"
	botProfilesFileName  = "bot_profiles.json"
	modelPricingFileName = "model_pricing.json"
	wakeSocketFileName   = "kow.sock"
	inboxDirName         = "inbox"
	classifyTimeout      = 10 * time.Minute
	notesTimeout         = 10 * time.Minute
	gradeTimeout         = 5 * time.Minute
	summaryTimeout       = 5 * time.Minute
	routeTimeout         = 2 * time.Minute
	handoffTimeout       = 2 * time.Minute
	triageTimeout        = 3 * time.Minute
	// dashboardSessionTTL is how long the dashboard shows the sessions of one botmux observe.
	dashboardSessionTTL = 10 * time.Second
)

type App struct {
	DirectionFacade       *facade.DirectionFacade
	MessageFacade         *facade.MessageFacade
	ReplyDelayFacade      *facade.ReplyDelayFacade
	ClassifyFacade        *facade.ClassifyFacade
	GradeFacade           *facade.GradeFacade
	DecisionItemFacade    *facade.DecisionItemFacade
	DecisionSummaryFacade *facade.DecisionSummaryFacade
	RoundFacade           *facade.RoundFacade
	SessionFacade         *facade.SessionFacade
	HealthFacade          *facade.HealthFacade
	EventFacade           *facade.EventFacade
	TaskFacade            *facade.TaskFacade
	UsageFacade           *facade.UsageFacade
	WorklogFacade         *facade.WorklogFacade
	NodeFacade            *facade.NodeFacade
	BackendFacade         *facade.BackendFacade

	db *gorm.DB
}

func Home() (string, error) {
	if home := os.Getenv("KOWALSKI_HOME"); home != "" {
		return home, nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home dir: %w", err)
	}
	return defaultHome(userHome), nil
}

// NewSendCheckFacade checks the sends of the session a hook runs in, reading the tasks and the messages of home
// read-only to tell the sessions that run a task; without a database every session sends as one the user runs. close
// closes the database.
func NewSendCheckFacade(ctx context.Context, home string) (check *facade.SendCheckFacade, close func()) {
	impl := &service_impl.SendCheckServiceImpl{
		SendCommandReader: botmux.SendCommandReader{},
		HookSessionReader: botmux.HookSessionReader{},
		Config:            &model.Config{},
		Now:               time.Now,
	}
	check, close = &facade.SendCheckFacade{SendCheckService: impl}, func() {}
	db, found := openReadOnlyDB(home)
	if !found {
		return check, close
	}
	if config, found := readHookConfig(ctx, home); found {
		impl.Config = config
	}
	if reader, err := botmux.NewOpenIDReader(); err == nil {
		impl.OpenIDReader = reader
	}
	impl.ManagedThreadRepo = &repo_impl.ManagedThreadRepoImpl{DB: db, ManagedThreadDao: &dal.ManagedThreadDao{}}
	impl.MessageRepo = &repo_impl.MessageRepoImpl{DB: db, MessageDao: &dal.MessageDao{}}
	impl.InboxRepo = newInboxRepo(home)
	return check, func() { _ = closeDB(db) }
}

// openReadOnlyDB opens the database of home for a hook of a session Kowalski manages, and returns false for any other
// session or when home has no database.
func openReadOnlyDB(home string) (*gorm.DB, bool) {
	if home == "" || !(botmux.HookSessionReader{}).Read().ManagedByKowalski() {
		return nil, false
	}
	path := filepath.Join(home, databaseFileName)
	if _, err := os.Stat(path); err != nil {
		return nil, false
	}
	db, err := dal.OpenReadOnly(path)
	if err != nil {
		return nil, false
	}
	return db, true
}

// readHookConfig resolves the config of home for a hook of a session Kowalski manages, and returns false for any other
// session or a config kow can not read.
func readHookConfig(ctx context.Context, home string) (*model.Config, bool) {
	if home == "" || !(botmux.HookSessionReader{}).Read().ManagedByKowalski() {
		return nil, false
	}
	config, err := newConfigService(home).Resolve(ctx, &model.Config{})
	return config, err == nil
}

// NewSessionRulesFacade gives the session rules: the deputy's to the Kowalski bot's session, by the config of home, and
// the rules of a task's session to the sessions that run one, reading the tasks of home read-only; without a database
// it gives every other session the rules of a session the user runs. close closes the database.
func NewSessionRulesFacade(ctx context.Context, home string) (rules *facade.SessionRulesFacade, close func()) {
	impl := &service_impl.SessionRulesServiceImpl{HookSessionReader: botmux.HookSessionReader{}, Home: home, KowPath: kowPath()}
	rules, close = &facade.SessionRulesFacade{SessionRulesService: impl}, func() {}
	if config, found := readHookConfig(ctx, home); found {
		impl.Config = config
	}
	db, found := openReadOnlyDB(home)
	if !found {
		return rules, close
	}
	impl.ManagedThreadRepo = &repo_impl.ManagedThreadRepoImpl{DB: db, ManagedThreadDao: &dal.ManagedThreadDao{}}
	return rules, func() { _ = closeDB(db) }
}

// kowPath is the kow binary that runs, or kow from the PATH when the system can not tell.
func kowPath() string {
	path, err := os.Executable()
	if err != nil {
		return "kow"
	}
	return path
}

// DeputyRole returns the instructions that make a botmux bot Kowalski's deputy.
func DeputyRole() string {
	return (&service_impl.SessionRulesServiceImpl{}).DeputyRole()
}

func NewInboxFacade(home string) *facade.InboxFacade {
	return &facade.InboxFacade{
		InboxService: &service_impl.InboxServiceImpl{
			InboxRepo:         newInboxRepo(home),
			HookSessionReader: botmux.HookSessionReader{},
			SendCommandReader: botmux.SendCommandReader{},
		},
	}
}

func newInboxRepo(home string) *repo_impl.InboxRepoImpl {
	return &repo_impl.InboxRepoImpl{InboxDao: &dal.InboxDao{Dir: filepath.Join(home, inboxDirName)}}
}

func WakeSocketPath(home string) string {
	return filepath.Join(home, wakeSocketFileName)
}

// Init creates the database of home and the notes vault, and returns their paths.
func Init(ctx context.Context, home string, config *model.Config) (string, string, error) {
	database := newDatabaseFile(home)
	if err := database.Create(); err != nil {
		return "", "", err
	}
	notesDir := config.NotesPath(home)
	if err := localnotes.NewStore(notesDir).Init(ctx); err != nil {
		return "", "", err
	}
	return database.Path, notesDir, nil
}

func newDatabaseFile(home string) *dal.DatabaseFile {
	return &dal.DatabaseFile{Path: filepath.Join(home, databaseFileName)}
}

// NewConfigFacade resolves the config of home from the command line, the KOWALSKI_ environment variables and config.json.
func NewConfigFacade(home string) *facade.ConfigFacade {
	return &facade.ConfigFacade{ConfigService: newConfigService(home)}
}

func newConfigService(home string) *service_impl.ConfigServiceImpl {
	return &service_impl.ConfigServiceImpl{
		ConfigRepo: &repo_impl.ConfigRepoImpl{ConfigDao: &dal.ConfigDao{Path: filepath.Join(home, configFileName)}},
		EnvReader:  envconfig.Reader{Getenv: os.Getenv},
	}
}

// Open opens the database in home and builds the app with the config.
func Open(home string, config *model.Config) (*App, error) {
	path := filepath.Join(home, databaseFileName)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("database %s not found, run kow init first", path)
	}
	db, err := dal.Open(path)
	if err != nil {
		return nil, err
	}
	if err := dal.Migrate(db); err != nil {
		closeDB(db)
		return nil, err
	}
	directionRepo := &repo_impl.DirectionRepoImpl{DB: db, DirectionDao: &dal.DirectionDao{}}
	botmuxSessionLister, err := botmux.NewSessionLister()
	if err != nil {
		closeDB(db)
		return nil, err
	}
	startedSessionRepo := &repo_impl.StartedSessionRepoImpl{DB: db, StartedSessionDao: &dal.StartedSessionDao{}}
	remoteNodeRepo := &repo_impl.RemoteNodeRepoImpl{DB: db, RemoteNodeDao: &dal.RemoteNodeDao{}}
	nodeCommandRepo := &repo_impl.NodeCommandRepoImpl{DB: db, RemoteNodeCommandDao: &dal.RemoteNodeCommandDao{}}
	// The services see the sessions of this machine's botmux and those the kow nodes on other machines reported.
	withRemote := func(local service_impl.SessionLister) service_impl.SessionLister {
		return &service_impl.CompositeSessionLister{Local: local, RemoteNodeRepo: remoteNodeRepo, Now: time.Now}
	}
	sessionLister := &service_impl.StartedSessionMarker{Lister: withRemote(botmuxSessionLister), StartedSessionRepo: startedSessionRepo}
	turnSendReader, err := botmux.NewTurnSendReader()
	if err != nil {
		closeDB(db)
		return nil, err
	}
	openIDReader, err := botmux.NewOpenIDReader()
	if err != nil {
		closeDB(db)
		return nil, err
	}
	transcriptReader := botmux.TranscriptReader{}
	sessionController := botmux.NewSessionController()
	dashboardSessionLister := &service_impl.StartedSessionMarker{
		Lister:             withRemote(botmux.NewCachedSessionLister(botmuxSessionLister, dashboardSessionTTL)),
		StartedSessionRepo: startedSessionRepo,
	}
	events := eventbus.New()
	obsidianVault := config.ObsidianVaultName(home)
	messageRepo := &repo_impl.MessageRepoImpl{DB: db, MessageDao: &dal.MessageDao{}}
	managedThreadRepo := &repo_impl.ManagedThreadRepoImpl{DB: db, ManagedThreadDao: &dal.ManagedThreadDao{}}
	tokenUsageRepo := &repo_impl.TokenUsageRepoImpl{DB: db, TokenUsageDao: &dal.TokenUsageDao{}}
	impactEventRepo := &repo_impl.ImpactEventRepoImpl{DB: db, ImpactEventDao: &dal.ImpactEventDao{}}
	impactRecorder := &service_impl.ImpactRecorder{ImpactEventRepo: impactEventRepo, ErrorLog: os.Stderr, Now: time.Now}
	modelPriceRepo := &repo_impl.ModelPriceRepoImpl{ModelPricingDao: &dal.ModelPricingDao{Path: filepath.Join(home, modelPricingFileName)}}
	taskService := &service_impl.TaskServiceImpl{
		ManagedThreadRepo: managedThreadRepo,
		MessageRepo:       messageRepo,
		TokenUsageRepo:    tokenUsageRepo,
		DirectionRepo:     directionRepo,
		BotProfileRepo:    &repo_impl.BotProfileRepoImpl{BotProfilesDao: &dal.BotProfilesDao{Path: filepath.Join(home, botProfilesFileName)}},
		Messenger:         botmux.NewThreadMessenger(),
		Recycler: &service_impl.CompositeSessionRecycler{
			Local:           botmux.NewSessionRecycler(),
			RemoteNodeRepo:  remoteNodeRepo,
			NodeCommandRepo: nodeCommandRepo,
			Wait:            service_impl.DefaultNodeCommandWait,
			Poll:            service_impl.DefaultNodeCommandPoll,
			Now:             time.Now,
		},
		SessionLister:  sessionLister,
		OpenIDReader:   openIDReader,
		Events:         events,
		ImpactRecorder: impactRecorder,
		Config:         config,
		Now:            time.Now,
	}
	usageService := &service_impl.UsageServiceImpl{
		TokenUsageRepo:     tokenUsageRepo,
		DirectionRepo:      directionRepo,
		ManagedThreadRepo:  managedThreadRepo,
		ModelPriceRepo:     modelPriceRepo,
		SessionTokenReader: botmux.NewSessionTokenReader(),
		Config:             config,
		Now:                time.Now,
	}
	messageSyncService := &service_impl.MessageSyncServiceImpl{
		MessageRepo:      messageRepo,
		InboxRepo:        newInboxRepo(home),
		SessionLister:    sessionLister,
		TranscriptReader: transcriptReader,
		TurnSendReader:   turnSendReader,
		HeadlessResults:  sessionController,
		ThreadClaimer:    taskService,
		TokenRecorder:    usageService,
		Now:              time.Now,
	}
	replyDelayService := &service_impl.ReplyDelayServiceImpl{
		SessionLister:    sessionLister,
		TranscriptReader: transcriptReader,
		Now:              time.Now,
	}
	newLLMClient := newAskerFactory(llm.Options{
		CLI:       llm.CLI(config.LLMCLI),
		Bin:       config.LLMBin,
		Model:     config.LLMModel,
		BaseURL:   config.LLMBaseURL,
		APIKeyEnv: config.LLMAPIKeyEnv,
	})
	// newAsker gives each use its own client, whose calls are recorded under the use's purpose.
	newAsker := func(purpose model.LLMPurpose, timeout time.Duration) llm.TimedAsker {
		return newLLMClient(timeout, &service_impl.LLMCallRecorder{
			Purpose:        purpose,
			TokenUsageRepo: tokenUsageRepo,
			Now:            time.Now,
			ErrorLog:       os.Stderr,
		})
	}
	notesStore := localnotes.NewStore(config.NotesPath(home))
	directionService := &service_impl.DirectionServiceImpl{
		DirectionRepo:      directionRepo,
		MessageRepo:        messageRepo,
		NoteCommentRepo:    &repo_impl.NoteCommentRepoImpl{DB: db, NoteCommentDao: &dal.NoteCommentDao{}},
		Asker:              newAsker(model.LLMPurposeNotes, notesTimeout),
		NotesStore:         notesStore,
		Events:             events,
		ObsidianVault:      obsidianVault,
		SessionController:  sessionController,
		StartedSessionRepo: startedSessionRepo,
		ManagedThreadRepo:  managedThreadRepo,
	}
	classifyService := &service_impl.ClassifyServiceImpl{
		Asker:              newAsker(model.LLMPurposeClassify, classifyTimeout),
		SessionLister:      sessionLister,
		TranscriptReader:   transcriptReader,
		TurnSendReader:     turnSendReader,
		DirectionRepo:      directionRepo,
		MessageRepo:        messageRepo,
		ClassifyCursorRepo: &repo_impl.ClassifyCursorRepoImpl{DB: db, ClassifyCursorDao: &dal.ClassifyCursorDao{}},
	}
	gradeService := &service_impl.GradeServiceImpl{
		GradeRepo:    &repo_impl.GradeRepoImpl{DB: db, GradeDao: &dal.GradeDao{}},
		MessageRepo:  messageRepo,
		RuleLoader:   &graderules.Loader{Path: filepath.Join(home, gradeRulesFileName)},
		OpenIDReader: openIDReader,
		Asker:        newAsker(model.LLMPurposeGrade, gradeTimeout),
	}
	decisionItemRepo := &repo_impl.DecisionItemRepoImpl{
		DB:                 db,
		DecisionItemDao:    &dal.DecisionItemDao{},
		DecisionSummaryDao: &dal.DecisionSummaryDao{},
	}
	urgentNotifiers, err := newUrgentNotifiers(config)
	if err != nil {
		closeDB(db)
		return nil, err
	}
	decisionItemService := &service_impl.DecisionItemServiceImpl{
		DecisionItemRepo:  decisionItemRepo,
		MessageRepo:       messageRepo,
		SessionLister:     sessionLister,
		UrgentNotifiers:   urgentNotifiers,
		Events:            events,
		SessionController: sessionController,
		Tasks:             taskService,
	}
	if config.MessageLinkCmd != "" {
		decisionItemService.MessageLinkResolver = messagelink.NewCommand(config.MessageLinkCmd)
	}
	taskService.DirectionService = directionService
	taskService.DecisionItemService = decisionItemService
	taskService.NotesStore = notesStore
	taskService.Asker = newAsker(model.LLMPurposeRoute, routeTimeout)
	taskService.HandoffAsker = newAsker(model.LLMPurposeHandoff, handoffTimeout)
	decisionQueueService := &service_impl.DecisionQueueServiceImpl{
		DecisionItemRepo:  decisionItemRepo,
		MessageRepo:       messageRepo,
		DirectionRepo:     directionRepo,
		SessionLister:     dashboardSessionLister,
		ManagedThreadRepo: managedThreadRepo,
		ObsidianVault:     obsidianVault,
	}
	decisionSummaryService := &service_impl.DecisionSummaryServiceImpl{
		Asker:            newAsker(model.LLMPurposeSummary, summaryTimeout),
		DecisionItemRepo: decisionItemRepo,
		MessageRepo:      messageRepo,
		DirectionRepo:    directionRepo,
		NotesStore:       notesStore,
	}
	triageService := &service_impl.TriageServiceImpl{
		ManagedThreadRepo:   managedThreadRepo,
		MessageRepo:         messageRepo,
		InboxRepo:           newInboxRepo(home),
		MessageSyncService:  messageSyncService,
		DirectionRepo:       directionRepo,
		NotesStore:          notesStore,
		TaskService:         taskService,
		DecisionItemService: decisionItemService,
		UserMessenger:       botmux.NewUserMessenger(),
		UserOpenIDReader:    openIDReader,
		Asker:               newAsker(model.LLMPurposeTriage, triageTimeout),
		Events:              events,
		ImpactRecorder:      impactRecorder,
		Config:              config,
		Now:                 time.Now,
	}
	nodeService := &service_impl.NodeServiceImpl{
		RemoteNodeRepo:  remoteNodeRepo,
		NodeCommandRepo: nodeCommandRepo,
		TranscriptSaver: messageSyncService,
		ThreadClaimer:   taskService,
		TokenRecorder:   usageService,
		Waker:           wakesignal.Notifier{Path: WakeSocketPath(home)},
		Now:             time.Now,
	}
	worklogService := &service_impl.WorklogServiceImpl{
		WorklogRepo:       &repo_impl.WorklogRepoImpl{DB: db, WorklogDao: &dal.WorklogDao{}},
		ImpactEventRepo:   impactEventRepo,
		MessageRepo:       messageRepo,
		TokenUsageRepo:    tokenUsageRepo,
		ModelPriceRepo:    modelPriceRepo,
		DirectionRepo:     directionRepo,
		ManagedThreadRepo: managedThreadRepo,
		SessionLister:     dashboardSessionLister,
		Now:               time.Now,
	}
	if config.WorklogSourceCmd != "" {
		worklogService.Source = worklogcmd.NewSource(config.WorklogSourceCmd)
	}
	if config.WorklogSyncCmd != "" {
		worklogService.Syncer = worklogcmd.NewSync(config.WorklogSyncCmd)
	}
	var backendFacade *facade.BackendFacade
	if config.BackendSwitchCmd != "" {
		backendFacade = &facade.BackendFacade{
			BackendService: &service_impl.BackendServiceImpl{
				Switcher: backendcmd.New(config.BackendSwitchCmd),
			},
		}
	}
	roundRepo := repo_impl.NewRoundRepo()
	roundService := &service_impl.RoundServiceImpl{
		MessageSyncService:     messageSyncService,
		GradeService:           gradeService,
		DecisionItemService:    decisionItemService,
		DecisionSummaryService: decisionSummaryService,
		DirectionService:       directionService,
		ClassifyService:        classifyService,
		TriageService:          triageService,
		TaskService:            taskService,
		LinkDecisionMessages:   config.MessageLinkCmd != "",
		RoundRepo:              roundRepo,
		Events:                 events,
	}
	return &App{
		DirectionFacade:       &facade.DirectionFacade{DirectionService: directionService},
		MessageFacade:         &facade.MessageFacade{MessageSyncService: messageSyncService},
		ReplyDelayFacade:      &facade.ReplyDelayFacade{ReplyDelayService: replyDelayService},
		ClassifyFacade:        &facade.ClassifyFacade{ClassifyService: classifyService},
		GradeFacade:           &facade.GradeFacade{GradeService: gradeService},
		DecisionItemFacade:    &facade.DecisionItemFacade{DecisionItemService: decisionItemService, DecisionQueueService: decisionQueueService},
		DecisionSummaryFacade: &facade.DecisionSummaryFacade{DecisionSummaryService: decisionSummaryService},
		RoundFacade:           &facade.RoundFacade{RoundService: roundService},
		SessionFacade: &facade.SessionFacade{SessionService: &service_impl.SessionServiceImpl{
			SessionLister:    dashboardSessionLister,
			MessageRepo:      messageRepo,
			DirectionRepo:    directionRepo,
			DecisionItemRepo: decisionItemRepo,
		}},
		HealthFacade: &facade.HealthFacade{HealthService: &service_impl.HealthServiceImpl{
			RoundRepo:     roundRepo,
			SessionLister: dashboardSessionLister,
			Config:        config,
			Home:          home,
			PID:           os.Getpid(),
			StartedAt:     time.Now(),
			LookupEnv:     os.LookupEnv,
			NodeService:   nodeService,
		}},
		EventFacade:   &facade.EventFacade{EventService: &service_impl.EventServiceImpl{Subscriber: events}},
		TaskFacade:    &facade.TaskFacade{TaskService: taskService, DirectionService: directionService},
		UsageFacade:   &facade.UsageFacade{UsageService: usageService},
		WorklogFacade: &facade.WorklogFacade{WorklogService: worklogService},
		NodeFacade:    &facade.NodeFacade{NodeService: nodeService},
		BackendFacade: backendFacade,
		db:            db,
	}, nil
}

// newUrgentNotifiers shows urgent decisions as macOS notifications, or writes them to the log of kow run on another
// host, and also sends them through botmux when the config turns that on.
func newUrgentNotifiers(config *model.Config) ([]service_impl.UrgentNotifier, error) {
	var desktop service_impl.UrgentNotifier = &notify.Log{Writer: os.Stderr}
	if runtime.GOOS == "darwin" {
		desktop = notify.NewMacOS()
	}
	notifiers := []service_impl.UrgentNotifier{desktop}
	if !config.UrgentBotmuxNotifyOn() {
		return notifiers, nil
	}
	if err := config.CheckBotmuxNotify(); err != nil {
		return nil, err
	}
	return append(notifiers, botmux.NewPrivateMessageSender(config.UrgentBotAppID, config.UserOpenID)), nil
}

// newAskerFactory returns the factory of the provider's clients, or, when the provider can not be set up, such as a CLI
// binary that can not be found, one of askers that report why.
func newAskerFactory(options llm.Options) llm.Factory {
	newAsker, err := llm.New(options)
	if err != nil {
		return func(time.Duration, llm.CallObserver) llm.TimedAsker { return unavailableAsker{err: err} }
	}
	return newAsker
}

type unavailableAsker struct {
	err error
}

func (a unavailableAsker) Ask(ctx context.Context, prompt string, schema json.RawMessage, out any) error {
	return a.err
}

func (a unavailableAsker) AskText(ctx context.Context, prompt string) (string, error) {
	return "", a.err
}

func (a *App) Close() error {
	return closeDB(a.db)
}

func closeDB(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get database handle: %w", err)
	}
	return sqlDB.Close()
}
