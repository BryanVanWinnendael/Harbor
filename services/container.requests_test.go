package services

import (
	"strings"
	"testing"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types/container"
)

func TestParseRequest(t *testing.T) {
	for line, want := range map[string]request{
		`172.19.0.8 - - [26/Dec/2026:12:04:48 +0000] "GET /a?token=x HTTP/1.1" 200 896 "-" "iPhone 5s" "-"`:                                                   {"GET /a", "172.19.0.8", 200, 0},
		`2026-12-26 12:04:46 INFO GET /products/4128 200 201ms`:                                                                                               {"GET /products/:id", "", 200, 201},
		`GET /users/12/34/edit 500 5.5 ms - 12`:                                                                                                               {"GET /users/:id/:id/edit", "", 500, 5.5},
		`INFO:     127.0.0.1:5000 - "POST /login HTTP/1.1" 401 Unauthorized`:                                                                                  {"POST /login", "", 401, 0},
		`[GIN] 2026/12/26 - 12:00:00 | 200 |      1.5ms |       10.0.0.1 | GET      "/ping"`:                                                                  {"GET /ping", "", 200, 1.5},
		`Started GET "/orders" for 127.0.0.1 at 2026-12-26`:                                                                                                   {"GET /orders", "", 0, 0},
		`{"remote_ip":"10.0.0.2","method":"GET","uri":"/x?y=1","status":503,"latency_human":"2.5ms"}`:                                                         {"GET /x", "10.0.0.2", 503, 2.5},
		`{"msg":"handled request","request":{"client_ip":"::1","method":"PUT","uri":"/f/0a1b2c3d-0000-4000-8000-0a1b2c3d4e5f"},"duration":0.25,"status":201}`: {"PUT /f/:id", "::1", 201, 250},
	} {
		if got, ok := parseRequest(line); !ok || got != want {
			t.Errorf("%s\n got %+v\nwant %+v", line, got, want)
		}
	}
	for _, line := range []string{"", "database system is ready", "DELETE FROM orders", `2026/12/26 12:10:13 [error] 30#30: *1 open() failed, client: 1.2.3.4, server: x, request: "GET /a HTTP/1.1", host: "x"`, "TARGET /x", `{"method":"notify"}`} {
		if got, ok := parseRequest(line); ok {
			t.Errorf("%q is not a request: %+v", line, got)
		}
	}
}

func TestCompareRequests(t *testing.T) {
	var spike, before requestCounter
	spike.Write([]byte(strings.Repeat("1.2.3.4 - \"GET /slow HTTP/1.1\" 500 1\n", 90) + strings.Repeat("GET /always 200 10ms\n", 10) + "start\nGET /cut"))
	spike.Write([]byte(" 200\n"))
	before.Write([]byte(strings.Repeat("GET /always 200 10ms\n", 100)))

	r := compareRequests(&spike, &before, time.Minute, 10*time.Minute)
	if r.Lines != 102 || r.PerMinute != 101 || r.Before != 10 || r.Address != "1.2.3.4" || len(r.Endpoints) != 3 {
		t.Errorf("requests = %+v", r)
	}
	if e := r.Endpoints[0]; e != (dto.Endpoint{Name: "GET /slow", PerMinute: 90, Errors: 90}) {
		t.Errorf("first endpoint = %+v", e)
	}
	if e := r.Endpoints[2]; e != (dto.Endpoint{Name: "GET /always", PerMinute: 10, Before: 10, Milliseconds: 10}) {
		t.Errorf("last endpoint = %+v", e)
	}

	r.Comparable = true
	c := dto.Cause{Spike: dto.Period{From: time.Unix(1000, 0), To: time.Unix(1060, 0)}, Requests: r}
	if got := c.Summary(); got != "It got 10 times as many requests as shortly before, mostly GET /slow." {
		t.Error(got)
	}
	c.Requests.Comparable, c.StartedAt = false, time.Unix(1010, 0)
	if got := c.Summary(); got != "The container had just started. It got 101 requests per minute, mostly GET /slow." {
		t.Error(got)
	}
	c.StartedAt, c.Requests = time.Unix(10, 0), dto.Requests{}
	if got := c.Summary(); !strings.HasPrefix(got, "Nothing clear") {
		t.Error(got)
	}
}

func TestFirstLine(t *testing.T) {
	var f firstLine
	if n, err := f.Write([]byte("2026-12-26T12:10:13.582649836Z hello\n")); n != 0 || err == nil {
		t.Error("must stop after the first line")
	}
	if got := f.time().Format(time.TimeOnly); got != "12:10:13" {
		t.Error(got)
	}
	if !new(firstLine).time().IsZero() {
		t.Error("an empty log has no first line")
	}
}

func TestProgramsSince(t *testing.T) {
	top := func(processes ...[]string) map[string]process {
		return parseTop(container.ContainerTopOKBody{Processes: processes})
	}
	old := top([]string{"1", "100", "node"}, []string{"2", "50", "sh"})
	now := top([]string{"1", "103", "node"}, []string{"2", "50", "sh"}, []string{"3", "30", "ffmpeg"}, []string{"4", "30", "ffmpeg"})
	got := programsSince(now, old, 60)
	if len(got) != 2 || got[0] != (dto.ProgramUsage{Name: "ffmpeg", CPU: 100}) || got[1] != (dto.ProgramUsage{Name: "node", CPU: 5}) {
		t.Errorf("programs = %+v", got)
	}
	if programsSince(now, nil, 60) != nil {
		t.Error("the first measurement has nothing to compare with")
	}
}
