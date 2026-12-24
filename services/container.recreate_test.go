package services

import (
	"slices"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
)

func TestRecreateConfigKeepsSettingsAndVolumes(t *testing.T) {
	id := "0123456789abcdef0123"
	old := types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{ID: id, HostConfig: &container.HostConfig{
			RestartPolicy: container.RestartPolicy{Name: "always"},
			Binds:         []string{"named:/named:ro"},
			Mounts:        []mount.Mount{{Type: mount.TypeVolume, Target: "/mounted"}},
		}},
		Config: &container.Config{Hostname: id[:12], User: "app"},
		Mounts: []types.MountPoint{
			{Type: mount.TypeVolume, Name: "named", Destination: "/named"},
			{Type: mount.TypeVolume, Name: "anon1", Destination: "/mounted"},
			{Type: mount.TypeVolume, Name: "anon2", Destination: "/data"},
			{Type: mount.TypeBind, Source: "/host", Destination: "/bind"},
		},
		NetworkSettings: &types.NetworkSettings{Networks: map[string]*network.EndpointSettings{
			"shop": {Aliases: []string{"db", id[:12]}, IPAddress: "172.18.0.2"},
		}},
	}

	config, host, networks := recreateConfig(old)

	if config.Hostname != "" || config.User != "app" || host.RestartPolicy.Name != "always" {
		t.Errorf("settings changed: %+v %+v", config, host.RestartPolicy)
	}
	if want := []string{"named:/named:ro", "anon2:/data"}; !slices.Equal(host.Binds, want) {
		t.Errorf("binds = %v, want %v", host.Binds, want)
	}
	if host.Mounts[0].Source != "anon1" {
		t.Errorf("unnamed mount lost its volume: %+v", host.Mounts[0])
	}
	if shop := networks.EndpointsConfig["shop"]; !slices.Equal(shop.Aliases, []string{"db"}) || shop.IPAddress != "" {
		t.Errorf("network = %+v", shop)
	}
}
