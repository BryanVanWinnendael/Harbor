package dto

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Cause is what a container did during a spike, compared with shortly before it.
type Cause struct {
	Spike     Period
	Before    Period
	Usage     []UsageChange
	Programs  []ProgramUsage // most CPU first
	StartedAt time.Time
	Requests  Requests
}

type UsageChange struct {
	Kind          string
	Spike, Before float64
}

func (u UsageChange) Amount(value float64) string {
	return Spike{Kind: u.Kind}.Amount(value)
}

type ProgramUsage struct {
	Name string
	CPU  float64
}

// Requests are read from the log, so there are none if the container doesn't log them.
type Requests struct {
	Lines             int  // everything logged during the spike
	TooLarge          bool // the log couldn't be read in time
	Missing           bool // Docker already threw away (part of) the log of the spike
	Comparable        bool // the log goes back to before the spike
	PerMinute, Before float64
	Endpoints         []Endpoint // most extra requests first
	Address           string     // sent the most requests
	AddressShare      float64
}

type Endpoint struct {
	Name              string
	PerMinute, Before float64
	Milliseconds      float64 // on average, 0 if the log doesn't say
	Errors            int     // status 500 and up
}

// Summary names what stands out. It happened at the same time, which doesn't prove that it is the cause.
func (c Cause) Summary() string {
	found := []string{}
	if started := c.StartedAt; !started.Before(c.Spike.From.Add(-time.Minute)) && !started.After(c.Spike.To) {
		found = append(found, "The container had just started.")
	}
	if r := c.Requests; r.PerMinute >= 10 && r.PerMinute >= 2*r.Before && len(r.Endpoints) > 0 {
		more := "It got many requests, and none shortly before"
		if !r.Comparable {
			more = fmt.Sprintf("It got %.0f requests per minute", r.PerMinute)
		} else if r.Before > 0 {
			more = fmt.Sprintf("It got %.0f times as many requests as shortly before", math.Round(r.PerMinute/r.Before))
		}
		found = append(found, more+", mostly "+r.Endpoints[0].Name+".")
	}
	for _, u := range c.Usage {
		if u.Kind == "CPU" && u.Spike >= 1.5*u.Before && len(c.Programs) > 0 && c.Programs[0].CPU >= u.Spike/2 {
			found = append(found, fmt.Sprintf("The program %q used most of the CPU.", c.Programs[0].Name))
		}
	}
	if len(found) > 0 {
		return strings.Join(found, " ")
	}
	for _, u := range c.Usage {
		minimum := 10.0 // percent
		if u.Kind == "Network" || u.Kind == "Disk" {
			minimum = 1_000_000
		}
		if u.Spike >= 2*u.Before && u.Spike-u.Before >= minimum {
			return fmt.Sprintf("%s went from %s to %s, but nothing here shows why.", u.Kind, u.Amount(u.Before), u.Amount(u.Spike))
		}
	}
	return "Nothing clear stands out. The logs below may say more."
}
