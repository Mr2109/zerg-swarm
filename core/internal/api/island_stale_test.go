package api

import (
	"testing"
	"time"
)

func TestIslandStale(t *testing.T) {
	now := time.Now()

	// a) nil task => false
	if islandStale(nil, now) {
		t.Fatal("a: nil task should return false")
	}

	// b) paused task => false even if created 1 hour ago
	paused := &Task{Status: StatusPaused, CreatedAt: now.Add(-3600 * time.Second)}
	if islandStale(paused, now) {
		t.Fatal("b: paused task should return false")
	}

	// c) CreatedAt=now-700s, UpdatedAt zero => true (700 > 600)
	stale := &Task{Status: StatusCancelled, CreatedAt: now.Add(-700 * time.Second)}
	if !islandStale(stale, now) {
		t.Fatal("c: stale task (700s > 600s) should return true")
	}

	// d) CreatedAt=now-700s but UpdatedAt=now-10s => false (later wins)
	active := &Task{Status: StatusCancelled, CreatedAt: now.Add(-700 * time.Second), UpdatedAt: now.Add(-10 * time.Second)}
	if islandStale(active, now) {
		t.Fatal("d: recently updated task should return false")
	}
}

func TestIslandConstants(t *testing.T) {
	if IslandLimit != 3 {
		t.Fatalf("IslandLimit should be 3, got %d", IslandLimit)
	}
	if islandWaitWarnSec != 600 {
		t.Fatalf("islandWaitWarnSec should be 600, got %d", islandWaitWarnSec)
	}
}
