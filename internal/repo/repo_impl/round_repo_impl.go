package repo_impl

import (
	"sync"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type RoundRepoImpl struct {
	mu        sync.RWMutex
	reportMap map[model.RoundKind]*model.RoundReport
}

func NewRoundRepo() *RoundRepoImpl {
	return &RoundRepoImpl{reportMap: map[model.RoundKind]*model.RoundReport{}}
}

func (impl *RoundRepoImpl) Save(report *model.RoundReport) {
	impl.mu.Lock()
	defer impl.mu.Unlock()
	impl.reportMap[report.Kind] = report
}

func (impl *RoundRepoImpl) Latest(kind model.RoundKind) *model.RoundReport {
	impl.mu.RLock()
	defer impl.mu.RUnlock()
	return impl.reportMap[kind]
}
