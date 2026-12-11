package api

import (
	"path/filepath"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

func TestDerivedDirs(t *testing.T) {
	// 1. checkpointDir base name
	if got := filepath.Base(checkpointDir()); got != "chat-checkpoints" {
		t.Errorf("assert1: Base(checkpointDir()) = %q, want %q", got, "chat-checkpoints")
	}

	// 2. checkpointDir parent == statepath.File("chat-aliases.json") parent
	if got := filepath.Dir(checkpointDir()); got != filepath.Dir(statepath.File("chat-aliases.json")) {
		t.Errorf("assert2: Dir(checkpointDir()) = %q, want %q", got, filepath.Dir(statepath.File("chat-aliases.json")))
	}

	// 3. docsRootPath base name
	if got := filepath.Base(docsRootPath()); got != "docs" {
		t.Errorf("assert3: Base(docsRootPath()) = %q, want %q", got, "docs")
	}

	// 4. docsRootPath parent == WorkspaceRoot
	if got := filepath.Dir(docsRootPath()); got != statepath.WorkspaceRoot() {
		t.Errorf("assert4: Dir(docsRootPath()) = %q, want %q", got, statepath.WorkspaceRoot())
	}
}
