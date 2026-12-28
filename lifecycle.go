package main

import (
	"net/http"
	"sync"
	"time"
)

// A live dashboard owns a streaming HTTP request, not a JavaScript timer.
// Closing the last page disconnects the request, even with a background tab
// or browser shutdown. A grace period allows navigation/reload to reconnect.
const pageCloseGrace = 5 * time.Second
const pageStartupGrace = 90 * time.Second

type pageTracker struct {
	mu         sync.Mutex
	active     int
	emptySince time.Time
	everOpened bool
	expired    bool
}

func (p *pageTracker) opened() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.expired {
		return false
	}
	p.active++
	p.everOpened = true
	return true
}

func (p *pageTracker) closed(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.active--
	if p.active == 0 {
		p.emptySince = now
	}
}

func (p *pageTracker) start(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.emptySince.IsZero() {
		p.emptySince = now
	}
}

func (p *pageTracker) shouldExit(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.expired {
		return true
	}
	if p.active != 0 || p.emptySince.IsZero() {
		return false
	}
	grace := pageStartupGrace
	if p.everOpened {
		grace = pageCloseGrace
	}
	if now.Sub(p.emptySince) < grace {
		return false
	}
	p.expired = true // no new lease after shutdown is committed
	return true
}

func (a *App) requestStop() {
	a.once.Do(func() { close(a.stop) })
}

func (a *App) watchPages() {
	a.pages.start(time.Now())
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-a.stop:
			return
		case now := <-ticker.C:
			if a.pages.shouldExit(now) {
				a.requestStop()
				return
			}
		}
	}
}

func (a *App) pageConnection(w http.ResponseWriter, r *http.Request) {
	if !a.pages.opened() {
		http.Error(w, "application exiting", http.StatusServiceUnavailable)
		return
	}
	defer func() { a.pages.closed(time.Now()) }()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rc := http.NewResponseController(w)
	send := func() error {
		// Reset the server's ordinary per-response deadline for this stream,
		// but never let a stuck receiver block a heartbeat indefinitely.
		if err := rc.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
			return err
		}
		if _, err := w.Write([]byte("alive\n")); err != nil {
			return err
		}
		return rc.Flush()
	}
	if send() != nil {
		return
	}
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-a.stop:
			return
		case <-ticker.C:
			if send() != nil {
				return
			}
		}
	}
}
