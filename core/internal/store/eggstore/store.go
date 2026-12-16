package eggstore

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// Store 卵库（名册 ＋ 引用图 ＋ 审计流水 ＋ df 采样器）—— 本包唯一的入口对象。
type Store struct {
	// Root 卵库根目录（df 读数的取证卷）。
	//
	// ★ #93 修：`Open` 落进来的恒是**已解析的真路径**（`/var/folders/…` → `/private/var/folders/…`）——
	// 根是**调用方声明的边界**，把根这一截的链解析掉，之后所有由 `s.Root` 拼出来的路径都在
	// 「根边界之下不含链」的干净面上（见 safefs.go 的「根边界」）。✗ 这不是防护本身：
	// 防护是逐分量 `openat(O_NOFOLLOW)`，解析根只是让**库根落在用户自己的链下**时也不误拒。
	Root   string
	Roster *Roster
	Refs   *RefGraph
	Log    *AuditLog
	// Sampler df 探针（nil ⇒ StatfsAvailable）。注入它是为了让负控确定性可造。
	Sampler FreedSampler
	// Waterline 水线（nil ⇒ DefaultWaterline）。★ 注入它是为了能在**真盘读数**上
	// 把「到水线 ⇒ 拒孵」那一态真跑出来（本机盘面 × 注入阈值），✗ 不去真填满盘。
	Waterline *Waterline
	// Now 时钟（nil ⇒ time.Now）。测试与审计对拍用。
	Now func() time.Time
}

// Open 打开卵库：<root>/egg-roster.json · <root>/egg-refs.json ·
// <root>/egg-lifecycle-audit.jsonl（件都不存在 ⇒ 空库，✗ 不报错）。
func Open(root string) (*Store, error) {
	real, err := canonicalRoot(root)
	if err != nil {
		return nil, err
	}
	roster, err := OpenRoster(filepath.Join(real, RosterFileName))
	if err != nil {
		return nil, err
	}
	refs := NewRefGraph(filepath.Join(real, RefGraphName))
	if err := refs.Load(); err != nil {
		return nil, err
	}
	return &Store{
		Root:   real,
		Roster: roster,
		Refs:   refs,
		Log:    NewAuditLog(filepath.Join(real, AuditFileName)),
	}, nil
}

// canonicalRoot 把卵库根解析成**真路径**（根是调用方声明的边界 ⇒ 这一截的链可以解析）。
//
// 根还不存在时（空库/首次落地），解析**最近的已存在祖先**再把未建的剩余段拼回去 ——
// ★ 这只在「根」这一截上做，**绝不会**在根之内做（错路②正是在根之内解析，才把
// `root/eggs → 库外` 放跑了）。
func canonicalRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("eggstore: 卵库根是空串 ⇒ 拒（✗ 不许拿 cwd 当库根）")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("eggstore: 解析卵库根失败（%s）：%w", abs, err)
	}
	dir, rest := abs, ""
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return abs, nil
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest), nil
		}
	}
}

// SetState 改态 ＋ 落审计（**两件事必须一起成功**：审计写不进 ⇒ 这次变更不算数）。
func (s *Store) SetState(name string, to Lifecycle, by, reason string) (Egg, Egg, error) {
	refs := s.Refs.Count(name)
	before, after, err := s.Roster.SetState(name, to, refs, s.now())
	if err != nil {
		return Egg{}, Egg{}, err
	}
	if err := s.Log.Append(ChangeRecord{
		Egg: name, From: before.State, To: after.State, At: s.now(),
		By: by, Reason: reason, Refs: refs, SHA256: after.SHA256,
	}); err != nil {
		return before, after, err
	}
	return before, after, nil
}

// MarkBroken 内容不符 ⇒ 置 broken（只可删或重取）。
func (s *Store) MarkBroken(name, why string) error {
	_, _, err := s.SetState(name, StateBroken, "verify", why)
	return err
}

// Register 把一枚**已校验完工**的卵登记进名册（★ 半成品不许走这条路）。
//
// 不变量：进册的卵 ⇒ 完工标记 true 且块数 > 0；否则拒（✗ 不让半成品混进名册）。
func (s *Store) Register(e Egg) error {
	if !e.Complete || e.Blocks <= 0 {
		return &RefuseError{Egg: e.Name, State: e.State,
			Reason: "半成品不入名册（完工标记未置位 / 块数为 0）—— 落地走 LandFile，校验全过才登记"}
	}
	if _, ok := s.Roster.Get(e.Name); ok {
		return &RefuseError{Egg: e.Name, Reason: "名册里已有同名卵（✗ 不静默覆盖）"}
	}
	if err := s.Roster.Upsert(e); err != nil {
		return err
	}
	return s.Log.Append(ChangeRecord{
		Egg: e.Name, From: "", To: e.State, At: s.now(), By: "landing",
		Reason: "落地校验全过后登记（完工标记 true）", Refs: 0, SHA256: e.SHA256,
	})
}
