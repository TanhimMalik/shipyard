package deployments

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFailureOutputTailIsStorableAndKeepsTheEnd(t *testing.T) {
	if got := failureOutputTail("\n bad\x00 byte \xff\n\n"); got != "bad byte \uFFFD" {
		t.Errorf("cleaned output = %q", got)
	}
	if got := failureOutputTail(" \n\x00"); got != "" {
		t.Errorf("blank output = %q", got)
	}
	lines := failureOutputTail(strings.Repeat("0123456789\n", maxFailureOutput) + "final error")
	if len(lines) > maxFailureOutput || !strings.HasPrefix(lines, "0123456789\n") || !strings.HasSuffix(lines, "\nfinal error") {
		t.Errorf("long output kept %d bytes from %q", len(lines), lines[:20])
	}
	long := failureOutputTail(strings.Repeat("é", maxFailureOutput) + "x")
	if len(long) > maxFailureOutput || len(long) < maxFailureOutput-4 || !utf8.ValidString(long) || !strings.HasSuffix(long, "éx") {
		t.Errorf("single long line kept %d bytes, valid = %t", len(long), utf8.ValidString(long))
	}
}
