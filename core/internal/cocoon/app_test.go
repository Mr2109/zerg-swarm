package cocoon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewApp(t *testing.T) {
	a := NewApp("test-id", "test-name", "/tmp/app-dir")
	if a.ID != "test-id" {
		t.Fatalf("ID = %q, want %q", a.ID, "test-id")
	}
	if a.Name != "test-name" {
		t.Fatalf("Name = %q, want %q", a.Name, "test-name")
	}
	if a.Dir != "/tmp/app-dir" {
		t.Fatalf("Dir = %q, want %q", a.Dir, "/tmp/app-dir")
	}
	if len(a.Events) != 0 {
		t.Fatalf("Events len = %d, want 0", len(a.Events))
	}
	if a.Cache.Kinds == nil {
		t.Fatal("Cache.Kinds is nil")
	}
}

func TestLoadAppEmpty(t *testing.T) {
	dir := t.TempDir()
	epath := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(epath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := LoadApp("id1", "name1", dir)
	if err != nil {
		t.Fatalf("LoadApp error: %v", err)
	}
	if a.ID != "id1" {
		t.Fatalf("ID = %q", a.ID)
	}
	if len(a.Events) != 0 {
		t.Fatalf("Events len = %d, want 0", len(a.Events))
	}
}

func TestLoadAppWithEvents(t *testing.T) {
	dir := t.TempDir()
	epath := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(epath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	ev1 := &AppEvent{
		Seq:  1,
		At:   time.Now().UTC().Format(time.RFC3339),
		Kind: EventDeployRequested,
	}
	if _, err := AppendEvent(epath, ev1); err != nil {
		t.Fatal(err)
	}

	ev2 := &AppEvent{
		Seq:          2,
		At:           time.Now().UTC().Format(time.RFC3339),
		Kind:         EventApproved,
		DeploymentID: "dep-1",
	}
	if _, err := AppendEvent(epath, ev2); err != nil {
		t.Fatal(err)
	}

	a, err := LoadApp("id2", "name2", dir)
	if err != nil {
		t.Fatalf("LoadApp error: %v", err)
	}
	if len(a.Events) != 2 {
		t.Fatalf("Events len = %d, want 2", len(a.Events))
	}
	if a.Cache.Total != 2 {
		t.Fatalf("Cache.Total = %d, want 2", a.Cache.Total)
	}
	if a.Cache.Kinds[EventDeployRequested] != 1 {
		t.Fatalf("Cache.Kinds[deploy_requested] = %d, want 1", a.Cache.Kinds[EventDeployRequested])
	}
	if a.Cache.Kinds[EventApproved] != 1 {
		t.Fatalf("Cache.Kinds[approved] = %d, want 1", a.Cache.Kinds[EventApproved])
	}
}

func TestEventsPathInApp(t *testing.T) {
	a := NewApp("x", "y", "/some/dir")
	got := a.EventsPathInApp()
	want := filepath.Join("/some/dir", "events.jsonl")
	if got != want {
		t.Fatalf("EventsPathInApp() = %q, want %q", got, want)
	}
}

