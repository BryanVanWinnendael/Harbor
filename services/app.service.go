package services

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
)

func NewAppServices(cli *client.Client) *AppServices {
	return &AppServices{cli: cli}
}

type AppServices struct {
	cli *client.Client
}

type appContainer struct {
	name, image, dataDir string
	port                 nat.Port // published on the host; empty keeps it internal
	env, cmd             []string
}

// appContainers is the list of templates.
func appContainers(app dto.NewApp) ([]appContainer, error) {
	if app.Name == "" || (app.Kind != "wordpress" && app.Password == "") {
		return nil, errors.New("a name and a password are required")
	}

	switch app.Kind {
	case "mysql":
		return []appContainer{{
			name: app.Name, image: "mysql:latest", dataDir: "/var/lib/mysql", port: "3306/tcp",
			env: []string{"MYSQL_ROOT_PASSWORD=" + app.Password, "MYSQL_DATABASE=" + app.Database},
		}}, nil
	case "postgres":
		return []appContainer{{
			name: app.Name, image: "postgres:17-alpine", dataDir: "/var/lib/postgresql/data", port: "5432/tcp",
			env: []string{"POSTGRES_PASSWORD=" + app.Password, "POSTGRES_DB=" + app.Database},
		}}, nil
	case "redis":
		return []appContainer{{
			name: app.Name, image: "redis:8-alpine", dataDir: "/data", port: "6379/tcp",
			cmd: []string{"redis-server", "--appendonly", "yes", "--requirepass", app.Password},
		}}, nil
	case "wordpress":
		db, password := app.Name+"-db", rand.Text()
		return []appContainer{{
			name: db, image: "mariadb:11", dataDir: "/var/lib/mysql",
			env: []string{"MARIADB_RANDOM_ROOT_PASSWORD=1", "MARIADB_DATABASE=wordpress", "MARIADB_USER=wordpress", "MARIADB_PASSWORD=" + password},
		}, {
			name: app.Name, image: "wordpress:latest", dataDir: "/var/www/html", port: "80/tcp",
			env: []string{"WORDPRESS_DB_HOST=" + db, "WORDPRESS_DB_NAME=wordpress", "WORDPRESS_DB_USER=wordpress", "WORDPRESS_DB_PASSWORD=" + password},
		}}, nil
	}
	return nil, errors.New("unknown app")
}

// CreateApp downloads and starts an app. If that fails, everything it made is removed again.
func (as *AppServices) CreateApp(app dto.NewApp, progress Progress) (err error) {
	ctx := context.Background()

	containers, err := appContainers(app)
	if err != nil {
		return err
	}
	if _, err := nat.ParsePort(app.Port); err != nil || app.Port == "" {
		return errors.New("enter a port between 1 and 65535")
	}

	// Old data would win over the password and database chosen now
	for _, c := range containers {
		if _, err := as.cli.VolumeInspect(ctx, c.name+"-data"); err == nil {
			return fmt.Errorf("there is still data of an earlier app in the volume %s-data, so choose another name", c.name)
		} else if !client.IsErrNotFound(err) {
			return err
		}
	}

	for i, c := range containers {
		err := pullImage(as.cli, c.image, func(percent int, status string) {
			progress((i*100+percent)/len(containers), c.image+": "+status)
		})
		if err != nil {
			return err
		}
	}
	progress(100, "Starting…")

	var undo []func()
	defer func() {
		if err != nil {
			for i := len(undo) - 1; i >= 0; i-- {
				undo[i]()
			}
		}
	}()

	hostConfig := container.HostConfig{RestartPolicy: container.RestartPolicy{Name: "always"}}
	labels := map[string]string{}
	if len(containers) > 1 {
		// Its own network lets the containers find each other by name, the label shows them as one group
		created, err := as.cli.NetworkCreate(ctx, app.Name, network.CreateOptions{})
		if err != nil {
			return err
		}
		undo = append(undo, func() { as.cli.NetworkRemove(ctx, created.ID) })
		hostConfig.NetworkMode = container.NetworkMode(app.Name)
		labels["com.docker.compose.project"] = app.Name
	}

	hostIP := "127.0.0.1"
	if app.Public {
		hostIP = "0.0.0.0"
	}

	for _, c := range containers {
		config := &container.Config{Image: c.image, Env: c.env, Cmd: c.cmd, Labels: labels}
		host := hostConfig
		if c.port != "" {
			config.ExposedPorts = nat.PortSet{c.port: {}}
			host.PortBindings = nat.PortMap{c.port: {{HostIP: hostIP, HostPort: app.Port}}}
		}

		data, err := as.cli.VolumeCreate(ctx, volume.CreateOptions{Name: c.name + "-data"})
		if err != nil {
			return err
		}
		undo = append(undo, func() { as.cli.VolumeRemove(ctx, data.Name, false) })
		host.Mounts = []mount.Mount{{Type: mount.TypeVolume, Source: data.Name, Target: c.dataDir}}

		created, err := as.cli.ContainerCreate(ctx, config, &host, nil, nil, c.name)
		if err != nil {
			return err
		}
		undo = append(undo, func() { as.cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true}) })

		if err := as.cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
			return err
		}
	}
	return nil
}
