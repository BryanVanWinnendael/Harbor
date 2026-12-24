package services

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
)

const (
	spikeLasts  = 5 * time.Minute // shorter ones are not worth an email
	spikePause  = time.Hour       // how long a container must be normal before it can alert again
	normalNeeds = 180             // measurements, so about 3 hours, to know what is normal
)

// WatchSpikes emails about containers that keep using far more than normal, for as long as Harbor runs.
func (as *AlertServices) WatchSpikes() {
	lastSeen := map[string]time.Time{}
	for ; ; time.Sleep(time.Minute) {
		s, err := as.GetSettings()
		if err != nil || !s.Enabled || !s.Spikes {
			continue
		}

		spikes, err := as.newSpikes(lastSeen, time.Now())
		if err != nil {
			log.Println("Couldn't look for spikes:", err)
			continue
		}
		for name, found := range spikes {
			if err := sendMail(s, name+" uses much more than normal", spikeMessage(name, found)); err != nil {
				log.Println("Couldn't send the alert email:", err)
			}
		}
	}
}

// newSpikes returns the current spikes per container, without the ones that were already reported.
// lastSeen is when each container was last too high.
func (as *AlertServices) newSpikes(lastSeen map[string]time.Time, now time.Time) (map[string][]dto.Spike, error) {
	// Count back from the latest measurement, which can be up to a minute old. Older means Harbor was off.
	var latest int64
	err := as.store.Db.QueryRow("SELECT COALESCE(MAX(time), 0) FROM usage_history WHERE time <= ?", now.Unix()).Scan(&latest)
	if err != nil || now.Unix()-latest > 120 {
		return nil, err
	}
	// Measurements are a bit more than a minute apart, so look back far enough to see all 5 minutes
	recent := latest - int64((spikeLasts + 90*time.Second).Seconds())
	current := map[string][]dto.Spike{}

	for _, kind := range spikeKinds {
		rows, err := as.store.Db.Query(fmt.Sprintf(`
			SELECT recent.container, recent.start, recent.highest, normal.average FROM
				(SELECT container, MIN(time) AS start, MIN(%[1]s) AS lowest, MAX(%[1]s) AS highest FROM usage_history
					WHERE time BETWEEN ?1 AND ?2 AND %[1]s IS NOT NULL GROUP BY container
					HAVING MAX(time) - MIN(time) >= ?3 AND COUNT(*) >= 5) AS recent
			JOIN
				(SELECT container, AVG(%[1]s) AS average FROM usage_history
					WHERE time >= ?4 AND time < ?1 GROUP BY container HAVING COUNT(%[1]s) >= ?5) AS normal
			USING (container)
			WHERE recent.lowest >= 2 * normal.average AND recent.lowest - normal.average >= ?6`, kind.column),
			recent, now.Unix(), int64(spikeLasts.Seconds()), now.Add(-24*time.Hour).Unix(), normalNeeds, kind.minimum)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			s := dto.Spike{Kind: kind.name}
			if err := rows.Scan(&s.Container, &s.Time, &s.Highest, &s.Average); err != nil {
				rows.Close()
				return nil, err
			}
			current[s.Container] = append(current[s.Container], s)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	for name := range current {
		reported := now.Sub(lastSeen[name]) < spikePause
		lastSeen[name] = now
		if reported {
			delete(current, name)
		}
	}
	return current, nil
}

func spikeMessage(name string, spikes []dto.Spike) string {
	lines := []string{name + " has been using much more than normal for at least 5 minutes.", ""}
	for _, s := range spikes {
		lines = append(lines, fmt.Sprintf("%s: up to %s, normally %s", s.Kind, s.Amount(s.Highest), s.Amount(s.Average)))
	}
	lines = append(lines, "", "Since about "+time.Unix(spikes[0].Time, 0).Format(time.RFC1123), "",
		"You get one email per spike. The next one can come once this container has been normal for an hour.")
	return strings.Join(lines, "\n")
}
