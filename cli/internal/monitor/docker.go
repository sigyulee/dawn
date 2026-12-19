package monitor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

type dockerContainer struct {
	ID    string `json:"ID"`
	Suite string `json:"Suite"`
}

type dockerStat struct {
	ID       string `json:"ID"`
	CPUPerc  string `json:"CPUPerc"`
	MemUsage string `json:"MemUsage"`
}

func (s Local) command(ctx context.Context, args ...string) ([]byte, error) {
	binary := s.DockerBinary
	if binary == "" {
		binary = "docker"
	}
	if s.DockerContext != "" {
		args = append([]string{"--context", s.DockerContext}, args...)
	}
	out, err := exec.CommandContext(ctx, binary, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("docker resources: %w", err)
	}
	return out, nil
}

func (s Local) sampleDocker(ctx context.Context, runID string) ([]Container, error) {
	if strings.TrimSpace(runID) == "" {
		return nil, fmt.Errorf("run ID is required for Docker monitoring")
	}
	raw, err := s.command(ctx, "ps", "--no-trunc", "--filter", "label=dawn.run_id="+runID, "--format", `{"ID":{{json .ID}},"Suite":{{json (.Label "dawn.suite")}}}`)
	if err != nil {
		return nil, err
	}
	var containers []dockerContainer
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		var item dockerContainer
		if err := json.Unmarshal(scanner.Bytes(), &item); err != nil {
			return nil, fmt.Errorf("parse Docker container: %w", err)
		}
		if item.ID != "" {
			containers = append(containers, item)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read Docker containers: %w", err)
	}
	if len(containers) == 0 {
		return nil, nil
	}
	args := []string{"stats", "--no-stream", "--no-trunc", "--format", "{{json .}}"}
	for _, item := range containers {
		args = append(args, item.ID)
	}
	raw, err = s.command(ctx, args...)
	if err != nil {
		return nil, err
	}
	stats, err := parseStats(raw)
	if err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(containers))
	for _, item := range containers {
		if resource, ok := stats[item.ID]; ok {
			out = append(out, Container{ID: item.ID, Suite: item.Suite, Resources: resource})
		} else {
			return nil, fmt.Errorf("Docker stats unavailable for container %s", item.ID)
		}
	}
	return out, nil
}

func parseStats(raw []byte) (map[string]Resources, error) {
	out := make(map[string]Resources)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		var item dockerStat
		if err := json.Unmarshal(scanner.Bytes(), &item); err != nil {
			return nil, fmt.Errorf("parse Docker stats: %w", err)
		}
		percent, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(item.CPUPerc), "%"), 64)
		if err != nil || math.IsNaN(percent) || math.IsInf(percent, 0) || percent < 0 {
			return nil, fmt.Errorf("invalid Docker CPU measurement %q", item.CPUPerc)
		}
		parts := strings.Split(item.MemUsage, "/")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid Docker memory measurement %q", item.MemUsage)
		}
		used, err := parseBytes(strings.TrimSpace(parts[0]))
		if err != nil {
			return nil, err
		}
		limit, err := parseBytes(strings.TrimSpace(parts[1]))
		if err != nil {
			return nil, err
		}
		out[item.ID] = Resources{CPUPercent: percent, MemoryBytes: used, MemoryLimitBytes: limit}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read Docker stats: %w", err)
	}
	return out, nil
}

func parseBytes(value string) (uint64, error) {
	units := []struct {
		suffix string
		factor float64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"TiB", 1 << 40}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"KB", 1e3}, {"B", 1}}
	for _, unit := range units {
		if !strings.HasSuffix(value, unit.suffix) {
			continue
		}
		number, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(value, unit.suffix)), 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number*unit.factor >= math.MaxUint64 {
			return 0, fmt.Errorf("invalid Docker memory size %q", value)
		}
		return uint64(number * unit.factor), nil
	}
	return 0, fmt.Errorf("unknown Docker memory unit %q", value)
}
