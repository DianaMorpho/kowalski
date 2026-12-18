package hookfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/renameio/v2"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

var (
	ErrBadJSON  = errors.New("hook file is not valid JSON")
	ErrBadShape = errors.New("hook file does not have the shape its CLI writes")
)

const (
	commandKey   = "command"
	backupSuffix = ".bak-before-kow"
	indent       = "  "
	pathSpecials = `\.*?|#@!=<>%:`
	filePerm     = 0o644
	dirPerm      = 0o755
)

// document is a hook file that kow edits in place, so that whatever it does not own stays as the user wrote it.
type document struct {
	path    string
	data    []byte
	existed bool
}

func readDocument(path, empty string) (*document, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &document{path: path, data: []byte(empty)}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return &document{path: path, data: []byte(empty), existed: true}, nil
	}
	if !gjson.ValidBytes(data) {
		return nil, fmt.Errorf("%w: %s", ErrBadJSON, path)
	}
	return &document{path: path, data: data, existed: true}, nil
}

func (d *document) get(path string) gjson.Result {
	if path == "" {
		return gjson.ParseBytes(d.data)
	}
	return gjson.GetBytes(d.data, path)
}

func (d *document) set(path, raw string) error {
	if path == "" {
		d.data = []byte(raw)
		return nil
	}
	data, err := sjson.SetRawBytes(d.data, path, []byte(raw))
	if err != nil {
		return fmt.Errorf("edit %s: %w", d.path, err)
	}
	d.data = data
	return nil
}

func (d *document) delete(path string) error {
	data, err := sjson.DeleteBytes(d.data, path)
	if err != nil {
		return fmt.Errorf("edit %s: %w", d.path, err)
	}
	d.data = data
	return nil
}

// save keeps the file as it was before kow first changed it next to it, then writes the document indented.
func (d *document) save() error {
	var buffer bytes.Buffer
	if err := json.Indent(&buffer, d.data, "", indent); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrBadJSON, d.path, err)
	}
	buffer.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(d.path), dirPerm); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(d.path), err)
	}
	perm := fs.FileMode(filePerm)
	if info, err := os.Stat(d.path); err == nil {
		perm = info.Mode().Perm()
		if err := backUp(d.path); err != nil {
			return err
		}
	}
	if err := renameio.WriteFile(d.path, buffer.Bytes(), perm); err != nil {
		return fmt.Errorf("write %s: %w", d.path, err)
	}
	return nil
}

func backUp(path string) error {
	backup := path + backupSuffix
	if _, err := os.Stat(backup); err == nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("back up %s: %w", path, err)
	}
	if err := os.WriteFile(backup, data, 0o600); err != nil {
		return fmt.Errorf("back up %s: %w", path, err)
	}
	return nil
}

// element is one entry of a JSON array in a hook file, with the owner of the kow commands in it.
type element struct {
	raw      string
	owner    owner
	commands int
}

// elements reads the array, taking an entry as this home's only when every command in it runs kow with this home,
// so an entry the user mixed with commands of their own stays theirs.
func (c KowCommand) elements(array gjson.Result) []*element {
	var list []*element
	array.ForEach(func(_, value gjson.Result) bool {
		list = append(list, c.element(value))
		return true
	})
	return list
}

func (c KowCommand) element(value gjson.Result) *element {
	owners := xslices.Map(collectCommands(value), c.owner)
	switch {
	case len(owners) > 0 && xslices.All(owners, func(o owner) bool { return o == ownerThisHome }):
		return &element{raw: value.Raw, owner: ownerThisHome, commands: len(owners)}
	case slices.Contains(owners, ownerOtherHome):
		return &element{raw: value.Raw, owner: ownerOtherHome, commands: xslices.CountBy(owners, func(o owner) bool { return o == ownerOtherHome })}
	}
	return &element{raw: value.Raw, owner: ownerNone}
}

func collectCommands(value gjson.Result) []string {
	var commands []string
	value.ForEach(func(key, child gjson.Result) bool {
		switch {
		case key.String() == commandKey && child.Type == gjson.String:
			commands = append(commands, child.String())
		case child.IsObject() || child.IsArray():
			commands = append(commands, collectCommands(child)...)
		}
		return true
	})
	return commands
}

func ownedBy(list []*element, o owner) []*element {
	return xslices.Filter(list, func(e *element) bool { return e.owner == o })
}

func countCommands(list []*element) int {
	return xslices.SumBy(list, func(e *element) int { return e.commands })
}

// sameEntries tells whether the entries this home owns are, in order, the wanted ones.
func sameEntries(list []*element, wanted []string) bool {
	owned := ownedBy(list, ownerThisHome)
	return slices.EqualFunc(owned, wanted, func(e *element, raw string) bool { return compact(e.raw) == compact(raw) })
}

// replaceOwned puts the wanted entries where the first entry of this home was, or at the end, and drops this home's
// other entries; the user's entries keep their order and their place before the ones kow adds, so the positions Codex
// keys its trust on do not move.
func replaceOwned(list []*element, wanted []string) string {
	at := slices.IndexFunc(list, func(e *element) bool { return e.owner == ownerThisHome })
	if at < 0 {
		at = len(list)
	}
	var raws []string
	for i, e := range list {
		if i == at {
			raws = append(raws, wanted...)
		}
		if e.owner != ownerThisHome {
			raws = append(raws, e.raw)
		}
	}
	if at == len(list) {
		raws = append(raws, wanted...)
	}
	return "[" + strings.Join(raws, ",") + "]"
}

func compact(raw string) string {
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, []byte(raw)); err != nil {
		return raw
	}
	return buffer.String()
}

// marshal encodes an entry kow writes; it leaves <, > and & as they are, as the CLIs write them.
func marshal(value any) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		panic(fmt.Sprintf("encode hook entry: %v", err))
	}
	return strings.TrimSpace(buffer.String())
}

// escapeKey escapes a JSON key for a gjson or sjson path.
func escapeKey(key string) string {
	var builder strings.Builder
	for _, r := range key {
		if strings.ContainsRune(pathSpecials, r) {
			builder.WriteByte('\\')
		}
		builder.WriteRune(r)
	}
	return builder.String()
}
