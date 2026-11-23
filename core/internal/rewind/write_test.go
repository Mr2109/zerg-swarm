package rewind

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWriteCreatesBackupOnce：先写 A，再写 B（备份 A），第三次写 C（备份 B）；各次备份独立。
func TestWriteCreatesBackupOnce(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "f.txt")

	if _, err := Write(a, []byte("A"), "s1"); err != nil {
		t.Fatalf("first write: %v", err)
	}

	res2, err := Write(a, []byte("B"), "s2")
	if err != nil {
		t.Fatalf("second write: %v", err)
	}
	if !res2.Existed {
		t.Fatalf("Existed = false, want true")
	}
	if res2.BackupPath == "" {
		t.Fatalf("BackupPath empty, want non-empty")
	}
	if got, err := os.ReadFile(res2.BackupPath); err != nil {
		t.Fatalf("read backup: %v", err)
	} else if string(got) != "A" {
		t.Fatalf("backup content = %q, want %q", string(got), "A")
	}

	res3, err := Write(a, []byte("C"), "s3")
	if err != nil {
		t.Fatalf("third write: %v", err)
	}
	if !res3.Existed {
		t.Fatalf("Existed = false, want true")
	}

	// 每个备份名形如 .bak-<yyyymmdd-HHMMSS>-<who>，用 who 区分。
	wantBackup := func(who string) string {
		prefix := filepath.Base(a) + ".bak-"
		ents, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir: %v", err)
		}
		for _, e := range ents {
			n := e.Name()
			if strings.HasPrefix(n, prefix) && strings.HasSuffix(n, "-"+who) {
				return filepath.Join(dir, n)
			}
		}
		t.Fatalf("no backup for who=%q", who)
		return ""
	}

	b1 := wantBackup("s2")
	b2 := wantBackup("s3")
	if b1 == b2 {
		t.Fatalf("two backups collide: %q", b1)
	}
	if got, _ := os.ReadFile(b1); string(got) != "A" {
		t.Fatalf("backup s2 = %q, want A", string(got))
	}
	if got, _ := os.ReadFile(b2); string(got) != "B" {
		t.Fatalf("backup s3 = %q, want B", string(got))
	}
	if got, _ := os.ReadFile(a); string(got) != "C" {
		t.Fatalf("file = %q, want C", string(got))
	}
}

// TestWriteRequiresWho：who="" ⇒ 报错且目标文件不被创建。
func TestWriteRequiresWho(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "f.txt")

	if _, err := Write(a, []byte("A"), ""); err == nil {
		t.Fatalf("expected error for empty who")
	}
	if _, err := os.Stat(a); !os.IsNotExist(err) {
		t.Fatalf("target must not exist, stat err = %v", err)
	}
}

// TestUndoRestoresContent：写 A → 写 B → 用第一次的备份回滚 ⇒ 内容回到 A。
func TestUndoRestoresContent(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "f.txt")

	if _, err := Write(a, []byte("A"), "s1"); err != nil {
		t.Fatalf("first write: %v", err)
	}
	res2, err := Write(a, []byte("B"), "s2")
	if err != nil {
		t.Fatalf("second write: %v", err)
	}

	if err := Undo(a, res2.BackupPath, "s2"); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got, err := os.ReadFile(a); err != nil {
		t.Fatalf("read after undo: %v", err)
	} else if string(got) != "A" {
		t.Fatalf("content after undo = %q, want A", string(got))
	}
}

// TestUndoRejectsForeignBackup：把 .bak- 文件放到别的目录，Undo 必须报错。
func TestUndoRejectsForeignBackup(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "f.txt")

	other := filepath.Join(t.TempDir(), "f.txt.bak-foreign-s2")
	if err := os.WriteFile(other, []byte("foreign"), 0600); err != nil {
		t.Fatalf("seed foreign backup: %v", err)
	}

	if err := Undo(a, other, "s2"); err == nil {
		t.Fatalf("expected error for foreign backup")
	}
}
