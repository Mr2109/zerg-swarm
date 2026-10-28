// obs_consumers_test.go — §二十一 已红第 10 条（T-32「`internal/audit` 与 `obs/redact` 的 import 消费者 = 0」）
// 的**机检棘轮 + 成对负控**。
//
// 为什么要有它：这条已红的判据本身就是一个 grep（两条 import 计数非 0）——**grep 判据不会自己跑**，
// 谁把那一行 import 删掉，仓里不会有任何东西报红（这正是「规则写了、没人接电」的形态）。
// 这里把那条 grep **落成每次 `go test` 都跑的断言**，再加两格行为断言：脱敏真的脱、指纹真的稳。
package api

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// repoRootFromAPI 从 core/internal/api 往上找仓根。
func repoRootFromAPI(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	d := wd
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(d, "core", "cmd", "zerg")); err == nil {
			return d
		}
		d = filepath.Dir(d)
	}
	t.Fatalf("找不到仓根（从 %s 往上）", wd)
	return ""
}

// importIndex —— `core/**` + `agent/**` 非测试 .go 的**导入行索引**（一遍走完的产物）。
//
// 口径与原 scanImportConsumers 逐条对齐 —— 只是把「每问一个 importPath 就整树走一遍」
// 换成「整树走一遍、按 importPath 在内存里查」：
//   - 只看**真 import 行**（`^\s*"<路径>"\s*$`，查询时仍用**同一份正则**，匹配口径一字不改），
//     注释里提到不算（这正是已红第 10 条「`git grep -l internal/audit` 的 3 件全是注释行」那个坑）；
//   - 只看非测试 .go；walk 序 = core 后 agent（与原 `for _, base := range []string{"core","agent"}`
//     同序 ⇒ 命中列表顺序也逐字不变）；
//   - 排除被导入的包自身 —— 这一半留在**查**的时候做：「排除哪些目录」是每个问题自己的输入，
//     不是树的属性（所以它不能进缓存键，也不能进缓存内容）。
type importIndex struct {
	files []importFile // 依 walk 序
}

type importFile struct {
	rel   string          // 相对 root（ToSlash）
	lines map[string]bool // 该件里「首尾都是引号」的行（已 TrimSpace；查询时过原正则）
}

// consumers 按 importPath 取消费者（每件最多一条、顺序 = walk 序，与原实现一致）。
func (ix importIndex) consumers(importPath string, excludeDirs []string) []string {
	line := regexp.MustCompile(`^\s*"` + regexp.QuoteMeta(importPath) + `"\s*$`)
	var hits []string
	for _, f := range ix.files {
		matched := false
		for ln := range f.lines {
			if line.MatchString(ln) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		excluded := false
		for _, ex := range excludeDirs {
			if strings.HasPrefix(f.rel, ex) {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		hits = append(hits, f.rel)
	}
	return hits
}

// buildImportIndex —— **一遍**走 `core/` + `agent/`（walk 错误与原实现同：忽略、继续）。
func buildImportIndex(root string) importIndex {
	ix := importIndex{}
	for _, base := range []string{"core", "agent"} {
		_ = filepath.Walk(filepath.Join(root, base), func(p string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return nil
			}
			var set map[string]bool
			for _, l := range strings.Split(string(b), "\n") {
				lt := strings.TrimSpace(l)
				if len(lt) < 2 || lt[0] != '"' || lt[len(lt)-1] != '"' {
					continue
				}
				if set == nil {
					set = map[string]bool{}
				}
				set[lt] = true
			}
			if set == nil {
				return nil
			}
			ix.files = append(ix.files, importFile{rel: filepath.ToSlash(rel), lines: set})
			return nil
		})
	}
	return ix
}

// ── 进程内单例：key = abs(root) ────────────────────────────────────────────────
//
// 只治**取数据的方式**：三问（:79 audit · :80 redact · :92 负控）原先各整树走一遍
// （2026-10-27 现读：每次 2,596 项目录项 / 887 份读，暖态 ~22ms；阵列排队档 74ms/stat
// ⇒ 三遍 ~9.6 分钟；现在一遍）。
//
// ★ 键只含 **abs(root)**，不带 importPath —— 因为缓存里存的是**整棵树的导入索引**，
// importPath 只是查的条件。这正是 TestImportConsumerScanSingletonContract 的牙口：
// 若把「某一问的结果」按 root 缓存（= 键只取 root、不取输入），:92 那条既有负控就会拿到
// audit 的命中 ⇒ 当场红。
type importIndexEntry struct {
	once sync.Once
	ix   importIndex
	calc int // 真走树次数（负控读它）
}

var (
	importIndexMu     sync.Mutex
	importIndexByRoot = map[string]*importIndexEntry{}
)

// importIndexKey —— abs(root)；取不到就退回原串（宁可少命中，不许多复用）。
func importIndexKey(root string) string {
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

// importIndexOnce —— 同 abs(root) 只真走一遍树。
func importIndexOnce(root string) importIndex {
	key := importIndexKey(root)
	importIndexMu.Lock()
	e := importIndexByRoot[key]
	if e == nil {
		e = &importIndexEntry{}
		importIndexByRoot[key] = e
	}
	importIndexMu.Unlock()
	e.once.Do(func() {
		e.ix = buildImportIndex(root)
		e.calc++
	})
	return e.ix
}

// importIndexCalcs —— 该 root 真走树几次（0 = 命中缓存）。负控读它。
func importIndexCalcs(root string) int {
	importIndexMu.Lock()
	defer importIndexMu.Unlock()
	if e := importIndexByRoot[importIndexKey(root)]; e != nil {
		return e.calc
	}
	return 0
}

// importIndexForget —— 丢一个 root 的缓存（夹具被改写后要重扫时用）。
func importIndexForget(root string) {
	importIndexMu.Lock()
	defer importIndexMu.Unlock()
	delete(importIndexByRoot, importIndexKey(root))
}

// scanImportConsumers 扫 `core/**` + `agent/**` 的**非测试 .go**，找 import 行的文件。
//   - 只看**真 import 行**（行首制表符 + 带引号的导入路径），注释里提到不算（这正是已红第 10 条
//     「`git grep -l internal/audit` 的 3 件全是注释行」那个坑）；
//   - 排除被导入的包自身（audit 包 / redact 包自己的文件当然会提到自己的名字）。
//
// 语义与原实现逐字相同（同一批文件、同一份正则、同一套排除、同一顺序），
// 区别只是整树只走一遍（同 abs(root) 由 importIndexOnce 供料）。
func scanImportConsumers(t *testing.T, root, importPath string, excludeDirs []string) []string {
	t.Helper()
	return importIndexOnce(root).consumers(importPath, excludeDirs)
}

// TestAuditAndRedactHaveRealConsumers —— 判据本身（两条 import 计数非 0）改成每次测试都跑。
func TestAuditAndRedactHaveRealConsumers(t *testing.T) {
	root := repoRootFromAPI(t)
	const auditPath = "github.com/Mr2109/zerg-swarm/core/internal/audit"
	const redactPath = "github.com/Mr2109/zerg-swarm/core/internal/obs/redact"

	auditConsumers := scanImportConsumers(t, root, auditPath, []string{"core/internal/audit"})
	redactConsumers := scanImportConsumers(t, root, redactPath, []string{"core/internal/obs/redact"})
	if len(auditConsumers) == 0 {
		t.Errorf("`%s` 的 import 消费者 = 0（已红第 10 条的形态：规则写了、没人接电）", auditPath)
	}
	if len(redactConsumers) == 0 {
		t.Errorf("`%s` 的 import 消费者 = 0（同上）", redactPath)
	}
	t.Logf("audit 消费者 %d 件：%v", len(auditConsumers), auditConsumers)
	t.Logf("redact 消费者 %d 件：%v", len(redactConsumers), redactConsumers)

	// 成对负控：**注释里提到不算**（已红原话「3 件全是注释行」）——
	// 拿一个只出现在注释里的路径试一次，必须扫不到。
	if got := scanImportConsumers(t, root, "github.com/Mr2109/zerg-swarm/core/internal/zz_只有注释提到", nil); len(got) != 0 {
		t.Errorf("扫描器把不存在的东西也当消费者了：%v", got)
	}
}

// TestImportConsumerScanSingletonContract —— 单例的**负控**：键少一项 / 缓存不失效 ⇒ 本件当场红。
//
// 为什么必须有它：把三遍整树走换成一遍索引，唯一的新风险是**缓存串味** —— 拿了 audit 的命中
// 去回答 redact（甚至回答「不存在的东西」），而断言恰好还是绿的。
//
// 四条牙口（夹具**只建在 t.TempDir()**，不扫真仓）：
//
//	① 同 root 三问（两个真路径 + 一个不存在）⇒ 真走树 **1** 次（原实现是 3 次）；
//	② 三问的答案各自对得上（a=1 件 · b=1 件 · 不存在=0 件）——**这才是不串味的证据**；
//	③ 换 root ⇒ 必须重算，答案跟着换（新 root 里只有 b）；
//	④ 回到原 root ⇒ 仍是原来那份，真走树次数还是 1。
//
// 哑化取证：把 consumers 的匹配串写成常量（= 「键只取 root、不取输入」）⇒ ② 的 b 与
// 「不存在」两条当场红；把 importIndexOnce 的键改成常量（= 缓存不失效）⇒ ③ 当场红。
func TestImportConsumerScanSingletonContract(t *testing.T) {
	const (
		pathA = "github.com/Mr2109/zerg-swarm/core/internal/aa_one"
		pathB = "github.com/Mr2109/zerg-swarm/core/internal/bb_two"
		pathN = "github.com/Mr2109/zerg-swarm/core/internal/zz_nope"
	)
	mk := func(files map[string]string) string {
		root := t.TempDir()
		for rel, body := range files {
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatalf("造夹具 %s：%v", rel, err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatalf("写夹具 %s：%v", rel, err)
			}
		}
		return root
	}
	both := mk(map[string]string{
		"core/pkg/use_a.go": "package pkg\n\nimport (\n	\"" + pathA + "\"\n)\n",
		"core/pkg/use_b.go": "package pkg\n\nimport (\n	\"" + pathB + "\"\n)\n",
		// 只出现在注释里的路径：不算消费者
		"core/pkg/comment_only.go": "package pkg\n\n// 这里提到 " + pathN + " 但只是注释\n",
		// 被导入的包自身：排除表要把它剔掉
		"core/internal/aa_one/self.go": "package aa_one\n\nimport (\n	\"" + pathA + "\"\n)\n",
		// 测试件不算
		"core/pkg/use_a_test.go": "package pkg\n\nimport (\n	\"" + pathA + "\"\n)\n",
	})
	onlyB := mk(map[string]string{
		"core/pkg/use_b.go": "package pkg\n\nimport (\n	\"" + pathB + "\"\n)\n",
	})
	importIndexForget(both)
	importIndexForget(onlyB)
	t.Cleanup(func() { importIndexForget(both); importIndexForget(onlyB) })

	// ① 三问只走一遍树
	a1 := scanImportConsumers(t, both, pathA, []string{"core/internal/aa_one"})
	b1 := scanImportConsumers(t, both, pathB, nil)
	n1 := scanImportConsumers(t, both, pathN, nil)
	if c := importIndexCalcs(both); c != 1 {
		t.Fatalf("三问之后真走树次数=%d 应 1（原实现是 3）", c)
	}

	// ② 答案各对得上 —— 这条才是「没串味」
	if len(a1) != 1 || a1[0] != "core/pkg/use_a.go" {
		t.Fatalf("a 的消费者应恰好 [core/pkg/use_a.go]（自身包被排除表剔掉、测试件不算），得到 %v", a1)
	}
	if len(b1) != 1 || b1[0] != "core/pkg/use_b.go" {
		t.Fatalf("b 的消费者应恰好 [core/pkg/use_b.go]，得到 %v（拿到 a 的命中？缓存串味）", b1)
	}
	if len(n1) != 0 {
		t.Fatalf("不存在的路径必须 0 命中（注释行不算消费者），得到 %v", n1)
	}

	// ③ 换 root 必须重算
	a2 := scanImportConsumers(t, onlyB, pathA, nil)
	if c := importIndexCalcs(onlyB); c != 1 {
		t.Fatalf("换 root 后真走树次数=%d 应 1", c)
	}
	if len(a2) != 0 {
		t.Fatalf("新 root 里没有 a，应 0 命中，得到 %v（拿到上个 root 的索引？key 没含 root）", a2)
	}

	// ④ 回到原 root：不被上个 root 串味
	a3 := scanImportConsumers(t, both, pathA, []string{"core/internal/aa_one"})
	if c := importIndexCalcs(both); c != 1 {
		t.Fatalf("回到原 root 又真走了（次数=%d 应仍 1）", c)
	}
	if len(a3) != 1 || a3[0] != "core/pkg/use_a.go" {
		t.Fatalf("原 root 的索引被上个 root 串味：%v", a3)
	}
}

// TestRedactionActuallyRedacts —— 行为格：真链路上用的那个函数必须真的遮住**带键的令牌形状**。
//
// 口径（照实测，不照想当然）：脱敏管线遮的是 **key/value 形状**（哨兵键 + 冒号或等号 + 值）。
// 本机现跑（2026-09-20 · 批 C · T-32）四种形状逐条:
//
//	token=<64hex>            → token=[REDACTED]
//	token: <64hex>           → token=[REDACTED]
//	X-Auth-Token: <64hex>    → X-Auth-Token=[REDACTED]
//	{"token":"<64hex>"}      → {"token=[REDACTED]"}
//
// ★ 同一跑里测出的一处**缺口**（登记在批 C 记录「所见非本批」，关联定稿 `U-011`「64 位 hex 令牌
// 能否被遮住——未实测」⇒ 现在实测了）：**裸 64-hex 串**（不带键、不带分隔）**不被遮**；
// `Authorization: Bearer <64hex>` 只遮到键、Bearer 后面那截原样留着。本批**只报不改**
// （改脱敏规则要连它的语料与基线一起动 = 另一个面上的活，且设计稿明写要先跑 `redact-probes.sh`
// + 自定义语料才定论）——所以这一格在这里**只打日志、不写成断言**（不把没遮住写成「预期如此」）。
func TestRedactionActuallyRedacts(t *testing.T) {
	const tok = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" // 64 hex（虫族令牌形状）
	shapes := []string{
		"token=" + tok,
		"token: " + tok,
		"X-Auth-Token: " + tok,
		`{"token":"` + tok + `"}`,
	}
	for _, in := range shapes {
		out := redactedMessage(in)
		if strings.Contains(out, tok) {
			t.Errorf("脱敏没生效（带键的令牌形状也原样吐出）：%q → %q", in, out)
		}
		if !strings.Contains(out, "REDACTED") {
			t.Errorf("脱敏应是替换成标记而不是删值：%q → %q", in, out)
		}
	}
	// 缺口照实打印（每次跑都看得见；不写成断言 ⇒ 不把它固化成「预期」）
	t.Logf("[已知缺口 · 只报不判] 裸 64-hex 不被遮：%q → %q", tok, redactedMessage(tok))
	t.Logf("[已知缺口 · 只报不判] Authorization: Bearer 只遮键：%q", redactedMessage("Authorization: Bearer "+tok))

	// 成对：普通文本不许被改坏（脱敏 ≠ 乱改）——口径是「内容还在」（管线会做键值分隔符归一化，
	// 所以不做逐字节相等断言：实测 `失败：exit=1` 会被归一成 `失败:exit=1`）。
	plain := "任务 wait-test-2 失败：exit=1"
	out := redactedMessage(plain)
	for _, must := range []string{"任务 wait-test-2", "exit=1"} {
		if !strings.Contains(out, must) {
			t.Errorf("普通文本被改坏（丢了 %q）：%q → %q", must, plain, out)
		}
	}
}

// TestControlFingerprintIsStableAndSensitive —— 行为格：指纹「同参同值 · 异参异值」（日志↔响应 对账的前提）。
func TestControlFingerprintIsStableAndSensitive(t *testing.T) {
	a := controlFingerprint("config_reload", map[string]any{"host": "node-local", "n": 1})
	b := controlFingerprint("config_reload", map[string]any{"host": "node-local", "n": 1})
	c := controlFingerprint("config_reload", map[string]any{"host": "node-a", "n": 1})
	if a == "" {
		t.Fatalf("指纹为空（audit.ArgsFingerprint 没接上）")
	}
	if a != b {
		t.Errorf("同参必须同值：%q ≠ %q", a, b)
	}
	if a == c {
		t.Errorf("异参必须异值：%q == %q", a, c)
	}
	if !strings.HasPrefix(a, "config_reload#") {
		t.Errorf("指纹形态应为 <op>#<fp>：%q", a)
	}
}
