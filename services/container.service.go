package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/strslice"
	"github.com/docker/docker/pkg/stdcopy"

	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
)

func NewContainerServices(cli *client.Client) *ContainerServices {
	return &ContainerServices{
		cli:  cli,
		cwds: make(map[string]string),
	}
}

type ContainerServices struct {
	cli   *client.Client
	cwdMu sync.RWMutex
	cwds  map[string]string
}

func (cs *ContainerServices) GetContainers() ([]types.Container, error) {
	containers, err := cs.cli.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		return nil, err
	}

	return containers, nil
}

func (cs *ContainerServices) GetContainer(id string) (types.ContainerJSON, error) {
	return cs.cli.ContainerInspect(context.Background(), id)
}

func (cs *ContainerServices) RestartContainer(id string) error {
	err := cs.cli.ContainerRestart(context.Background(), id, container.StopOptions{})
	if err != nil {
		return err
	}
	return nil
}

func (cs *ContainerServices) PauseContainer(id string) error {
	err := cs.cli.ContainerPause(context.Background(), id)
	if err != nil {
		return err
	}
	return nil
}

func (cs *ContainerServices) UnpauseContainer(id string) error {
	err := cs.cli.ContainerUnpause(context.Background(), id)
	if err != nil {
		return err
	}
	return nil
}

// StreamContainerLogs writes the log to w. With follow it sends the last 1000 lines and then
// new ones, also after a restart, until ctx ends.
func (cs *ContainerServices) StreamContainerLogs(ctx context.Context, id string, follow bool, w io.Writer) error {
	info, err := cs.cli.ContainerInspect(ctx, id)
	if err != nil {
		return err
	}

	options := container.LogsOptions{ShowStdout: true, ShowStderr: true, Follow: follow}
	if follow {
		options.Tail = "1000"
	}

	for {
		logs, err := cs.cli.ContainerLogs(ctx, id, options)
		if err != nil {
			return err
		}

		// Containers with a TTY send plain text, others multiplex stdout/stderr
		if info.Config.Tty {
			_, err = io.Copy(w, logs)
		} else {
			_, err = stdcopy.StdCopy(w, w, logs)
		}
		logs.Close()
		if err != nil || !follow {
			return err
		}

		// The container stopped: wait for it to log again
		options.Tail, options.Since = "", time.Now().Format(time.RFC3339Nano)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (cs *ContainerServices) StopContainer(id string) error {
	err := cs.cli.ContainerStop(context.Background(), id, container.StopOptions{})
	if err != nil {
		return err
	}
	return nil
}

func (cs *ContainerServices) StartContainer(id string) error {
	err := cs.cli.ContainerStart(context.Background(), id, container.StartOptions{})
	if err != nil {
		return err
	}

	return nil
}

func (cs *ContainerServices) RemoveContainer(id string) error {
	removeOptions := container.RemoveOptions{
		RemoveVolumes: true,
		Force:         true,
	}

	err := cs.cli.ContainerRemove(context.Background(), id, removeOptions)
	if err != nil {
		return err
	}

	return nil
}

func (cs *ContainerServices) SetupMySQLContainer(containerName, rootPassword, databaseName, hostPort string, public bool, progress Progress) error {
	hostIP := "127.0.0.1"
	if public {
		hostIP = "0.0.0.0"
	}

	imageName := "mysql:latest"
	if err := pullImage(cs.cli, imageName, progress); err != nil {
		return fmt.Errorf("error pulling image: %w", err)
	}

	config := &container.Config{
		Image: imageName,
		Env: []string{
			fmt.Sprintf("MYSQL_ROOT_PASSWORD=%s", rootPassword),
			fmt.Sprintf("MYSQL_DATABASE=%s", databaseName),
		},
		ExposedPorts: map[nat.Port]struct{}{
			"3306/tcp": {},
		},
	}

	hostConfig := &container.HostConfig{
		PortBindings: map[nat.Port][]nat.PortBinding{
			"3306/tcp": {
				{
					HostIP:   hostIP,
					HostPort: hostPort,
				},
			},
		},
		RestartPolicy: container.RestartPolicy{
			Name: "always",
		},
		LogConfig: container.LogConfig{
			Type:   "json-file",
			Config: map[string]string{},
		},
	}

	resp, err := cs.cli.ContainerCreate(context.Background(), config, hostConfig, nil, nil, containerName)
	if err != nil {
		return fmt.Errorf("error creating container: %w", err)
	}

	if err := cs.cli.ContainerStart(context.Background(), resp.ID, container.StartOptions{}); err != nil {
		return fmt.Errorf("error starting container: %w", err)
	}

	return nil
}

func (cs *ContainerServices) getCWD(id string) string {
	cs.cwdMu.RLock()
	defer cs.cwdMu.RUnlock()

	if cwd, ok := cs.cwds[id]; ok {
		return cwd
	}

	return "/"
}

func (cs *ContainerServices) setCWD(id, cwd string) {
	cs.cwdMu.Lock()
	defer cs.cwdMu.Unlock()

	cs.cwds[id] = cwd
}

func (cs *ContainerServices) RemoveCWD(id string) {
	cs.cwdMu.Lock()
	defer cs.cwdMu.Unlock()

	delete(cs.cwds, id)
}

func (cs *ContainerServices) ExecCommandInContainer(id, cmd string) (string, string, error) {
	cwd := cs.getCWD(id)

	// Use a marker so that it can reliably separate the command's
	// output from the final working directory.
	const marker = "__HARBOR_CWD_7f3c9a__"

	script := fmt.Sprintf(
		`cd %s 2>/dev/null || exit $?; %s; printf '\n%s%%s\n' "$PWD"`,
		shellQuote(cwd),
		cmd,
		marker,
	)

	execConfig := container.ExecOptions{
		Cmd:          strslice.StrSlice([]string{"/bin/sh", "-c", script}),
		AttachStdout: true,
		AttachStderr: true,
	}

	resp, err := cs.cli.ContainerExecCreate(
		context.Background(),
		id,
		execConfig,
	)
	if err != nil {
		return "", cwd, err
	}

	attachResp, err := cs.cli.ContainerExecAttach(
		context.Background(),
		resp.ID,
		container.ExecStartOptions{},
	)
	if err != nil {
		return "", cwd, err
	}
	defer attachResp.Close()

	var output strings.Builder

	// Docker multiplexes stdout/stderr. stdcopy handles the Docker headers
	_, err = stdcopy.StdCopy(
		&output,
		&output,
		attachResp.Reader,
	)
	if err != nil {
		return "", cwd, err
	}

	result := output.String()

	newCWD := cwd

	if index := strings.LastIndex(result, "\n"+marker); index != -1 {
		commandOutput := result[:index]

		pathStart := index + len("\n"+marker)
		path := strings.TrimSpace(result[pathStart:])

		if path != "" {
			newCWD = path
		}

		result = strings.TrimRight(commandOutput, "\n")
	}

	cs.setCWD(id, newCWD)

	return result, newCWD, nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func (cs *ContainerServices) GetContainerStats(containerID string) (*dto.ContainerStats, error) {
	statsResponse, err := cs.cli.ContainerStats(
		context.Background(),
		containerID,
		false,
	)
	if err != nil {
		return &dto.ContainerStats{}, err
	}

	defer statsResponse.Body.Close()

	var v types.StatsJSON

	dec := json.NewDecoder(statsResponse.Body)

	if err := dec.Decode(&v); err != nil {
		return &dto.ContainerStats{}, err
	}

	// -------------------------
	// CPU
	// -------------------------

	cpuDelta :=
		float64(v.CPUStats.CPUUsage.TotalUsage) -
			float64(v.PreCPUStats.CPUUsage.TotalUsage)

	systemDelta :=
		float64(v.CPUStats.SystemUsage) -
			float64(v.PreCPUStats.SystemUsage)

	numberOfCores := float64(v.CPUStats.OnlineCPUs)

	cpuPercentage := float64(0)

	if systemDelta > 0 && cpuDelta > 0 {
		if numberOfCores == 0 {
			numberOfCores = float64(len(v.CPUStats.CPUUsage.PercpuUsage))
		}

		cpuPercentage =
			(cpuDelta / systemDelta) *
				numberOfCores *
				100
	}

	// -------------------------
	// Memory
	// -------------------------

	memoryUsageMB :=
		float64(v.MemoryStats.Usage) / 1024 / 1024

	memoryLimitMB :=
		float64(v.MemoryStats.Limit) / 1024 / 1024

	memoryUsagePercentage := float64(0)

	if memoryLimitMB > 0 {
		memoryUsagePercentage =
			(memoryUsageMB / memoryLimitMB) *
				100
	}

	// -------------------------
	// Network
	// -------------------------

	var networkRx uint64
	var networkTx uint64

	for _, network := range v.Networks {
		networkRx += network.RxBytes
		networkTx += network.TxBytes
	}

	networkRxMB :=
		float64(networkRx) / 1024 / 1024

	networkTxMB :=
		float64(networkTx) / 1024 / 1024

	// -------------------------
	// Block I/O
	// -------------------------

	var blockRead uint64
	var blockWrite uint64

	for _, entry := range v.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(entry.Op) {
		case "read":
			blockRead += entry.Value

		case "write":
			blockWrite += entry.Value
		}
	}

	blockReadMB :=
		float64(blockRead) / 1024 / 1024

	blockWriteMB :=
		float64(blockWrite) / 1024 / 1024

	// -------------------------
	// PIDs
	// -------------------------

	pids := v.PidsStats.Current

	stats := &dto.ContainerStats{
		CPUPercentage: fmt.Sprintf(
			"%.2f%%",
			cpuPercentage,
		),

		MemoryUsageMB: fmt.Sprintf(
			"%.2f",
			memoryUsageMB,
		),

		MemoryLimitMB: fmt.Sprintf(
			"%.2f",
			memoryLimitMB,
		),

		MemoryUsagePercentage: fmt.Sprintf(
			"%.2f%%",
			memoryUsagePercentage,
		),

		NetworkRxMB: fmt.Sprintf(
			"%.2f MB",
			networkRxMB,
		),

		NetworkTxMB: fmt.Sprintf(
			"%.2f MB",
			networkTxMB,
		),

		BlockReadMB: fmt.Sprintf(
			"%.2f MB",
			blockReadMB,
		),

		BlockWriteMB: fmt.Sprintf(
			"%.2f MB",
			blockWriteMB,
		),

		PIDs: fmt.Sprintf(
			"%d",
			pids,
		),
	}

	return stats, nil
}

func (cs *ContainerServices) PruneContainers() (string, error) {
	rep, err := cs.cli.ContainersPrune(context.Background(), filters.Args{})
	if err != nil {
		return "", err
	}

	res := fmt.Sprintf("Space reclaimed: %d bytes\n", rep.SpaceReclaimed)

	return res, nil
}

func (cs *ContainerServices) PruneImages() (string, error) {
	rep, err := cs.cli.ImagesPrune(context.Background(), filters.Args{})
	if err != nil {
		return "", err
	}

	res := fmt.Sprintf("Space reclaimed: %d bytes\n", rep.SpaceReclaimed)

	return res, nil
}

func (cs *ContainerServices) PruneVolumes() (string, error) {
	rep, err := cs.cli.VolumesPrune(context.Background(), filters.Args{})
	if err != nil {
		return "", err
	}

	res := fmt.Sprintf("Space reclaimed: %d bytes\n", rep.SpaceReclaimed)

	return res, nil
}

func (cs *ContainerServices) PruneNetworks() (string, error) {
	rep, err := cs.cli.NetworksPrune(context.Background(), filters.Args{})
	if err != nil {
		return "", err
	}

	res := ""
	for _, container := range rep.NetworksDeleted {
		res += fmt.Sprintf("Volume ID: %s\n", container)
	}

	return res, nil
}

func (cs *ContainerServices) PruneAll() error {
	_, err := cs.PruneContainers()
	if err != nil {
		return err
	}

	_, err = cs.PruneImages()
	if err != nil {
		return err
	}

	_, err = cs.PruneVolumes()
	if err != nil {
		return err
	}

	_, err = cs.PruneNetworks()
	if err != nil {
		return err
	}

	return nil
}

