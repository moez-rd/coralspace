package tool

import (
	"fmt"
	"strings"
	"time"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/memory"
)

type TimeLimit time.Duration

// Nil is the tool's default.
type Limits struct {
	Memory    *memory.Amount
	TimeLimit *TimeLimit
}

type Bounds struct {
	Memory    memory.Amount
	TimeLimit TimeLimit
}

const longestTimeLimit = TimeLimit(access.LongestRun)

func ParseBounds(maxMemory, timeLimit string) (Bounds, error) {
	most, err := memory.Parse(maxMemory)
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

// Reads the memory of all runs together. With less than one run may have, such a run would never start.
func (b Bounds) ParseTotalMemory(text string) (memory.Amount, error) {
	total, err := memory.Parse(text)
	if err != nil {
		return 0, fmt.Errorf("launcher.total_memory: %w", err)
	}
	if total < b.Memory {
		return 0, fmt.Errorf("launcher.total_memory: %s is less than launcher.max_memory, which is %s", total, b.Memory)
	}
	return total, nil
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

func (b Bounds) checkMemory(wanted memory.Amount) error {
	if wanted > b.Memory {
		return fmt.Errorf("%s is more than a run may have here, which is %s", wanted, b.Memory)
	}
	return nil
}

func (b Bounds) checkTimeLimit(limit TimeLimit) error {
	if limit > b.TimeLimit {
		return fmt.Errorf("%s is longer than a run may take here, which is %s", limit, b.TimeLimit)
	}
	return nil
}
