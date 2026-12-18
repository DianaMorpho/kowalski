package repo_impl

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/DianaMorpho/kowalski/internal/dal"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

type ImpactEventRepoImpl struct {
	DB             *gorm.DB
	ImpactEventDao *dal.ImpactEventDao
}

func (impl *ImpactEventRepoImpl) SaveTriageEvent(ctx context.Context, event *model.TriageEvent) error {
	if err := impl.ImpactEventDao.CreateTriageEvent(ctx, impl.DB, TriageEventDO(event)); err != nil {
		return fmt.Errorf("record the triage of message %s: %w", event.MessageID, err)
	}
	return nil
}

func (impl *ImpactEventRepoImpl) SaveRouteEvent(ctx context.Context, event *model.RouteEvent) error {
	if err := impl.ImpactEventDao.CreateRouteEvent(ctx, impl.DB, RouteEventDO(event)); err != nil {
		return fmt.Errorf("record the route of a task: %w", err)
	}
	return nil
}

func (impl *ImpactEventRepoImpl) ListTriageEvents(ctx context.Context, span model.TimeSpan) ([]*model.TriageEvent, error) {
	list, err := impl.ImpactEventDao.ListTriageEvents(ctx, impl.DB, span.Start.UTC(), span.End.UTC())
	if err != nil {
		return nil, fmt.Errorf("read triage events: %w", err)
	}
	return xslices.Map(list, TriageEvent), nil
}

func (impl *ImpactEventRepoImpl) FirstTriageEventAt(ctx context.Context) (time.Time, error) {
	first, err := impl.ImpactEventDao.FirstTriageEvent(ctx, impl.DB)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the first triage event: %w", err)
	}
	if first == nil {
		return time.Time{}, nil
	}
	return first.CreatedAt.UTC(), nil
}

func (impl *ImpactEventRepoImpl) ListRouteEvents(ctx context.Context, span model.TimeSpan) ([]*model.RouteEvent, error) {
	list, err := impl.ImpactEventDao.ListRouteEvents(ctx, impl.DB, span.Start.UTC(), span.End.UTC())
	if err != nil {
		return nil, fmt.Errorf("read route events: %w", err)
	}
	return xslices.Map(list, RouteEvent), nil
}

type WorklogRepoImpl struct {
	DB         *gorm.DB
	WorklogDao *dal.WorklogDao
}

func (impl *WorklogRepoImpl) ListWorkSessions(ctx context.Context, span model.TimeSpan) (map[string][]*model.WorkMessage, error) {
	sessionIDs, err := impl.WorklogDao.ListActiveSessionIDs(ctx, impl.DB, span.Start.UTC(), span.End.UTC())
	if err != nil {
		return nil, fmt.Errorf("read the sessions active in the worklog: %w", err)
	}
	list, err := impl.WorklogDao.ListWorkMessages(ctx, impl.DB, sessionIDs, span.End.UTC())
	if err != nil {
		return nil, fmt.Errorf("read the messages of the worklog: %w", err)
	}
	sessionMap := make(map[string][]*model.WorkMessage, len(sessionIDs))
	for _, data := range list {
		sessionMap[data.SessionID] = append(sessionMap[data.SessionID], WorkMessage(data))
	}
	return sessionMap, nil
}

func (impl *WorklogRepoImpl) CountGrades(ctx context.Context, span model.TimeSpan) (map[string]int, error) {
	list, err := impl.WorklogDao.ListGradeStamps(ctx, impl.DB)
	if err != nil {
		return nil, fmt.Errorf("read grades: %w", err)
	}
	inSpan := xslices.Filter(list, func(stamp *dal.GradeStamp) bool { return stamp.GmtCreated != nil && span.Contains(*stamp.GmtCreated) })
	return xslices.CountValuesBy(inSpan, func(stamp *dal.GradeStamp) string { return stamp.Needs }), nil
}

func (impl *WorklogRepoImpl) CountPostedSends(ctx context.Context, span model.TimeSpan, kinds ...model.SendKind) (map[model.SendKind]int, error) {
	marks := xslices.Map(kinds, model.SendKind.Mark)
	list, err := impl.WorklogDao.ListMarkedBotMessages(ctx, impl.DB, span.Start.UTC(), span.End.UTC(), marks)
	if err != nil {
		return nil, fmt.Errorf("read the messages Kowalski posted: %w", err)
	}
	counts := map[model.SendKind]int{}
	for _, text := range list {
		if kind, marked := model.SendKindOf(text); marked {
			counts[kind]++
		}
	}
	return counts, nil
}

func (impl *WorklogRepoImpl) ListDecisionItems(ctx context.Context, span model.TimeSpan) ([]*model.DecisionItemDigest, error) {
	list, err := impl.WorklogDao.ListDecisionDigests(ctx, impl.DB)
	if err != nil {
		return nil, fmt.Errorf("read decision items: %w", err)
	}
	inSpan := xslices.Filter(list, func(data *dal.DecisionDigest) bool { return span.Contains(data.MessageAt) })
	return xslices.Map(inSpan, DecisionItemDigest), nil
}

func (impl *WorklogRepoImpl) CountNotesUpdates(ctx context.Context, r *model.WorklogRange) (int, error) {
	count, err := impl.WorklogDao.CountLLMCalls(ctx, impl.DB, string(model.LLMPurposeNotes), r.FirstDay, r.LastDay)
	if err != nil {
		return 0, fmt.Errorf("count notes writes: %w", err)
	}
	return int(count), nil
}

func (impl *WorklogRepoImpl) CountResolvedComments(ctx context.Context, span model.TimeSpan) (int, error) {
	list, err := impl.WorklogDao.ListResolvedCommentTimes(ctx, impl.DB)
	if err != nil {
		return 0, fmt.Errorf("read resolved comments: %w", err)
	}
	return xslices.CountBy(list, func(at sql.NullTime) bool { return at.Valid && span.Contains(at.Time) }), nil
}
