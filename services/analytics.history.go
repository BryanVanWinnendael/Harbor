package services

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
)

const historyKept = 7 * 24 * time.Hour

// RecordHistory saves what every running container uses, once a minute, for as long as Harbor runs.
func (is *AnalyticsServices) RecordHistory() {
	previous := map[string]containerUsage{}
	var before time.Time

	for ; ; time.Sleep(time.Minute) {
		usages, err := is.runningUsage()
		if err != nil {
			continue // Docker is unreachable, which leaves a gap
		}

		is.addProcesses(usages)

		now, current := time.Now(), map[string]containerUsage{}
		for i, u := range usages {
			current[u.name] = u
			if old, ok := previous[u.name]; ok {
				usages[i] = u.since(old, now.Sub(before).Seconds())
			}
		}
		previous, before = current, now

		if err := is.saveHistory(usages, now); err != nil {
			log.Println("Couldn't save the usage history:", err)
		}
	}
}

// since turns Docker's ever growing totals into the average over the time between two measurements,
// so that nothing in between is missed.
func (u containerUsage) since(old containerUsage, seconds float64) containerUsage {
	average := func(total, oldTotal float64) float64 {
		if total < oldTotal {
			oldTotal = 0 // the container restarted, which resets its totals
		}
		return (total - oldTotal) / seconds
	}
	network, disk := average(u.networkBytes, old.networkBytes), average(u.diskBytes, old.diskBytes)
	u.cpu = average(u.cpuSeconds, old.cpuSeconds) * 100
	u.network, u.disk = &network, &disk
	u.programs = programsSince(u.processes, old.processes, seconds)
	return u
}

func (is *AnalyticsServices) saveHistory(usages []containerUsage, now time.Time) error {
	tx, err := is.store.Db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, u := range usages {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO usage_history (time, container, cpu, memory, memory_bytes, network, disk) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			now.Unix(), u.name, u.cpu, u.memory, u.memoryMB*1024*1024, u.network, u.disk); err != nil {
			return err
		}
		for _, p := range u.programs {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO program_usage (time, container, name, cpu) VALUES (?, ?, ?, ?)`, now.Unix(), u.name, p.Name, p.CPU); err != nil {
				return err
			}
		}
	}
	for _, table := range []string{"usage_history", "program_usage"} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE time < ?", now.Add(-historyKept).Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetHistory returns nil without a period, because the browser collects live graphs itself.
func (is *AnalyticsServices) GetHistory(container string, period *dto.Period) (*dto.UsageHistory, error) {
	if period == nil {
		return nil, nil
	}
	return is.history(`SELECT time, cpu, memory, network, disk FROM usage_history WHERE time BETWEEN ? AND ? AND container = ?`, *period, container)
}

// topContainers is how many containers a graph names, the browser adds up the others.
const topContainers = 5

// GetTotalHistory adds up all containers. Its memory is in bytes, because percentages of different limits don't add up.
func (is *AnalyticsServices) GetTotalHistory(period dto.Period) (*dto.UsageHistory, error) {
	h, err := is.history(`SELECT time, SUM(cpu) AS cpu, SUM(memory_bytes) AS memory, SUM(network) AS network, SUM(disk) AS disk
		FROM usage_history WHERE time BETWEEN ? AND ? GROUP BY time`, period)
	if err != nil {
		return nil, err
	}
	for column, points := range map[string][]dto.UsagePoint{"cpu": h.CPU, "memory_bytes": h.Memory, "network": h.Network, "disk": h.Disk} {
		if err := is.addContainers(h, column, points); err != nil {
			return nil, err
		}
	}
	return h, nil
}

// addContainers fills in who used what at the highest moment of each point, so together they are exactly its Highest.
func (is *AnalyticsServices) addContainers(h *dto.UsageHistory, column string, points []dto.UsagePoint) error {
	// SQLite takes time from the row that has the MAX
	rows, err := is.store.Db.Query(fmt.Sprintf(`
		SELECT time, container, %[1]s FROM usage_history WHERE %[1]s > 0 AND time IN
			(SELECT time FROM
				(SELECT time, MAX(total) FROM
					(SELECT time, SUM(%[1]s) AS total FROM usage_history WHERE time BETWEEN ? AND ? GROUP BY time)
				GROUP BY time / %[2]d))
		ORDER BY time, %[1]s DESC`, column, h.Step), h.From, h.To)
	if err != nil {
		return err
	}
	defer rows.Close()

	i := 0
	for rows.Next() {
		var time int64
		var c dto.ContainerUsage
		if err := rows.Scan(&time, &c.Name, &c.Value); err != nil {
			return err
		}
		for i < len(points) && points[i].Time < time/h.Step*h.Step {
			i++
		}
		if i == len(points) {
			break
		}
		if p := &points[i]; len(p.Containers) < topContainers {
			p.HighestAt = time
			p.Containers = append(p.Containers, c)
		}
	}
	return rows.Err()
}

func (is *AnalyticsServices) history(measurements string, period dto.Period, args ...any) (*dto.UsageHistory, error) {
	h := &dto.UsageHistory{From: period.From.Unix(), To: period.To.Unix(), Step: historyStep(period.To.Sub(period.From))}
	rows, err := is.store.Db.Query(fmt.Sprintf(`SELECT time / %d * %[1]d, AVG(cpu), MAX(cpu), AVG(memory), MAX(memory), AVG(network), MAX(network), AVG(disk), MAX(disk)
		FROM (%s) GROUP BY 1 ORDER BY 1`, h.Step, measurements), append([]any{h.From, h.To}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var time int64
		var values [8]sql.NullFloat64
		if err := rows.Scan(&time, &values[0], &values[1], &values[2], &values[3], &values[4], &values[5], &values[6], &values[7]); err != nil {
			return nil, err
		}
		for i, points := range []*[]dto.UsagePoint{&h.CPU, &h.Memory, &h.Network, &h.Disk} {
			if average, highest := values[2*i], values[2*i+1]; average.Valid {
				*points = append(*points, dto.UsagePoint{Time: time, Average: average.Float64, Highest: highest.Float64})
			}
		}
	}
	return h, rows.Err()
}

// spikeKinds has the least a value must be above the average to count as a spike.
var spikeKinds = []struct {
	name, column string
	minimum      int
}{
	{"CPU", "cpu", 15},
	{"Memory", "memory", 10},
	{"Network", "network", 1_000_000},
	{"Disk", "disk", 5_000_000},
}

// GetSpikes finds, for each container, the moment it used far more than its average in the period. The biggest come first.
func (is *AnalyticsServices) GetSpikes(period dto.Period) ([]dto.Spike, error) {
	// SQLite takes time from the row that has the MAX
	parts := []string{}
	for _, kind := range spikeKinds {
		parts = append(parts, fmt.Sprintf(`SELECT '%s' AS kind, container, time, MAX(%s) AS highest, AVG(%[2]s) AS average FROM usage_history
			WHERE time BETWEEN ?1 AND ?2 GROUP BY container HAVING highest >= 2 * average AND highest - average >= %d`, kind.name, kind.column, kind.minimum))
	}

	rows, err := is.store.Db.Query("SELECT * FROM ("+strings.Join(parts, " UNION ALL ")+") ORDER BY highest / MAX(average, 0.01) DESC LIMIT 8",
		period.From.Unix(), period.To.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []dto.Spike{}
	for rows.Next() {
		var s dto.Spike
		if err := rows.Scan(&s.Kind, &s.Container, &s.Time, &s.Highest, &s.Average); err != nil {
			return nil, err
		}
		result = append(result, s)
	}
	return result, rows.Err()
}

// historyStep is how many seconds one point covers, so that a graph has at most 100 points.
func historyStep(length time.Duration) int64 {
	steps := []int64{60, 5 * 60, 15 * 60, 30 * 60, 60 * 60}
	for _, step := range steps {
		if int64(length.Seconds())/step <= 100 {
			return step
		}
	}
	return 2 * 60 * 60
}
