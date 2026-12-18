package service_impl

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

// WorklogSource measures the effort of the sessions outside Kowalski, on the local days from firstDay to lastDay.
type WorklogSource interface {
	Read(ctx context.Context, firstDay, lastDay string) ([]*model.ExternalEffort, error)
}

// WorklogSyncer records the worklog outside Kowalski, or says what it would record in preview mode.
type WorklogSyncer interface {
	Sync(ctx context.Context, mode model.WorklogSyncMode, worklog json.RawMessage) (*model.WorklogSyncResult, error)
}

type WorklogServiceImpl struct {
	WorklogRepo       repo.WorklogRepo
	ImpactEventRepo   repo.ImpactEventRepo
	MessageRepo       repo.MessageRepo
	TokenUsageRepo    repo.TokenUsageRepo
	ModelPriceRepo    repo.ModelPriceRepo
	DirectionRepo     repo.DirectionRepo
	ManagedThreadRepo repo.ManagedThreadRepo
	// SessionLister tells the sessions of all machines, which bot runs each, and which another agent started; nil, or
	// botmux failing, leaves the worklog without that, with a warning when it fails.
	SessionLister SessionLister
	// Source measures the effort outside Kowalski; nil estimates every session from its messages.
	Source WorklogSource
	// Syncer records the worklog outside Kowalski; nil syncs nothing.
	Syncer WorklogSyncer
	Now    func() time.Time
}

func (impl *WorklogServiceImpl) SyncConfigured() bool {
	return impl.Syncer != nil
}

func (impl *WorklogServiceImpl) Sync(ctx context.Context, mode model.WorklogSyncMode, worklog json.RawMessage) (*model.WorklogSyncResult, error) {
	if impl.Syncer == nil {
		return nil, model.ErrWorklogSyncNotConfigured
	}
	return impl.Syncer.Sync(ctx, mode, worklog)
}

// worklogFacts is what the worklog knows of the sessions besides their messages.
type worklogFacts struct {
	sessions   map[string]*model.Session
	tasks      map[string]*model.ManagedThread
	directions []*model.Direction
	// directionIDs are the directions the sessions are in now.
	directionIDs map[string]int64
	known        map[string]bool
	titles       map[string]string
	warnings     []string
}

func (f *worklogFacts) agentSubSession(sessionID string) bool {
	session := f.sessions[sessionID]
	return session != nil && session.IsAgentSubSession()
}

func (impl *WorklogServiceImpl) Report(ctx context.Context, query *model.WorklogQuery) (*model.WorklogReport, error) {
	r, err := model.NewWorklogRange(query.Window, query.From, query.To, impl.Now())
	if err != nil {
		return nil, err
	}
	facts, err := impl.facts(ctx)
	if err != nil {
		return nil, err
	}
	workSessions, err := impl.WorklogRepo.ListWorkSessions(ctx, r.Span())
	if err != nil {
		return nil, err
	}
	effortSessions := xslices.Map(slices.Sorted(maps.Keys(workSessions)), func(sessionID string) *model.EffortSession {
		return &model.EffortSession{
			SessionID:       sessionID,
			AgentSubSession: facts.agentSubSession(sessionID),
			ManagedTask:     facts.tasks[sessionID] != nil,
			Messages:        workSessions[sessionID],
		}
	})
	estimated := xslices.FlatMap(effortSessions, func(session *model.EffortSession) []*model.SessionDayEffort {
		return model.EstimateEffort(session, r.Location)
	})
	efforts := model.MergeEffort(estimated, impl.readSource(ctx, r, estimated, facts), model.EffortSessionFacts{
		Known:           func(sessionID string) bool { return facts.known[sessionID] },
		AgentSubSession: facts.agentSubSession,
	})
	usageRows, err := impl.TokenUsageRepo.ListSessionUsage(ctx, r.FirstDay)
	if err != nil {
		return nil, err
	}
	usageRows = xslices.Filter(usageRows, func(row *model.SessionUsageRow) bool { return !row.IsBaseline && r.ContainsDay(row.Day) })
	prices, err := impl.ModelPriceRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	impact, err := impl.impact(ctx, r, effortSessions, usageRows)
	if err != nil {
		return nil, err
	}
	shown := xslices.Uniq(append(
		xslices.Map(xslices.Filter(efforts, func(effort *model.SessionDayEffort) bool { return r.ContainsDay(effort.Day) }), func(effort *model.SessionDayEffort) string { return effort.SessionID }),
		xslices.Map(usageRows, func(row *model.SessionUsageRow) string { return row.SessionID })...,
	))
	sessionInfos, err := impl.sessionInfos(ctx, shown, facts)
	if err != nil {
		return nil, err
	}
	return model.BuildWorklog(&model.WorklogInput{
		Range:                    r,
		Efforts:                  efforts,
		Sessions:                 sessionInfos,
		SessionDirectionIDs:      facts.directionIDs,
		Directions:               facts.directions,
		UsageRows:                usageRows,
		Prices:                   model.NewPriceTable(prices),
		Impact:                   impact,
		SyncConfigured:           impl.Syncer != nil,
		ExternalSourceConfigured: impl.Source != nil,
		Warnings:                 facts.warnings,
	}), nil
}

// facts reads the sessions, tasks and directions Kowalski knows; a session list that fails leaves a warning, since the
// stored messages still tell the effort.
func (impl *WorklogServiceImpl) facts(ctx context.Context) (*worklogFacts, error) {
	facts := &worklogFacts{sessions: map[string]*model.Session{}, known: map[string]bool{}, titles: map[string]string{}}
	if impl.SessionLister != nil {
		sessions, _, err := impl.SessionLister.List(ctx)
		if err != nil {
			facts.warnings = append(facts.warnings, fmt.Sprintf("读取会话列表失败，未区分 Agent 子会话和所在主机：%v", err))
		}
		for _, session := range sessions {
			facts.sessions[session.ID] = session
			facts.known[session.ID] = true
			facts.titles[session.ID] = session.Title
		}
	}
	tasks, err := impl.ManagedThreadRepo.List(ctx, &model.ManagedThreadQuery{Statuses: model.AllManagedThreadStatuses()})
	if err != nil {
		return nil, err
	}
	// The list is newest first, so each session keeps its newest task.
	facts.tasks = map[string]*model.ManagedThread{}
	for _, task := range tasks {
		if _, found := facts.tasks[task.SessionID]; task.SessionID != "" && !found {
			facts.tasks[task.SessionID] = task
			facts.known[task.SessionID] = true
		}
	}
	if facts.directions, err = impl.DirectionRepo.List(ctx); err != nil {
		return nil, err
	}
	facts.directionIDs = directionIDsBySession(facts.directions)
	for sessionID := range facts.directionIDs {
		facts.known[sessionID] = true
	}
	knownSessions, err := impl.MessageRepo.ListKnownSessions(ctx)
	if err != nil {
		return nil, err
	}
	for _, known := range knownSessions {
		facts.known[known.ID] = true
		facts.titles[known.ID] = cmp.Or(facts.titles[known.ID], known.Title)
	}
	snapshotTitles, err := impl.TokenUsageRepo.ListSessionTitles(ctx)
	if err != nil {
		return nil, err
	}
	for sessionID, title := range snapshotTitles {
		facts.titles[sessionID] = cmp.Or(facts.titles[sessionID], title)
	}
	return facts, nil
}

// readSource reads the measures of the range's days, from the first day with an estimate for the window all; a
// command that fails leaves the estimates, with a warning on facts.
func (impl *WorklogServiceImpl) readSource(ctx context.Context, r *model.WorklogRange, estimated []*model.SessionDayEffort, facts *worklogFacts) []*model.ExternalEffort {
	if impl.Source == nil {
		return nil
	}
	firstDay := r.FirstDay
	if firstDay == "" {
		firstDay = r.LastDay
		for _, effort := range estimated {
			firstDay = min(firstDay, effort.Day)
		}
	}
	external, err := impl.Source.Read(ctx, firstDay, r.LastDay)
	if err != nil {
		facts.warnings = append(facts.warnings, fmt.Sprintf("外部工时来源读取失败，已改用 Kowalski 估算：%v", err))
		return nil
	}
	return external
}

// sessionInfos are what the worklog shows of the sessions besides their effort: the session's title, bot and machine,
// its newest task, and the start of its newest answer.
func (impl *WorklogServiceImpl) sessionInfos(ctx context.Context, sessionIDs []string, facts *worklogFacts) (map[string]*model.WorklogSessionInfo, error) {
	infos := make(map[string]*model.WorklogSessionInfo, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		info := &model.WorklogSessionInfo{Title: facts.titles[sessionID], Task: facts.tasks[sessionID]}
		if session := facts.sessions[sessionID]; session != nil {
			info.BotName, info.NodeID = session.BotName, session.NodeID
		}
		latest, err := impl.MessageRepo.LastFinalSessionMessage(ctx, sessionID)
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return nil, err
		}
		if latest != nil {
			info.LatestSummary = model.LatestSummaryOf(latest.Text)
		}
		infos[sessionID] = info
	}
	return infos, nil
}

// impact counts what Kowalski did in the user's place over the range. The answers and push backs from before it
// recorded its triage count from the messages it posted then, so no turn counts twice.
func (impl *WorklogServiceImpl) impact(ctx context.Context, r *model.WorklogRange, sessions []*model.EffortSession, usageRows []*model.SessionUsageRow) (*model.MissionImpact, error) {
	span := r.Span()
	grades, err := impl.WorklogRepo.CountGrades(ctx, span)
	if err != nil {
		return nil, err
	}
	events, err := impl.ImpactEventRepo.ListTriageEvents(ctx, span)
	if err != nil {
		return nil, err
	}
	firstEventAt, err := impl.ImpactEventRepo.FirstTriageEventAt(ctx)
	if err != nil {
		return nil, err
	}
	var posted map[model.SendKind]int
	if historical := model.HistoricalTriageSpan(span, firstEventAt); !historical.IsEmpty() {
		if posted, err = impl.WorklogRepo.CountPostedSends(ctx, historical, model.SendAnswer, model.SendPushback); err != nil {
			return nil, err
		}
	}
	items, err := impl.WorklogRepo.ListDecisionItems(ctx, span)
	if err != nil {
		return nil, err
	}
	notesUpdates, err := impl.WorklogRepo.CountNotesUpdates(ctx, r)
	if err != nil {
		return nil, err
	}
	resolvedComments, err := impl.WorklogRepo.CountResolvedComments(ctx, span)
	if err != nil {
		return nil, err
	}
	routes, err := impl.ImpactEventRepo.ListRouteEvents(ctx, span)
	if err != nil {
		return nil, err
	}
	handovers := model.HandoversIn(xslices.FlatMap(sessions, (*model.EffortSession).Handovers), span)
	cacheTokens := model.TokenCounts{}
	for _, row := range usageRows {
		cacheTokens = cacheTokens.Add(row.Tokens)
	}
	return &model.MissionImpact{
		NoiseFilter:    model.NewNoiseFilterImpact(grades),
		Deputy:         model.NewDeputyImpact(events, posted),
		Decision:       model.NewDecisionImpact(items, handovers),
		MemoryAndCache: model.NewMemoryImpact(notesUpdates, resolvedComments, routes, cacheTokens),
	}, nil
}
