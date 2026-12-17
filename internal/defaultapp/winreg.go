package defaultapp

import (
	"path/filepath"
	"strings"
)

// Windows lets no app make itself the default: an app registers what it can open ("Open with"
// and its page in Settings > Default apps), and the user picks it there. Scarp registers itself
// for the current user (HKCU, no admin rights) on every start, so the portable zip and a moved
// exe stay registered too. The installer's uninstaller removes it (build/windows/nsis).

// winProgID is Scarp's file type class.
const winProgID = "Scarp.File"

// winAppName is Scarp's name under RegisteredApplications and in Settings > Default apps.
const winAppName = "Scarp"

// winCapabilitiesKey describes Scarp for Settings > Default apps.
const winCapabilitiesKey = `Software\Scarp\Capabilities`

// winExts are the extensions Scarp registers for: those of Info.plist, so both systems offer
// the same files.
var winExts = []string{
	"json", "jsonc", "json5", "txt", "text", "md", "markdown", "yaml", "yml", "toml", "xml", "csv", "tsv", "log",
	"ini", "conf", "cfg", "properties", "env", "sh", "bash", "zsh", "fish", "py", "js", "mjs", "cjs", "jsx", "ts", "tsx",
	"go", "mod", "sum", "rs", "svelte", "vue", "css", "scss", "sql", "graphql", "proto", "lock", "java", "kt", "rb", "php",
	"lua", "c", "h", "cpp", "hpp", "swift",
}

// regValue is one string value under HKEY_CURRENT_USER.
type regValue struct {
	Key   string
	Name  string // "" is the key's default value
	Value string
}

// winOpenCommand is how Windows starts Scarp for a file. Both parts are quoted: an exe under
// "C:\Users\First Last\..." or a file name with spaces would otherwise split into several
// arguments.
func winOpenCommand(exe string) string {
	return `"` + exe + `" "%1"`
}

// winExeName is the exe's file name as Windows keys it under Applications.
func winExeName(exe string) string {
	return filepath.Base(strings.ReplaceAll(exe, `\`, "/"))
}

// windowsRegistration lists every value Scarp writes to register exe.
func windowsRegistration(exe string) []regValue {
	icon := exe + ",0"
	cmd := winOpenCommand(exe)
	progKey := `Software\Classes\` + winProgID
	appKey := `Software\Classes\Applications\` + winExeName(exe)
	out := []regValue{
		{progKey, "", "Text File (Scarp)"},
		{progKey + `\DefaultIcon`, "", icon},
		{progKey + `\shell\open\command`, "", cmd},
		{appKey, "FriendlyAppName", winAppName},
		{appKey + `\DefaultIcon`, "", icon},
		{appKey + `\shell\open\command`, "", cmd},
		{winCapabilitiesKey, "ApplicationName", winAppName},
		{winCapabilitiesKey, "ApplicationDescription", "Code editor and IDE"},
		{`Software\RegisteredApplications`, winAppName, winCapabilitiesKey},
	}
	for _, ext := range winExts {
		dot := "." + ext
		out = append(out,
			regValue{`Software\Classes\` + dot + `\OpenWithProgids`, winProgID, ""},
			regValue{appKey + `\SupportedTypes`, dot, ""},
			regValue{winCapabilitiesKey + `\FileAssociations`, dot, winProgID},
		)
	}
	return out
}
