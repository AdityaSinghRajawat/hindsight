package utils

import (
	"database/sql"
	"time"
)

// Generic, stateless conversions between SQL nullable columns, pointers, and
// query-argument slices. None of these carry HINDSIGHT domain meaning, so they
// live here rather than in any repository or handler.
//
// Timestamps are stored as Unix-millisecond INTEGER columns; these helpers are
// the single boundary that converts between those millis and time.Time (always
// UTC, since the stored value carries no zone).

func NullStringToPointer(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	result := value.String
	return &result
}

// NullInt64ToTime turns a nullable millis column into an optional UTC time.
func NullInt64ToTime(value sql.NullInt64) *time.Time {
	if !value.Valid {
		return nil
	}
	result := time.UnixMilli(value.Int64).UTC()
	return &result
}

// TimePointerToMillisAny renders an optional time as a millis query argument
// (or nil, for a NULL column). Returns `any` for direct use in a query args list.
func TimePointerToMillisAny(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UnixMilli()
}

// TimePointerToMillis renders an optional time as optional millis for transport.
func TimePointerToMillis(value *time.Time) *int64 {
	if value == nil {
		return nil
	}
	result := value.UnixMilli()
	return &result
}

func Int64sToAny(values []int64) []any {
	arguments := make([]any, len(values))
	for index, value := range values {
		arguments[index] = value
	}
	return arguments
}
