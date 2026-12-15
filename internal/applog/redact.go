package applog

import "regexp"

type redaction struct {
	re   *regexp.Regexp
	repl string
}

// The log is meant to be sent to someone, so anything that looks like a credential is masked
// before it is written. Callers still keep secrets out on purpose (no SQL, no DB/account call
// arguments, no file contents); this is the safety net for error messages and command lines.
var redactions = []redaction{
	// PEM private keys.
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(-----END [A-Z ]*PRIVATE KEY-----|$)`), "[private key]"},
	// user:password@ and token@ in URLs (https://, postgres://, mysql://, redis://, ...).
	{regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s@"']+@`), "${1}***@"},
	// Go MySQL DSN: user:password@tcp(host)/db.
	{regexp.MustCompile(`[^\s:/@"'(]+:[^\s@"']*@(tcp|unix)\(`), "***@${1}("},
	// Authorization header values.
	{regexp.MustCompile(`(?i)\b(authorization:\s*)[^\s"']+(\s+[^\s"']+)?`), "${1}***"},
	{regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{8,}`), "Bearer ***"},
	{regexp.MustCompile(`\btoken\s+[A-Za-z0-9_]{30,}`), "token ***"},
	// Well-known token formats.
	{regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}`), "${1}_***"},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`), "github_pat_***"},
	{regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`), "glpat-***"},
	{regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`), "xox*-***"},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`), "sk-***"},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), "AKIA***"},
	// key=value / key: value / "key":"value" for secret-sounding keys.
	{
		regexp.MustCompile(`(?i)((?:password|passwd|pwd|pass|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|auth|credentials?|sslpassword)"?\s*[:=]\s*"?)[^\s"'&,;}]+`),
		"${1}***",
	},
}

// Redact masks passwords, tokens and keys in s.
func Redact(s string) string {
	if s == "" {
		return s
	}
	for _, r := range redactions {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s
}
