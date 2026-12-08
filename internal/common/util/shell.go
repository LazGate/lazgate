package util

import "strings"

// ShellQuote represents one literal argument in a POSIX shell script.
func ShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
