package blob

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ─────────────────────── 3d · 延迟 GC（六步）───────────────────────
//
// 为什么不用纯引用计数：多进程下没有原子的「+1/-1」，漏减=永久泄漏、错减=永久丢件，
// 而且硬链农场在换根窗口里会让 nlink 短暂变成 3（CAS + 旧视图 + 新视图）——
// 拿 nlink 当唯一真源，就会在窗口里**误判为有人用**（保守，不丢件）或
// 在旧视图删完后**误判为没人用**（激进，丢件）。所以 nlink 只做提示。
//
// 六步（与任务单 3d 逐字对应）：
//
//	① 候选化：只把「够老（NewGrace）」的件写进 gc/candidates，不动盘上字节；
//	② 复核 ≥1h：候选时间到之前，Sweep 一律跳过；
//	③ 锁内复核：持 gc/.lock 重读引用账（RefsSince）＋ nlink；
//	④ 删：**先写意图账（state=moving）+ fsync，再 rename 进 trash** —— 顺序反了，
//	   在两步之间崩溃就是「对象没了、也没有 trash 记录」= 静默丢件；
//	⑤ 期内被引用则救回：trash 里的件在 Rescue 窗口内被 Ref/Open 命中 ⇒ rename 回 CAS；
//	⑥ 新 blob 宽限期：NewGrace 内的件连候选都不进（防「刚发布就被当垃圾」）。
//
// 崩溃面（故障注入见 gc_test.go）：
//   - 候选写完就崩 ⇒ 只是一个候选文件，无副作用；
//   - 意图账写完、rename 前崩 ⇒ 对象还在、trash 无件 ⇒ 下次 Sweep 视为「未删除」清账；
//   - rename 后、更新账前崩 ⇒ trash 有件、账是 moving ⇒ 下次 Sweep 收尾为 trashed；
//   - purge 删件后、删账前崩 ⇒ 账指向不存在的件 ⇒ 下次 Purge 清账（不算丢件）。

// GCOptions —— 三个时间窗（测试注入小时级/秒级时钟）。
type GCOptions struct {
	Recheck  time.Duration // ② 候选复核窗口（缺省 1h）
	Rescue   time.Duration // ⑤ trash 救回窗口（缺省 10m）
	NewGrace time.Duration // ⑥ 新件宽限（缺省 24h）
	Warnf    func(format string, args ...any)
}

// GC —— 一个 CAS 根的回收器。
type GC struct {
	Store *Store
	Opts  GCOptions
	Now   func() time.Time

	// testHook —— 只在包内测试里用：在「意图账已落 / 已 rename」两处插一脚，
	// 用来在两步之间 kill -9（故障注入必须能精确落在窗口里，不能靠掐表碰运气）。
	testHook func(stage string)
}

// DefaultGC —— 生产口径（★ 三个数都是**下界**，只许调大）。
func DefaultGC(s *Store) *GC {
	return &GC{Store: s, Now: time.Now, Opts: GCOptions{
		Recheck: time.Hour, Rescue: 10 * time.Minute, NewGrace: 24 * time.Hour, Warnf: s.Warnf,
	}}
}

func (g *GC) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *GC) opt() GCOptions {
	o := g.Opts
	if o.Recheck <= 0 {
		o.Recheck = time.Hour
	}
	if o.Rescue <= 0 {
		o.Rescue = 10 * time.Minute
	}
	if o.NewGrace <= 0 {
		o.NewGrace = 24 * time.Hour
	}
	return o
}

func (g *GC) warnf(format string, args ...any) {
	if g.Opts.Warnf != nil {
		g.Opts.Warnf(format, args...)
	}
}

func (g *GC) path(parts ...string) string {
	return filepath.Join(append([]string{g.Store.Root}, parts...)...)
}

// Candidate —— ① 候选化。刚落的件（<NewGrace）直接拒：这不是错误，是宽限期。
func (g *GC) Candidate(sha string) error {
	st, err := g.Store.Stat(sha)
	if err != nil {
		return err
	}
	if !st.Present {
		return fmt.Errorf("blob: 候选 %s 不在盘", sha)
	}
	if age := g.now().Sub(st.MTime); age < g.opt().NewGrace {
		return fmt.Errorf("blob: %s 才落盘 %s（宽限 %s）⇒ 不进候选", sha, age.Round(time.Second), g.opt().NewGrace)
	}
	c := candidate{SHA: sha, At: g.now().UnixNano(), Nlink: st.Nlink, Size: st.Size}
	b, _ := json.Marshal(c)
	tmp := g.path("gc", "candidates", sha+".json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, g.path("gc", "candidates", sha+".json"))
}

type candidate struct {
	SHA   string `json:"sha"`
	At    int64  `json:"at"`
	Nlink uint64 `json:"nlink"`
	Size  int64  `json:"size"`
}

type trashMeta struct {
	SHA       string `json:"sha"`
	DeletedAt int64  `json:"deleted_at"`
	State     string `json:"state"` // moving | trashed
}

// GCReport —— 一轮 Sweep 的读数（每一格都是一个判据的落点）。
type GCReport struct {
	Candidates int      `json:"candidates"`
	Young      int      `json:"young"`
	Deleted    int      `json:"deleted"`
	KeptRefs   int      `json:"kept_refs"`
	KeptLinked int      `json:"kept_linked"`
	Rescued    int      `json:"rescued"`
	Purged     int      `json:"purged"`
	TrashKept  int      `json:"trash_kept"`
	Errors     []string `json:"errors,omitempty"`
}

// Sweep —— ②③④ ＋ ⑤⑥ 的收尾（purge 单独一步，便于「期内救回」有时间发生）。
func (g *GC) Sweep() (GCReport, error) {
	var rep GCReport
	lock, err := os.OpenFile(g.path("gc", ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return rep, err
	}
	defer lock.Close()
	if err := flockEx(lock); err != nil {
		return rep, err
	}
	defer funlock(lock)

	o := g.opt()
	// 先把崩溃留下的「moving」意图收尾（rename 是否发生，以盘上事实为准）。
	g.finishMoving(&rep)

	ents, err := os.ReadDir(g.path("gc", "candidates"))
	if err != nil {
		return rep, err
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		p := g.path("gc", "candidates", e.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var c candidate
		if err := json.Unmarshal(b, &c); err != nil {
			_ = os.Remove(p)
			continue
		}
		rep.Candidates++
		if g.now().Sub(time.Unix(0, c.At)) < o.Recheck {
			rep.Young++
			continue
		}
		st, err := g.Store.Stat(c.SHA)
		if err != nil {
			rep.Errors = append(rep.Errors, err.Error())
			continue
		}
		if !st.Present {
			_ = os.Remove(p) // 已经不在了（别处删/救回）⇒ 清候选
			continue
		}
		// ③ 锁内复核之一：引用账。
		n, err := g.Store.RefsSince(c.SHA, time.Unix(0, c.At))
		if err != nil {
			rep.Errors = append(rep.Errors, err.Error())
			continue
		}
		if n > 0 {
			rep.KeptRefs++
			_ = os.Remove(p) // 期内被引用 ⇒ 放弃这一轮（下一轮要重新候选、重新等 1h）
			continue
		}
		// ③ 锁内复核之二：nlink 只做提示（>1 = 还被某个视图挂着，含换根窗口的 3）。
		if st.Nlink > 1 {
			rep.KeptLinked++
			_ = os.Remove(p)
			continue
		}
		// ④ 先写意图、再 rename —— 顺序是崩溃安全的全部。
		m := trashMeta{SHA: c.SHA, DeletedAt: g.now().UnixNano(), State: "moving"}
		mb, _ := json.Marshal(m)
		meta := g.path("trash", c.SHA+".json")
		if err := writeFileSync(meta+".tmp", mb); err != nil {
			rep.Errors = append(rep.Errors, err.Error())
			continue
		}
		if err := os.Rename(meta+".tmp", meta); err != nil {
			rep.Errors = append(rep.Errors, err.Error())
			continue
		}
		if g.testHook != nil {
			g.testHook("intent-written") // ← kill 在这里：对象还在、账是 moving
		}
		obj, _ := g.Store.ObjectPath(c.SHA)
		if err := os.Rename(obj, g.path("trash", c.SHA)); err != nil {
			rep.Errors = append(rep.Errors, err.Error())
			_ = os.Remove(meta)
			continue
		}
		if g.testHook != nil {
			g.testHook("moved") // ← kill 在这里：trash 有件、账还是 moving
		}
		_ = fsyncDir(g.path("trash"))
		m.State = "trashed"
		mb, _ = json.Marshal(m)
		_ = writeFileSync(meta, mb)
		rep.Deleted++
		_ = os.Remove(p)
	}
	// ⑤ 期内救回：trash 里但被引用过 ⇒ 扶回（Ref/Open 也会主动救，这里兜「引用早于删除」的交错）。
	trashEnts, _ := os.ReadDir(g.path("trash"))
	for _, e := range trashEnts {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		sha := strings.TrimSuffix(e.Name(), ".json")
		m, err := readTrashMeta(g.path("trash", e.Name()))
		if err != nil || m.State != "trashed" {
			continue
		}
		n, _ := g.Store.RefsSince(sha, time.Unix(0, m.DeletedAt))
		if n == 0 {
			continue
		}
		if ok, _ := g.Store.rescue(sha, "gc:ref-after-delete"); ok {
			rep.Rescued++
			_ = os.Remove(g.path("trash", e.Name()))
		}
	}
	return rep, nil
}

// finishMoving —— 把「意图账写了但没走完」的件按盘上事实收尾（持锁调用）。
func (g *GC) finishMoving(rep *GCReport) {
	ents, err := os.ReadDir(g.path("trash"))
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		meta := g.path("trash", e.Name())
		m, err := readTrashMeta(meta)
		if err != nil || m.State != "moving" {
			continue
		}
		sha := m.SHA
		obj, _ := g.Store.ObjectPath(sha)
		_, objErr := os.Lstat(obj)
		_, trashErr := os.Lstat(g.path("trash", sha))
		switch {
		case objErr == nil && trashErr != nil:
			// rename 没发生 ⇒ 撤销意图（对象仍在，等于没删）。
			_ = os.Remove(meta)
		case trashErr == nil:
			// rename 已发生 ⇒ 收尾。
			m.State = "trashed"
			b, _ := json.Marshal(m)
			_ = writeFileSync(meta, b)
			rep.Deleted++
		default:
			// 两边都没有：只能是外部动过盘。**不静默**：留账、报错。
			rep.Errors = append(rep.Errors, fmt.Sprintf("trash 意图 %s：对象与 trash 都不在（外部删过？）", sha))
		}
	}
}

// Purge —— ⑤ 窗口到期后清 trash。到期前一件都不删。
func (g *GC) Purge() (int, error) {
	lock, err := os.OpenFile(g.path("gc", ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return 0, err
	}
	defer lock.Close()
	if err := flockEx(lock); err != nil {
		return 0, err
	}
	defer funlock(lock)

	n := 0
	ents, err := os.ReadDir(g.path("trash"))
	if err != nil {
		return 0, err
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		meta := g.path("trash", e.Name())
		m, err := readTrashMeta(meta)
		if err != nil || m.State != "trashed" {
			continue
		}
		if g.now().Sub(time.Unix(0, m.DeletedAt)) < g.opt().Rescue {
			continue
		}
		// 到期前最后再核一次引用（防「刚被引用、救回还没发生」）。
		if refs, _ := g.Store.RefsSince(m.SHA, time.Unix(0, m.DeletedAt)); refs > 0 {
			if ok, _ := g.Store.rescue(m.SHA, "purge:last-check"); ok {
				_ = os.Remove(meta)
			}
			continue
		}
		if err := os.Remove(g.path("trash", m.SHA)); err != nil && !errors.Is(err, os.ErrNotExist) {
			continue
		}
		_ = os.Remove(meta)
		n++
	}
	return n, nil
}

// rescue —— trash → CAS（持 GC 锁的调用方要小心：本函数自己不加锁，靠 rename 的原子性；
// 两边同时 rename 只会有一边成功，另一边拿到 ENOENT 后按「已被救」处理）。
func (s *Store) rescue(sha, reason string) (bool, error) {
	if !shaRe.MatchString(sha) {
		return false, ErrBadSHA
	}
	obj, err := s.ObjectPath(sha)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(obj); err == nil {
		return false, nil
	}
	trash := filepath.Join(s.Root, "trash", sha)
	if _, err := os.Lstat(trash); err != nil {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(obj), 0o755); err != nil {
		return false, err
	}
	if err := os.Rename(trash, obj); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil // 另一端先救走了
		}
		return false, err
	}
	_ = fsyncDir(filepath.Dir(obj))
	_ = os.Remove(filepath.Join(s.Root, "trash", sha+".json"))
	line := fmt.Sprintf(`{"ts":%d,"sha":%q,"reason":%q}`+"\n", s.now().UnixNano(), sha, reason)
	f, ferr := os.OpenFile(filepath.Join(s.Root, "gc", "rescued.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if ferr == nil {
		_, _ = f.WriteString(line)
		_ = f.Sync()
		_ = f.Close()
	}
	return true, nil
}

// Rescues —— 读救回账（判据/审计用）。
func (s *Store) Rescues() (int, error) {
	b, err := os.ReadFile(filepath.Join(s.Root, "gc", "rescued.log"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	return strings.Count(string(b), "\n"), nil
}

func readTrashMeta(p string) (trashMeta, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return trashMeta{}, err
	}
	var m trashMeta
	err = json.Unmarshal(b, &m)
	return m, err
}

func writeFileSync(p string, b []byte) error {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
