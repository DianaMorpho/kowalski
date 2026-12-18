package model

// HookSession is the botmux session a hook runs in, as botmux tells the CLI it starts.
type HookSession struct {
	BotmuxSessionID string
	// RootMessageID is the first message of the session's thread, empty for a session without one.
	RootMessageID string
	BotAppID      string
}

func (s HookSession) ManagedByKowalski() bool {
	return s.BotmuxSessionID != ""
}

// RunsKowalskiBot says whether the session is the Kowalski bot's, the deputy that hands the user's tasks to the other
// bots and alone mentions the user about them.
func (s HookSession) RunsKowalskiBot(kowalskiBotAppID string) bool {
	return kowalskiBotAppID != "" && s.BotAppID == kowalskiBotAppID
}

// RunsTask says whether the session is the worker's session of the task: bound to it, or the task's bot in the task's
// thread before Kowalski saw the session.
func (s HookSession) RunsTask(thread *ManagedThread) bool {
	if thread == nil || !thread.IsOpen() {
		return false
	}
	if thread.SessionID != "" {
		return thread.SessionID == s.BotmuxSessionID
	}
	return s.RootMessageID != "" && s.RootMessageID == thread.ThreadRootID && s.BotAppID == thread.WorkerBotAppID
}
