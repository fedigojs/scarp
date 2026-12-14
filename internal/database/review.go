package database

import (
	"regexp"
	"strings"
)

var (
	whereRe        = regexp.MustCompile(`(?i)\bwhere\b`)
	quotedRe       = regexp.MustCompile(`'(?:[^']|'')*'|"(?:[^"]|"")*"|` + "`[^`]*`")
	lineCommentRe  = regexp.MustCompile(`--[^\n]*`)
	blockCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)
	alterDropRe    = regexp.MustCompile(`(?i)^alter\s+table\b.*\bdrop\b`)
)

// ReviewStatement explains why a statement is destructive, or returns "" when it is not.
// The console asks for confirmation before running such statements on connections that
// have "Confirm destructive statements" on.
func (s *Service) ReviewStatement(statement string) string { return reviewStatement(statement) }

func reviewStatement(statement string) string {
	for _, stmt := range splitSQL(statement) {
		if why := reviewOne(stmt); why != "" {
			return why
		}
	}
	return ""
}

func reviewOne(stmt string) string {
	text := blockCommentRe.ReplaceAllString(stmt, " ")
	text = lineCommentRe.ReplaceAllString(text, " ")
	text = strings.TrimSpace(quotedRe.ReplaceAllString(text, "''"))
	words := strings.Fields(strings.ToLower(text))
	if len(words) == 0 {
		return ""
	}
	// Skip a leading WITH ... clause: look at the main verb.
	verb := words[0]
	if verb == "with" {
		for _, w := range words {
			if w == "delete" || w == "update" {
				verb = w
				break
			}
		}
	}
	switch verb {
	case "drop":
		if len(words) > 1 {
			return "DROP " + strings.ToUpper(words[1]) + " deletes it permanently."
		}
		return "DROP deletes objects permanently."
	case "truncate":
		return "TRUNCATE deletes every row of the table."
	case "delete":
		if !whereRe.MatchString(topLevel(text)) {
			return "DELETE without WHERE deletes every row of the table."
		}
	case "update":
		if !whereRe.MatchString(topLevel(text)) {
			return "UPDATE without WHERE changes every row of the table."
		}
	case "alter":
		if alterDropRe.MatchString(text) {
			return "ALTER TABLE … DROP removes a column or constraint permanently."
		}
	}
	return ""
}

// topLevel keeps only the text outside parentheses: a WHERE inside a subquery or a WITH clause
// (UPDATE t SET a = (SELECT b FROM u WHERE ...)) does not limit the rows of the statement.
// Quoted text and comments are already removed.
func topLevel(text string) string {
	var b strings.Builder
	depth := 0
	for _, r := range text {
		switch {
		case r == '(':
			depth++
			b.WriteByte(' ')
		case r == ')':
			if depth > 0 {
				depth--
			}
			b.WriteByte(' ')
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}
