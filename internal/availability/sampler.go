package availability

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	SampleInterval = 5 * time.Second

	busyCPU  = 0.80
	readyCPU = 0.60
	busyIO   = 0.80
	readyIO  = 0.60
)

type Sampler struct {
	storeDir       string
	state          State
	readFile       func(string) ([]byte, error)
	statFile       func(string) (os.FileInfo, error)
	now            func() time.Time
	devicePath     string
	deviceResolved bool
	hasCPU         bool
	lastIdle       uint64
	lastTotal      uint64
	hasIO          bool
	lastIOTicks    uint64
	lastIOTime     time.Time
}

func NewSampler(storeDir string) *Sampler {
	return &Sampler{
		storeDir: storeDir,
		state:    Ready,
		readFile: os.ReadFile,
		statFile: os.Stat,
		now:      time.Now,
	}
}

func (sampler *Sampler) Sample() State {
	now := sampler.clock()
	cpu, cpuOK := sampler.cpuUsage()
	io, ioOK := sampler.ioUsage(now)

	high := (cpuOK && cpu >= busyCPU) || (ioOK && io >= busyIO)
	low := (!cpuOK || cpu <= readyCPU) && (!ioOK || io <= readyIO)

	switch {
	case high:
		sampler.state = Busy
	case low:
		sampler.state = Ready
	}

	return sampler.state
}

func (sampler *Sampler) clock() time.Time {
	if sampler.now != nil {
		return sampler.now()
	}

	return time.Now()
}

func (sampler *Sampler) cpuUsage() (float64, bool) {
	body, err := sampler.readFile("/proc/stat")

	if err != nil {
		return 0, false
	}

	idle, total, ok := parseCPUStat(body)

	if !ok {
		return 0, false
	}

	if !sampler.hasCPU {
		sampler.hasCPU = true
		sampler.lastIdle = idle
		sampler.lastTotal = total
		return 0, false
	}

	if total <= sampler.lastTotal || idle < sampler.lastIdle {
		sampler.lastIdle = idle
		sampler.lastTotal = total
		return 0, false
	}

	totalDelta := total - sampler.lastTotal
	idleDelta := idle - sampler.lastIdle

	sampler.lastIdle = idle
	sampler.lastTotal = total

	if idleDelta > totalDelta {
		return 0, false
	}

	return float64(totalDelta-idleDelta) / float64(totalDelta), true
}

func (sampler *Sampler) ioUsage(now time.Time) (float64, bool) {
	path := sampler.deviceStat()

	if path == "" {
		return 0, false
	}

	body, err := sampler.readFile(path)

	if err != nil {
		return 0, false
	}

	ticks, ok := parseIOTicks(body)

	if !ok {
		return 0, false
	}

	if !sampler.hasIO {
		sampler.hasIO = true
		sampler.lastIOTicks = ticks
		sampler.lastIOTime = now
		return 0, false
	}

	elapsed := now.Sub(sampler.lastIOTime)

	if elapsed <= 0 || ticks < sampler.lastIOTicks {
		sampler.lastIOTicks = ticks
		sampler.lastIOTime = now
		return 0, false
	}

	busy := float64(ticks - sampler.lastIOTicks)
	total := float64(elapsed / time.Millisecond)

	sampler.lastIOTicks = ticks
	sampler.lastIOTime = now

	if total <= 0 {
		return 0, false
	}

	usage := busy / total

	if usage > 1 {
		usage = 1
	}

	return usage, true
}

func (sampler *Sampler) deviceStat() string {
	if sampler.deviceResolved {
		return sampler.devicePath
	}

	sampler.deviceResolved = true

	info, err := sampler.statFile(sampler.storeDir)

	if err != nil {
		return ""
	}

	stat, ok := info.Sys().(*syscall.Stat_t)

	if !ok {
		return ""
	}

	device := uint64(stat.Dev)
	major := ((device >> 8) & 0xfff) | ((device >> 32) & 0xfffff000)
	minor := (device & 0xff) | ((device >> 12) & 0xffffff00)

	sampler.devicePath = fmt.Sprintf("/sys/dev/block/%d:%d/stat", major, minor)

	return sampler.devicePath
}

func parseCPUStat(body []byte) (uint64, uint64, bool) {
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)

		if len(fields) == 0 || fields[0] != "cpu" {
			continue
		}

		if len(fields) < 5 {
			return 0, 0, false
		}

		var (
			total  uint64
			values = make([]uint64, 0, len(fields)-1)
		)

		for _, field := range fields[1:] {
			value, err := strconv.ParseUint(field, 10, 64)

			if err != nil {
				return 0, 0, false
			}

			values = append(values, value)
			total += value
		}

		idle := values[3] + values[4]

		return idle, total, true
	}

	return 0, 0, false
}

func parseIOTicks(body []byte) (uint64, bool) {
	fields := strings.Fields(string(body))

	if len(fields) < 10 {
		return 0, false
	}

	ticks, err := strconv.ParseUint(fields[9], 10, 64)

	if err != nil {
		return 0, false
	}

	return ticks, true
}

func RunSampler(ctx context.Context, sampler *Sampler, controller *Controller, interval time.Duration) {
	if interval <= 0 {
		interval = SampleInterval
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			controller.SetDynamic(sampler.Sample())
		}
	}
}
