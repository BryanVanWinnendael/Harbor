package handlers

import (
	"net/netip"
	"sync"
	"time"
)

const (
	loginAttempts = 5
	loginPause    = 15 * time.Minute
)

// loginLimit counts the login attempts per address since its last successful one.
// shortcut: kept in memory, so a restart of Harbor clears it; store it once that matters.
type loginLimit struct {
	mu    sync.Mutex
	tries map[string]loginTries
}

type loginTries struct {
	count int
	last  time.Time
}

// try counts an attempt before the password is checked, so many at once can't slip through.
// It returns how long the address has to wait, or 0 when it may try.
func (l *loginLimit) try(ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	for key, t := range l.tries {
		if time.Since(t.last) >= loginPause {
			delete(l.tries, key)
		}
	}

	t := l.tries[limitKey(ip)]
	if t.count >= loginAttempts {
		return loginPause - time.Since(t.last)
	}
	l.tries[limitKey(ip)] = loginTries{t.count + 1, time.Now()}
	return 0
}

func (l *loginLimit) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.tries, limitKey(ip))
}

// limitKey groups IPv6 addresses by /64, because one visitor usually has all of those.
func limitKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Unmap().Is4() {
		return ip
	}
	network, _ := addr.WithZone("").Prefix(64)
	return network.String()
}
