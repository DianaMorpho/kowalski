package facade

import (
	"strings"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

func trimAndDedupe(ids []string) []string {
	trimmed := xslices.Map(ids, strings.TrimSpace)
	return xslices.Uniq(xslices.Filter(trimmed, func(s string) bool { return s != "" }))
}
