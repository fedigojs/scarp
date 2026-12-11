package httpclient

import (
	"sort"
	"strings"
)

func sortStrings(s []string) { sort.Strings(s) }

func sortHeaders(h []Header) {
	sort.SliceStable(h, func(i, j int) bool { return strings.ToLower(h[i].Name) < strings.ToLower(h[j].Name) })
}
