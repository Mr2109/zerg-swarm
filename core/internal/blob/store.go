package blob

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// 布局（全部相对 Store.Root）：
//
//	objects/sha256/<aa>/<bbbb…>   CAS 对象（0444 · 只读 · 名字 = 内容 sha256）
//	tmp/                          Put 的半成品（同一卷 ⇒ rename 原子）
//	refs/<sha>.log                引用账（append-only；GC 复核读它）
//	trash/<sha> + <sha>.json      GC 移出的对象与意图账
//	gc/candidates/<sha>.json      GC 候选
//	bus/<ns>/<topic>.log          跨茧清单（只放 sha，不放字节）
var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ErrBadSHA —— 名字不是 64 位小写 hex：一律拒，不去猜大小写。
var ErrBadSHA = errors.New("blob: sha256 名字非法（要 64 位小写 hex）")

// Store —— 一个 CAS 根。并发安全由文件系统原语（O_EXCL / rename）保证，不靠进程内锁：
// 茧是**多进程**的，进程内 mutex 对另一个 `zerg` 进程不成立。
type Store struct {
	Root  string
	Now   func() time.Time
	Warnf func(format string, args ...any)
}

// Open —— 建布局（幂等）。
func Open(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("blob: 根不能为空")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	s := &Store{Root: abs, Now: time.Now}
	for _, d := range []string{"objects/sha256", "tmp", "refs", "trash", "gc/candidates", "bus"} {
		if err := os.MkdirAll(filepath.Join(abs, d), 0o755); err != nil {
			return nil, fmt.Errorf("blob: 建布局 %s：%w", d, err)
		}
	}
	return s, nil
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) warnf(format string, args ...any) {
	if s.Warnf != nil {
		s.Warnf(format, args...)
	}
}

// ObjectPath —— sha ⇒ 宿主绝对路径。★ 这个返回值**只许宿主侧用**：它一旦进了沙箱
// （env / 契约 / 日志回显给应用），3b 的「永不直读宿主 CAS」就破了。
func (s *Store) ObjectPath(sha string) (string, error) {
	if !shaRe.MatchString(sha) {
		return "", ErrBadSHA
	}
	return filepath.Join(s.Root, "objects", "sha256", sha[:2], sha[2:]), nil
}

// PutResult —— 一次写入的读数（Deduped=true 表示内容已在盘，未新增块）。
type PutResult struct {
	SHA     string `json:"sha"`
	Bytes   int64  `json:"bytes"`
	Deduped bool   `json:"deduped"`
}

// Put —— 流式写入 CAS：tmp + fsync + rename（件级原子）。
//
// limit ≤0 表示不限；超过 limit 直接失败（不落半件）。
func (s *Store) Put(r io.Reader, limit int64) (PutResult, error) {
	tmp, err := os.CreateTemp(filepath.Join(s.Root, "tmp"), "put-*")
	if err != nil {
		return PutResult{}, err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	h := sha256.New()
	var n int64
	if limit > 0 {
		// 多读 1 字节就能判「超了」，不必读完整条流。
		n, err = io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, limit+1))
		if err == nil && n > limit {
			cleanup()
			return PutResult{}, fmt.Errorf("blob: 超过上限 %d 字节 ⇒ 拒收（不落半件）", limit)
		}
	} else {
		n, err = io.Copy(io.MultiWriter(tmp, h), r)
	}
	if err != nil {
		cleanup()
		return PutResult{}, err
	}
	if err := tmp.Sync(); err != nil { // 数据先落盘，再让名字可见
		cleanup()
		return PutResult{}, err
	}
	if err := tmp.Chmod(0o444); err != nil {
		cleanup()
		return PutResult{}, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return PutResult{}, err
	}
	sha := hex.EncodeToString(h.Sum(nil))
	final, err := s.ObjectPath(sha)
	if err != nil {
		os.Remove(tmpName)
		return PutResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		os.Remove(tmpName)
		return PutResult{}, err
	}
	if fi, err := os.Lstat(final); err == nil {
		if !fi.Mode().IsRegular() {
			os.Remove(tmpName)
			// 同名但不是普通文件（symlink/目录/设备）⇒ 拒收：CAS 里出现第二种东西，
			// 后面每一次「按 sha 取字节」都要先猜它是什么。
			return PutResult{}, fmt.Errorf("blob: 目标 %s 已在盘但不是普通文件（拒收）", sha)
		}
		os.Remove(tmpName) // 同一内容已在盘 ⇒ 不新增 inode/块
		return PutResult{SHA: sha, Bytes: n, Deduped: true}, nil
	}
	if err := os.Rename(tmpName, final); err != nil {
		os.Remove(tmpName)
		return PutResult{}, err
	}
	if err := fsyncDir(filepath.Dir(final)); err != nil {
		return PutResult{SHA: sha, Bytes: n}, err
	}
	return PutResult{SHA: sha, Bytes: n}, nil
}

// PutBytes —— 小件便捷口。
func (s *Store) PutBytes(b []byte) (PutResult, error) {
	return s.Put(strings.NewReader(string(b)), 0)
}

// Stat —— 现读一件的宿主事实（GC 的 nlink 提示也走这里）。
type Stat struct {
	SHA     string    `json:"sha"`
	Size    int64     `json:"size"`
	MTime   time.Time `json:"mtime"`
	Nlink   uint64    `json:"nlink"`
	Present bool      `json:"present"`
}

func (s *Store) Stat(sha string) (Stat, error) {
	p, err := s.ObjectPath(sha)
	if err != nil {
		return Stat{}, err
	}
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Stat{SHA: sha}, nil
		}
		return Stat{}, err
	}
	if !fi.Mode().IsRegular() {
		// CAS 里只许普通文件（防 symlink 投毒：0h 的同一口径，这里只做读侧兜底）。
		return Stat{}, fmt.Errorf("blob: %s 不是普通文件（拒读）", sha)
	}
	nl, _ := nlinkOf(p)
	return Stat{SHA: sha, Size: fi.Size(), MTime: fi.ModTime(), Nlink: nl, Present: true}, nil
}

// Open —— 按 sha 打开（只读）。对象在 trash 里 ⇒ 先救回（GC 与服务并发时的兜底）。
func (s *Store) Open(sha string) (*os.File, error) {
	p, err := s.ObjectPath(sha)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err == nil {
		return f, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if ok, rerr := s.rescue(sha, "open"); rerr == nil && ok {
		return os.Open(p)
	}
	return nil, fmt.Errorf("blob: 没有 %s（且不在 trash 里）", sha)
}

// Ref —— 记一次引用（append-only 账），并在对象已被移入 trash 时**救回**。
//
// ★ 为什么不是引用计数：计数一旦漏减就永久泄漏、错减就永久丢件，且多进程下没有
// 一个「原子的 +1 与 -1」可言（硬链的 nlink 是内核给的，但它只覆盖「视图里挂着」
// 这一种引用，覆盖不到 bus 清单里的待用引用）。账本可重放、可审计，代价是 GC 要扫。
func (s *Store) Ref(sha, ns, reason string) error {
	if !shaRe.MatchString(sha) {
		return ErrBadSHA
	}
	f, err := os.OpenFile(filepath.Join(s.Root, "refs", sha+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := flockEx(f); err != nil {
		return err
	}
	defer funlock(f)
	line := fmt.Sprintf(`{"ts":%d,"ns":%q,"reason":%q}`+"\n", s.now().UnixNano(), ns, reason)
	if _, err := f.WriteString(line); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if _, err := s.rescue(sha, "ref:"+ns); err != nil {
		return err
	}
	// 记账之后对象必须真的在：可能在「Ref 写账」与「Purge 检查」之间被清 trash。
	// 这时不能装作记上了 —— 调用方（清单发布/视图重建）要拿到错并重放 Put。
	if _, err := os.Lstat(filepath.Join(s.Root, "objects", "sha256", sha[:2], sha[2:])); err != nil {
		return fmt.Errorf("blob: 引用 %s 记账后对象仍不在（刚被 GC 清掉？先重新 Put 再 Ref）：%w", sha, err)
	}
	return nil
}

// RefsSince —— 读出某件在 since 之后的引用条数（GC 锁内复核用）。
func (s *Store) RefsSince(sha string, since time.Time) (int, error) {
	b, err := os.ReadFile(filepath.Join(s.Root, "refs", sha+".log"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec struct {
			TS int64 `json:"ts"`
		}
		if _, err := fmt.Sscanf(line, `{"ts":%d,`, &rec.TS); err != nil {
			continue
		}
		if rec.TS >= since.UnixNano() {
			n++
		}
	}
	return n, nil
}
