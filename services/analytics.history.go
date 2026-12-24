package services

import (
	"log"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
)

const historyKept = 7 * 24 * time.Hour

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

// GetHistory returns nil without a period, because the browser collects live graphs itself.
func (is *AnalyticsServices) GetHistory(container string, period *dto.Period) (*dto.UsageHistory, error) {
	if period == nil {
		return nil, nil
	}

	history := &dto.UsageHistory{From: period.From.Unix(), To: period.To.Unix(), Step: historyStep(period.To.Sub(period.From))}
	rows, err := is.store.Db.Query(`SELECT time / ? * ?, AVG(cpu), AVG(memory) FROM usage_history
		WHERE container = ? AND time BETWEEN ? AND ? GROUP BY 1 ORDER BY 1`, history.Step, history.Step, container, history.From, history.To)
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
