package auth

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronSpec is a parsed five-field cron expression (minute hour day-of-month
// month day-of-week). It supports *, lists, ranges and steps.
type CronSpec struct {
	minute, hour, dom, month, dow uint64
}

// ParseCron parses a standard five field cron expression.
func ParseCron(expr string) (*CronSpec, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron expression must have five fields")
	}
	spec := &CronSpec{}
	var err error
	if spec.minute, err = parseCronField(fields[0], 0, 59); err != nil {
		return nil, fmt.Errorf("minute: %w", err)
	}
	if spec.hour, err = parseCronField(fields[1], 0, 23); err != nil {
		return nil, fmt.Errorf("hour: %w", err)
	}
	if spec.dom, err = parseCronField(fields[2], 1, 31); err != nil {
		return nil, fmt.Errorf("day of month: %w", err)
	}
	if spec.month, err = parseCronField(fields[3], 1, 12); err != nil {
		return nil, fmt.Errorf("month: %w", err)
	}
	if spec.dow, err = parseCronField(fields[4], 0, 6); err != nil {
		return nil, fmt.Errorf("day of week: %w", err)
	}
	return spec, nil
}

func parseCronField(field string, min, max int) (uint64, error) {
	var bits uint64
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return 0, fmt.Errorf("empty interval")
		}
		step := 1
		if idx := strings.Index(part, "/"); idx >= 0 {
			var err error
			step, err = strconv.Atoi(part[idx+1:])
			if err != nil || step <= 0 {
				return 0, fmt.Errorf("invalid step %q", part)
			}
			part = part[:idx]
		}
		start, end := min, max
		switch {
		case part == "*":
			// full range
		case strings.Contains(part, "-"):
			bounds := strings.SplitN(part, "-", 2)
			var err error
			start, err = strconv.Atoi(bounds[0])
			if err != nil {
				return 0, fmt.Errorf("invalid value %q", bounds[0])
			}
			end, err = strconv.Atoi(bounds[1])
			if err != nil {
				return 0, fmt.Errorf("invalid value %q", bounds[1])
			}
		default:
			v, err := strconv.Atoi(part)
			if err != nil {
				return 0, fmt.Errorf("invalid value %q", part)
			}
			start, end = v, v
		}
		if start < min || end > max || start > end {
			return 0, fmt.Errorf("value out of range %d-%d", min, max)
		}
		for v := start; v <= end; v += step {
			bits |= 1 << uint(v)
		}
	}
	return bits, nil
}

// Matches reports whether t (in local time) satisfies the expression.
func (c *CronSpec) Matches(t time.Time) bool {
	if c.minute&(1<<uint(t.Minute())) == 0 {
		return false
	}
	if c.hour&(1<<uint(t.Hour())) == 0 {
		return false
	}
	if c.month&(1<<uint(int(t.Month()))) == 0 {
		return false
	}
	domMatch := c.dom&(1<<uint(t.Day())) != 0
	dowMatch := c.dow&(1<<uint(int(t.Weekday()))) != 0
	// Standard cron: when both day fields are restricted, either may match.
	domRestricted := c.dom != fullBits(1, 31)
	dowRestricted := c.dow != fullBits(0, 6)
	if domRestricted && dowRestricted {
		return domMatch || dowMatch
	}
	return domMatch && dowMatch
}

func fullBits(min, max int) uint64 {
	var bits uint64
	for v := min; v <= max; v++ {
		bits |= 1 << uint(v)
	}
	return bits
}
