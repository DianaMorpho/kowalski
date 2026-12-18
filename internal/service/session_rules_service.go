package service

import "context"

type SessionRulesService interface {
	// ListCurrentSessionRules returns the rules Kowalski asks of the session the hook runs in, with the rule of a task's
	// session on top when the session runs a task Kowalski handed to its bot, and nothing for a session Kowalski does
	// not manage.
	ListCurrentSessionRules(ctx context.Context) string
}
