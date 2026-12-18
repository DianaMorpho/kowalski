package botmux

import (
	"context"
	"sync"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type sessionLister interface {
	List(ctx context.Context) ([]*model.Session, []string, error)
}

// CachedSessionLister runs botmux observe at most once per TTL, so the dashboard's pages, which all show sessions, do
// not each run it; callers that come while it runs wait for its answer.
type CachedSessionLister struct {
	Lister sessionLister
	TTL    time.Duration
	Now    func() time.Time

	mu          sync.Mutex
	listedAt    time.Time
	sessions    []*model.Session
	unreachable []string
	err         error
}

func NewCachedSessionLister(lister sessionLister, ttl time.Duration) *CachedSessionLister {
	return &CachedSessionLister{Lister: lister, TTL: ttl, Now: time.Now}
}

func (l *CachedSessionLister) List(ctx context.Context) ([]*model.Session, []string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.Now()
	if !l.listedAt.IsZero() && now.Sub(l.listedAt) < l.TTL {
		return l.sessions, l.unreachable, l.err
	}
	l.sessions, l.unreachable, l.err = l.Lister.List(ctx)
	l.listedAt = now
	return l.sessions, l.unreachable, l.err
}
