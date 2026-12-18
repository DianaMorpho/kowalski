package service_impl

import (
	"context"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type SendCheckServiceImpl struct {
	SendCommandReader SendCommandReader
	HookSessionReader HookSessionReader
	// ManagedThreadRepo tells the sessions that run a task Kowalski handed to their bot; nil checks every session as one
	// the user runs.
	ManagedThreadRepo repo.ManagedThreadRepo
	MessageRepo       repo.MessageRepo
	InboxRepo         repo.InboxRepo
	OpenIDReader      OpenIDReader
	Config            *model.Config
	Now               func() time.Time
}

func (impl *SendCheckServiceImpl) CheckSend(ctx context.Context, command string) *model.SendNeedsCheck {
	session := impl.HookSessionReader.Read()
	if !session.ManagedByKowalski() {
		return &model.SendNeedsCheck{}
	}
	check := &model.SendNeedsCheck{Values: impl.SendCommandReader.ListSendNeeds(command)}
	sends := impl.SendCommandReader.ListSends(command)
	mentions := slices.ContainsFunc(sends, (*model.SessionMessage).Mentions)
	asksWithoutFinal := slices.ContainsFunc(sends, (*model.SessionMessage).AsksUserWithoutFinal)
	if impl.ManagedThreadRepo == nil || (!mentions && !asksWithoutFinal) {
		return check
	}
	if session.RunsKowalskiBot(impl.Config.KowalskiBotAppID) {
		return check
	}
	if _, runsTask := findSessionTask(ctx, impl.ManagedThreadRepo, session); !runsTask {
		return check
	}
	// Kowalski takes up only the final answers of a task's bot, so a send that asks the user to act must be final.
	check.AsksUserWithoutFinal = asksWithoutFinal
	if !mentions {
		return check
	}
	namesOpenIDs := slices.ContainsFunc(sends, func(send *model.SessionMessage) bool { return len(send.MentionOpenIDs) > 0 })
	guard := &model.TaskMentionGuard{UserPresent: impl.userPresent(ctx, session), OpenIDs: impl.knownOpenIDs(namesOpenIDs)}
	check.MentionsUser = slices.ContainsFunc(sends, guard.Blocks)
	return check
}

// userPresent says whether the user wrote in the session within the quiet window, as kow run stored it or as the hooks
// left it in the inbox since; what kow can not read counts as away.
func (impl *SendCheckServiceImpl) userPresent(ctx context.Context, session model.HookSession) bool {
	now := impl.Now()
	since := now.Add(-impl.Config.EffectiveHumanQuietWindow())
	if impl.MessageRepo != nil {
		if message, err := impl.MessageRepo.LastHumanMessageBefore(ctx, session.BotmuxSessionID, now.Add(time.Minute)); err == nil && message.At.After(since) {
			return true
		}
	}
	if impl.InboxRepo != nil {
		if at, err := impl.InboxRepo.LastHumanMessageAt(ctx, session.BotmuxSessionID); err == nil && at.After(since) {
			return true
		}
	}
	return false
}

// knownOpenIDs are the open ids botmux knows the user and the bots by, with the user's of the config and the bots' of
// the bot profiles; only mentions that name an open id need them.
func (impl *SendCheckServiceImpl) knownOpenIDs(needed bool) *model.KnownOpenIDs {
	known := &model.KnownOpenIDs{}
	if !needed {
		return known
	}
	if impl.OpenIDReader != nil {
		if read, err := impl.OpenIDReader.Read(impl.Config.UserOpenID); err == nil {
			known = read
		}
	}
	for _, openID := range []string{impl.Config.UserOpenID, impl.Config.KowalskiUserOpenID} {
		if openID != "" {
			known.UserOpenIDs = append(known.UserOpenIDs, openID)
		}
	}
	for _, profile := range impl.Config.BotProfiles {
		if profile.OpenID != "" {
			known.BotOpenIDs = append(known.BotOpenIDs, profile.OpenID)
		}
	}
	return known
}

func (impl *SendCheckServiceImpl) SendNeedsRule() string {
	return sendNeedsRule
}

// findSessionTask looks the task up by the session, then by the thread for a session Kowalski has not seen yet; a
// task kow can not read counts as none.
func findSessionTask(ctx context.Context, threadRepo repo.ManagedThreadRepo, session model.HookSession) (*model.ManagedThread, bool) {
	if thread, err := threadRepo.GetBySessionID(ctx, session.BotmuxSessionID); err == nil && session.RunsTask(thread) {
		return thread, true
	}
	if session.RootMessageID == "" {
		return nil, false
	}
	thread, err := threadRepo.GetByThreadRootID(ctx, session.RootMessageID)
	if err != nil || !session.RunsTask(thread) {
		return nil, false
	}
	return thread, true
}
