package model

type SessionSync struct {
	SessionID  string
	NewHuman   int
	NewBot     int
	NewSession int
	NewSystem  int
}

func (s *SessionSync) Total() int {
	return s.NewHuman + s.NewBot + s.NewSession + s.NewSystem
}

type SessionSyncError struct {
	SessionID string
	Err       error
}

type SyncReport struct {
	Sessions             []*SessionSync
	Errors               []*SessionSyncError
	UnreachableBotAppIDs []string
	// ClaimedThreads are the tasks whose worker session this sync saw first.
	ClaimedThreads []*ManagedThread
}

func NewSyncReport(unreachableBotAppIDs []string) *SyncReport {
	return &SyncReport{
		Sessions:             []*SessionSync{},
		Errors:               []*SessionSyncError{},
		UnreachableBotAppIDs: append([]string{}, unreachableBotAppIDs...),
		ClaimedThreads:       []*ManagedThread{},
	}
}

func (r *SyncReport) AddSession(sync *SessionSync) {
	if sync.Total() > 0 {
		r.Sessions = append(r.Sessions, sync)
	}
}

func (r *SyncReport) AddError(sessionID string, err error) {
	r.Errors = append(r.Errors, &SessionSyncError{SessionID: sessionID, Err: err})
}
