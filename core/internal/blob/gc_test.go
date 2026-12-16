package blob

import (
	"os"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time      { return c.t }
func (c *fakeClock) add(d time.Duration) { c.t = c.t.Add(d) }

func newGC(t *testing.T, s *Store, c *fakeClock) *GC {
	t.Helper()
	s.Now = c.now
	return &GC{Store: s, Now: c.now, Opts: GCOptions{
		Recheck: time.Hour, Rescue: 10 * time.Minute, NewGrace: 24 * time.Hour,
	}}
}

// 六步全链：宽限 → 候选 → 复核 → 删（进 trash）→ 救回 → 清 trash。
func TestGCFullChain(t *testing.T) {
	s := newStore(t)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	g := newGC(t, s, c)
	r, _ := s.PutBytes([]byte("gc-chain"))
	old := c.now().Add(-48 * time.Hour)
	p := mustPath(t, s, r.SHA)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	if err := g.Candidate(r.SHA); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Sweep()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Young != 1 || rep.Deleted != 0 {
		t.Fatalf("复核窗口内不许删：%+v", rep)
	}
	if st, _ := s.Stat(r.SHA); !st.Present {
		t.Fatal("窗口内对象被删了")
	}
	c.add(61 * time.Minute)
	rep, err = g.Sweep()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Deleted != 1 {
		t.Fatalf("过窗口应删：%+v", rep)
	}
	if st, _ := s.Stat(r.SHA); st.Present {
		t.Fatal("对象应已移出 CAS")
	}
	if _, err := os.Stat(g.path("trash", r.SHA)); err != nil {
		t.Fatal("对象应在 trash 里（救回窗口）")
	}
	// ⑤ 期内被引用 ⇒ Open 即救回。
	if _, err := s.Open(r.SHA); err != nil {
		t.Fatalf("trash 里的件应能救回：%v", err)
	}
	if st, _ := s.Stat(r.SHA); !st.Present {
		t.Fatal("救回后对象应回到 CAS")
	}
	if n, _ := s.Rescues(); n != 1 {
		t.Fatalf("救回账 %d 条（要 1）", n)
	}
}

// ④① 宽限期：刚落的件连候选都不进。
func TestGCNewBlobGrace(t *testing.T) {
	s := newStore(t)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	g := newGC(t, s, c)
	r, _ := s.PutBytes([]byte("fresh"))
	now := c.now()
	os.Chtimes(mustPath(t, s, r.SHA), now, now)
	err := g.Candidate(r.SHA)
	if err == nil {
		t.Fatal("24h 内的新件不该进候选")
	}
}

// ③ 引用账复核：候选之后有人 Ref ⇒ 不删。
func TestGCRefsKeep(t *testing.T) {
	s := newStore(t)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	g := newGC(t, s, c)
	r, _ := s.PutBytes([]byte("referenced"))
	old := c.now().Add(-48 * time.Hour)
	os.Chtimes(mustPath(t, s, r.SHA), old, old)
	if err := g.Candidate(r.SHA); err != nil {
		t.Fatal(err)
	}
	c.add(10 * time.Minute)
	if err := s.Ref(r.SHA, "app", "bus:pending"); err != nil {
		t.Fatal(err)
	}
	c.add(51 * time.Minute)
	rep, err := g.Sweep()
	if err != nil {
		t.Fatal(err)
	}
	if rep.KeptRefs != 1 || rep.Deleted != 0 {
		t.Fatalf("有引用应留：%+v", rep)
	}
	if st, _ := s.Stat(r.SHA); !st.Present {
		t.Fatal("被引用的件被删了")
	}
}

// ③ 换根窗口：nlink=3（CAS+旧视图+新视图）时 GC 必须不删；视图摘掉后 nlink=1 才会删。
func TestGCNlinkWindowTolerated(t *testing.T) {
	s := newStore(t)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	g := newGC(t, s, c)
	f, _ := NewFarm(t.TempDir(), s)
	f.Now = c.now
	r, _ := s.PutBytes([]byte("linked"))
	old := c.now().Add(-48 * time.Hour)
	os.Chtimes(mustPath(t, s, r.SHA), old, old)

	// 制造换根窗口：先建一次视图（nlink=2），再手动挂第二条链（nlink=3）。
	if _, err := f.BuildView("app", []string{r.SHA}); err != nil {
		t.Fatal(err)
	}
	extra := mustPath(t, s, r.SHA) + ".extra"
	if err := os.Link(mustPath(t, s, r.SHA), extra); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Stat(r.SHA)
	if st.Nlink != 3 {
		t.Fatalf("夹具没造出 nlink=3：%d", st.Nlink)
	}
	if err := g.Candidate(r.SHA); err != nil {
		t.Fatal(err)
	}
	c.add(61 * time.Minute)
	rep, _ := g.Sweep()
	if rep.KeptLinked != 1 || rep.Deleted != 0 {
		t.Fatalf("换根窗口里不许删：%+v", rep)
	}

	// 摘掉两条链 ⇒ nlink=1；重新候选并过窗口 ⇒ 删。
	os.Remove(extra)
	if _, err := f.BuildView("app", nil); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Stat(r.SHA)
	if st.Nlink != 1 {
		t.Fatalf("摘净后 nlink=%d（要 1）", st.Nlink)
	}
	if err := g.Candidate(r.SHA); err != nil {
		t.Fatal(err)
	}
	c.add(61 * time.Minute)
	rep, _ = g.Sweep()
	if rep.Deleted != 1 {
		t.Fatalf("nlink=1 且过窗口应删：%+v", rep)
	}
}

// ⑤ 清 trash：窗口内一件不删；到期才删；到期前被引用则救回。
func TestGCPurgeWindowAndLastCheck(t *testing.T) {
	s := newStore(t)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	g := newGC(t, s, c)
	r, _ := s.PutBytes([]byte("purge"))
	old := c.now().Add(-48 * time.Hour)
	os.Chtimes(mustPath(t, s, r.SHA), old, old)
	g.Candidate(r.SHA)
	c.add(61 * time.Minute)
	if rep, _ := g.Sweep(); rep.Deleted != 1 {
		t.Fatalf("应先删：%+v", rep)
	}
	c.add(5 * time.Minute)
	if n, _ := g.Purge(); n != 0 {
		t.Fatalf("窗口内 Purge=%d（要 0）", n)
	}
	// 到期前被引用 ⇒ 救回、Purge 不删。
	if err := s.Ref(r.SHA, "app", "late"); err != nil {
		t.Fatal(err)
	}
	c.add(10 * time.Minute)
	if n, _ := g.Purge(); n != 0 {
		t.Fatalf("被引用后 Purge=%d（要 0）", n)
	}
	if st, _ := s.Stat(r.SHA); !st.Present {
		t.Fatal("引用后应已救回")
	}
}

// 空视图合法（不挂任何件），但 `BuildView(ns, nil)` 的清单 count=0 —— Plan 应拒挂（无可见件 ≠ 完整）。
func TestEmptyViewNotMountable(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	if _, err := f.BuildView("app", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.PlanVisibility([]string{"app"}); err == nil {
		t.Fatal("空视图不该被挂（挂上去等于把空目录当数据面）")
	}
}

// 3a×3d 接缝：经 PublishRef 发布的件，GC 必须看得见引用（清单里的 sha 不许悬空）。
func TestBusRefKeepsBlobFromGC(t *testing.T) {
	s := newStore(t)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	g := newGC(t, s, c)
	bus, err := OpenBus(s.Root)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := s.PutBytes([]byte("published"))
	old := c.now().Add(-48 * time.Hour)
	os.Chtimes(mustPath(t, s, r.SHA), old, old)
	if _, err := bus.PublishRef(s, "app", "feed", BusRecord{SHA: r.SHA}); err != nil {
		t.Fatal(err)
	}
	if err := g.Candidate(r.SHA); err != nil {
		t.Fatal(err)
	}
	c.add(61 * time.Minute)
	rep, err := g.Sweep()
	if err != nil {
		t.Fatal(err)
	}
	if rep.KeptRefs != 1 || rep.Deleted != 0 {
		t.Fatalf("清单引用应挡住 GC：%+v", rep)
	}
	recs, _, _ := bus.Read("app", "feed")
	if len(recs) != 1 {
		t.Fatalf("清单应有一条：%d", len(recs))
	}
	if _, err := s.Open(recs[0].SHA); err != nil {
		t.Fatalf("清单指向的件必须取得到：%v", err)
	}
}
