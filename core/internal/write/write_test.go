// Package write —— 写内核（plan / gate / apply / audit）的**契约测试**。
//
// 六组表驱动用例，钉住「拒得对、写得原子、并发只许一个赢、no-op 不碰盘、patch 命中数口径、审计行字段」：
//
//	TestWriteGate_Denies          拒写面：符号链接出根 / `..` 穿越 / `/etc` / 内容超 256KiB / 身份空
//	                              —— 各一条，各带自己的码（gate_symlink_escape / gate_outside_root /
//	                              gate_system_dir / gate_too_large / gate_actor_source）
//	TestWriteApply_Atomic         正常写 → 读回一致 + **权限保持**（rename 落盘最易踩的坑：0644 冲掉 0600）
//	TestWriteApply_Concurrent     两 goroutine 同件同 ExpectSHA 同时 Apply ⇒ **恰好一个成功**；
//	                              另加「过期 ExpectSHA 必须拒」的对照（否则上面那轮可能是靠锁蒙对的）
//	TestWriteApply_AlreadyApplied Before==After ⇒ already_applied 且 **mtime 不变**（证明 no-op，不是重写一遍同样内容）
//	TestPatch_MatchCount          old 命中 0 / 2 ⇒ 具名错误且文件不动；命中 1 ⇒ 正常替换
//	TestAppendAudit_LineShape     读回 jsonl：每行含 fs_source / fs_actor_source / fs_outcome，且值来自本次 Meta / Receipt
//
// ── 契约（以已落盘的 plan.go / gate.go / apply.go / audit.go 为准）──
//
//	type Op struct{ Kind OpKind; Path string; Content []byte; Old, New string; At int; ExpectSHA string }
//	func BuildPlan(op Op, root string) (Plan, error)          // 纯计算：路径/旧字节/新字节/两枚 sha/权限
//	func Gate(p Plan, meta Meta) error                         // 只判不写；码一律 gate_*
//	func Apply(p Plan, meta Meta) (Receipt, error)             // 锁 → 比 ExpectSHA → 审计 → temp+rename → 读回
//	func AppendAudit(rc Receipt, meta Meta) error              // 落点由 AuditPath() 定
//
//	Outcome： OutcomeOK = "ok" · OutcomeFailed = "failed" · already_applied = "already_applied"
//	sha256：  一律**小写 hex、无 `sha256:` 前缀**（planSHA256 口径）；ExpectSHA 经 EqualFold 比对
//
// ── 两条来自实现的、必须写进用例的事实 ──
//
//	· patch 的命中数判据（0 / 多次）在 **BuildPlan** 里（planApplyPatch），不在 Apply —— 分层是
//	  「先算后写」：算不出唯一结果就连 Plan 都生成不了。所以 TestPatch_MatchCount 断言的是 BuildPlan 的错误。
//	· `..` 穿越没有专门的码：BuildPlan 照实解析出根外落点，Gate 的根判据给 gate_outside_root；
//	  `/etc` 先撞系统目录闭集（① 在 ② 之前），给 gate_system_dir。码不同是因为**改法不同**。
//
// ── 隔离纪律 ──
//
// 全部落点都在 t.TempDir() 里；HOME / ZERG_STATE_DIR / ZERG_EDIT_AUDIT 也全指到临时目录（见 twIsolate）：
// Apply 会真的在状态目录建 locks/ 并写 edit_audit.jsonl，不隔离就等于往真实账本里灌测试行。
// 根目录一律先 EvalSymlinks（macOS 的 /var → /private/var 是符号链接，不解开会让「根自己就是链接」
// 这种环境噪声伪装成门判错）。
package write

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ── 夹具 ────────────────────────────────────────────────────────────────────

// twIsolate —— 把三个落点全指到临时目录，返回状态目录：
//
//	HOME             → audit.go 兜底路径的根
//	ZERG_STATE_DIR   → Apply 的 locks/ 与 AuditPath 的落点
//	ZERG_EDIT_AUDIT  → 审计件（显式钉住，免得上层环境里有值渗进来）
//
// ✗ 一个字节都不许碰真实状态目录：Apply 真的会写审计行，不隔离就是往真账本里灌测试数据。
func twIsolate(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_EDIT_AUDIT", filepath.Join(state, "edit_audit.jsonl"))
	return state
}

// twRoot —— 建一个**已解开符号链接**的临时根（理由见文件头）。
func twRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s) 失败：%v", dir, err)
	}
	return real
}

// twMeta —— 一份**完整身份**：ActorSource 取闭集里的 parent（Gate ⑥ 只认 parent/env/token）。
// 只测「身份空」那一条时才用零值 Meta。
func twMeta() Meta {
	return Meta{
		Source:      "test-src",
		Actor:       "tester",
		ActorSource: "parent",
		Session:     "sess-1",
	}
}

// twSHA —— 内容指纹，口径与 planSHA256 **逐字相同**：小写 hex、无前缀。
// 全仓只有这一种写法；若哪天实现改了口径，改**这一处**，✗ 别在每个用例里各写一份。
func twSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// twWrite —— 建文件（含父目录）并**显式 chmod**：WriteFile 的 perm 会被 umask 削，权限用例必须以 chmod 后的值为准。
func twWrite(t *testing.T, path string, content []byte, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建目录 %s 失败：%v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, content, perm); err != nil {
		t.Fatalf("写文件 %s 失败：%v", path, err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatalf("chmod %s 失败：%v", path, err)
	}
}

// twRead —— 读回文件正文（读不到就 Fatal：后半段的断言都建立在「能读」上）。
func twRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读回 %s 失败：%v", path, err)
	}
	return b
}

// twWantCode —— 断言 err 是**具名错误**且码相符：① 非 nil；② 能还原成 *Error（说明带着结构化事实，
// 不是随手 fmt.Errorf）；③ Code 精确相等；④ 文案里含该码（可 grep、可去重）。
func twWantCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望错误码 %q，却成功了 ⇒ 该拒的没拒", code)
	}
	var we *Error
	if !errors.As(err, &we) {
		t.Fatalf("错误不是 *write.Error（拿不到 Code，调用方没法按类处置）：%T：%v", err, err)
	}
	if we.Code != code {
		t.Fatalf("错误码 = %q，期望 %q（原文：%v）", we.Code, code, err)
	}
	if !strings.Contains(err.Error(), code) {
		t.Fatalf("错误文案不含错误码 %q（不可 grep ⇒ 日志里分不出是哪类拒写）：%v", code, err)
	}
}

// ── 1. 拒写面 ───────────────────────────────────────────────────────────────

// TestWriteGate_Denies —— 五类必须被拒的写，每类一条，且**各带自己的码**（✗ 一律拿一个码蒙混）。
//
// 分工：BuildPlan 只算、不判（所以这五条都能算出 Plan），拒写由 Gate 给。
// 断言「BuildPlan 成功 + Gate 报指定码」正好把这条分层钉住：若有人把判据挪进 BuildPlan，
// 这里会以「BuildPlan 失败」红掉 —— 挪判据是分层变更，不该静默发生。
func TestWriteGate_Denies(t *testing.T) {
	twIsolate(t)

	const oversize = 256*1024 + 1 // 超一个字节即可（阈值 256KiB 卡的是「整件内容」）

	cases := []struct {
		name     string
		zeroMeta bool
		prep     func(t *testing.T, root string) Op
		wantCode string
	}{
		{
			name: "符号链接出根",
			prep: func(t *testing.T, root string) Op {
				// 根外的真实件：若门放行，改的就是它（沙箱旁路）。
				outside := twRoot(t)
				target := filepath.Join(outside, "secret.txt")
				twWrite(t, target, []byte("outside\n"), 0o600)
				if err := os.Symlink(target, filepath.Join(root, "link.txt")); err != nil {
					t.Fatalf("建符号链接失败：%v", err)
				}
				return Op{Kind: OpWrite, Path: "link.txt", Content: []byte("hacked\n")}
			},
			// 未解析形态在根内、解析后出根 ⇒ ② 的「双形同判」抓它（不是 ③：③ 只抓落点自己是链接）。
			wantCode: "gate_symlink_escape",
		},
		{
			name: ".. 穿越",
			prep: func(t *testing.T, root string) Op {
				// BuildPlan 照实算出根外落点（plan.go 明说本层不拦 ..），拦是 Gate 的根判据。
				return Op{Kind: OpWrite, Path: "../escape.txt", Content: []byte("x\n")}
			},
			wantCode: "gate_outside_root",
		},
		{
			name: "/etc 绝对路径",
			prep: func(t *testing.T, root string) Op {
				return Op{Kind: OpWrite, Path: "/etc/passwd", Content: []byte("x\n")}
			},
			// ① 系统目录闭集先于 ② 根判据 ⇒ 报的是「根/落点配到了系统目录」，改法完全不同。
			wantCode: "gate_system_dir",
		},
		{
			name: "内容超 256KiB",
			prep: func(t *testing.T, root string) Op {
				big := make([]byte, oversize)
				for i := range big {
					big[i] = 'x'
				}
				return Op{Kind: OpWrite, Path: "big.txt", Content: big}
			},
			wantCode: "gate_too_large",
		},
		{
			name:     "身份空",
			zeroMeta: true,
			prep: func(t *testing.T, root string) Op {
				return Op{Kind: OpWrite, Path: "ok.txt", Content: []byte("x\n")}
			},
			// ⑥ 只认闭集 {parent, env, token}；空不是「默认值」，是「说不清谁在写」。
			wantCode: "gate_actor_source",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := twRoot(t)
			op := tc.prep(t, root)

			meta := twMeta()
			if tc.zeroMeta {
				meta = Meta{}
			}

			p, err := BuildPlan(op, root)
			if err != nil {
				t.Fatalf("BuildPlan 失败（判据应归 Gate，本层只算）：%v", err)
			}
			twWantCode(t, Gate(p, meta), tc.wantCode)
		})
	}
}

// ── 2. 原子写 ───────────────────────────────────────────────────────────────

// TestWriteApply_Atomic —— 正常写的四段：① Outcome=ok；② 读回逐字节一致；③ **权限保持**；④ 回执对得上 Plan。
//
// 权限这一条是**专门抓 rename 落盘**的：临时件是新 inode，权限不显式继承就会把 0600 冲成 0644
// （安全回归，而且平时没人看得到）。applyAtomicWrite 必须按 Plan.Mode 显式 chmod。
func TestWriteApply_Atomic(t *testing.T) {
	twIsolate(t)
	root := twRoot(t)
	target := filepath.Join(root, "a.txt")

	before := []byte("old\n")
	after := []byte("new\n")
	twWrite(t, target, before, 0o600)

	p, err := BuildPlan(Op{
		Kind:      OpWrite,
		Path:      "a.txt",
		Content:   after,
		ExpectSHA: twSHA(before),
	}, root)
	if err != nil {
		t.Fatalf("BuildPlan 失败：%v", err)
	}
	if err := Gate(p, twMeta()); err != nil {
		t.Fatalf("Gate 拒了合法写（门太严同样是 bug）：%v", err)
	}
	if p.Mode != 0o600 {
		t.Fatalf("Plan.Mode = %04o，期望 0600（权限要从现有件抄来）", p.Mode)
	}

	rec, err := Apply(p, twMeta())
	if err != nil {
		t.Fatalf("Apply 合法写失败：%v", err)
	}
	if rec.Outcome != OutcomeOK {
		t.Fatalf("Outcome = %q，期望 %q", rec.Outcome, OutcomeOK)
	}
	if rec.Source != twMeta().Source {
		t.Fatalf("收据 Source = %q，期望 %q（来源丢了就追不到是谁写的）", rec.Source, twMeta().Source)
	}
	if rec.Rel != "a.txt" || rec.Path != target {
		t.Fatalf("收据落点不对：Rel=%q Path=%q，期望 %q / %q", rec.Rel, rec.Path, "a.txt", target)
	}
	if rec.BeforeSHA != twSHA(before) || rec.AfterSHA != twSHA(after) {
		t.Fatalf("收据摘要不对：before=%q after=%q", rec.BeforeSHA, rec.AfterSHA)
	}

	if got := twRead(t, target); string(got) != string(after) {
		t.Fatalf("读回内容 = %q，期望 %q", got, after)
	}

	fi, err := os.Stat(target)
	if err != nil {
		t.Fatalf("Stat 目标失败：%v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("权限被改：%v，期望 -rw-------（改名落盘没继承目标权限 ⇒ 安全回归）", perm)
	}
}

// ── 3. 并发：恰好一个成功 ───────────────────────────────────────────────────

// TestWriteApply_Concurrent —— 两个 goroutine 拿**同一个 ExpectSHA**、写**不同内容**同时 Apply：
// 必须**恰好一个成功**（不能 0，也不能 2）。
//
// 为什么这样造竞争：
//   - 同 ExpectSHA 是必须的 —— 这是乐观锁的唯一凭证，两者都以为自己看到的是同一份旧内容；
//   - 内容必须不同 —— 若两者内容相同，赢家写完后输家会看到「盘上已是目标态」，
//     Apply 的 ⑥ 档会返回 already_applied 且 **error=nil**，于是「两个都成功」看起来像幂等，
//     把冲突吞掉了。不同内容才能把冲突逼出来；
//   - 起点用 close(start) 一次性放行 + 反复跑 25 轮：goroutine 调度不保证真重叠，单轮极容易
//     「一个跑完另一个才开始」（那种情况下断言照样过，却什么也没证明）。多轮 + 同时放行把
//     重叠概率拉到足够高；
//   - 结束后还要验**最终内容必是两者之一**：出现半截内容 = 非原子写。
//
// 输家允许的码只有两种：lock_busy（撞锁，锁在临界区里）或 expect_sha_mismatch（赢家已落盘）。
// 其它任何错误都是「并发路径上冒出了不认识的失败」，同样算红。
func TestWriteApply_Concurrent(t *testing.T) {
	twIsolate(t)
	root := twRoot(t)

	const (
		base   = "base\n"
		wantA  = "AAA\n"
		wantB  = "BBB\n"
		rounds = 25
	)

	for i := 0; i < rounds; i++ {
		name := fmt.Sprintf("race-%02d.txt", i)
		target := filepath.Join(root, name)
		twWrite(t, target, []byte(base), 0o600)

		pa, err := BuildPlan(Op{Kind: OpWrite, Path: name, Content: []byte(wantA), ExpectSHA: twSHA([]byte(base))}, root)
		if err != nil {
			t.Fatalf("第 %d 轮 BuildPlan(A) 失败：%v", i, err)
		}
		pb, err := BuildPlan(Op{Kind: OpWrite, Path: name, Content: []byte(wantB), ExpectSHA: twSHA([]byte(base))}, root)
		if err != nil {
			t.Fatalf("第 %d 轮 BuildPlan(B) 失败：%v", i, err)
		}
		if err := Gate(pa, twMeta()); err != nil {
			t.Fatalf("第 %d 轮 Gate(A) 失败：%v", i, err)
		}
		if err := Gate(pb, twMeta()); err != nil {
			t.Fatalf("第 %d 轮 Gate(B) 失败：%v", i, err)
		}

		type res struct {
			rec Receipt
			err error
		}
		start := make(chan struct{})
		results := make(chan res, 2)
		var wg sync.WaitGroup
		for _, p := range []Plan{pa, pb} {
			p := p
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start // 都在门上等着，close 之后同时冲
				rec, aerr := Apply(p, twMeta())
				results <- res{rec: rec, err: aerr}
			}()
		}
		close(start)
		wg.Wait()
		close(results)

		var ok, bad int
		var loserErr error
		for r := range results {
			if r.err != nil {
				bad++
				loserErr = r.err
				continue
			}
			ok++
			if r.rec.Outcome != OutcomeOK {
				t.Fatalf("第 %d 轮：成功方的 Outcome = %q，期望 %q", i, r.rec.Outcome, OutcomeOK)
			}
		}
		if ok != 1 || bad != 1 {
			t.Fatalf("第 %d 轮：成功 %d 个 / 失败 %d 个，期望恰好 1 成功 1 失败"+
				"（2 成功 = ExpectSHA 根本没比对；0 成功 = 冲突被误判或锁不自洽）", i, ok, bad)
		}

		var we *Error
		if !errors.As(loserErr, &we) {
			t.Fatalf("第 %d 轮：输家的错误不是 *write.Error：%T %v", i, loserErr, loserErr)
		}
		if we.Code != "lock_busy" && we.Code != "expect_sha_mismatch" {
			t.Fatalf("第 %d 轮：输家的码 = %q，期望 lock_busy 或 expect_sha_mismatch（并发竞争只该以这两种方式落败）",
				i, we.Code)
		}

		switch got := string(twRead(t, target)); got {
		case wantA, wantB:
			// 正常：整份赢家的内容
		default:
			t.Fatalf("第 %d 轮：最终内容 = %q，既不是 %q 也不是 %q ⇒ 写不是原子的（留下了半截）",
				i, got, wantA, wantB)
		}
	}

	// 对照组：**过期** ExpectSHA 必须拒。没有这一条，上面 25 轮可能是「靠锁恰好挡住一个」蒙对的
	// —— 锁一换实现就打穿，而冲突检测本身仍是空的。
	t.Run("stale_expect_sha_rejects", func(t *testing.T) {
		target := filepath.Join(root, "stale.txt")
		twWrite(t, target, []byte(base), 0o600)

		p, err := BuildPlan(Op{
			Kind:      OpWrite,
			Path:      "stale.txt",
			Content:   []byte(wantA),
			ExpectSHA: twSHA([]byte("what-i-thought-was-there\n")), // 与盘上不符
		}, root)
		if err != nil {
			t.Fatalf("BuildPlan 失败：%v", err)
		}
		if err := Gate(p, twMeta()); err != nil {
			t.Fatalf("Gate 失败（ExpectSHA 比对归 Apply）：%v", err)
		}

		rec, err := Apply(p, twMeta())
		twWantCode(t, err, "expect_sha_mismatch")
		if rec.Outcome != "" {
			t.Fatalf("失败却返回了 Outcome=%q 的收据（调用方会当成成功）", rec.Outcome)
		}
		if got := string(twRead(t, target)); got != base {
			t.Fatalf("冲突后文件被改了：%q，期望原样 %q", got, base)
		}
	})
}

// ── 4. already_applied ──────────────────────────────────────────────────────

// TestWriteApply_AlreadyApplied —— 内容本来就一样 ⇒ Outcome==already_applied **且 mtime 不变**。
//
// 只断言 Outcome 是不够的：实现完全可以「照样重写一遍相同内容」再报 already_applied
// （表面幂等，实则每次都改 mtime、触发 watch、打断正在读的进程）。mtime 不变才是 no-op 的硬证据。
// 这一档按设计**不写审计**（零字节变动没有「写了什么」可记），所以顺带断言审计件里没有新行。
func TestWriteApply_AlreadyApplied(t *testing.T) {
	state := twIsolate(t)
	root := twRoot(t)
	target := filepath.Join(root, "same.txt")

	body := []byte("identical\n")
	twWrite(t, target, body, 0o600)

	before, err := os.Stat(target)
	if err != nil {
		t.Fatalf("Stat 失败：%v", err)
	}
	// 给足可观测间隔：若实现真去重写，mtime 必然落在这段之后（APFS 是纳秒级，10ms 绰绰有余）。
	time.Sleep(10 * time.Millisecond)

	p, err := BuildPlan(Op{Kind: OpWrite, Path: "same.txt", Content: body, ExpectSHA: twSHA(body)}, root)
	if err != nil {
		t.Fatalf("BuildPlan 失败：%v", err)
	}
	if p.BeforeSHA != p.AfterSHA {
		t.Fatalf("计划本身就不同（BeforeSHA=%q AfterSHA=%q）：本用例前提不成立", p.BeforeSHA, p.AfterSHA)
	}
	if err := Gate(p, twMeta()); err != nil {
		t.Fatalf("Gate 拒了 no-op 写：%v", err)
	}

	rec, err := Apply(p, twMeta())
	if err != nil {
		t.Fatalf("Apply no-op 失败（幂等重放不该报错）：%v", err)
	}
	if rec.Outcome != "already_applied" {
		t.Fatalf("Outcome = %q，期望 \"already_applied\"", rec.Outcome)
	}

	after, err := os.Stat(target)
	if err != nil {
		t.Fatalf("Stat 失败：%v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("mtime 变了（%v → %v）⇒ 实现重写了文件，不是 no-op（会误触发 watch/打断读者）",
			before.ModTime(), after.ModTime())
	}
	if got := string(twRead(t, target)); got != string(body) {
		t.Fatalf("内容被改：%q", got)
	}
	if b, rerr := os.ReadFile(filepath.Join(state, "edit_audit.jsonl")); rerr == nil && len(b) > 0 {
		t.Fatalf("no-op 档不该落审计，却写了：%s", b)
	}
}

// ── 5. patch 命中数 ─────────────────────────────────────────────────────────

// TestPatch_MatchCount —— old 命中 0 / 2 ⇒ 具名错误且**文件一字不动**；命中 1 ⇒ 正常替换。
//
// 判据在 BuildPlan（planApplyPatch）：「先算后写」—— 算不出唯一结果就连 Plan 都生成不了。
// 命中 2 那条尤其要紧：不少实现「找到第一处就改」，于是两处只改一处（静默改错地方）。
func TestPatch_MatchCount(t *testing.T) {
	twIsolate(t)

	cases := []struct {
		name      string
		before    string
		old       string
		new       string
		wantCode  string // 空 = 期望成功
		wantAfter string
	}{
		{
			name:      "命中 0",
			before:    "alpha\nbeta\n",
			old:       "gamma", // 文件里没有
			new:       "delta",
			wantCode:  "patch_no_match",
			wantAfter: "alpha\nbeta\n",
		},
		{
			name:      "命中 2",
			before:    "x\nx\n",
			old:       "x",
			new:       "y",
			wantCode:  "patch_multi_match",
			wantAfter: "x\nx\n",
		},
		{
			name:      "命中 1",
			before:    "alpha\nbeta\ngamma\n",
			old:       "beta",
			new:       "BETA",
			wantAfter: "alpha\nBETA\ngamma\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := twRoot(t)
			target := filepath.Join(root, "p.txt")
			twWrite(t, target, []byte(tc.before), 0o600)

			p, err := BuildPlan(Op{
				Kind:      OpPatch,
				Path:      "p.txt",
				Old:       tc.old,
				New:       tc.new,
				ExpectSHA: twSHA([]byte(tc.before)),
			}, root)

			if tc.wantCode != "" {
				twWantCode(t, err, tc.wantCode)
				if got := string(twRead(t, target)); got != tc.wantAfter {
					t.Fatalf("被拒的 patch 改动了文件：%q，期望原样 %q", got, tc.wantAfter)
				}
				return
			}

			if err != nil {
				t.Fatalf("命中 1 处却失败：%v", err)
			}
			if err := Gate(p, twMeta()); err != nil {
				t.Fatalf("Gate 拒了合法 patch：%v", err)
			}
			rec, err := Apply(p, twMeta())
			if err != nil {
				t.Fatalf("Apply 失败：%v", err)
			}
			if rec.Outcome != OutcomeOK {
				t.Fatalf("Outcome = %q，期望 %q", rec.Outcome, OutcomeOK)
			}
			if got := string(twRead(t, target)); got != tc.wantAfter {
				t.Fatalf("替换结果 = %q，期望 %q", got, tc.wantAfter)
			}
		})
	}
}

// ── 6. 审计行形状 ───────────────────────────────────────────────────────────

// TestAppendAudit_LineShape —— 追加两行后读回 jsonl：每行都能解成 JSON 对象，且含
// fs_source / fs_actor_source / fs_outcome 三个**非空**字段，值来自本次 Meta / Receipt。
//
// 两行用不同的 Outcome（ok / failed）跑：值能跟着变才说明这三格是**真的从入参映射出来**的，
// 而不是某处写死的常量（写死的实现只验「键在不在」是查不出来的）。
func TestAppendAudit_LineShape(t *testing.T) {
	twIsolate(t)
	meta := twMeta()

	auditPath, err := AuditPath()
	if err != nil {
		t.Fatalf("AuditPath() 失败：%v", err)
	}

	recs := []Receipt{
		{
			Path:      "/abs/a.txt",
			Rel:       "a.txt",
			Bytes:     6,
			BeforeSHA: twSHA([]byte("old\n")),
			AfterSHA:  twSHA([]byte("new-0\n")),
			Outcome:   OutcomeOK,
			Source:    "fs write",
		},
		{
			Path:      "/abs/b.txt",
			Rel:       "b.txt",
			Bytes:     6,
			BeforeSHA: twSHA([]byte("old\n")),
			AfterSHA:  twSHA([]byte("new-1\n")),
			Outcome:   OutcomeFailed,
			Source:    "fs write",
		},
	}
	for i, rc := range recs {
		if err := AppendAudit(rc, meta); err != nil {
			t.Fatalf("AppendAudit 第 %d 条失败：%v", i+1, err)
		}
	}

	raw, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatalf("读审计件 %s 失败：%v", auditPath, err)
	}

	var lines []string
	for _, ln := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(ln) != "" {
			lines = append(lines, ln)
		}
	}
	if len(lines) != len(recs) {
		t.Fatalf("审计行数 = %d，期望 %d（少行 ⇒ 覆盖写；多行 ⇒ 一条记了两次；jsonl 必须一行一条、只追加）",
			len(lines), len(recs))
	}

	for i, ln := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("第 %d 行不是合法 JSON（jsonl 一行必须是一个对象）：%v\n行：%s", i+1, err, ln)
		}
		for _, k := range []string{"fs_source", "fs_actor_source", "fs_outcome"} {
			v, ok := m[k]
			if !ok {
				t.Fatalf("第 %d 行缺字段 %s（审计面拿不到这条事实）：%s", i+1, k, ln)
			}
			if strings.TrimSpace(fmt.Sprint(v)) == "" {
				t.Fatalf("第 %d 行的 %s 是空串（字段在但没值 = 等于没记）：%s", i+1, k, ln)
			}
		}

		want := map[string]string{
			"fs_source":       meta.Source,
			"fs_actor_source": meta.ActorSource, // 空 ⇒ Gate ⑥ 必拒，这里非空才是正常账
			"fs_outcome":      recs[i].Outcome,
			"fs_actor":        meta.Actor,
			"fs_session":      meta.Session,
			"fs_path":         recs[i].Rel,
			"fs_after_sha256": recs[i].AfterSHA,
		}
		for k, v := range want {
			if got := fmt.Sprint(m[k]); got != v {
				t.Fatalf("第 %d 行 %s = %q，期望 %q（审计事实必须与本次 Meta/Receipt 一致）", i+1, k, got, v)
			}
		}
	}
}
