package utils

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

func ComputeTimeTaken(startTime time.Time) float64 {
	return float64(time.Since(startTime).Microseconds()) / 1000.0
}

// GetCurrTimeStamp is the single source of "now" for stamping models. It is
// UTC and millisecond-meaningful: every timestamp column is persisted as Unix
// milliseconds, so anything finer would be lost on the next read. Model
// constructors use it to initialize CreatedAt/UpdatedAt, and UpdateTimestamp()
// uses it to bump UpdatedAt before a repository update.
func GetCurrTimeStamp() time.Time {
	return time.Now().UTC()
}

// CurrentTimestampMillis is the repository's "now in Unix milliseconds" for
// write-time stamping of update-only paths (status transitions, soft-deletes)
// that never rebuild a model. New entities carry their own timestamps from
// GetCurrTimeStamp(); this covers the mutations that do not.
func CurrentTimestampMillis() int64 {
	return time.Now().UnixMilli()
}

var relativeTimePattern = regexp.MustCompile(`^(\d+)([smhdw])$`)

// RelativeTimeToUnixMillis turns a "7d"-style relative value into an absolute
// Unix-millisecond timestamp that far in the past (used by CLI time filters).
func RelativeTimeToUnixMillis(value string) (int64, error) {
	match := relativeTimePattern.FindStringSubmatch(value)
	if match == nil {
		return 0, fmt.Errorf("invalid time %q — use a number plus s/m/h/d/w, e.g. 7d", value)
	}
	amount, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, fmt.Errorf("invalid time %q: %w", value, err)
	}
	var unit time.Duration
	switch match[2] {
	case "s":
		unit = time.Second
	case "m":
		unit = time.Minute
	case "h":
		unit = time.Hour
	case "d":
		unit = 24 * time.Hour
	case "w":
		unit = 7 * 24 * time.Hour
	}
	return time.Now().Add(-time.Duration(amount) * unit).UnixMilli(), nil
}
