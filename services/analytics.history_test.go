package services

import (
	"testing"
	"time"

	"github.com/BryanVanWinnendael/Harbor/db"
	"github.com/BryanVanWinnendael/Harbor/dto"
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

	last := func(length time.Duration) *dto.Period { return &dto.Period{From: now.Add(-length), To: now} }
	day, err := is.GetHistory("web", last(24*time.Hour))
	if err != nil || len(day.CPU) != 2 || day.CPU[0].Average != 20 || day.CPU[0].Highest != 30 || day.Memory[0].Average != 10 || day.CPU[1].Average != 40 {
		t.Errorf("day = %+v, %v", day, err)
	}
	if hour, _ := is.GetHistory("web", last(time.Hour)); len(hour.CPU) != 1 {
		t.Errorf("hour = %+v", hour)
	}
	if early, _ := is.GetHistory("web", &dto.Period{From: now.Add(-3 * time.Hour), To: now.Add(-time.Hour)}); len(early.CPU) != 1 || early.CPU[0].Average != 20 {
		t.Errorf("a period in the past = %+v", early)
	}
	if live, err := is.GetHistory("web", nil); live != nil || err != nil {
		t.Errorf("live = %+v, %v", live, err)
	}

	var rows int
	store.Db.QueryRow(`SELECT COUNT(*) FROM usage_history`).Scan(&rows)
	if rows != 4 {
		t.Errorf("%d rows left, want 4: older than a week must go", rows)
	}
}

func TestSinceAveragesTheTimeBetween(t *testing.T) {
	old := containerUsage{cpuSeconds: 10, networkBytes: 1000, diskBytes: 500}
	u := containerUsage{cpuSeconds: 40, networkBytes: 7000, diskBytes: 500}.since(old, 60)
	if u.cpu != 50 || *u.network != 100 || *u.disk != 0 {
		t.Errorf("cpu %v, network %v, disk %v", u.cpu, *u.network, *u.disk)
	}
	if restarted := (containerUsage{cpuSeconds: 6}).since(old, 60); restarted.cpu != 10 || *restarted.network != 0 {
		t.Errorf("after a restart: cpu %v, network %v", restarted.cpu, *restarted.network)
	}
}

func TestTotalsAndSpikes(t *testing.T) {
	t.Chdir(t.TempDir())
	store, err := db.NewStore("test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Db.Close()
	is := NewAnalyticsServices(nil, store)

	now := time.Unix(1_800_000_000, 0)
	night := now.Add(-5 * time.Hour)
	for ago := 10 * time.Hour; ago >= 0; ago -= time.Minute {
		at, cpu := now.Add(-ago), 5.0
		if at.Equal(night) {
			cpu = 180
		}
		idle := 0.0
		if err := is.saveHistory([]containerUsage{{name: "web", cpu: cpu, memoryMB: 1, network: &idle}, {name: "db", cpu: 20, memoryMB: 2}}, at); err != nil {
			t.Fatal(err)
		}
	}

	period := dto.Period{From: now.Add(-24 * time.Hour), To: now}
	spikes, err := is.GetSpikes(period)
	if err != nil || len(spikes) != 1 || spikes[0].Container != "web" || spikes[0].Kind != "CPU" || spikes[0].Time != night.Unix() || spikes[0].Highest != 180 {
		t.Errorf("spikes = %+v, %v", spikes, err)
	}

	total, err := is.GetTotalHistory(period)
	if err != nil {
		t.Fatal(err)
	}
	highest := 0.0
	for _, p := range total.CPU {
		highest = max(highest, p.Highest)
		sum := 0.0
		for _, c := range p.Containers {
			sum += c.Value
		}
		if sum != p.Highest || len(p.Containers) != 2 {
			t.Errorf("containers %v don't add up to %v", p.Containers, p.Highest)
		}
		if p.Highest == 200 && (p.HighestAt != night.Unix() || p.Containers[0] != dto.ContainerUsage{Name: "web", Value: 180}) {
			t.Errorf("spike at %d by %v, want web at %d", p.HighestAt, p.Containers, night.Unix())
		}
	}
	if last := total.Memory[len(total.Memory)-1].Containers; len(last) != 2 || last[0].Name != "db" {
		t.Errorf("memory by %v, want db first", last)
	}
	if highest != 200 || total.Memory[0].Average != 3*1024*1024 || len(total.Disk) != 0 {
		t.Errorf("highest %v, memory %v, disk %v", highest, total.Memory[0], total.Disk)
	}
}
