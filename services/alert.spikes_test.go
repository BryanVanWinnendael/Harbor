package services

import (
	"strings"
	"testing"
	"time"

	"github.com/BryanVanWinnendael/Harbor/db"
)

func TestNewSpikes(t *testing.T) {
	// Harbor can check at any moment between two measurements
	for _, delay := range []time.Duration{0, 30 * time.Second, 61 * time.Second} {
		t.Run(delay.String(), func(t *testing.T) { testNewSpikes(t, delay) })
	}
}

func testNewSpikes(t *testing.T, delay time.Duration) {
	t.Chdir(t.TempDir())
	store, err := db.NewStore("test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Db.Close()
	history, alerts := NewAnalyticsServices(nil, store), NewAlertServices(nil, store)

	start := time.Unix(1_800_000_000, 0)
	const tick = 62 * time.Second // how often Harbor measures in practice
	lastSeen, found := map[string]time.Time{}, map[string][]int{}

	for i := range 800 {
		now := start.Add(time.Duration(i) * tick)
		if i > 303 {
			now = now.Add(-tick / 2) // Harbor restarted during a spike, so it measured sooner
		}
		between := func(from, to int) bool { return i >= from && i < to }
		usage := func(name string, high bool) containerUsage {
			network := 1000.0
			u := containerUsage{name: name, cpu: 5, memory: 20, network: &network, disk: &network}
			if high {
				u.cpu = 90
			}
			return u
		}
		usages := []containerUsage{
			usage("steady", false),
			usage("short", between(300, 304)),
			usage("long", between(300, 420)), // 2 hours, one email
			usage("twice", between(300, 307) || between(500, 510)),
			usage("small", false),
			usage("last", i >= 790),
		}
		if between(300, 320) {
			usages[4].cpu = 12 // more than twice as much, but nothing to worry about
		}
		if i >= 290 {
			usages = append(usages, usage("new", i >= 300)) // nobody knows yet what is normal
		}
		if err := history.saveHistory(usages, now); err != nil {
			t.Fatal(err)
		}

		spikes, err := alerts.newSpikes(lastSeen, now.Add(delay))
		if err != nil {
			t.Fatal(err)
		}
		for name, s := range spikes {
			found[name] = append(found[name], i)
			if text := spikeMessage(name, s); !strings.Contains(text, "CPU: up to 90%, normally") {
				t.Errorf("%s: %s", name, text)
			}
		}
	}

	if old, err := alerts.newSpikes(map[string]time.Time{}, start.Add(800*tick+10*time.Minute)); err != nil || len(old) != 0 {
		t.Errorf("found %v without recent measurements, %v", old, err)
	}

	if len(found) != 3 || len(found["last"]) != 1 || len(found["long"]) != 1 || len(found["twice"]) != 2 {
		t.Errorf("found %v, want long and last once and twice twice", found)
	}
	if at := found["long"]; len(at) > 0 && (at[0] < 305 || at[0] > 306) {
		t.Errorf("reported after %d measurements, want about 5 minutes", at[0]-300)
	}
}
