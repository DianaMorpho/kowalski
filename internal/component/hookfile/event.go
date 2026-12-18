package hookfile

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/iancoleman/strcase"
	"github.com/tidwall/gjson"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const (
	eventsKey         = "hooks"
	versionKey        = "version"
	commandType       = "command"
	cursorFileVersion = 1
)

// EventFile is a hook file that lists the entries of each event under "hooks". Claude Code's settings.json and Codex's
// hooks.json list groups, each a matcher and the hooks it runs, and Kowalski writes one hook per group; Cursor's
// hooks.json, which NewCursorFile returns, lists the hooks themselves.
type EventFile struct {
	HookTarget model.HookTarget
	Path       string
	Command    KowCommand
	// TrustPath is Codex's config.toml, where Codex records the hooks the user trusted; empty for a CLI that runs every
	// hook in the file.
	TrustPath string
	// flat lists each hook right in its event's list, with its own matcher, instead of in a group.
	flat bool
	// version is the version the file must say it has, 0 for a file that says none.
	version int
}

// NewCursorFile returns Cursor's hooks.json, which lists each hook right in its event's list, with its own matcher, and
// which Cursor reads only when it says its version.
func NewCursorFile(path string, command KowCommand) *EventFile {
	return &EventFile{HookTarget: model.HookTargetCursor, Path: path, Command: command, flat: true, version: cursorFileVersion}
}

type eventGroup struct {
	Matcher string       `json:"matcher,omitempty"`
	Hooks   []*eventHook `json:"hooks"`
}

type eventHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int64  `json:"timeout"`
}

type flatHook struct {
	Command string `json:"command"`
	Matcher string `json:"matcher,omitempty"`
	Timeout int64  `json:"timeout"`
}

func (f *EventFile) Target() model.HookTarget {
	return f.HookTarget
}

func (f *EventFile) Read(specs []*model.HookSpec) (*model.HookFileState, error) {
	doc, err := f.read()
	if err != nil {
		return nil, err
	}
	state := &model.HookFileState{Path: f.Path, Current: f.hasVersion(doc)}
	wanted := f.entries(specs)
	for _, event := range f.events(doc, specs) {
		list := f.Command.elements(doc.get(eventPath(event)))
		state.Current = state.Current && sameEntries(list, wanted[event])
		state.Count += countCommands(ownedBy(list, ownerThisHome))
		state.OtherHomeCount += countCommands(ownedBy(list, ownerOtherHome))
		state.Untrusted += f.countUntrusted(event, list)
	}
	return state, nil
}

func (f *EventFile) Write(specs []*model.HookSpec) error {
	doc, err := f.read()
	if err != nil {
		return err
	}
	versioned := f.hasVersion(doc)
	if !versioned {
		if err := doc.set(versionKey, strconv.Itoa(f.version)); err != nil {
			return err
		}
	}
	wanted := f.entries(specs)
	changed, err := f.replace(doc, specs, func(event string) []string { return wanted[event] })
	if err != nil {
		return err
	}
	if versioned && !changed {
		return nil
	}
	return doc.save()
}

func (f *EventFile) hasVersion(doc *document) bool {
	return f.version == 0 || doc.get(versionKey).Exists()
}

func (f *EventFile) Remove() (int, error) {
	doc, err := f.read()
	if err != nil {
		return 0, err
	}
	removed := xslices.SumBy(f.events(doc, nil), func(event string) int {
		return countCommands(ownedBy(f.Command.elements(doc.get(eventPath(event))), ownerThisHome))
	})
	if removed == 0 {
		return 0, nil
	}
	if _, err := f.replace(doc, nil, func(string) []string { return nil }); err != nil {
		return 0, err
	}
	return removed, doc.save()
}

func (f *EventFile) read() (*document, error) {
	doc, err := readDocument(f.Path, "{}")
	if err != nil {
		return nil, err
	}
	if !doc.get("").IsObject() {
		return nil, fmt.Errorf("%w: %s is not a JSON object", ErrBadShape, f.Path)
	}
	if events := doc.get(eventsKey); events.Exists() && !events.IsObject() {
		return nil, fmt.Errorf("%w: %q in %s is not a JSON object", ErrBadShape, eventsKey, f.Path)
	}
	for _, event := range f.events(doc, nil) {
		if !doc.get(eventPath(event)).IsArray() {
			return nil, fmt.Errorf("%w: event %q in %s is not a JSON array", ErrBadShape, event, f.Path)
		}
	}
	return doc, nil
}

// replace puts the wanted groups of each event in place of this home's groups, and removes the events it leaves empty,
// and the "hooks" object too unless the file says its version, since Cursor reads no file without it.
func (f *EventFile) replace(doc *document, specs []*model.HookSpec, wanted func(event string) []string) (bool, error) {
	changed := false
	for _, event := range f.events(doc, specs) {
		list := f.Command.elements(doc.get(eventPath(event)))
		if sameEntries(list, wanted(event)) && doc.get(eventPath(event)).Exists() {
			continue
		}
		changed = true
		replaced := replaceOwned(list, wanted(event))
		if replaced == "[]" && len(ownedBy(list, ownerThisHome)) > 0 {
			if err := doc.delete(eventPath(event)); err != nil {
				return false, err
			}
			continue
		}
		if err := doc.set(eventPath(event), replaced); err != nil {
			return false, err
		}
	}
	if events := doc.get(eventsKey); events.Exists() && len(events.Map()) == 0 && changed && f.version == 0 {
		if err := doc.delete(eventsKey); err != nil {
			return false, err
		}
	}
	return changed, nil
}

// events returns the events in the file, then the events of specs the file does not have yet.
func (f *EventFile) events(doc *document, specs []*model.HookSpec) []string {
	var events []string
	doc.get(eventsKey).ForEach(func(key, _ gjson.Result) bool {
		events = append(events, key.String())
		return true
	})
	return xslices.Uniq(append(events, xslices.Map(specs, func(spec *model.HookSpec) string { return spec.Event })...))
}

// entries returns the entries of each event that run the hooks of specs: a group per hook, or the hook itself in a flat
// file.
func (f *EventFile) entries(specs []*model.HookSpec) map[string][]string {
	entries := map[string][]string{}
	for _, spec := range specs {
		if f.flat {
			hook := &flatHook{Command: f.Command.Render(spec.Args), Matcher: spec.Matcher, Timeout: int64(spec.Timeout.Seconds())}
			entries[spec.Event] = append(entries[spec.Event], marshal(hook))
			continue
		}
		group := &eventGroup{
			Matcher: spec.Matcher,
			Hooks:   []*eventHook{{Type: commandType, Command: f.Command.Render(spec.Args), Timeout: int64(spec.Timeout.Seconds())}},
		}
		entries[spec.Event] = append(entries[spec.Event], marshal(group))
	}
	return entries
}

// countUntrusted counts this home's hooks of the event that Codex has no trust record for. Codex keys the record on
// the file, the event, the group's position and the hook's position in the group.
func (f *EventFile) countUntrusted(event string, list []*element) int {
	if f.TrustPath == "" {
		return 0
	}
	trust, err := os.ReadFile(f.TrustPath)
	if err != nil {
		return countCommands(ownedBy(list, ownerThisHome))
	}
	untrusted := 0
	for position, e := range list {
		if e.owner != ownerThisHome {
			continue
		}
		for hook := range e.commands {
			key := fmt.Sprintf("[hooks.state.%q]", fmt.Sprintf("%s:%s:%d:%d", f.Path, strcase.ToSnake(event), position, hook))
			if !strings.Contains(string(trust), key) {
				untrusted++
			}
		}
	}
	return untrusted
}

func eventPath(event string) string {
	return eventsKey + "." + escapeKey(event)
}
