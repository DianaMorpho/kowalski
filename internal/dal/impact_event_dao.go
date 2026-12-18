package dal

import (
	"context"
	"time"

	"gorm.io/gorm"
)

type ImpactEventDao struct{}

func (d *ImpactEventDao) CreateTriageEvent(ctx context.Context, db *gorm.DB, data *TriageEvent) error {
	return db.WithContext(ctx).Create(data).Error
}

func (d *ImpactEventDao) CreateRouteEvent(ctx context.Context, db *gorm.DB, data *RouteEvent) error {
	return db.WithContext(ctx).Create(data).Error
}

// ListTriageEvents returns the events created from start, zero for the first, up to end, both in UTC as stored.
func (d *ImpactEventDao) ListTriageEvents(ctx context.Context, db *gorm.DB, start, end time.Time) ([]*TriageEvent, error) {
	var list []*TriageEvent
	err := db.WithContext(ctx).Where("created_at >= ? AND created_at < ?", start, end).Order("created_at, id").Find(&list).Error
	return list, err
}

// FirstTriageEvent returns the event created first, nil when there is none.
func (d *ImpactEventDao) FirstTriageEvent(ctx context.Context, db *gorm.DB) (*TriageEvent, error) {
	var list []*TriageEvent
	if err := db.WithContext(ctx).Order("created_at, id").Limit(1).Find(&list).Error; err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// ListRouteEvents returns the events created from start, zero for the first, up to end, both in UTC as stored.
func (d *ImpactEventDao) ListRouteEvents(ctx context.Context, db *gorm.DB, start, end time.Time) ([]*RouteEvent, error) {
	var list []*RouteEvent
	err := db.WithContext(ctx).Where("created_at >= ? AND created_at < ?", start, end).Order("created_at, id").Find(&list).Error
	return list, err
}
