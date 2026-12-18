package service_impl

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

const (
	// sessionTokenReadLimit is how many open sessions one round reads the tokens of; the others wait for the next rounds.
	sessionTokenReadLimit   = 30
	sessionTokenReadWorkers = 4
)

type UsageServiceImpl struct {
	TokenUsageRepo    repo.TokenUsageRepo
	DirectionRepo     repo.DirectionRepo
	ManagedThreadRepo repo.ManagedThreadRepo
	ModelPriceRepo    repo.ModelPriceRepo
	// SessionTokenReader reads the tokens of the open sessions, which botmux observe lists without them; nil records only
	// the sessions botmux observe counted.
	SessionTokenReader SessionTokenReader
	Config             *model.Config
	Now                func() time.Time
}

// SessionTokenReader reads the tokens botmux counts for one session.
type SessionTokenReader interface {
	// Read returns nil when botmux counts no tokens for the session.
	Read(ctx context.Context, sessionID string) (*model.SessionTokenUsage, error)
}

// RecordSessionTokens records the usage of each session against what was stored for it, in one transaction, so two
// processes that observe botmux at once do not both record the same usage. It reads the tokens of the open sessions
// first, outside the transaction; a session it fails to read is left for the next round, and the failure returned
// after the others are recorded.
func (impl *UsageServiceImpl) RecordSessionTokens(ctx context.Context, sessions []*model.Session) error {
	read, readErr := impl.readOpenSessionTokens(ctx, sessions)
	counted := append(xslices.Filter(sessions, func(session *model.Session) bool { return session.TokenUsage != nil }), read...)
	if len(counted) == 0 {
		return readErr
	}
	return errors.Join(impl.recordSessionTokens(ctx, counted), readErr)
}

// readOpenSessionTokens reads the tokens of the open sessions of this machine that need a read, at most
// sessionTokenReadLimit, the ones at work first, then the latest active; a node reads those of its own machine. It returns a copy of each session it read with its tokens; a session botmux
// has not counted yet, as on the first read of an agy session, is left out and read again the next round.
func (impl *UsageServiceImpl) readOpenSessionTokens(ctx context.Context, sessions []*model.Session) ([]*model.Session, error) {
	if impl.SessionTokenReader == nil {
		return nil, nil
	}
	open := xslices.Filter(sessions, func(session *model.Session) bool { return !session.IsRemote() && session.NeedsTokenRead(nil) })
	if len(open) == 0 {
		return nil, nil
	}
	stored, err := impl.TokenUsageRepo.ListSessionSnapshots(ctx, xslices.Map(open, func(session *model.Session) string { return session.ID }))
	if err != nil {
		return nil, err
	}
	toRead := model.SelectTokenReads(open, func(session *model.Session) bool {
		return session.NeedsTokenRead(model.LastTokenRead(stored[session.ID]))
	}, sessionTokenReadLimit)
	return impl.readSessionTokens(ctx, toRead)
}

func (impl *UsageServiceImpl) readSessionTokens(ctx context.Context, sessions []*model.Session) ([]*model.Session, error) {
	read := make([]*model.Session, len(sessions))
	errs := make([]error, len(sessions))
	var group errgroup.Group
	group.SetLimit(sessionTokenReadWorkers)
	for i, session := range sessions {
		group.Go(func() error {
			usage, err := impl.SessionTokenReader.Read(ctx, session.ID)
			if err != nil {
				errs[i] = fmt.Errorf("read tokens of session %s: %w", session.ID, err)
				return nil
			}
			counted := *session
			counted.TokenUsage = usage
			read[i] = &counted
			return nil
		})
	}
	_ = group.Wait()
	return xslices.Filter(read, func(session *model.Session) bool { return session != nil && session.TokenUsage != nil }), errors.Join(errs...)
}

func (impl *UsageServiceImpl) recordSessionTokens(ctx context.Context, counted []*model.Session) error {
	directionIDs, err := impl.sessionDirectionIDs(ctx)
	if err != nil {
		return err
	}
	tasks, err := impl.ManagedThreadRepo.List(ctx, &model.ManagedThreadQuery{Statuses: model.AllManagedThreadStatuses()})
	if err != nil {
		return err
	}
	taskSessionIDs := xslices.ToMap(tasks, func(task *model.ManagedThread) (string, bool) { return task.SessionID, task.SessionID != "" })
	now := impl.Now()
	return impl.TokenUsageRepo.Transaction(ctx, func(r repo.TokenUsageRepo) error {
		trackingSince, err := r.SessionTrackingSince(ctx)
		if err != nil {
			return err
		}
		stored, err := r.ListSessionSnapshots(ctx, xslices.Map(counted, func(session *model.Session) string { return session.ID }))
		if err != nil {
			return err
		}
		for _, session := range counted {
			attribution := model.SessionTokenAttribution{
				DirectionID:   directionIDs[session.ID],
				IsKowalskiBot: impl.Config.KowalskiBotAppID != "" && session.BotAppID == impl.Config.KowalskiBotAppID,
				IsManagedTask: taskSessionIDs[session.ID],
			}
			take := model.TakeSessionTokens(session, attribution, stored[session.ID], trackingSince, now)
			if !take.Changed {
				continue
			}
			if err := r.SaveSessionTokens(ctx, session.ID, take.Snapshots, take.Deltas); err != nil {
				return err
			}
		}
		return nil
	})
}

func (impl *UsageServiceImpl) Report(ctx context.Context, window model.UsageWindow) (*model.UsageReport, error) {
	now := impl.Now()
	fromDay := window.QueryFirstDay(now)
	sessionRows, err := impl.TokenUsageRepo.ListSessionUsage(ctx, fromDay)
	if err != nil {
		return nil, err
	}
	callRows, err := impl.TokenUsageRepo.ListLLMCallUsage(ctx, fromDay)
	if err != nil {
		return nil, err
	}
	titles, err := impl.TokenUsageRepo.ListSessionTitles(ctx)
	if err != nil {
		return nil, err
	}
	countingSince, err := impl.TokenUsageRepo.CountingSince(ctx)
	if err != nil {
		return nil, err
	}
	userPrices, err := impl.ModelPriceRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	directions, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	return model.BuildUsageReport(&model.UsageInput{
		Window:              window,
		Now:                 now,
		SessionRows:         sessionRows,
		CallRows:            callRows,
		Prices:              model.NewPriceTable(userPrices),
		MonthlyBudgetUSD:    impl.Config.MonthlyBudgetUSD,
		SessionDirectionIDs: directionIDsBySession(directions),
		DirectionNames:      xslices.ToMap(directions, func(direction *model.Direction) (int64, string) { return direction.ID, direction.Name }),
		SessionTitles:       titles,
		CountingSince:       countingSince,
	}), nil
}

func (impl *UsageServiceImpl) sessionDirectionIDs(ctx context.Context) (map[string]int64, error) {
	directions, err := impl.DirectionRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	return directionIDsBySession(directions), nil
}

func directionIDsBySession(directions []*model.Direction) map[string]int64 {
	idMap := map[string]int64{}
	for _, direction := range directions {
		for _, sessionID := range direction.SessionIDs {
			idMap[sessionID] = direction.ID
		}
	}
	return idMap
}
