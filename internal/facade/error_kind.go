package facade

import (
	"errors"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// ErrorKind tells a caller outside kow, such as the dashboard, how to take an error the facades return.
type ErrorKind int

const (
	ErrorInternal ErrorKind = iota
	ErrorNotFound
	ErrorConflict
	ErrorBadInput
	// ErrorUpstream is botmux failing a call.
	ErrorUpstream
)

var badInputErrors = []error{
	model.ErrEmptyName,
	model.ErrEmptyComment,
	model.ErrEmptyNotes,
	model.ErrUnknownStatus,
	model.ErrUnknownFilter,
	model.ErrSessionInTwoDirections,
	model.ErrEmptyReply,
	model.ErrNoBot,
	model.ErrRelativeWorkingDir,
	model.ErrEmptyTask,
	model.ErrEmptyTaskGoal,
	model.ErrUnknownTaskStatus,
	model.ErrUnknownSendKind,
	model.ErrEmptyTaskRef,
	model.ErrEmptyTaskMessage,
	model.ErrTaskMessageTooLong,
	model.ErrUnknownBot,
	model.ErrBadSessionID,
	model.ErrUnknownUsageWindow,
	model.ErrBadWorklogRange,
	model.ErrBadExternalRef,
	model.ErrBadNodeID,
	model.ErrBadRemoteSession,
	model.ErrForeignTranscript,
	model.ErrNodeCommandOfOther,
	model.ErrUnknownNodeCommand,
	model.ErrBadBackendProfile,
	errBadCommandID,
	errEmptyMessageID,
	errEmptySessionID,
	errNegativeLimit,
	errNonPositiveLimit,
}

func KindOf(err error) ErrorKind {
	switch {
	case errors.Is(err, model.ErrNotFound):
		return ErrorNotFound
	case errors.Is(err, model.ErrExists), errors.Is(err, model.ErrNoteChanged), errors.Is(err, model.ErrReplyUnsupported),
		errors.Is(err, model.ErrCommentResolved), errors.Is(err, model.ErrTaskClosed), errors.Is(err, model.ErrTaskChanged),
		isTaskSetupError(err):
		return ErrorConflict
	case errors.Is(err, model.ErrNodeCommandFinished), errors.Is(err, model.ErrWorklogSyncNotConfigured), errors.Is(err, model.ErrBackendSwitchNotConfigured):
		return ErrorConflict
	case errors.Is(err, model.ErrBotmuxCallFailed), errors.Is(err, model.ErrNodeCommandNotRunYet), errors.Is(err, model.ErrWorklogSyncFailed), errors.Is(err, model.ErrBackendSwitchFailed):
		return ErrorUpstream
	}
	for _, target := range badInputErrors {
		if errors.Is(err, target) {
			return ErrorBadInput
		}
	}
	return ErrorInternal
}

// isTaskSetupError is a task kow can not hand to a bot until the config says how.
func isTaskSetupError(err error) bool {
	for _, target := range []error{model.ErrNoKowalskiBot, model.ErrNoWorkChat, model.ErrNoBotProfiles, model.ErrNoOpenID, model.ErrBadBotProfile} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
