package lens

import (
	"context"
	"fmt"
)

// cancelPollInterval is how many units of work pass between ctx.Err() calls.
const cancelPollInterval = 256

// canceller polls a context cheaply from hot loops. A nil canceller never
// cancels, which is what the context-free entry points use.
type canceller struct {
	ctx context.Context
	n   uint
	err error
}

// newCanceller returns nil for contexts that can never be cancelled.
func newCanceller(ctx context.Context) *canceller {
	if ctx.Done() == nil {
		return nil
	}
	return &canceller{ctx: ctx}
}

func (c *canceller) stopped() bool {
	if c == nil {
		return false
	}
	if c.err == nil {
		c.n++
		if c.n%cancelPollInterval == 0 {
			c.err = c.ctx.Err()
		}
	}
	return c.err != nil
}

// interrupted wraps ctx.Err() with the stage that was cut short, or returns nil.
func interrupted(ctx context.Context, stage string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("lens: %s interrupted: %w", stage, err)
	}
	return nil
}
