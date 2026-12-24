package handlers

import (
	"fmt"
	"maps"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/go-connections/nat"
	"github.com/labstack/echo/v4"
)

func TestPublishedURLsUseHarborsAddress(t *testing.T) {
	container := types.ContainerJSON{NetworkSettings: &types.NetworkSettings{}}
	container.NetworkSettings.Ports = nat.PortMap{
		"80/tcp":   {{HostIP: "0.0.0.0", HostPort: "8080"}, {HostIP: "::", HostPort: "8080"}},
		"9000/tcp": nil, // exposed, but not reachable from outside
	}

	for host, want := range map[string]string{
		"nas.local:3000": "http://nas.local:8080",
		"nas.local":      "http://nas.local:8080",
		"[::1]:3000":     "http://[::1]:8080",
	} {
		if got := publishedURLs(container, host); !maps.Equal(got, map[string]string{"8080": want}) {
			t.Errorf("host %s: got %v, want %s", host, got, want)
		}
	}
}

func TestGetPeriod(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for query, want := range map[string]string{
		"":                                     "live",
		"range=live&from=1&to=2":               "live",
		"range=hour":                           "1799996400-1800000000 follow",
		"range=week":                           "1799395200-1800000000 follow",
		"range=custom&from=100&to=200":         "100-200",
		"range=custom&from=100&to=1900000000":  "100-1900000000 follow",
		"range=custom&from=200&to=100":         "error",
		"range=custom&from=100&to=100":         "error",
		"range=custom&from=yesterday&to=today": "error",
		"range=custom":                         "error",
	} {
		c := echo.New().NewContext(httptest.NewRequest("GET", "/?"+query, nil), nil)
		period, err := getPeriod(c, now)
		got := "live"
		if err != nil {
			got = "error"
		} else if period != nil {
			got = fmt.Sprintf("%d-%d", period.From.Unix(), period.To.Unix())
			if period.Follow {
				got += " follow"
			}
		}
		if got != want {
			t.Errorf("%q: got %s, want %s", query, got, want)
		}
	}
}
