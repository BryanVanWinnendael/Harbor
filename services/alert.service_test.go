package services

import (
	"testing"
	"time"

	"github.com/docker/docker/api/types/events"
)

func TestAlertsOnlyForRealProblems(t *testing.T) {
	now := time.Now()
	event := func(id string, action events.Action, exitCode string) events.Message {
		return events.Message{Action: action, Actor: events.Actor{ID: id, Attributes: map[string]string{"exitCode": exitCode}}}
	}

	w := alertWatcher{killed: map[string]time.Time{}, alerted: map[string]time.Time{}}
	for _, step := range []struct {
		name  string
		event events.Message
		after time.Duration
		want  string
	}{
		{"docker stop", event("a", events.ActionKill, ""), 0, ""},
		{"docker stop", event("a", events.ActionDie, "137"), time.Second, ""},
		{"crash after a stop", event("a", events.ActionDie, "1"), time.Minute, "stopped unexpectedly with exit code 1"},
		{"crash loop", event("a", events.ActionDie, "1"), 2 * time.Minute, ""},
		{"still crashing later", event("a", events.ActionDie, "1"), 20 * time.Minute, "stopped unexpectedly with exit code 1"},
		{"finished job", event("b", events.ActionDie, "0"), 0, ""},
		{"out of memory", event("c", events.ActionOOM, ""), 0, "ran out of memory"},
		{"the stop that follows it", event("c", events.ActionDie, "137"), time.Second, ""},
		{"unhealthy", event("d", events.ActionHealthStatusUnhealthy, ""), 0, "is unhealthy"},
		{"healthy", event("e", events.ActionHealthStatusHealthy, ""), 0, ""},
	} {
		if got := w.problem(step.event, now.Add(step.after)); got != step.want {
			t.Errorf("%s: got %q, want %q", step.name, got, step.want)
		}
	}
}
