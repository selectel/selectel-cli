// Package waiter polls asynchronous operations until they settle.
package waiter

import (
	"context"
	"fmt"
	"time"
)

// Options configure a wait.
type Options struct {
	// Interval between polls. Defaults to 10s.
	Interval time.Duration
	// Timeout of the whole wait. Zero means no timeout besides ctx.
	Timeout time.Duration
	// OnStatus is called when the reported status changes.
	OnStatus func(status string)
}

// CheckFunc reports the current status and whether the wait is over.
// A non-nil error stops the wait immediately.
type CheckFunc func(ctx context.Context) (status string, done bool, err error)

// Wait polls check until it reports done, fails, or the time is up.
func Wait(ctx context.Context, opts Options, check CheckFunc) error {
	if opts.Interval <= 0 {
		opts.Interval = 10 * time.Second
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	last := ""
	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()

	for {
		status, done, err := check(ctx)
		if err != nil {
			return err
		}
		if status != last && opts.OnStatus != nil {
			opts.OnStatus(status)
		}
		last = status
		if done {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait interrupted (last status %q): %w", last, ctx.Err())
		case <-ticker.C:
		}
	}
}
