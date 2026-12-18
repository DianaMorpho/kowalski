package facade

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/service"
)

type SessionRulesFacade struct {
	SessionRulesService service.SessionRulesService
}

// GiveRules answers a CLI's hook with the rules Kowalski asks of the session, and with nothing for a session it does not manage.
func (f *SessionRulesFacade) GiveRules(ctx context.Context, runtime string, input []byte) (*HookOutput, error) {
	protocol, err := protocolFor(runtime)
	if err != nil {
		return nil, err
	}
	return protocol.giveRules(input, f.SessionRulesService.ListCurrentSessionRules(ctx))
}
