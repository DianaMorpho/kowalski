package service

import (
	"context"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type ClassifyService interface {
	// Classify proposes directions for the open sessions and writes nothing.
	Classify(ctx context.Context, excludedBotAppIDs []string) (*model.Classification, error)

	// SaveClassification creates the missing directions, assigns the sessions and returns one assignment per direction.
	SaveClassification(ctx context.Context, classification *model.Classification) ([]*model.Assignment, error)

	// ProposeForUnassigned asks which existing direction each open session in no direction belongs to, and writes nothing.
	// It leaves out the sessions with no title and no messages and the sessions with no message newer than the last try,
	// and asks nothing when there are no directions.
	ProposeForUnassigned(ctx context.Context) (*model.AutoClassification, error)

	// ClassifyUnassigned proposes as ProposeForUnassigned does, puts each session the answer is confident about in its direction
	// unless the session is in a direction by then, and records the newest message it read of each session in the answer.
	// It never creates a direction and never takes a session out of a direction.
	ClassifyUnassigned(ctx context.Context) (*model.AutoClassification, error)
}
