package service_impl

import (
	"context"
	"fmt"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/model"
	"github.com/DianaMorpho/kowalski/internal/repo"
)

type DirectionServiceImpl struct {
	DirectionRepo   repo.DirectionRepo
	MessageRepo     repo.MessageRepo
	NoteCommentRepo repo.NoteCommentRepo
	Asker           llm.TextAsker
	NotesStore      NotesStore
	Events          EventPublisher
	// SessionController starts the headless sessions the user starts in a direction.
	SessionController SessionController
	// StartedSessionRepo records those sessions, so Kowalski reads them unlike the agent sub-sessions.
	StartedSessionRepo repo.StartedSessionRepo
	// ObsidianVault is the name Obsidian knows the notes vault by.
	ObsidianVault string
	// ManagedThreadRepo gives the notes the open tasks Kowalski handed to bots in the direction; nil gives none.
	ManagedThreadRepo repo.ManagedThreadRepo
}

func (impl *DirectionServiceImpl) Add(ctx context.Context, name, description string) (*model.Direction, error) {
	direction, err := model.NewDirection(name, description)
	if err != nil {
		return nil, err
	}
	if err := impl.DirectionRepo.Create(ctx, direction); err != nil {
		return nil, err
	}
	impl.refreshIndex(ctx)
	publish(impl.Events, model.NewDirectionEvent(model.EventDirectionUpdated, direction.Name))
	return direction, nil
}

func (impl *DirectionServiceImpl) Rename(ctx context.Context, name, newName string) (*model.Direction, error) {
	return impl.change(ctx, name, func(direction *model.Direction) error {
		return direction.Rename(newName)
	})
}

func (impl *DirectionServiceImpl) Describe(ctx context.Context, name, description string) (*model.Direction, error) {
	return impl.change(ctx, name, func(direction *model.Direction) error {
		direction.Describe(description)
		return nil
	})
}

func (impl *DirectionServiceImpl) Refer(ctx context.Context, name string, ref model.ExternalRef) (*model.Direction, error) {
	return impl.change(ctx, name, func(direction *model.Direction) error {
		direction.Refer(ref)
		return nil
	})
}

func (impl *DirectionServiceImpl) Remove(ctx context.Context, name string) error {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return err
	}
	if err := impl.DirectionRepo.Delete(ctx, direction); err != nil {
		return err
	}
	if direction.NotesFile != "" {
		if err := impl.NotesStore.Archive(ctx, direction.NotesFile); err != nil {
			return fmt.Errorf("direction %q removed, but its notes were not archived: %w", name, err)
		}
	}
	impl.refreshIndex(ctx)
	publish(impl.Events, model.NewDirectionEvent(model.EventDirectionUpdated, direction.Name))
	return nil
}

// refreshIndex rewrites INDEX.md after a direction changed; a failure waits for the next notes round, which writes
// INDEX.md again and reports why it can not.
func (impl *DirectionServiceImpl) refreshIndex(ctx context.Context) {
	_ = impl.writeIndex(ctx)
}

func (impl *DirectionServiceImpl) Assign(ctx context.Context, name string, sessionIDs ...string) (*model.Assignment, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	holders, err := impl.DirectionRepo.ListBySessions(ctx, sessionIDs...)
	if err != nil {
		return nil, err
	}
	assignment := model.MoveSessions(sessionIDs, holders, direction)
	if err := impl.DirectionRepo.Update(ctx, assignment.ChangedDirections...); err != nil {
		return nil, err
	}
	publish(impl.Events, model.NewDirectionEvent(model.EventDirectionUpdated, direction.Name))
	return assignment, nil
}

func (impl *DirectionServiceImpl) StartSession(ctx context.Context, name string, start *model.SessionStart) (*model.StartedSession, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	notesPath := ""
	if direction.NotesFile != "" {
		notesPath = impl.NotesStore.Path(direction.NotesFile)
	}
	started, err := impl.SessionController.Start(ctx, start, start.Prompt(direction, notesPath))
	if err != nil {
		return nil, err
	}
	if err := impl.StartedSessionRepo.Save(ctx, started); err != nil {
		return started, fmt.Errorf("botmux started session %s, but recording it as the user's failed, so Kowalski will not read it: %w", started.SessionID, err)
	}
	if _, err := impl.Assign(ctx, direction.Name, started.SessionID); err != nil {
		return started, fmt.Errorf("botmux started session %s, but assigning it to direction %q failed: %w", started.SessionID, direction.Name, err)
	}
	return started, nil
}

func (impl *DirectionServiceImpl) Unassign(ctx context.Context, name string, sessionIDs ...string) (*model.Direction, error) {
	return impl.change(ctx, name, func(direction *model.Direction) error {
		direction.Unassign(sessionIDs...)
		return nil
	})
}

func (impl *DirectionServiceImpl) Get(ctx context.Context, name string) (*model.Direction, error) {
	return impl.DirectionRepo.GetByName(ctx, name)
}

func (impl *DirectionServiceImpl) List(ctx context.Context) ([]*model.Direction, error) {
	return impl.DirectionRepo.List(ctx)
}

func (impl *DirectionServiceImpl) change(ctx context.Context, name string, apply func(*model.Direction) error) (*model.Direction, error) {
	direction, err := impl.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if err := apply(direction); err != nil {
		return nil, err
	}
	if err := impl.DirectionRepo.Update(ctx, direction); err != nil {
		return nil, err
	}
	impl.refreshIndex(ctx)
	publish(impl.Events, model.NewDirectionEvent(model.EventDirectionUpdated, direction.Name))
	return direction, nil
}
