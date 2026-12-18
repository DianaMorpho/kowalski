package model

import (
	"errors"
	"strings"
)

var (
	ErrWorklogSyncNotConfigured = errors.New("no worklog sync command is set: worklog_sync_cmd in config.json names one")
	// ErrWorklogSyncFailed is a worklog sync command that failed, ran too long or printed no result kow can read.
	ErrWorklogSyncFailed = errors.New("the worklog sync command failed")
)

// WorklogQuery asks for the worklog of a usage window, or of the days from and to; empty asks for today.
type WorklogQuery struct {
	Window string
	From   string
	To     string
}

// WorklogSyncMode says whether the worklog sync command only says what it would change or changes it.
type WorklogSyncMode string

const (
	WorklogSyncPreview WorklogSyncMode = "preview"
	WorklogSyncApply   WorklogSyncMode = "apply"
)

// SyncModeOf is apply when apply is set, else preview.
func SyncModeOf(apply bool) WorklogSyncMode {
	if apply {
		return WorklogSyncApply
	}
	return WorklogSyncPreview
}

// WorklogSyncResult is what the worklog sync command did, or would do, with the worklog.
type WorklogSyncResult struct {
	OK      bool
	Mode    WorklogSyncMode
	Summary string
	Items   []*WorklogSyncItem
}

// WorklogSyncItem is one change outside Kowalski, such as the time logged on one issue of a tracker.
type WorklogSyncItem struct {
	Direction   string
	ExternalRef string
	// Action is update, create or skip.
	Action string
	Detail string
	// Status is planned, synced, skipped or error.
	Status string
	Error  string
}

// FailedItems are the items the command could not change.
func (r *WorklogSyncResult) FailedItems() []*WorklogSyncItem {
	var failed []*WorklogSyncItem
	for _, item := range r.Items {
		if item.Status == "error" || strings.TrimSpace(item.Error) != "" {
			failed = append(failed, item)
		}
	}
	return failed
}
