// Package pool runs a function over a slice with bounded concurrency.
package pool

import (
	"runtime"
	"sync"
)

// DefaultJobs is the concurrency used when none is configured. Most of the
// work is waiting on git and the network, so it runs wider than the CPU count.
func DefaultJobs() int {
	return max(4, 2*runtime.NumCPU())
}

// Map calls fn on every item with at most jobs calls running at once, and
// returns the results in the items' order.
func Map[T, R any](items []T, jobs int, fn func(T) R) []R {
	if jobs <= 0 {
		jobs = DefaultJobs()
	}
	out := make([]R, len(items))
	sem := make(chan struct{}, jobs)
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = fn(item)
		}()
	}
	wg.Wait()
	return out
}
