package handlers

import (
	"maps"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/go-connections/nat"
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
