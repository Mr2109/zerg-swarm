package blob

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// 正控：写→读→名字=内容 sha；同内容再写不新增 inode/块。
func TestPutGetDedup(t *testing.T) {
	s := newStore(t)
	payload := []byte("虫茧数据面 · blob-cas 正控")
	r1, err := s.Put(bytes.NewReader(payload), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r1.SHA) != 64 || r1.Deduped {
		t.Fatalf("sha=%q deduped=%v", r1.SHA, r1.Deduped)
	}
	f, err := s.Open(r1.SHA)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err := f.Read(got); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("读回不一致：%q", got)
	}
	fi1, _ := os.Stat(mustPath(t, s, r1.SHA))
	r2, err := s.Put(bytes.NewReader(payload), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Deduped || r2.SHA != r1.SHA {
		t.Fatalf("同内容应去重：%+v", r2)
	}
	fi2, _ := os.Stat(mustPath(t, s, r1.SHA))
	if !os.SameFile(fi1, fi2) {
		t.Fatal("去重后应是同一 inode")
	}
	// 对象只读（0444）：CAS 里没有「原地改」这条路。
	if fi2.Mode().Perm() != 0o444 {
		t.Fatalf("对象权限 = %o，要 0444", fi2.Mode().Perm())
	}
}

// 负控：超过上限 ⇒ 拒收，且 tmp 里不留半件。
func TestPutLimitNoPartial(t *testing.T) {
	s := newStore(t)
	_, err := s.Put(strings.NewReader(strings.Repeat("x", 100)), 50)
	if err == nil {
		t.Fatal("超限应失败")
	}
	ents, _ := os.ReadDir(filepath.Join(s.Root, "tmp"))
	if len(ents) != 0 {
		t.Fatalf("超限后 tmp 残留 %d 件", len(ents))
	}
}

// 负控：名字非法一律拒（不猜、不补零、不大写归一）。
func TestBadSHARejected(t *testing.T) {
	s := newStore(t)
	for _, bad := range []string{"", "ABC", strings.Repeat("A", 64), "../etc/passwd", strings.Repeat("z", 64)} {
		if _, err := s.ObjectPath(bad); err == nil {
			t.Fatalf("非法 sha %q 应拒", bad)
		}
	}
}

func mustPath(t *testing.T, s *Store, sha string) string {
	t.Helper()
	p, err := s.ObjectPath(sha)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
