package dto

import "time"

// Period is the time that graphs and logs show. Follow means that new logs keep coming in.
type Period struct {
	From   time.Time
	To     time.Time
	Follow bool
}
