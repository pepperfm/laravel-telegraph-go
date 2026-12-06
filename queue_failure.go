package telegraph

import (
	"context"
	"errors"

	"go.laravel.com/queue"
)

// Laravel Go v0.2.0 replaces any returned error matching a cancelled attempt's
// context error with context.Cause before interpreting queue.Fail. Preserve
// the delivery metadata without the context sentinel at that boundary, so an
// already attempted send cannot become retryable. Outside an attempt, keep
// the original error chain (including context.Canceled/DeadlineExceeded).
func terminalQueueFailure(ctx context.Context, err error) error {
	// Do not test ctx.Err() here: the parent can be cancelled after this
	// function returns but before the worker classifies the failure.
	if ctx != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && inQueueAttempt(ctx) {
		var delivery *DeliveryError
		if errors.As(err, &delivery) {
			safe := *delivery
			safe.cause = nil
			err = &safe
		} else {
			err = &DeliveryError{Kind: CanceledError}
		}
	}
	return queue.Fail(err)
}

// AttemptOf is the only public attempt lookup in the pinned Laravel version;
// it explicitly panics outside a job. Recover only around that lookup, never
// around application or transport code. Called only on matching cancellation.
func inQueueAttempt(ctx context.Context) (active bool) {
	defer func() {
		if recover() != nil {
			active = false
		}
	}()
	return queue.AttemptOf(ctx) != nil
}
