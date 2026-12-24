package services

import (
	"cmp"
	"context"
	"slices"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
)

func NewStorageServices(cli *client.Client) *StorageServices {
	return &StorageServices{cli: cli}
}

type StorageServices struct {
	cli *client.Client
}

// GetVolumes lists the largest volumes first.
func (ss *StorageServices) GetVolumes() ([]dto.Volume, error) {
	usage, err := ss.cli.DiskUsage(context.Background(), types.DiskUsageOptions{Types: []types.DiskUsageObject{types.VolumeObject}})
	if err != nil {
		return nil, err
	}
	containers, err := ss.cli.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		return nil, err
	}

	volumes := []dto.Volume{}
	for _, v := range usage.Volumes {
		size := -1.0
		if v.UsageData != nil && v.UsageData.Size >= 0 {
			size = float64(v.UsageData.Size) / 1000 / 1000
		}
		volumes = append(volumes, dto.Volume{Name: v.Name, SizeMB: size, Containers: usersOf(containers, func(c types.Container) bool {
			return slices.ContainsFunc(c.Mounts, func(m types.MountPoint) bool { return m.Type == mount.TypeVolume && m.Name == v.Name })
		})})
	}
	slices.SortFunc(volumes, func(a, b dto.Volume) int {
		return cmp.Or(cmp.Compare(b.SizeMB, a.SizeMB), cmp.Compare(a.Name, b.Name))
	})
	return volumes, nil
}

func (ss *StorageServices) GetNetworks() ([]dto.Network, error) {
	list, err := ss.cli.NetworkList(context.Background(), network.ListOptions{})
	if err != nil {
		return nil, err
	}
	containers, err := ss.cli.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		return nil, err
	}

	networks := []dto.Network{}
	for _, n := range list {
		networks = append(networks, dto.Network{Summary: n, Containers: usersOf(containers, func(c types.Container) bool {
			return c.NetworkSettings != nil && c.NetworkSettings.Networks[n.Name] != nil
		})})
	}
	slices.SortFunc(networks, func(a, b dto.Network) int { return cmp.Compare(a.Name, b.Name) })
	return networks, nil
}

func usersOf(containers []types.Container, uses func(types.Container) bool) (users []types.Container) {
	for _, c := range containers {
		if uses(c) {
			users = append(users, c)
		}
	}
	return users
}

// RemoveVolume deletes the data for good. Docker refuses while a container uses it.
func (ss *StorageServices) RemoveVolume(name string) error {
	return ss.cli.VolumeRemove(context.Background(), name, false)
}

func (ss *StorageServices) RemoveNetwork(id string) error {
	return ss.cli.NetworkRemove(context.Background(), id)
}
