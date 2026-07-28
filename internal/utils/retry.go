package utils

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"
)

type RetryPolicy struct {
	MaxAttempts    int
	InitialDelay   time.Duration
	MaxDelay       time.Duration
	Multiplier     float64
	JitterFraction float64
}

// Retry runs operation up to MaxAttempts times with exponential backoff and
// jitter, stopping early when the context is cancelled.
func Retry(ctx context.Context, policy RetryPolicy, operation func() error) error {
	if policy.MaxAttempts < 1 {
		policy.MaxAttempts = 1
	}
	if policy.Multiplier <= 1 {
		policy.Multiplier = 2
	}
	delay := policy.InitialDelay
	var lastErr error
	for attempt := 1; attempt <= policy.MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("retry cancelled after %d attempts: %w", attempt-1, err)
		}
		lastErr = operation()
		if lastErr == nil {
			return nil
		}
		if attempt == policy.MaxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("retry cancelled after %d attempts: %w", attempt, ctx.Err())
		case <-time.After(withJitter(delay, policy.JitterFraction)):
		}
		delay = time.Duration(float64(delay) * policy.Multiplier)
		if policy.MaxDelay > 0 && delay > policy.MaxDelay {
			delay = policy.MaxDelay
		}
	}
	return fmt.Errorf("retry exhausted after %d attempts: %w", policy.MaxAttempts, lastErr)
}

func withJitter(delay time.Duration, jitterFraction float64) time.Duration {
	if delay <= 0 || jitterFraction <= 0 {
		return delay
	}
	jitterRange := float64(delay) * jitterFraction
	offset := (rand.Float64()*2 - 1) * jitterRange
	return time.Duration(float64(delay) + offset)
}
