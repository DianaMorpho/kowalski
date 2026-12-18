package hookfile

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

const antigravityGroupName = "kowalski"

// AntigravityFile is Antigravity's hooks.json: named groups, each mapping events to hooks. A hook of a tool event sits
// under a matcher; a hook of any other event sits right in the event's list. Kowalski keeps its hooks in one group.
type AntigravityFile struct {
	Path    string
	Command KowCommand
}

type antigravityMatcher struct {
	Matcher string       `json:"matcher"`
	Hooks   []*eventHook `json:"hooks"`
}

type antigravityGroup struct {
	name  string
	value *element
}

func (f *AntigravityFile) Target() model.HookTarget {
	return model.HookTargetAntigravity
}

func (f *AntigravityFile) Read(specs []*model.HookSpec) (*model.HookFileState, error) {
	_, groups, err := f.read()
	if err != nil {
		return nil, err
	}
	values := groupValues(groups)
	return &model.HookFileState{
		Path:           f.Path,
		Current:        sameEntries(values, []string{f.group(specs)}),
		Count:          countCommands(ownedBy(values, ownerThisHome)),
		OtherHomeCount: countCommands(ownedBy(values, ownerOtherHome)),
	}, nil
}

// Write keeps Kowalski's hooks under the name of the group that holds them already, or a free name.
func (f *AntigravityFile) Write(specs []*model.HookSpec) error {
	doc, groups, err := f.read()
	if err != nil {
		return err
	}
	wanted := f.group(specs)
	if sameEntries(groupValues(groups), []string{wanted}) {
		return nil
	}
	name := ""
	for _, group := range groups {
		if group.value.owner != ownerThisHome {
			continue
		}
		if name == "" {
			name = group.name
			continue
		}
		if err := doc.delete(escapeKey(group.name)); err != nil {
			return err
		}
	}
	if name == "" {
		name = freeGroupName(groups)
	}
	if err := doc.set(escapeKey(name), wanted); err != nil {
		return err
	}
	return doc.save()
}

func (f *AntigravityFile) Remove() (int, error) {
	doc, groups, err := f.read()
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, group := range groups {
		if group.value.owner != ownerThisHome {
			continue
		}
		removed += group.value.commands
		if err := doc.delete(escapeKey(group.name)); err != nil {
			return 0, err
		}
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, doc.save()
}

func (f *AntigravityFile) read() (*document, []*antigravityGroup, error) {
	doc, err := readDocument(f.Path, "{}")
	if err != nil {
		return nil, nil, err
	}
	root := doc.get("")
	if !root.IsObject() {
		return nil, nil, fmt.Errorf("%w: %s is not a JSON object", ErrBadShape, f.Path)
	}
	var groups []*antigravityGroup
	root.ForEach(func(key, value gjson.Result) bool {
		groups = append(groups, &antigravityGroup{name: key.String(), value: f.Command.element(value)})
		return true
	})
	return doc, groups, nil
}

func (f *AntigravityFile) group(specs []*model.HookSpec) string {
	var events []string
	lists := map[string][]any{}
	for _, spec := range specs {
		if _, ok := lists[spec.Event]; !ok {
			events = append(events, spec.Event)
		}
		hook := &eventHook{Type: commandType, Command: f.Command.Render(spec.Args), Timeout: int64(spec.Timeout.Seconds())}
		if spec.Matcher == "" {
			lists[spec.Event] = append(lists[spec.Event], hook)
			continue
		}
		lists[spec.Event] = append(lists[spec.Event], &antigravityMatcher{Matcher: spec.Matcher, Hooks: []*eventHook{hook}})
	}
	members := xslices.Map(events, func(event string) string { return marshal(event) + ":" + marshal(lists[event]) })
	return "{" + strings.Join(members, ",") + "}"
}

func groupValues(groups []*antigravityGroup) []*element {
	return xslices.Map(groups, func(group *antigravityGroup) *element { return group.value })
}

func freeGroupName(groups []*antigravityGroup) string {
	taken := map[string]bool{}
	for _, group := range groups {
		taken[group.name] = true
	}
	name := antigravityGroupName
	for i := 2; taken[name]; i++ {
		name = antigravityGroupName + "-" + strconv.Itoa(i)
	}
	return name
}
