package retry // import "github.com/xtls/xray-core/common/retry"

import (
	"context"
	"time"

	"github.com/xtls/xray-core/common/errors"
)

var ErrRetryFailed = errors.New("all retry attempts failed")

// Strategy is a way to retry on a specific function.
type Strategy interface {
	// On performs a retry on a specific function, until it doesn't return any error.
	On(func() error) error
}

type retryer struct {
	ctx          context.Context
	totalAttempt int
	nextDelay    func() uint32
}

// On implements Strategy.On.
func (r *retryer) On(method func() error) error {
	attempt := 0
	accumulatedError := make([]error, 0, r.totalAttempt)
	for attempt < r.totalAttempt {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		err := method()
		if err == nil {
			return nil
		}
		numErrors := len(accumulatedError)
		if numErrors == 0 || err.Error() != accumulatedError[numErrors-1].Error() {
			accumulatedError = append(accumulatedError, err)
		}
		if err := r.ctx.Err(); err != nil {
			return err
		}
		delay := r.nextDelay()
		wait := time.Duration(delay) * time.Millisecond
		if wait > 0 {
			if r.ctx.Done() == nil {
				time.Sleep(wait)
			} else {
				select {
				case <-r.ctx.Done():
					return r.ctx.Err()
				case <-time.After(wait):
				}
			}
		}
		attempt++
	}
	return errors.New(accumulatedError).Base(ErrRetryFailed)
}

// Timed returns a retry strategy with fixed interval.
func Timed(attempts int, delay uint32) Strategy {
	return &retryer{
		ctx:          context.Background(),
		totalAttempt: attempts,
		nextDelay: func() uint32 {
			return delay
		},
	}
}

func ExponentialBackoff(attempts int, delay uint32) Strategy {
	return ExponentialBackoffContext(context.Background(), attempts, delay)
}

// ExponentialBackoffContext interrupts the delay and stops scheduling attempts
// when ctx is canceled. The method itself must honor ctx while it runs.
func ExponentialBackoffContext(ctx context.Context, attempts int, delay uint32) Strategy {
	if ctx == nil {
		ctx = context.Background()
	}
	nextDelay := uint32(0)
	return &retryer{
		ctx:          ctx,
		totalAttempt: attempts,
		nextDelay: func() uint32 {
			r := nextDelay
			nextDelay += delay
			return r
		},
	}
}
