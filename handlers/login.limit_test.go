package handlers

import (
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestLoginLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := loginLimit{tries: map[string]loginTries{}}

		var allowed atomic.Int32
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() {
				if l.try("203.0.113.1") == 0 {
					allowed.Add(1)
				}
			})
		}
		wg.Wait()
		if allowed.Load() != loginAttempts {
			t.Errorf("%d attempts at once were allowed, want %d", allowed.Load(), loginAttempts)
		}
		if l.try("203.0.113.2") != 0 {
			t.Error("another address must not have to wait")
		}

		time.Sleep(10 * time.Minute)
		if wait := l.try("203.0.113.1"); wait != 5*time.Minute {
			t.Errorf("wait is %s, want 5m", wait)
		}
		time.Sleep(5 * time.Minute) // trying while blocked must not make it longer
		if l.try("203.0.113.1") != 0 {
			t.Error("still blocked after the pause")
		}

		for range 10 { // logging in starts the count again
			if l.try("203.0.113.3") != 0 {
				t.Fatal("blocked after a successful login")
			}
			l.reset("203.0.113.3")
		}

		for range loginAttempts {
			l.try("2001:db8:1:2::1")
		}
		if l.try("2001:db8:1:2:ffff::9") == 0 {
			t.Error("another IPv6 address of the same visitor must wait too")
		}
		if l.try("2001:db8:1:3::1") != 0 {
			t.Error("another IPv6 network must not have to wait")
		}
	})
}
