package services

import (
	"bytes"
	"cmp"
	"context"
	"io"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types/container"
)

const topEndpoints = 5

// AddRequests compares the requests in the container's log during the spike with those shortly before it.
func (cs *ContainerServices) AddRequests(ctx context.Context, id string, cause *dto.Cause) error {
	info, err := cs.cli.ContainerInspect(ctx, id)
	if err != nil {
		return err
	}
	cause.StartedAt, _ = time.Parse(time.RFC3339Nano, info.State.StartedAt)
	created, _ := time.Parse(time.RFC3339Nano, info.Created)

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var spike, before requestCounter
	var oldest firstLine
	var spikeErr, beforeErr error
	var wg sync.WaitGroup
	read := func(p dto.Period, counter *requestCounter, err *error) {
		wg.Go(func() {
			*err = cs.copyLogs(ctx, id, container.LogsOptions{Since: logTime(p.From), Until: logTime(p.To)}, counter)
		})
	}
	read(cause.Spike, &spike, &spikeErr)
	read(cause.Before, &before, &beforeErr)
	wg.Go(func() { cs.copyLogs(ctx, id, container.LogsOptions{Timestamps: true}, &oldest) })
	wg.Wait()
	if ctx.Err() != nil {
		cause.Requests.TooLarge = true
		return nil
	}
	if err := cmp.Or(spikeErr, beforeErr); err != nil {
		return err
	}

	cause.Requests = compareRequests(&spike, &before, cause.Spike.To.Sub(cause.Spike.From), cause.Before.To.Sub(cause.Before.From))
	// Docker throws away the oldest lines of large logs. Then the first one is long after the container was made.
	first := oldest.time()
	lost := first.After(created.Add(time.Minute))
	cause.Requests.Missing = lost && first.After(cause.Spike.From)
	cause.Requests.Comparable = created.Before(cause.Before.From) && !(lost && first.After(cause.Before.From))
	return nil
}

func compareRequests(spike, before *requestCounter, spikeTime, beforeTime time.Duration) dto.Requests {
	r := dto.Requests{
		Lines:     spike.lines,
		PerMinute: float64(spike.requests) / spikeTime.Minutes(),
		Before:    float64(before.requests) / beforeTime.Minutes(),
	}
	for name, e := range spike.endpoints {
		endpoint := dto.Endpoint{Name: name, PerMinute: float64(e.requests) / spikeTime.Minutes(), Errors: e.errors}
		if old := before.endpoints[name]; old != nil {
			endpoint.Before = float64(old.requests) / beforeTime.Minutes()
		}
		if e.timed > 0 {
			endpoint.Milliseconds = e.milliseconds / float64(e.timed)
		}
		r.Endpoints = append(r.Endpoints, endpoint)
	}
	slices.SortFunc(r.Endpoints, func(a, b dto.Endpoint) int {
		return cmp.Or(cmp.Compare(b.PerMinute-b.Before, a.PerMinute-a.Before), cmp.Compare(a.Name, b.Name))
	})
	r.Endpoints = r.Endpoints[:min(len(r.Endpoints), topEndpoints)]

	most := 0
	for address, n := range spike.addresses {
		if n > most {
			most, r.Address = n, address
		}
	}
	if most > 0 {
		r.AddressShare = float64(most) / float64(spike.requests)
	}
	return r
}

// firstLine keeps the start of what is written to it, and then stops the writer.
type firstLine struct{ start []byte }

func (f *firstLine) Write(b []byte) (int, error) {
	f.start = append(f.start, b...)
	if len(f.start) < len(time.RFC3339Nano) {
		return len(b), nil
	}
	return 0, io.EOF
}

func (f *firstLine) time() time.Time {
	stamp, _, _ := bytes.Cut(f.start, []byte(" "))
	t, _ := time.Parse(time.RFC3339Nano, string(stamp))
	return t
}

type endpointCount struct {
	requests, errors, timed int
	milliseconds            float64
}

// requestCounter counts the requests in the log written to it.
type requestCounter struct {
	rest            []byte
	lines, requests int
	endpoints       map[string]*endpointCount
	addresses       map[string]int
}

func (r *requestCounter) Write(b []byte) (int, error) {
	r.rest = append(r.rest, b...)
	for {
		i := bytes.IndexByte(r.rest, '\n')
		if i < 0 {
			return len(b), nil
		}
		r.add(string(r.rest[:i]))
		r.rest = r.rest[i+1:]
	}
}

func (r *requestCounter) add(line string) {
	r.lines++
	q, ok := parseRequest(line)
	if !ok {
		return
	}
	if r.endpoints == nil {
		r.endpoints, r.addresses = map[string]*endpointCount{}, map[string]int{}
	}
	r.requests++
	e := r.endpoints[q.endpoint]
	if e == nil {
		e = &endpointCount{}
		r.endpoints[q.endpoint] = e
	}
	e.requests++
	if q.status >= 500 {
		e.errors++
	}
	if q.milliseconds > 0 {
		e.timed++
		e.milliseconds += q.milliseconds
	}
	if q.address != "" {
		r.addresses[q.address]++
	}
}

type request struct {
	endpoint, address string
	status            int
	milliseconds      float64
}

var (
	// GET /path, as in the logs of nginx, Apache and most frameworks. The status and time come after it, except in Gin.
	textRequest = regexp.MustCompile(`\b(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)"?\s+"?(?:https?://[^/\s"]+)?(/[^\s"?]*)[^\s"]*(.*)`)
	textStatus  = regexp.MustCompile(`(?:^|[\s"=:|])([1-5]\d\d)(?:[\s",|]+(?:in\s+)?([\d.]+)\s?(µs|us|ms|s)\b|[\s",|]|$)`)
	ginStatus   = regexp.MustCompile(`\|\s*([1-5]\d\d)\s*\|\s*([\d.]+)(µs|ms|s)\s*\|`)
	textAddress = regexp.MustCompile(`^([0-9a-fA-F:.]+) `)

	jsonMethod   = regexp.MustCompile(`"method":\s?"([A-Z]+)"`)
	jsonPath     = regexp.MustCompile(`"(?:path|uri|url)":\s?"(/[^"?]*)`)
	jsonStatus   = regexp.MustCompile(`"status(?:_code|Code)?":\s?"?([1-5]\d\d)\b`)
	jsonLatency  = regexp.MustCompile(`"latency_human":\s?"([\d.]+)(µs|ms|s)"`)
	caddyLatency = regexp.MustCompile(`"msg":\s?"handled request".*"duration":\s?([\d.]+)()`)
	jsonAddress  = regexp.MustCompile(`"(?:client_ip|remote_ip)":\s?"([^"]+)"`)

	pathID = regexp.MustCompile(`/(?:\d+|[0-9a-fA-F-]{16,})(/|$)`)
)

func parseRequest(line string) (request, bool) {
	first := func(p *regexp.Regexp) string {
		if m := p.FindStringSubmatch(line); m != nil {
			return m[1]
		}
		return ""
	}

	// nginx also writes an error line for some requests, which would count them twice
	if strings.Contains(line, `, request: "`) {
		return request{}, false
	}

	var method, path, status, address string
	var latency []string // number and unit
	if m := textRequest.FindStringSubmatch(line); m != nil {
		method, path, address = m[1], m[2], first(textAddress)
		s := textStatus.FindStringSubmatch(m[3])
		if s == nil {
			s = ginStatus.FindStringSubmatch(line)
		}
		if s != nil {
			status, latency = s[1], s[2:]
		}
	} else if method, path = first(jsonMethod), first(jsonPath); method != "" && path != "" {
		status, address = first(jsonStatus), first(jsonAddress)
		if m := jsonLatency.FindStringSubmatch(line); m != nil {
			latency = m[1:]
		} else if m := caddyLatency.FindStringSubmatch(line); m != nil {
			latency = []string{m[1], "s"}
		}
	} else {
		return request{}, false
	}

	// Twice, because two IDs in a row share a slash
	path = pathID.ReplaceAllString(pathID.ReplaceAllString(path, "/:id$1"), "/:id$1")
	if len(path) > 80 {
		path = path[:80] + "…"
	}
	r := request{endpoint: method + " " + path}
	r.status, _ = strconv.Atoi(status)
	if len(latency) == 2 {
		value, _ := strconv.ParseFloat(latency[0], 64)
		r.milliseconds = value * map[string]float64{"s": 1000, "ms": 1, "us": 0.001, "µs": 0.001}[latency[1]]
	}
	if _, err := netip.ParseAddr(address); err == nil {
		r.address = address
	}
	return r, true
}
