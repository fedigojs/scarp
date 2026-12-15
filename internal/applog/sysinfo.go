package applog

import (
	"fmt"
	"runtime"
	"strings"
)

// Fact is one line of the machine description.
type Fact struct {
	Key, Value string
}

// SystemFacts describes the machine and the build: enough to tell an Intel Mac under load from
// an M-series one without asking the user. version is Scarp's own version.
func SystemFacts(version string) []Fact {
	facts := []Fact{
		{"scarp", version},
		{"go", runtime.Version()},
		{"os", runtime.GOOS},
		{"arch", runtime.GOARCH},
		{"cpus", fmt.Sprint(runtime.NumCPU())},
	}
	facts = append(facts, platformFacts()...)
	return facts
}

// FactsKV flattens facts into key/value pairs for Log.
func FactsKV(facts []Fact) []any {
	kv := make([]any, 0, 2*len(facts))
	for _, f := range facts {
		kv = append(kv, f.Key, f.Value)
	}
	return kv
}

// FactsText is the facts as "key: value" lines (system.txt in an export).
func FactsText(facts []Fact) string {
	var b strings.Builder
	for _, f := range facts {
		fmt.Fprintf(&b, "%s: %s\n", f.Key, f.Value)
	}
	return b.String()
}
