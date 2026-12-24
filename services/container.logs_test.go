package services

import (
	"fmt"
	"strings"
	"testing"
)

func TestLastLinesKeepsTheEnd(t *testing.T) {
	var few lastLines
	few.Write([]byte("one\ntw"))
	few.Write([]byte("o\nthree"))
	if got := string(few.bytes()); got != "one\ntwo\nthree" || few.dropped {
		t.Errorf("got %q, dropped %v", got, few.dropped)
	}

	for _, count := range []int{maxLogLines, maxLogLines + 1, 5 * maxLogLines} {
		var l lastLines
		for i := 1; i <= count; i++ {
			fmt.Fprintf(&l, "%d\n", i)
		}
		text := string(l.bytes())
		lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		if len(lines) != maxLogLines || lines[len(lines)-1] != fmt.Sprint(count) || l.dropped != (count > maxLogLines) {
			t.Errorf("%d lines: kept %d, last %s, dropped %v", count, len(lines), lines[len(lines)-1], l.dropped)
		}
	}
}
