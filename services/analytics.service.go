package services

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/BryanVanWinnendael/Harbor/db"
	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/shirou/gopsutil/disk"

	"github.com/docker/docker/client"
)

func NewAnalyticsServices(cli *client.Client, store db.Store) *AnalyticsServices {
	return &AnalyticsServices{
		cli:   cli,
		store: store,
	}
}

type AnalyticsServices struct {
	cli   *client.Client
	store db.Store
}

func (is *AnalyticsServices) GetTotalUsage() (dto.UsageDTO, error) {
	usage, err := is.cli.DiskUsage(context.Background(), types.DiskUsageOptions{})
	if err != nil {
		return dto.UsageDTO{}, err
	}

	var totalDiskUsage int64

	var imageUsage int64
	var imageTotal int
	var imageActive int

	var containerUsage int64
	var containerTotal int
	var containerActive int

	var volumeUsage int64
	var volumeTotal int
	var volumeActive int

	var buildCacheUsage int64
	var buildCacheTotal int
	var buildCacheActive int

	// Images share layers, so summing their sizes would count those more than once
	imageUsage = usage.LayersSize
	for _, image := range usage.Images {
		if image.Containers > 0 {
			imageActive++
		}
	}
	imageTotal += len(usage.Images)

	// Add the size of containers
	for _, container := range usage.Containers {
		containerUsage += container.SizeRw
		if container.State == "running" {
			containerActive++
		}
	}
	containerTotal += len(usage.Containers)

	// Add the size of volumes
	for _, volume := range usage.Volumes {
		if volume.UsageData.Size != -1 {
			volumeUsage += volume.UsageData.Size
		}
		if volume.UsageData.RefCount != 0 {
			volumeActive++
		}
	}
	volumeTotal += len(usage.Volumes)

	// Add the size of build cache
	for _, cache := range usage.BuildCache {
		buildCacheUsage += cache.Size
		if cache.InUse {
			buildCacheActive++
		}
	}
	buildCacheTotal += len(usage.BuildCache)

	totalDiskUsage += containerUsage + imageUsage + volumeUsage + buildCacheUsage

	totalImageUsageMB := imageUsage / 1000 / 1000
	totalContainerUsageMB := containerUsage / 1000 / 1000
	totalVolumeUsageMB := volumeUsage / 1000 / 1000
	totalBuildCacheUsageMB := buildCacheUsage / 1000 / 1000
	totalDiskUsageMB := totalDiskUsage / 1000 / 1000

	diskStat, err := disk.Usage("/")
	if err != nil {
		log.Fatalf("Error getting disk usage: %v", err)
	}

	totalDiskSpaceMB := diskStat.Total / 1000 / 1000
	usagePercent := (totalDiskUsageMB * 100) / int64(totalDiskSpaceMB)

	result := dto.UsageDTO{
		Images:       []interface{}{strconv.FormatInt(totalImageUsageMB, 10), imageTotal, imageActive},
		Containers:   []interface{}{strconv.FormatInt(totalContainerUsageMB, 10), containerTotal, containerActive},
		Volumes:      []interface{}{strconv.FormatInt(totalVolumeUsageMB, 10), volumeTotal, volumeActive},
		BuildCache:   []interface{}{strconv.FormatInt(totalBuildCacheUsageMB, 10), buildCacheTotal, buildCacheActive},
		TotalUsage:   strconv.FormatInt(totalDiskUsageMB, 10),
		UsagePercent: strconv.FormatInt(usagePercent, 10),
	}

	return result, nil
}

type containerUsage struct {
	name                                string
	cpu, memory, memoryMB               float64
	cpuSeconds, networkBytes, diskBytes float64  // totals since the container started
	network, disk                       *float64 // bytes per second, once there are two measurements
	processes                           map[string]process
	programs                            []dto.ProgramUsage
}

// runningUsage measures every running container at the same time, and leaves out those that stop meanwhile.
func (is *AnalyticsServices) runningUsage() ([]containerUsage, error) {
	containers, err := is.cli.ContainerList(context.Background(), container.ListOptions{})
	if err != nil {
		return nil, err
	}

	usages := make([]containerUsage, len(containers))
	var wg sync.WaitGroup
	for i, c := range containers {
		wg.Go(func() {
			response, err := is.cli.ContainerStats(context.Background(), c.ID, false)
			if err != nil {
				return
			}
			defer response.Body.Close()

			var stats types.StatsJSON
			if err := json.NewDecoder(response.Body).Decode(&stats); err != nil {
				return
			}

			usage := containerUsage{name: strings.TrimPrefix(c.Names[0], "/")}
			cpuDelta := float64(stats.CPUStats.CPUUsage.TotalUsage) - float64(stats.PreCPUStats.CPUUsage.TotalUsage)
			systemDelta := float64(stats.CPUStats.SystemUsage) - float64(stats.PreCPUStats.SystemUsage)
			if systemDelta > 0 && cpuDelta > 0 {
				usage.cpu = cpuDelta / systemDelta * float64(stats.CPUStats.OnlineCPUs) * 100
			}
			usage.memoryMB = float64(stats.MemoryStats.Usage) / 1024 / 1024
			if stats.MemoryStats.Limit > 0 {
				usage.memory = float64(stats.MemoryStats.Usage) / float64(stats.MemoryStats.Limit) * 100
			}
			usage.cpuSeconds = float64(stats.CPUStats.CPUUsage.TotalUsage) / 1e9
			for _, network := range stats.Networks {
				usage.networkBytes += float64(network.RxBytes + network.TxBytes)
			}
			for _, entry := range stats.BlkioStats.IoServiceBytesRecursive {
				if op := strings.ToLower(entry.Op); op == "read" || op == "write" {
					usage.diskBytes += float64(entry.Value)
				}
			}
			usages[i] = usage
		})
	}
	wg.Wait()

	return slices.DeleteFunc(usages, func(u containerUsage) bool { return u.name == "" }), nil
}

func (is *AnalyticsServices) GetContainersCpuUsage() (dto.ContainersCpuUsageDTO, error) {
	running, err := is.runningUsage()
	if err != nil {
		return dto.ContainersCpuUsageDTO{}, err
	}

	usages := []dto.ContainerCpuUsageDTO{}
	for _, u := range running {
		usages = append(usages, dto.ContainerCpuUsageDTO{ContainerName: u.name, CpuUsage: u.cpu})
	}

	sort.Slice(usages, func(i, j int) bool {
		return usages[i].CpuUsage > usages[j].CpuUsage
	})

	return dto.ContainersCpuUsageDTO{Containers: usages}, nil
}

func (is *AnalyticsServices) GetContainersMemoryUsage() (dto.ContainersMemoryUsageDTO, error) {
	running, err := is.runningUsage()
	if err != nil {
		return dto.ContainersMemoryUsageDTO{}, err
	}

	usages := []dto.ContainerMemoryUsageDTO{}
	for _, u := range running {
		usages = append(usages, dto.ContainerMemoryUsageDTO{ContainerName: u.name, MemoryUsage: u.memory, MemoryUsageMB: u.memoryMB})
	}

	sort.Slice(usages, func(i, j int) bool {
		return usages[i].MemoryUsage > usages[j].MemoryUsage
	})

	return dto.ContainersMemoryUsageDTO{Containers: usages}, nil
}

func (is *AnalyticsServices) GetContainersNetworkUsage() (dto.ContainersNetworkUsageDTO, error) {
	containers, err := is.cli.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		return dto.ContainersNetworkUsageDTO{}, err
	}

	type networkUsageResult struct {
		totalReceived     float64
		totalSent         float64
		inPackets         uint64
		outPackets        uint64
		receivedErrors    uint64
		sentErrors        uint64
		inPacketsDropped  uint64
		outPacketsDropped uint64
		err               error
	}

	results := make(chan networkUsageResult, len(containers))
	var wg sync.WaitGroup

	for _, container := range containers {
		wg.Add(1)
		go func(container types.Container) {
			defer wg.Done()

			statsResponse, err := is.cli.ContainerStats(context.Background(), container.ID, false)
			if err != nil {
				results <- networkUsageResult{err: err}
				return
			}
			defer statsResponse.Body.Close()

			var stats *types.StatsJSON
			dec := json.NewDecoder(statsResponse.Body)
			if err := dec.Decode(&stats); err != nil {
				results <- networkUsageResult{err: err}
				return
			}

			var totalReceived, totalSent float64
			var inPackets, outPackets, receivedErrors, sentErrors, inPacketsDropped, outPacketsDropped uint64

			for _, network := range stats.Networks {
				totalReceived += float64(network.RxBytes)
				totalSent += float64(network.TxBytes)
				inPackets += network.RxPackets
				outPackets += network.TxPackets
				receivedErrors += network.RxErrors
				sentErrors += network.TxErrors
				inPacketsDropped += network.RxDropped
				outPacketsDropped += network.TxDropped
			}

			results <- networkUsageResult{
				totalReceived:     totalReceived,
				totalSent:         totalSent,
				inPackets:         inPackets,
				outPackets:        outPackets,
				receivedErrors:    receivedErrors,
				sentErrors:        sentErrors,
				inPacketsDropped:  inPacketsDropped,
				outPacketsDropped: outPacketsDropped,
				err:               nil,
			}
		}(container)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	var totalReceived, totalSent float64
	var inPackets, outPackets, receivedErrors, sentErrors, inPacketsDropped, outPacketsDropped uint64

	for result := range results {
		if result.err != nil {
			return dto.ContainersNetworkUsageDTO{}, result.err
		}

		totalReceived += result.totalReceived
		totalSent += result.totalSent
		inPackets += result.inPackets
		outPackets += result.outPackets
		receivedErrors += result.receivedErrors
		sentErrors += result.sentErrors
		inPacketsDropped += result.inPacketsDropped
		outPacketsDropped += result.outPacketsDropped
	}

	return dto.ContainersNetworkUsageDTO{
		TotalReceived:     totalReceived / 1024 / 1024,
		TotalSent:         totalSent / 1024 / 1024,
		InPackets:         inPackets,
		OutPackets:        outPackets,
		ReceivedErrors:    receivedErrors,
		SentErrors:        sentErrors,
		InPacketsDropped:  inPacketsDropped,
		OutPacketsDropped: outPacketsDropped,
	}, nil
}

func (is *AnalyticsServices) GetContainersDiskUsage() (dto.ContainersDiskUsageDTO, error) {
	containers, err := is.cli.ContainerList(
		context.Background(),
		container.ListOptions{All: true},
	)
	if err != nil {
		return dto.ContainersDiskUsageDTO{}, err
	}

	type result struct {
		read  uint64
		write uint64
		err   error
	}

	results := make(chan result, len(containers))

	var wg sync.WaitGroup

	for _, c := range containers {
		wg.Add(1)

		go func(c types.Container) {
			defer wg.Done()

			statsResponse, err := is.cli.ContainerStats(
				context.Background(),
				c.ID,
				false,
			)

			if err != nil {
				results <- result{err: err}
				return
			}

			defer statsResponse.Body.Close()

			var stats types.StatsJSON

			if err := json.NewDecoder(statsResponse.Body).Decode(&stats); err != nil {
				results <- result{err: err}
				return
			}

			var read uint64
			var write uint64

			for _, entry := range stats.BlkioStats.IoServiceBytesRecursive {
				switch strings.ToLower(entry.Op) {
				case "read":
					read += entry.Value
				case "write":
					write += entry.Value
				}
			}

			results <- result{
				read:  read,
				write: write,
			}
		}(c)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	var totalRead uint64
	var totalWrite uint64

	for result := range results {
		if result.err != nil {
			return dto.ContainersDiskUsageDTO{}, result.err
		}

		totalRead += result.read
		totalWrite += result.write
	}

	return dto.ContainersDiskUsageDTO{
		TotalReadMB:  float64(totalRead) / 1024 / 1024,
		TotalWriteMB: float64(totalWrite) / 1024 / 1024,
	}, nil
}
