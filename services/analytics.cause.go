package services

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types/container"
)

const (
	topPrograms    = 3
	programMinimum = 5 // percent CPU, less is not worth saving
)

type process struct {
	name    string
	seconds float64 // of CPU since it started
}

// addProcesses only asks for program names, because full commands can contain passwords.
func (is *AnalyticsServices) addProcesses(usages []containerUsage) {
	var wg sync.WaitGroup
	for i := range usages {
		wg.Go(func() {
			top, err := is.cli.ContainerTop(context.Background(), usages[i].name, []string{"-eo", "pid,cputimes,comm"})
			if err != nil {
				return // it stopped meanwhile, or this host's ps can't do it
			}
			usages[i].processes = parseTop(top)
		})
	}
	wg.Wait()
}

func parseTop(top container.ContainerTopOKBody) map[string]process {
	result := map[string]process{}
	for _, p := range top.Processes {
		if len(p) == 3 {
			seconds, _ := strconv.ParseFloat(p[1], 64)
			result[p[0]] = process{p[2], seconds}
		}
	}
	return result
}

// programsSince adds up the CPU of processes with the same name. Those that ended in between are missed.
func programsSince(processes, old map[string]process, seconds float64) []dto.ProgramUsage {
	if old == nil {
		return nil
	}
	total := map[string]float64{}
	for pid, p := range processes {
		if before, ok := old[pid]; ok && before.name == p.name && before.seconds <= p.seconds {
			p.seconds -= before.seconds
		}
		total[p.name] += p.seconds / seconds * 100
	}
	programs := []dto.ProgramUsage{}
	for name, cpu := range total {
		if cpu >= programMinimum {
			programs = append(programs, dto.ProgramUsage{Name: name, CPU: cpu})
		}
	}
	slices.SortFunc(programs, func(a, b dto.ProgramUsage) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(a.Name, b.Name))
	})
	return programs[:min(len(programs), topPrograms)]
}

// GetCause collects what was measured at a spike, and shortly before it. The requests come from the log.
func (is *AnalyticsServices) GetCause(name string, at time.Time) (*dto.Cause, error) {
	// A measurement covers the time since the previous one
	var previous sql.NullInt64
	if err := is.store.Db.QueryRow(`SELECT MAX(time) FROM usage_history WHERE container = ? AND time < ? AND time > ?`,
		name, at.Unix(), at.Add(-3*time.Minute).Unix()).Scan(&previous); err != nil {
		return nil, err
	}
	from := at.Add(-time.Minute)
	if previous.Valid {
		from = time.Unix(previous.Int64, 0)
	}
	// Not right before it, because the spike may have been going on for a while
	c := &dto.Cause{
		Spike:  dto.Period{From: from, To: at},
		Before: dto.Period{From: at.Add(-25 * time.Minute), To: at.Add(-15 * time.Minute)},
	}

	for _, kind := range spikeKinds {
		var spike, before sql.NullFloat64
		if err := is.store.Db.QueryRow(`SELECT
			(SELECT `+kind.column+` FROM usage_history WHERE container = ?1 AND time = ?2),
			(SELECT AVG(`+kind.column+`) FROM usage_history WHERE container = ?1 AND time BETWEEN ?3 AND ?4)`,
			name, at.Unix(), c.Before.From.Unix(), c.Before.To.Unix()).Scan(&spike, &before); err != nil {
			return nil, err
		}
		if spike.Valid && before.Valid {
			c.Usage = append(c.Usage, dto.UsageChange{Kind: kind.name, Spike: spike.Float64, Before: before.Float64})
		}
	}

	rows, err := is.store.Db.Query(`SELECT name, cpu FROM program_usage WHERE container = ? AND time = ? ORDER BY cpu DESC`, name, at.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p dto.ProgramUsage
		if err := rows.Scan(&p.Name, &p.CPU); err != nil {
			return nil, err
		}
		c.Programs = append(c.Programs, p)
	}
	return c, rows.Err()
}
