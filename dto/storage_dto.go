package dto

import (
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/network"
)

type Volume struct {
	Name       string
	SizeMB     float64 // negative when Docker doesn't know
	Containers []types.Container
}

type Network struct {
	network.Summary
	Containers []types.Container
}
