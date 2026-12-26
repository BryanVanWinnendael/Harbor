package dto

import (
	"fmt"

	"github.com/docker/go-units"
)

type UsageDTO struct {
	Images       []interface{} `json:"images"`
	Containers   []interface{} `json:"containers"`
	Volumes      []interface{} `json:"volumes"`
	BuildCache   []interface{} `json:"buildCache"`
	TotalUsage   string        `json:"totalUsage"`
	UsagePercent string        `json:"usagePercent"`
}

type ContainerMemoryUsageDTO struct {
	ContainerName string  `json:"containerName"`
	MemoryUsage   float64 `json:"memoryUsage"`
	MemoryUsageMB float64 `json:"memoryUsageMB"`
}

// Containers is sorted from most to least usage.
type ContainersMemoryUsageDTO struct {
	Containers []ContainerMemoryUsageDTO `json:"containers"`
}

type ContainerCpuUsageDTO struct {
	ContainerName string  `json:"containerName"`
	CpuUsage      float64 `json:"cpuUsage"`
}

// Containers is sorted from most to least usage.
type ContainersCpuUsageDTO struct {
	Containers []ContainerCpuUsageDTO `json:"containers"`
}

type ContainersNetworkUsageDTO struct {
	TotalReceived     float64 `json:"totalReceived"`
	TotalSent         float64 `json:"totalSent"`
	InPackets         uint64  `json:"inPackets"`
	OutPackets        uint64  `json:"outPackets"`
	ReceivedErrors    uint64  `json:"receivedErrors"`
	SentErrors        uint64  `json:"sentErrors"`
	InPacketsDropped  uint64  `json:"inPacketsDropped"`
	OutPacketsDropped uint64  `json:"outPacketsDropped"`
}

type ContainersDiskUsageDTO struct {
	TotalReadMB  float64
	TotalWriteMB float64
}

// UsageHistory has one point per Step seconds, oldest first. Times without a point were not measured.
type UsageHistory struct {
	From    int64
	To      int64
	Step    int64
	CPU     []UsagePoint
	Memory  []UsagePoint
	Network []UsagePoint
	Disk    []UsagePoint
}

type UsagePoint struct {
	Time    int64
	Average float64
	Highest float64
	// Only for all containers together: when it was the highest, and what each container used then, most first
	HighestAt  int64
	Containers []ContainerUsage
}

type ContainerUsage struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

type Spike struct {
	Kind      string
	Container string
	Time      int64
	Highest   float64
	Average   float64
}

// Amount writes a value of this kind the way people read it.
func (s Spike) Amount(value float64) string {
	if s.Kind == "CPU" || s.Kind == "Memory" {
		return fmt.Sprintf("%.0f%%", value)
	}
	return units.HumanSize(value) + "/s"
}
