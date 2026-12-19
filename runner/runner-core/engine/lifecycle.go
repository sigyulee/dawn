package engine

import "context"

// Start launches a pool once. Cancel its context, then Wait before releasing
// resources used by executors or the store.
func (p *Pool) Start(ctx context.Context) {
	p.startOnce.Do(func() {
		p.workers.Add(p.cfg.WorkerCount + 1)
		close(p.started)
		for range p.cfg.WorkerCount {
			go func() { defer p.workers.Done(); p.workerLoop(ctx) }()
		}
		go func() { defer p.workers.Done(); p.reaperLoop(ctx) }()
		go func() { p.workers.Wait(); close(p.done) }()
	})
}

// Wait joins workers, claim watchers, and the reaper. A pool that has not been
// started has no work to join. Cancellation bounds the wait, not executor cleanup.
func (p *Pool) Wait(ctx context.Context) error {
	select {
	case <-p.started:
	default:
		return nil
	}
	select {
	case <-p.done:
		return nil
	default:
	}
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
