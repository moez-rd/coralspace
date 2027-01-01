package tool

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/moez-rd/coralspace/internal/access"
)

// In MiB.
type Memory int32

type TimeLimit time.Duration

// Nil is the tool's default.
type Limits struct {
	Memory    *Memory
	TimeLimit *TimeLimit
}

type Bounds struct {
	Memory    Memory
	TimeLimit TimeLimit
}

const longestTimeLimit = TimeLimit(access.LongestRun)

var validMemory = regexp.MustCompile(`^([1-9][0-9]{0,5}) ?(MiB|GiB)$`)

func ParseBounds(memory, timeLimit string) (Bounds, error) {
	most, err := ParseMemory(memory)
	if err != nil {
		return Bounds{}, fmt.Errorf("launcher.max_memory: %w", err)
	}
	longest, err := ParseTimeLimit(timeLimit)
	if err != nil {
		return Bounds{}, fmt.Errorf("runs.max_time_limit: %w", err)
	}
	if longest > longestTimeLimit {
		return Bounds{}, fmt.Errorf("runs.max_time_limit: it is at most %s", longestTimeLimit)
	}
	return Bounds{most, longest}, nil
}

func ParseMemory(text string) (Memory, error) {
	parts := validMemory.FindStringSubmatch(text)
	if parts == nil {
		return 0, fmt.Errorf("%q is no amount of memory such as 512 MiB or 2 GiB", text)
	}
	amount, err := strconv.ParseInt(parts[1], 10, 32)
	if err != nil {
		return 0, err
	}
	if parts[2] == "GiB" {
		amount *= 1024
	}
	return Memory(amount), nil
}

func (m Memory) String() string {
	if m%1024 == 0 {
		return fmt.Sprintf("%d GiB", m/1024)
	}
	return fmt.Sprintf("%d MiB", m)
}

func ParseTimeLimit(text string) (TimeLimit, error) {
	limit, err := time.ParseDuration(text)
	if err != nil || limit < time.Second || limit%time.Second != 0 {
		return 0, fmt.Errorf("%q is no time such as 45m or 1h30m", text)
	}
	return TimeLimit(limit), nil
}

func (l TimeLimit) String() string {
	text := time.Duration(l).String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

func (b Bounds) checkMemory(memory Memory) error {
	if memory > b.Memory {
		return fmt.Errorf("%s is more than a run may have here, which is %s", memory, b.Memory)
	}
	return nil
}

func (b Bounds) checkTimeLimit(limit TimeLimit) error {
	if limit > b.TimeLimit {
		return fmt.Errorf("%s is longer than a run may take here, which is %s", limit, b.TimeLimit)
	}
	return nil
}
