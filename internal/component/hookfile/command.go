package hookfile

import (
	"path/filepath"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const (
	homeVariable = "KOWALSKI_HOME"
	kowBinary    = "kow"
	envBinary    = "env"
	envPath      = "/usr/bin/env"
)

// KowCommand writes the commands that Kowalski puts in the hook files of the CLIs, and tells them apart from the other
// commands in those files. A command belongs to the Kowalski home it runs kow with, so the hooks of two homes on one host
// do not touch each other.
type KowCommand struct {
	KowPath string
	Home    string
	// DefaultHome is the home kow runs with when KOWALSKI_HOME is not set.
	DefaultHome string
}

type owner int

const (
	ownerNone owner = iota
	ownerThisHome
	ownerOtherHome
)

// Render returns the command that runs kow with args and this home, whatever environment the CLI runs its hooks in.
func (c KowCommand) Render(args []string) string {
	words := []string{envPath, homeVariable + "=" + quote(c.Home), quote(c.KowPath)}
	return strings.Join(append(words, xslices.Map(args, quote)...), " ")
}

func (c KowCommand) owner(command string) owner {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil || len(file.Stmts) != 1 {
		return ownerNone
	}
	call, ok := file.Stmts[0].Cmd.(*syntax.CallExpr)
	if !ok {
		return ownerNone
	}
	home := c.DefaultHome
	for _, assign := range call.Assigns {
		if assign.Name != nil && assign.Name.Value == homeVariable {
			home = literal(assign.Value)
		}
	}
	words := xslices.Map(call.Args, literal)
	if len(words) > 0 && filepath.Base(words[0]) == envBinary {
		words = words[1:]
		for len(words) > 0 && strings.Contains(words[0], "=") {
			if name, value, _ := strings.Cut(words[0], "="); name == homeVariable {
				home = value
			}
			words = words[1:]
		}
	}
	if len(words) == 0 || filepath.Base(words[0]) != kowBinary {
		return ownerNone
	}
	if filepath.Clean(home) == filepath.Clean(c.Home) {
		return ownerThisHome
	}
	return ownerOtherHome
}

func literal(word *syntax.Word) string {
	if word == nil {
		return ""
	}
	value, err := expand.Literal(nil, word)
	if err != nil {
		return ""
	}
	return value
}

func quote(value string) string {
	quoted, err := syntax.Quote(value, syntax.LangPOSIX)
	if err != nil {
		return value
	}
	return quoted
}
