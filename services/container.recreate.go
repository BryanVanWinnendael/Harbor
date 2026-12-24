package services

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
)

// RecreateContainer replaces a container with a fresh one that has the same settings and volumes.
// The old one is only removed once the new one has started, and is put back if that fails.
func (cs *ContainerServices) RecreateContainer(id string) error {
	ctx := context.Background()

	old, err := cs.cli.ContainerInspect(ctx, id)
	if err != nil {
		return err
	}
	if old.HostConfig.AutoRemove {
		// Docker deletes these, and their volumes, as soon as they stop
		return errors.New("a container started with --rm can't be recreated")
	}

	if err := cs.StopContainer(id); err != nil {
		return err
	}

	name := strings.TrimPrefix(old.Name, "/")
	var created container.CreateResponse

	err = cs.cli.ContainerRename(ctx, id, name+"-old-"+id[:12])
	if err == nil {
		config, hostConfig, networkConfig := recreateConfig(old)
		created, err = cs.cli.ContainerCreate(ctx, config, hostConfig, networkConfig, nil, name)
	}
	if err == nil {
		err = cs.StartContainer(created.ID)
	}
	if err == nil {
		return cs.cli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true})
	}

	var undo []error
	if created.ID != "" {
		undo = append(undo, cs.cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true}))
	}
	undo = append(undo, cs.cli.ContainerRename(ctx, id, name))
	if old.State.Running {
		undo = append(undo, cs.StartContainer(id))
	}
	return errors.Join(append([]error{err}, undo...)...)
}

// recreateConfig keeps every setting, except for what Docker derived from the old container's ID.
func recreateConfig(old types.ContainerJSON) (*container.Config, *container.HostConfig, *network.NetworkingConfig) {
	config, hostConfig, shortID := old.Config, old.HostConfig, old.ID[:12]

	if config.Hostname == shortID || hostConfig.NetworkMode.IsContainer() {
		config.Hostname = ""
	}

	// Unnamed volumes are not part of the settings, so attach them by the name Docker gave them
	for _, m := range old.Mounts {
		if m.Type != mount.TypeVolume {
			continue
		}
		known := slices.ContainsFunc(hostConfig.Binds, func(bind string) bool {
			parts := strings.Split(bind, ":")
			return len(parts) > 1 && parts[1] == m.Destination
		})
		for i := range hostConfig.Mounts {
			if hostConfig.Mounts[i].Target == m.Destination {
				hostConfig.Mounts[i].Source = m.Name
				known = true
			}
		}
		if !known {
			hostConfig.Binds = append(hostConfig.Binds, m.Name+":"+m.Destination)
		}
	}

	networks := map[string]*network.EndpointSettings{}
	if !hostConfig.NetworkMode.IsContainer() {
		for name, endpoint := range old.NetworkSettings.Networks {
			networks[name] = &network.EndpointSettings{
				IPAMConfig: endpoint.IPAMConfig,
				Links:      endpoint.Links,
				DriverOpts: endpoint.DriverOpts,
				Aliases:    slices.DeleteFunc(slices.Clone(endpoint.Aliases), func(alias string) bool { return alias == shortID }),
			}
		}
	}

	return config, hostConfig, &network.NetworkingConfig{EndpointsConfig: networks}
}
