package services

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestReadPullReportsProgress(t *testing.T) {
	var got []string
	progress := func(percent int, status string) { got = append(got, fmt.Sprint(percent, " ", status)) }

	err := readPull(strings.NewReader(`
		{"status":"Pulling from library/x","id":"latest"}
		{"status":"Already exists","id":"z"}
		{"status":"Downloading","id":"a","progressDetail":{"current":50,"total":100}}
		{"status":"Downloading","id":"a","progressDetail":{"current":50,"total":100}}
		{"status":"Downloading","id":"b","progressDetail":{"current":0,"total":100}}
		{"status":"Download complete","id":"a"}
		{"status":"Download complete","id":"b"}`), progress)

	want := []string{"50 Downloading 50B of 100B", "50 Downloading 50B of 200B", "50 Downloading 100B of 200B", "100 Unpacking…"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("err %v, got %q, want %q", err, got, want)
	}
}

func TestReadPullReturnsLateErrors(t *testing.T) {
	err := readPull(strings.NewReader(`{"status":"Downloading"}{"error":"no space left"}`), func(int, string) {})
	if err == nil || err.Error() != "no space left" {
		t.Errorf("err = %v", err)
	}
}
