// Package monitor samples host and run-scoped Docker resources independently of rendering.
package monitor

import (
	"context"
	"time"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/mem"
)

type Resources struct {
	CPUPercent       float64
	MemoryBytes      uint64
	MemoryLimitBytes uint64
}

type Container struct {
	ID        string
	Suite     string
	Resources Resources
}

type Snapshot struct {
	ObservedAt      time.Time
	Host            *Resources
	Containers      []Container
	DockerAvailable bool
}

type Sampler interface {
	Sample(context.Context, string) Snapshot
}

type Local struct {
	DockerBinary  string
	DockerContext string
}

func (s Local) Sample(ctx context.Context, runID string) Snapshot {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out := Snapshot{ObservedAt: time.Now()}
	percent, cpuErr := cpu.PercentWithContext(ctx, 0, false)
	memory, memErr := mem.VirtualMemoryWithContext(ctx)
	if cpuErr == nil && memErr == nil && len(percent) > 0 {
		out.Host = &Resources{CPUPercent: percent[0], MemoryBytes: memory.Used, MemoryLimitBytes: memory.Total}
	}
	containers, err := s.sampleDocker(ctx, runID)
	if err == nil {
		out.Containers = containers
		out.DockerAvailable = true
	}
	return out
}

func (s Snapshot) Total(suite string) *Resources {
	if !s.DockerAvailable {
		return nil
	}
	total := Resources{}
	for _, container := range s.Containers {
		if suite != "" && container.Suite != suite {
			continue
		}
		total.CPUPercent += container.Resources.CPUPercent
		total.MemoryBytes += container.Resources.MemoryBytes
	}
	return &total
}
