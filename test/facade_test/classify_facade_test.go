package facade

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/facade"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeClassifyService struct {
	excludedBotAppIDs  []string
	classification     *model.Classification
	saved              *model.Classification
	assignments        []*model.Assignment
	autoClassification *model.AutoClassification
	autoCalls          []string
	err                error
}

func (s *fakeClassifyService) ProposeForUnassigned(ctx context.Context) (*model.AutoClassification, error) {
	s.autoCalls = append(s.autoCalls, "propose")
	return s.autoClassification, s.err
}

func (s *fakeClassifyService) ClassifyUnassigned(ctx context.Context) (*model.AutoClassification, error) {
	s.autoCalls = append(s.autoCalls, "classify")
	return s.autoClassification, s.err
}

func (s *fakeClassifyService) Classify(ctx context.Context, excludedBotAppIDs []string) (*model.Classification, error) {
	s.excludedBotAppIDs = excludedBotAppIDs
	return s.classification, s.err
}

func (s *fakeClassifyService) SaveClassification(ctx context.Context, classification *model.Classification) ([]*model.Assignment, error) {
	s.saved = classification
	return s.assignments, s.err
}

// TestClassifyFacadeClassify covers:
// - when the bot ids have spaces, blanks and repeats, passes trimmed unique non-blank ids to the service
// - when the service returns a classification, returns it as a proposal view with camelCase keys
// - when the service reports unreachable bots, returns them in the view
// - when the service fails, returns its error
func TestClassifyFacadeClassify(t *testing.T) {
	ctx := context.Background()
	newService := func() *fakeClassifyService {
		return &fakeClassifyService{classification: &model.Classification{
			Directions: []*model.ClassifiedDirection{{Name: "billing", Description: "money", SessionIDs: []string{"s1"}}},
			Unassigned: []string{"s2"},
		}}
	}

	t.Run("when the bot ids have spaces, blanks and repeats, passes trimmed unique non-blank ids to the service", func(t *testing.T) {
		service := newService()
		f := &facade.ClassifyFacade{ClassifyService: service}

		_, err := f.Classify(ctx, []string{" bot2", "", "bot1 ", "bot2"})

		require.NoError(t, err)
		assert.Equal(t, []string{"bot2", "bot1"}, service.excludedBotAppIDs)
	})
	t.Run("when the service returns a classification, returns it as a proposal view with camelCase keys", func(t *testing.T) {
		f := &facade.ClassifyFacade{ClassifyService: newService()}

		view, err := f.Classify(ctx, nil)

		require.NoError(t, err)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"directions":[{"name":"billing","description":"money","sessionIds":["s1"]}],"unassigned":["s2"],"unreachableBotAppIds":[]}`, string(data))
	})
	t.Run("when the service reports unreachable bots, returns them in the view", func(t *testing.T) {
		service := newService()
		service.classification.UnreachableBotAppIDs = []string{"bot9"}
		f := &facade.ClassifyFacade{ClassifyService: service}

		view, err := f.Classify(ctx, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"bot9"}, view.UnreachableBotAppIDs)
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		service := &fakeClassifyService{err: errors.New("claude down")}
		f := &facade.ClassifyFacade{ClassifyService: service}

		_, err := f.Classify(ctx, nil)

		assert.ErrorIs(t, err, service.err)
	})
}

// TestClassifyFacadeSaveClassification covers:
// - when the proposal has spaces around names and ids, blank and repeated ids, passes a trimmed classification to the service
// - when the proposal is not valid JSON, returns an error and does not call the service
// - when the service returns assignments, returns them as assignment views
// - when the service fails, returns its error
func TestClassifyFacadeSaveClassification(t *testing.T) {
	ctx := context.Background()
	const edited = `{"directions":[{"name":" billing ","description":"money","sessionIds":[" s2","","s1 ","s2"]}],"unassigned":["s3"]}`

	t.Run("when the proposal has spaces around names and ids, blank and repeated ids, passes a trimmed classification to the service", func(t *testing.T) {
		service := &fakeClassifyService{}
		f := &facade.ClassifyFacade{ClassifyService: service}

		_, err := f.SaveClassification(ctx, []byte(edited))

		require.NoError(t, err)
		require.Len(t, service.saved.Directions, 1)
		assert.Equal(t, "billing", service.saved.Directions[0].Name)
		assert.Equal(t, "money", service.saved.Directions[0].Description)
		assert.Equal(t, []string{"s2", "s1"}, service.saved.Directions[0].SessionIDs)
	})
	t.Run("when the proposal is not valid JSON, returns an error and does not call the service", func(t *testing.T) {
		service := &fakeClassifyService{}
		f := &facade.ClassifyFacade{ClassifyService: service}

		_, err := f.SaveClassification(ctx, []byte("{"))

		assert.Error(t, err)
		assert.Nil(t, service.saved)
	})
	t.Run("when the service returns assignments, returns them as assignment views", func(t *testing.T) {
		service := &fakeClassifyService{assignments: []*model.Assignment{{Direction: &model.Direction{Name: "billing", SessionIDs: []string{"s1"}}}}}
		f := &facade.ClassifyFacade{ClassifyService: service}

		views, err := f.SaveClassification(ctx, []byte(edited))

		require.NoError(t, err)
		require.Len(t, views, 1)
		assert.Equal(t, "billing", views[0].Name)
		assert.Equal(t, []*facade.SessionMoveView{}, views[0].MovedSessions)
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		service := &fakeClassifyService{err: errors.New("db down")}
		f := &facade.ClassifyFacade{ClassifyService: service}

		_, err := f.SaveClassification(ctx, []byte(edited))

		assert.ErrorIs(t, err, service.err)
	})
}

// TestClassifyFacadeAutoClassify covers:
// - when it is a dry run, only proposes
// - when it is not a dry run, puts the sessions in directions
// - when the service returns matches, returns them as a view with camelCase keys
// - when the service fails, returns its error
func TestClassifyFacadeAutoClassify(t *testing.T) {
	ctx := context.Background()
	newService := func() *fakeClassifyService {
		return &fakeClassifyService{autoClassification: &model.AutoClassification{
			Matches: []*model.DirectionMatch{
				{Session: &model.UnassignedSession{ID: "u1", Title: "rounding bug"}, DirectionName: "billing", Confidence: "high", Reason: "invoices", Assigned: true},
				{Session: &model.UnassignedSession{ID: "u2", Title: "hello"}, Confidence: "low", Reason: "too little"},
			},
			UnreachableBotAppIDs: []string{"bot9"},
		}}
	}

	t.Run("when it is a dry run, only proposes", func(t *testing.T) {
		service := newService()
		f := &facade.ClassifyFacade{ClassifyService: service}

		_, err := f.AutoClassify(ctx, true)

		require.NoError(t, err)
		assert.Equal(t, []string{"propose"}, service.autoCalls)
	})
	t.Run("when it is not a dry run, puts the sessions in directions", func(t *testing.T) {
		service := newService()
		f := &facade.ClassifyFacade{ClassifyService: service}

		_, err := f.AutoClassify(ctx, false)

		require.NoError(t, err)
		assert.Equal(t, []string{"classify"}, service.autoCalls)
	})
	t.Run("when the service returns matches, returns them as a view with camelCase keys", func(t *testing.T) {
		f := &facade.ClassifyFacade{ClassifyService: newService()}

		view, err := f.AutoClassify(ctx, false)

		require.NoError(t, err)
		data, err := json.Marshal(view)
		require.NoError(t, err)
		assert.JSONEq(t, `{"matches":[
			{"sessionId":"u1","sessionTitle":"rounding bug","direction":"billing","confidence":"high","reason":"invoices","assigned":true},
			{"sessionId":"u2","sessionTitle":"hello","direction":"","confidence":"low","reason":"too little","assigned":false}
		],"unreachableBotAppIds":["bot9"]}`, string(data))
	})
	t.Run("when the service fails, returns its error", func(t *testing.T) {
		errAsk := errors.New("agy down")
		f := &facade.ClassifyFacade{ClassifyService: &fakeClassifyService{err: errAsk}}

		_, err := f.AutoClassify(ctx, true)

		assert.ErrorIs(t, err, errAsk)
	})
}
