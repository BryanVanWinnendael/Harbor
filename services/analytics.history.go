package services

import (
	"log"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
)

const historyKept = 7 * 24 * time.Hour

// historyRanges gives how far back each range goes and how many seconds one point covers.
var historyRanges = map[string]struct {
	length time.Duration
	step   int64
}{
	"hour": {time.Hour, 60},
	"day":  {24 * time.Hour, 15 * 60},
	"week": {historyKept, 2 * 60 * 60},
}

// RecordHistory saves what every running container uses, once a minute, for as long as Harbor runs.
func (is *AnalyticsServices) RecordHistory() {
	for ; ; time.Sleep(time.Minute) {
		usages, err := is.runningUsage()
		if err != nil {
			continue // Docker is unreachable, which leaves a gap
		}
		if err := is.saveHistory(usages, time.Now()); err != nil {
			log.Println("Couldn't save the usage history:", err)
		}
	}
}

func (is *AnalyticsServices) saveHistory(usages []containerUsage, now time.Time) error {
	tx, err := is.store.Db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, u := range usages {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO usage_history (time, container, cpu, memory) VALUES (?, ?, ?, ?)`, now.Unix(), u.name, u.cpu, u.memory); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM usage_history WHERE time < ?`, now.Add(-historyKept).Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// GetHistory returns nil for a range that doesn't exist, which is how the live graphs are asked for.
func (is *AnalyticsServices) GetHistory(container, period string, now time.Time) (*dto.UsageHistory, error) {
	r, ok := historyRanges[period]
	if !ok {
		return nil, nil
	}

	history := &dto.UsageHistory{From: now.Add(-r.length).Unix(), To: now.Unix(), Step: r.step}
	rows, err := is.store.Db.Query(`SELECT time / ? * ?, AVG(cpu), AVG(memory) FROM usage_history
		WHERE container = ? AND time >= ? GROUP BY 1 ORDER BY 1`, r.step, r.step, container, history.From)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var time int64
		var cpu, memory float64
		if err := rows.Scan(&time, &cpu, &memory); err != nil {
			return nil, err
		}
		history.CPU = append(history.CPU, dto.UsagePoint{Time: time, Value: cpu})
		history.Memory = append(history.Memory, dto.UsagePoint{Time: time, Value: memory})
	}
	return history, rows.Err()
}
