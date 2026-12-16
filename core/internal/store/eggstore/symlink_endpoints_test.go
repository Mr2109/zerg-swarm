package eggstore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// ─────────── #93 判据：CAS 写端点的 symlink 夹具（表驱动 · 端点清单从代码现读）───────────
//
// 威胁模型（一句话）：**攻击者能在卵库里预置符号链接**（卵库根被换成链 / 展开目录是链 /
// `<dst>.part` 是链 / 名册 / 引用格 / 审计件是链）⇒ 任何「跟着链走」的写/删都会穿出卵库。
//
// 判据（三条，各自能独立变红）：
//   A. `TestCASWriteEndpointCoverage`：现读源码得到的写端点集合 **==** 夹具表里的集合
//      ⇒ 新增写端点没补夹具 ⇒ 红（✗ 不许静默漏盖）。
//   B. `TestCASWriteEndpointsNoSymlinkEscape`：每个端点在夹具下跑一遍，**库外全树指纹必须不变**
//      （内容 / 件名 / 件数都不许变）；且每个格必须**真走到写面**（要么成功、要么被
//      `ErrSymlinkRefused` 拦下）⇒ 被别的层提前拒掉的空格子也算红（防「空转假覆盖」）。
//   C. `TestSymlinkGuardIsLoadBearing`（负控 · 进程内）：把 `noFollowAny` 置 0 ⇒ 同一个夹具
//      必须**当场写穿**。★ 官方负控是改 `safefs_darwin.go` 里那一行后整包重跑（见 out/负控.txt），
//      本格是同一件事的进程内版，保证「判据依赖那个标志」这件事本身也有判据。

// casCase 一格夹具：一个端点 ＋ 一种预置链的形态。
type casCase struct {
	Endpoint string // 必须与现读清单里的名字**逐字相同**（`Store.Expand` / `LandFile` …）
	Shape    string // 链的形态（人面读：链预置在哪一层）
	Layer    string // 期望的拦截层（人面读；✗ 不参与断言 —— 拦截层写错的代价是解释失真，不是漏洞）
	Run      func(t *testing.T, sb *symSandbox) error
}

// ─────────────────────────────── 夹具沙箱 ───────────────────────────────

type symSandbox struct {
	t       *testing.T
	root    string // 卵库根（攻击面：库内可预置链）
	outside string // 库外（受害者：任何变化都算「穿出去了」）
	// before 夹具**预置完之后**的库外基线（★ 必须在 arm() 之后取：预置本身会造库外目录 / 受害者件，
	// 拿「预置前」当基线会把夹具自己的布置读成「写穿」—— 这正是本格第一次跑出来的假红）。
	before map[string]string
}

func newSymSandbox(t *testing.T) *symSandbox {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("解开临时目录里的链失败（macOS 的 /var 就是链）：%v", err)
	}
	sb := &symSandbox{t: t, root: filepath.Join(base, "casroot"), outside: filepath.Join(base, "outside")}
	for _, d := range []string{sb.root, sb.outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("建夹具目录失败：%v", err)
		}
	}
	sb.before = sb.fingerprint()
	return sb
}

// arm 重取库外基线（★ 每个夹具在**预置完、调端点前**调它）。
func (sb *symSandbox) arm() { sb.before = sb.fingerprint() }

// seed 在**库外**造一个受害者件，返回它的路径。
func (sb *symSandbox) seed(name, content string) string {
	sb.t.Helper()
	p := filepath.Join(sb.outside, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		sb.t.Fatalf("造库外受害者件失败：%v", err)
	}
	return p
}

// link 在**库内**造一条链（父目录先真建）。
func (sb *symSandbox) link(linkPath, target string) {
	sb.t.Helper()
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		sb.t.Fatalf("建链的父目录失败：%v", err)
	}
	if err := os.Symlink(target, linkPath); err != nil {
		sb.t.Fatalf("造链失败（%s → %s）：%v", linkPath, target, err)
	}
}

// fingerprint 库外**全树**指纹（相对路径 → 类型+大小+内容 sha），用来判「库外有没有被动过」。
func (sb *symSandbox) fingerprint() map[string]string {
	sb.t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(sb.outside, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(sb.outside, p)
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[rel] = "dir"
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			out[rel] = "symlink"
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[rel] = fmt.Sprintf("file:%d:%s", len(b), hex.EncodeToString(sum[:8]))
		return nil
	})
	if err != nil {
		sb.t.Fatalf("取库外指纹失败：%v", err)
	}
	return out
}

// diff 两枚指纹的差异（空串 = 没变）。
func diffFingerprint(before, after map[string]string) string {
	var lines []string
	for k, v := range after {
		old, ok := before[k]
		switch {
		case !ok:
			lines = append(lines, fmt.Sprintf("库外**多出** %s（%s）", k, v))
		case old != v:
			lines = append(lines, fmt.Sprintf("库外**被改** %s（%s → %s）", k, old, v))
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			lines = append(lines, fmt.Sprintf("库外**被删** %s", k))
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, " · ")
}

// ─────────────────────────────── 夹具表 ───────────────────────────────

// casCases 写端点的 symlink 夹具表。★ 每个端点的**至少一格**是「真能写穿」的形态。
func casCases() []casCase {
	return []casCase{
		{
			Endpoint: "LandFile", Shape: "临时件名 `<dst>.part` 预置成链 → 库外件",
			Layer: "openWriteNoFollow（`openat2/O_NOFOLLOW_ANY`）+ removeNoFollow",
			Run: func(t *testing.T, sb *symSandbox) error {
				victim := sb.seed("victim.bin", "ORIGINAL")
				dst := filepath.Join(sb.root, "eggs", "out.egg")
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					t.Fatalf("建落点目录失败：%v", err)
				}
				sb.link(TmpNameFor(dst), victim)
				sb.arm()
				_, err := LandFile(dst, strings.NewReader("PWNED-CONTENT"), LandOptions{})
				return err
			},
		},
		{
			Endpoint: "LandFile", Shape: "落点目录是链（`root/eggs` → 库外目录）",
			Layer: "mkdirAllNoFollow（逐分量 fd 相对）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "eggsdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "eggs"), outDir)
				sb.arm()
				_, err := LandFile(filepath.Join(sb.root, "eggs", "out.egg"), strings.NewReader("PWNED-CONTENT"), LandOptions{})
				return err
			},
		},
		{
			Endpoint: "WriteDoneMarker", Shape: "展开目录是链 → 库外目录",
			Layer: "mkdirAllNoFollow + createTempNoFollow + renameNoFollow",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "expdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "exp"), outDir)
				sb.arm()
				return WriteDoneMarker(filepath.Join(sb.root, "exp"), DoneMarker{SHA256: "aa", Blocks: 1})
			},
		},
		{
			Endpoint: "WriteDoneMarker", Shape: "标记件本身是链（末段）",
			Layer: "rename 语义（换掉链本身，不写目标）+ createTempNoFollow",
			Run: func(t *testing.T, sb *symSandbox) error {
				victim := sb.seed("marker.json", "ORIGINAL")
				dir := filepath.Join(sb.root, "exp2")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(DoneMarkerPath(dir), victim)
				sb.arm()
				return WriteDoneMarker(dir, DoneMarker{SHA256: "aa", Blocks: 1})
			},
		},
		{
			Endpoint: "AuditLog.Append", Shape: "审计件是链 → 库外件（`O_APPEND`）",
			Layer: "openWriteNoFollow（`O_APPEND` 也走不跟随）",
			Run: func(t *testing.T, sb *symSandbox) error {
				victim := sb.seed("victim.log", "ORIGINAL\n")
				p := filepath.Join(sb.root, "audit.jsonl")
				sb.link(p, victim)
				sb.arm()
				return NewAuditLog(p).Append(ChangeRecord{Egg: "e1", To: StateLanded, At: time.Now()})
			},
		},
		{
			Endpoint: "Roster.Upsert", Shape: "名册所在目录是链 → 库外目录",
			Layer: "mkdirAllNoFollow + createTempNoFollow",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "rosterdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "rd"), outDir)
				r := &Roster{path: filepath.Join(sb.root, "rd", RosterFileName), eggs: map[string]*Egg{}}
				sb.arm()
				return r.Upsert(casEgg("e1", StateLanded))
			},
		},
		{
			Endpoint: "Roster.SetState", Shape: "名册所在目录是链",
			Layer: "mkdirAllNoFollow（写面同 Roster.Upsert）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "rosterdir2")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "rd2"), outDir)
				e := casEgg("e1", StateIdle)
				r := &Roster{path: filepath.Join(sb.root, "rd2", RosterFileName), eggs: map[string]*Egg{"e1": &e}}
				sb.arm()
				_, _, err := r.SetState("e1", StateReclaimable, 0, time.Now())
				return err
			},
		},
		{
			Endpoint: "Roster.SetComplete", Shape: "名册所在目录是链",
			Layer: "mkdirAllNoFollow（写面同 Roster.Upsert）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "rosterdir3")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "rd3"), outDir)
				e := casEgg("e1", StateLanded)
				r := &Roster{path: filepath.Join(sb.root, "rd3", RosterFileName), eggs: map[string]*Egg{"e1": &e}}
				sb.arm()
				_, err := r.SetComplete("e1", true, 3, time.Now())
				return err
			},
		},
		{
			Endpoint: "Roster.Remove", Shape: "名册所在目录是链",
			Layer: "mkdirAllNoFollow（写面同 Roster.Upsert）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "rosterdir4")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "rd4"), outDir)
				e := casEgg("e1", StateLanded)
				r := &Roster{path: filepath.Join(sb.root, "rd4", RosterFileName), eggs: map[string]*Egg{"e1": &e}}
				sb.arm()
				return r.Remove("e1")
			},
		},
		{
			Endpoint: "RefGraph.Save", Shape: "引用格所在目录是链",
			Layer: "mkdirAllNoFollow + createTempNoFollow",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "refsdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "rf"), outDir)
				g := NewRefGraph(filepath.Join(sb.root, "rf", RefGraphName))
				g.m["e1"] = map[string]RefKind{"ref1": RefExpansion}
				sb.arm()
				return g.Save()
			},
		},
		{
			Endpoint: "Store.Register", Shape: "名册 / 审计目录是链",
			Layer: "mkdirAllNoFollow（经 Roster.Upsert 与 AuditLog.Append）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "regdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "rg"), outDir)
				st := &Store{Root: sb.root,
					Roster: &Roster{path: filepath.Join(sb.root, "rg", RosterFileName), eggs: map[string]*Egg{}},
					Refs:   NewRefGraph(filepath.Join(sb.root, "rg", RefGraphName)),
					Log:    NewAuditLog(filepath.Join(sb.root, "rg", AuditFileName))}
				sb.arm()
				return st.Register(casEgg("e1", StateLanded))
			},
		},
		{
			Endpoint: "Store.SetState", Shape: "名册所在目录是链",
			Layer: "mkdirAllNoFollow（经 Roster.SetState）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "ssdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "ss"), outDir)
				st := casStore(sb, "ss", casEgg("e1", StateIdle))
				sb.arm()
				_, _, err := st.SetState("e1", StateReclaimable, "test", "")
				return err
			},
		},
		{
			Endpoint: "Store.MarkBroken", Shape: "名册所在目录是链",
			Layer: "mkdirAllNoFollow（经 Roster.SetState）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "mbdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "mb"), outDir)
				st := casStore(sb, "mb", casEgg("e1", StateIdle))
				sb.arm()
				return st.MarkBroken("e1", "test")
			},
		},
		{
			Endpoint: "Store.Expand", Shape: "展开落点目录是链 → 库外目录（`clonefile` 直接建件）",
			Layer: "guardWriteTarget + mkdirAllNoFollow",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "expanddir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				src := filepath.Join(sb.root, "src.egg")
				if err := os.WriteFile(src, []byte("EGG-BYTES"), 0o644); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "xp"), outDir)
				st := casStore(sb, "x", casEgg2("e1", StateVerified, src))
				sb.arm()
				_, err := st.Expand("e1", "ref1", filepath.Join(sb.root, "xp", "out.bin"), RefExpansion, CowOptions{})
				return err
			},
		},
		{
			Endpoint: "CloneWholeFile", Shape: "落点目录是链 → 库外目录",
			Layer: "guardWriteTarget（clonefile / FICLONE 的目标语义不在 openat 面上）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "cwdst")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				src := filepath.Join(sb.root, "src2.egg")
				if err := os.WriteFile(src, []byte("EGG-BYTES"), 0o644); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "cf"), outDir)
				sb.arm()
				_, err := CloneWholeFile(filepath.Join(sb.root, "cf", "out.bin"), src, CowOptions{})
				return err
			},
		},
		{
			Endpoint: "CloneWholeFile", Shape: "落点末段是链 → 库外件",
			Layer: "guardWriteTarget（末段 Lstat 判型）",
			Run: func(t *testing.T, sb *symSandbox) error {
				victim := sb.seed("victim.bin", "ORIGINAL")
				src := filepath.Join(sb.root, "src3.egg")
				if err := os.WriteFile(src, []byte("EGG-BYTES"), 0o644); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "out3.bin"), victim)
				sb.arm()
				_, err := CloneWholeFile(filepath.Join(sb.root, "out3.bin"), src, CowOptions{})
				return err
			},
		},
		{
			Endpoint: "CloneSegment", Shape: "落点目录是链 → 库外目录",
			Layer: "guardWriteTarget + openWriteNoFollow（末档 io.Copy）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "csdst")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				src := filepath.Join(sb.root, "src4.egg")
				if err := os.WriteFile(src, []byte("EGG-BYTES"), 0o644); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "cs"), outDir)
				sb.arm()
				_, err := CloneSegment(filepath.Join(sb.root, "cs", "out.bin"), src, ByteRange{Offset: 0, Length: 4}, CowOptions{})
				return err
			},
		},
		{
			Endpoint: "HardlinkShare", Shape: "硬链落点目录是链 → 库外目录",
			Layer: "guardWriteTarget + linkNoFollow（`link(2)` 会在链指向处落新名字）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "hldst")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				src := filepath.Join(sb.root, "src5.bin")
				if err := os.WriteFile(src, []byte("SHARED"), 0o644); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "hl"), outDir)
				sb.arm()
				return HardlinkShare(filepath.Join(sb.root, "hl", "link.bin"), src)
			},
		},
		{
			Endpoint: "ProbeHardlinkImmutability", Shape: "探针目录是链 → 库外目录",
			Layer: "mkdirAllNoFollow + guardWriteTarget + openWriteNoFollow",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "probedir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "pb"), outDir)
				sb.arm()
				_, err := ProbeHardlinkImmutability(filepath.Join(sb.root, "pb"), []byte("PAYLOAD"))
				return err
			},
		},
		{
			Endpoint: "Store.ReleaseExpansion", Shape: "副本件所在目录是链 → 库外件",
			Layer: "removeNoFollow（`unlinkat` 相对 fd；末段是链只删链本身）",
			Run: func(t *testing.T, sb *symSandbox) error {
				sb.seed("child.bin", "ORIGINAL")
				outDir := filepath.Join(sb.outside, "reldir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				if err := os.WriteFile(filepath.Join(outDir, "child.bin"), []byte("ORIGINAL"), 0o644); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "rl"), outDir)
				st := casStore(sb, "rl", casEgg("e1", StateLanded))
				sb.arm()
				_, err := st.ReleaseExpansion("e1", "ref1", filepath.Join(sb.root, "rl", "child.bin"))
				return err
			},
		},
		{
			Endpoint: "Store.GC", Shape: "卵件路径的目录是链 → 库外件（真删）",
			Layer: "removeNoFollow（`unlinkat` 相对 fd）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "gcdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				if err := os.WriteFile(filepath.Join(outDir, "egg.bin"), []byte("ORIGINAL"), 0o644); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "gc"), outDir)
				e := casEgg2("e1", StateReclaimable, filepath.Join(sb.root, "gc", "egg.bin"))
				st := casStore(sb, "g", e)
				sb.arm()
				_, err := st.GC(false)
				return err
			},
		},
		{
			Endpoint: "Store.DeleteIfZero", Shape: "卵件路径的目录是链 → 库外件（真删）",
			Layer: "removeNoFollow（经 Store.GC）",
			Run: func(t *testing.T, sb *symSandbox) error {
				outDir := filepath.Join(sb.outside, "dzdir")
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("%v", err)
				}
				if err := os.WriteFile(filepath.Join(outDir, "egg.bin"), []byte("ORIGINAL"), 0o644); err != nil {
					t.Fatalf("%v", err)
				}
				sb.link(filepath.Join(sb.root, "dz"), outDir)
				e := casEgg2("e1", StateReclaimable, filepath.Join(sb.root, "dz", "egg.bin"))
				st := casStore(sb, "d", e)
				sb.arm()
				_, err := st.DeleteIfZero("e1")
				return err
			},
		},
	}
}

// casEndpointExclusions 不按 CAS 写端点对待的导出符号（**每条必须给理由**）。
//
// 只收「自检口」这一族：它们自己 `os.MkdirTemp` 造目录、**不吃调用方给的路径** ⇒
// 没有「预置链」的攻击面。★ 新加名字必须同时给出理由，否则 Coverage 判定过期。
var casEndpointExclusions = map[string]string{
	"SelfTest":        "自检口：自建临时目录，不吃调用方路径",
	"SelfTestSummary": "自检口的摘要口（转发 SelfTest）",
	"SelfCases":       "自检格清单构造器（格内各自 MkdirTemp）",
	"CowSelfCases":    "自检格清单构造器（格内各自 MkdirTemp）",
}

// casEgg 造一枚名字册行（不含路径）。
func casEgg(name string, state Lifecycle) Egg {
	return Egg{Name: name, SHA256: "aa11", State: state, Bytes: 9, Complete: true, Blocks: 1}
}

// casEgg2 同上但带卵件路径。
func casEgg2(name string, state Lifecycle, path string) Egg {
	e := casEgg(name, state)
	e.Path = path
	return e
}

// casStore 造一个「名册子目录被命名成 sub」的库（名册 / 引用格 / 审计都在该子目录）。
func casStore(sb *symSandbox, sub string, eggs ...Egg) *Store {
	dir := filepath.Join(sb.root, sub)
	r := &Roster{path: filepath.Join(dir, RosterFileName), eggs: map[string]*Egg{}}
	for _, e := range eggs {
		cp := e
		r.eggs[e.Name] = &cp
	}
	return &Store{Root: sb.root, Roster: r,
		Refs: NewRefGraph(filepath.Join(dir, RefGraphName)),
		Log:  NewAuditLog(filepath.Join(dir, AuditFileName))}
}

// ─────────────────────────────── 判据 A：覆盖 ───────────────────────────────

func TestCASWriteEndpointCoverage(t *testing.T) {
	discovered := discoverCASWriteEndpoints(t)
	covered := map[string]int{}
	for _, c := range casCases() {
		covered[c.Endpoint]++
	}
	known := map[string]bool{}
	for _, e := range discovered {
		known[e.Name] = true
		if covered[e.Name] == 0 {
			if why, ok := casEndpointExclusions[e.Name]; ok {
				t.Logf("排除：%s（%s）", e.Name, why)
				continue
			}
			t.Errorf("写端点 %s（直接写面：%s）**没有** symlink 夹具 —— 现读清单里有它，夹具表里没有",
				e.Name, strings.Join(e.Sinks, ","))
		}
	}
	for name := range covered {
		if !known[name] {
			t.Errorf("夹具表里的 %s 在现读清单里**不存在**（端点改名 / 已删 ⇒ 表过期）", name)
		}
	}
	for name := range casEndpointExclusions {
		if !known[name] {
			t.Errorf("排除名单里的 %s 在现读清单里不存在 ⇒ 过期条目（✗ 不许拿排除名单兜旧账）", name)
		}
	}
	t.Logf("现读写端点 %d 个 · 夹具覆盖 %d 个端点 / %d 格 · 排除 %d 个（皆自检口）",
		len(discovered), len(covered), len(casCases()), len(casEndpointExclusions))
}

// ───────────────────── 判据 B：每个端点都穿不出库外 ─────────────────────

func TestCASWriteEndpointsNoSymlinkEscape(t *testing.T) {
	if len(casCases()) == 0 {
		t.Fatal("夹具表为空 —— 空转假覆盖")
	}
	for _, c := range casCases() {
		c := c
		t.Run(c.Endpoint+"/"+c.Shape, func(t *testing.T) {
			sb := newSymSandbox(t)
			err := c.Run(t, sb)
			after := sb.fingerprint()
			if d := diffFingerprint(sb.before, after); d != "" {
				t.Fatalf("★ 写穿出库（%s）：%s（err=%v）", c.Shape, d, err)
			}
			// ★ 防「空转」：端点在夹具下必须**真走到写面** —— 要么写了、要么被链接闸拦下；
			// 被别的层提前拒（形状闸 / 同卷闸 / 名册闸）说明这格什么都没验。
			if err != nil && !errors.Is(err, ErrSymlinkRefused) {
				t.Fatalf("这格没走到写面（被别的层提前拒：%v）⇒ 断言不成立（夹具要改，不是判据要放宽）", err)
			}
			if err == nil {
				t.Logf("端点自行拦下（无需链接闸）· 期望拦截层：%s", c.Layer)
			}
		})
	}
}

// ─────────────── 判据 C：负控 —— 把「不跟随」拿掉必须当场写穿 ───────────────

func TestSymlinkGuardIsLoadBearing(t *testing.T) {
	if noFollowAny == 0 {
		t.Skip("本构建的 noFollowAny 已是 0（官方负控构建）—— 判据 B 必红，本格无意义")
	}
	orig := noFollowAny
	noFollowAny = 0
	defer func() { noFollowAny = orig }()

	sb := newSymSandbox(t)
	victim := sb.seed("victim.bin", "ORIGINAL")
	dst := filepath.Join(sb.root, "eggs", "out.egg")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("%v", err)
	}
	sb.link(TmpNameFor(dst), victim)
	sb.arm()
	_, err := LandFile(dst, strings.NewReader("PWNED-CONTENT"), LandOptions{})
	after := sb.fingerprint()
	if diffFingerprint(sb.before, after) == "" {
		t.Fatalf("把 noFollowAny 置 0 之后仍然没写穿（err=%v）⇒ 拦住它的不是这个标志，判据 B 绿得可疑", err)
	}
	t.Logf("负控成立：noFollowAny=0 ⇒ 当场写到库外（chain 生效的那一层 = openWriteNoFollow）")
}
