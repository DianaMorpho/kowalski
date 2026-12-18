package hookfile

import (
	"fmt"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

// BotmuxFile is botmux's hooks.json: an array of entries, each running a command on one event.
type BotmuxFile struct {
	Path    string
	Command KowCommand
}

type botmuxEntry struct {
	Event     string        `json:"event"`
	Command   string        `json:"command"`
	TimeoutMs int64         `json:"timeoutMs"`
	Redact    *botmuxRedact `json:"redact,omitempty"`
}

type botmuxRedact struct {
	FullContentEvents []string `json:"fullContentEvents"`
}

func (f *BotmuxFile) Target() model.HookTarget {
	return model.HookTargetBotmux
}

func (f *BotmuxFile) Read(specs []*model.HookSpec) (*model.HookFileState, error) {
	_, list, err := f.read()
	if err != nil {
		return nil, err
	}
	return &model.HookFileState{
		Path:           f.Path,
		Current:        sameEntries(list, f.entries(specs)),
		Count:          countCommands(ownedBy(list, ownerThisHome)),
		OtherHomeCount: countCommands(ownedBy(list, ownerOtherHome)),
	}, nil
}

func (f *BotmuxFile) Write(specs []*model.HookSpec) error {
	doc, list, err := f.read()
	if err != nil {
		return err
	}
	wanted := f.entries(specs)
	if sameEntries(list, wanted) {
		return nil
	}
	if err := doc.set("", replaceOwned(list, wanted)); err != nil {
		return err
	}
	return doc.save()
}

func (f *BotmuxFile) Remove() (int, error) {
	doc, list, err := f.read()
	if err != nil {
		return 0, err
	}
	owned := countCommands(ownedBy(list, ownerThisHome))
	if owned == 0 {
		return 0, nil
	}
	if err := doc.set("", replaceOwned(list, nil)); err != nil {
		return 0, err
	}
	return owned, doc.save()
}

func (f *BotmuxFile) read() (*document, []*element, error) {
	doc, err := readDocument(f.Path, "[]")
	if err != nil {
		return nil, nil, err
	}
	root := doc.get("")
	if !root.IsArray() {
		return nil, nil, fmt.Errorf("%w: %s is not a JSON array", ErrBadShape, f.Path)
	}
	return doc, f.Command.elements(root), nil
}

func (f *BotmuxFile) entries(specs []*model.HookSpec) []string {
	return xslices.Map(specs, func(spec *model.HookSpec) string {
		entry := &botmuxEntry{Event: spec.Event, Command: f.Command.Render(spec.Args), TimeoutMs: spec.Timeout.Milliseconds()}
		if spec.FullContent {
			entry.Redact = &botmuxRedact{FullContentEvents: []string{spec.Event}}
		}
		return marshal(entry)
	})
}
