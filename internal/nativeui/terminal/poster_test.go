package terminal

import "sync"

// queuedPoster keeps posted work for the test goroutine, as the window thread
// does: a timer or request goroutine never runs window code itself.
type queuedPoster struct {
	mu   sync.Mutex
	work []func()
}

func (p *queuedPoster) post(fn func()) {
	p.mu.Lock()
	p.work = append(p.work, fn)
	p.mu.Unlock()
}

// drain runs what is queued, including work the drained functions post.
func (p *queuedPoster) drain() {
	for {
		p.mu.Lock()
		work := p.work
		p.work = nil
		p.mu.Unlock()
		if len(work) == 0 {
			return
		}
		for _, fn := range work {
			fn()
		}
	}
}
