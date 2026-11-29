package cmd

import (
	"context"
	"sync"
)

// statusProbeWorkers bounds how many probes (version commands, update
// look-ups) a single status section runs at the same time.
const statusProbeWorkers = 8

// mapConcurrently returns fn(item) for every item, in the order of items,
// running at most limit calls at the same time. Once ctx is cancelled no
// further call is started; the items that were skipped keep the zero value.
func mapConcurrently[T, R any](ctx context.Context, limit int, items []T, fn func(ctx context.Context, item T) R) []R {
	results := make([]R, len(items))
	slots := make(chan struct{}, max(limit, 1))

	var wg sync.WaitGroup
	defer wg.Wait()
	for i, item := range items {
		// Checked on its own first: with a free slot and a cancelled
		// context both ready, select would pick either.
		if ctx.Err() != nil {
			return results
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return results
		}
		wg.Go(func() {
			defer func() { <-slots }()
			results[i] = fn(ctx, item)
		})
	}
	return results
}
