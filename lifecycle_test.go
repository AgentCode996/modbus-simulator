package main

import (
	"testing"
	"time"
)

func TestPageTracker(t *testing.T) {
	now := time.Now()
	var p pageTracker
	p.start(now)
	if p.shouldExit(now.Add(pageStartupGrace - time.Second)) {
		t.Fatal("premature startup exit")
	}
	if !p.opened() || !p.opened() {
		t.Fatal("could not connect")
	}
	p.closed(now)
	if p.shouldExit(now.Add(time.Hour)) {
		t.Fatal("another page is still open")
	}
	p.closed(now)
	if p.shouldExit(now.Add(pageCloseGrace - time.Millisecond)) {
		t.Fatal("refresh grace not respected")
	}
	if !p.opened() {
		t.Fatal("refresh could not reconnect")
	}
	if p.shouldExit(now.Add(time.Hour)) {
		t.Fatal("reopened dashboard expired")
	}
	p.closed(now.Add(2 * time.Hour))
	if !p.shouldExit(now.Add(2*time.Hour + pageCloseGrace)) {
		t.Fatal("last page closure did not expire")
	}
	if p.opened() {
		t.Fatal("accepted page after shutdown committed")
	}
}

func TestPageTrackerStartupTimeout(t *testing.T) {
	now := time.Now()
	var p pageTracker
	p.start(now)
	if !p.shouldExit(now.Add(pageStartupGrace)) {
		t.Fatal("unopened dashboard did not expire")
	}
}
