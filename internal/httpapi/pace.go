package httpapi

import (
	"context"
	"sync"
	"time"
)

// Pace spreads the requests of several calls to one API over time: at most a number per
// second, and none while the API asks to wait (Retry-After). A nil Pace has no limits.
type Pace struct {
	interval time.Duration

	mu     sync.Mutex
	next   time.Time // no request before
	paused time.Time // the API asked to wait until then
}

// NewPace returns a pace of at most perSecond requests per second; 0: as many as come.
func NewPace(perSecond int) *Pace {
	p := &Pace{}
	if perSecond > 0 {
		p.interval = time.Second / time.Duration(perSecond)
	}
	return p
}

// wait returns when the next request may go out.
func (p *Pace) wait(ctx context.Context) error {
	if p == nil {
		return nil
	}
	for {
		at := p.reserve()
		if err := sleep(ctx, time.Until(at)); err != nil {
			return err
		}
		if !p.pausedAfter(at) {
			return nil
		}
		// The API asked to wait in the meantime: take a new turn after the pause.
	}
}

// reserve takes the next free time.
func (p *Pace) reserve() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	at := time.Now()
	for _, t := range []time.Time{p.next, p.paused} {
		if t.After(at) {
			at = t
		}
	}
	p.next = at.Add(p.interval)
	return at
}

func (p *Pace) pausedAfter(at time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused.After(at)
}

// pause holds back all requests for d.
func (p *Pace) pause(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if until := time.Now().Add(d); until.After(p.paused) {
		p.paused = until
	}
}

// sleep waits for d or until ctx has ended.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
