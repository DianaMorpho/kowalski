package model

// DaemonStatus is the state of the service that keeps kow run running for one Kowalski home.
type DaemonStatus struct {
	Label string
	Path  string
	// Current is true when the service file exists and runs this kow with this home.
	Current bool
	Loaded  bool
	// PID is 0 when kow run is not running.
	PID int
	// LastExit is how kow run last exited, as the service manager says it; empty when it never exited.
	LastExit string
}

// RunLog is what the newest rounds of kow run wrote to run.log.
type RunLog struct {
	Path string
	// LastRound is the summary line of the newest round; empty when run.log has none.
	LastRound string
	// LastRoundErrors are the step errors kow run printed for the newest round.
	LastRoundErrors []string
	// Trailing are the lines after the newest round, such as the error kow run stopped with.
	Trailing []string
}

func (l *RunLog) Healthy() bool {
	return l.LastRound != "" && len(l.LastRoundErrors) == 0 && len(l.Trailing) == 0
}
