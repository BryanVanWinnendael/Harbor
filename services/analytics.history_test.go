package services

import (
	"testing"
	"time"

	"github.com/BryanVanWinnendael/Harbor/db"
)

func TestHistoryAveragesAndForgets(t *testing.T) {
	t.Chdir(t.TempDir())
	store, err := db.NewStore("test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Db.Close()
	is := NewAnalyticsServices(nil, store)

	now := time.Unix(1_800_000_000, 0) // the start of a 15 minute step
	save := func(ago time.Duration, name string, cpu float64) {
		if err := is.saveHistory([]containerUsage{{name: name, cpu: cpu, memory: cpu / 2}}, now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	save(8*24*time.Hour, "web", 99)
	save(2*time.Hour, "web", 10)
	save(2*time.Hour-time.Minute, "web", 30)
	save(time.Minute, "db", 50)
	save(0, "web", 40)

	day, err := is.GetHistory("web", "day", now)
	if err != nil || len(day.CPU) != 2 || day.CPU[0].Value != 20 || day.Memory[0].Value != 10 || day.CPU[1].Value != 40 {
		t.Errorf("day = %+v, %v", day, err)
	}
	if hour, _ := is.GetHistory("web", "hour", now); len(hour.CPU) != 1 {
		t.Errorf("hour = %+v", hour)
	}
	if live, err := is.GetHistory("web", "live", now); live != nil || err != nil {
		t.Errorf("live = %+v, %v", live, err)
	}

	var rows int
	store.Db.QueryRow(`SELECT COUNT(*) FROM usage_history`).Scan(&rows)
	if rows != 4 {
		t.Errorf("%d rows left, want 4: older than a week must go", rows)
	}
}
