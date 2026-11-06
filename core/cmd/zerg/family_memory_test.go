// family_memory_test.go —— `family_memory.go` 的定向测试（`zerg memory` 族的四条面）。
//
// 落点：`package main`（内部测试 —— 直调 `cmdMemoryLs/Show/Add/Rm`）。
// 夹具全部在 `t.TempDir()` 里：`ZERG_MEMORY_DIR`（记忆根）与 `ZERG_STATE_DIR`（审计落点）
// 都指过去 ⇒ ✗ 不碰真 `~/.zerg/memory`、✗ 不碰真状态目录。
//
// 七格（每格读数打出来供报告取）：
//
//	① 往返：add → ls → show → rm → ls（序号 = ls 的 index 列，两个面同一把尺）；
//	② 幂等：同一条 add 两次 ⇒ 第二次 `result=unchanged` 且盘上字节不变；
//	③ 超容量 ⇒ rc=10 且 stderr 明说「要同批腾位」，**盘未改动**；
//	④ `--text` 命中多条 ⇒ rc=2 并列候选，**一条都不删**；
//	⑤ 缺 `--yes` ⇒ rc=2 且记忆根一个目录都不建；
//	⑥ 序号越界 / `--scope` 形状不合 ⇒ rc=2（用法错，不是 8）；
//	⑦ 干跑零写：`--dry-run` 跑完记忆根与状态目录都不存在。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/memory"
)

// memoryTEnv —— 把两份落点都指进 t.TempDir()，返回 (记忆根, 状态目录)。
func memoryTEnv(t *testing.T) (string, string) {
	t.Helper()
	mem := filepath.Join(t.TempDir(), "memory")
	state := filepath.Join(t.TempDir(), "state")
	t.Setenv("ZERG_MEMORY_DIR", mem)
	t.Setenv("ZERG_STATE_DIR", state)
	return mem, state
}

// memoryTInv —— 造一枚最小 invocation（`kv` 就是解析面的旗标表）。
func memoryTInv(path []string, args []string, kv map[string][]string, yes, dryRun bool) *invocation {
	if kv == nil {
		kv = map[string][]string{}
	}
	return &invocation{path: path, args: args, kv: kv, yes: yes, dryRun: dryRun}
}

// memoryTTreeSHA —— 一棵树「相对路径 → sha256」清单（零写自证用）。
func memoryTTreeSHA(t *testing.T, root string) []string {
	t.Helper()
	out := []string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		sum := sha256.Sum256(b)
		rel, _ := filepath.Rel(root, p)
		out = append(out, rel+"\t"+hex.EncodeToString(sum[:]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// memoryTAdd —— 走真命令加一条（`--yes` 真写），断言 rc=0。
func memoryTAdd(t *testing.T, text string) {
	t.Helper()
	inv := memoryTInv([]string{"memory", "add"}, nil, map[string][]string{"--text": {text}}, true, false)
	var out, errb bytes.Buffer
	if rc := cmdMemoryAdd(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`memory add %q` 应 rc=0，实得 %d（stderr=%q）", text, rc, errb.String())
	}
}

func TestMemoryCmdRoundTrip(t *testing.T) {
	mem, state := memoryTEnv(t)

	// ① 空根：ls 是「没有」而不是错（rc=0 · stdout 零字节 · stderr 一行 A 形态）
	inv := memoryTInv([]string{"memory", "ls"}, nil, nil, false, false)
	var out, errb bytes.Buffer
	if rc := cmdMemoryLs(inv, &out, &errb); rc != exitOK {
		t.Fatalf("空记忆的 `memory ls` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}

	memoryTAdd(t, "第一条：Go 工具链在 /opt/homebrew/bin/go")
	memoryTAdd(t, "第二条：素材盘挂在 /mnt/assets")

	// ls：两条 · 序号 1/2 · 正文照打
	inv = memoryTInv([]string{"memory", "ls"}, nil, nil, false, false)
	out.Reset()
	errb.Reset()
	if rc := cmdMemoryLs(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`memory ls` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(out.String(), "第一条") || !strings.Contains(out.String(), "第二条") {
		t.Fatalf("`memory ls` 没把两条都列出来：%q", out.String())
	}
	if !strings.Contains(errb.String(), "2 条") {
		t.Fatalf("`memory ls` 的 stderr 没报条数：%q", errb.String())
	}

	// show：正文逐字（stdout 只有正文 ＋ 一个换行）
	inv = memoryTInv([]string{"memory", "show"}, []string{"1"}, nil, false, false)
	out.Reset()
	errb.Reset()
	if rc := cmdMemoryShow(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`memory show 1` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if got := strings.TrimRight(out.String(), "\n"); got != "第一条：Go 工具链在 /opt/homebrew/bin/go" {
		t.Fatalf("`memory show 1` 正文不符：%q", got)
	}

	// ② 幂等：同一条再加一次 ⇒ unchanged · 盘上字节不变
	before := memoryTTreeSHA(t, mem)
	inv = memoryTInv([]string{"memory", "add"}, nil, map[string][]string{"--text": {"第一条：Go 工具链在 /opt/homebrew/bin/go"}}, true, false)
	out.Reset()
	errb.Reset()
	if rc := cmdMemoryAdd(inv, &out, &errb); rc != exitOK {
		t.Fatalf("重复 add 应 rc=0（幂等），实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(out.String(), "unchanged") {
		t.Fatalf("重复 add 应报 result=unchanged：%q", out.String())
	}
	if after := memoryTTreeSHA(t, mem); len(after) != len(before) {
		t.Fatalf("幂等档动了盘：前 %v / 后 %v", before, after)
	} else {
		for i := range before {
			if before[i] != after[i] {
				t.Fatalf("幂等档改了件：%q ⟷ %q", before[i], after[i])
			}
		}
	}

	// rm 按序号删第 1 条
	inv = memoryTInv([]string{"memory", "rm"}, []string{"1"}, nil, true, false)
	out.Reset()
	errb.Reset()
	if rc := cmdMemoryRm(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`memory rm 1` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(out.String(), "removed") {
		t.Fatalf("`memory rm 1` 应报 result=removed：%q", out.String())
	}
	es, err := memory.Open("").Entries("global", memory.TargetMemory)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || !strings.Contains(es[0], "素材盘") {
		t.Fatalf("删后应只剩「素材盘」那条，实得 %#v", es)
	}

	// 审计：add 两条 ＋ rm 一条 = 3 行
	b, rerr := os.ReadFile(filepath.Join(state, "memory_audit.jsonl"))
	if rerr != nil {
		t.Fatalf("审计没落盘：%v", rerr)
	}
	if n := strings.Count(string(b), "\n"); n != 3 {
		t.Fatalf("审计应有 3 行（add·add·rm），实得 %d：%s", n, string(b))
	}
	if !strings.Contains(string(b), "\"event\":\"memory_rm\"") {
		t.Fatalf("审计里没有 memory_rm 那一行：%s", string(b))
	}
}

func TestMemoryFamilyOverBudget(t *testing.T) {
	mem, _ := memoryTEnv(t)

	// 先把 2200 预算吃掉大半（一条 1200 chars）
	big1 := strings.Repeat("甲", 1200)
	memoryTAdd(t, big1)

	// 再加一条 1200 ⇒ 超 2200 ⇒ rc=10 ＋ 「要同批腾位」
	big2 := strings.Repeat("乙", 1200)
	inv := memoryTInv([]string{"memory", "add"}, nil, map[string][]string{"--text": {big2}}, true, false)
	var out, errb bytes.Buffer
	rc := cmdMemoryAdd(inv, &out, &errb)
	if rc != exitResource {
		t.Fatalf("超容量应 rc=%d（资源不足），实得 %d（stderr=%q）", exitResource, rc, errb.String())
	}
	for _, want := range []string{"超预算", "同批腾位", "memory rm"} {
		if !strings.Contains(errb.String(), want) {
			t.Fatalf("超容量档 stderr 缺 %q：%q", want, errb.String())
		}
	}
	// 盘未改动：只剩第一条
	es, err := memory.Open("").Entries("global", memory.TargetMemory)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || es[0] != big1 {
		t.Fatalf("超容量被拒后盘应原样（1 条），实得 %d 条", len(es))
	}
	_ = mem
}

func TestMemoryCmdRmVetoesAmbiguous(t *testing.T) {
	memoryTEnv(t)
	memoryTAdd(t, "端口 8080 是旧环境的")
	memoryTAdd(t, "端口 8080 备用机的")
	memoryTAdd(t, "素材盘挂在 /mnt/assets")

	// ④ `--text 8080` 命中两条 ⇒ rc=2 并列候选，一条都不删
	inv := memoryTInv([]string{"memory", "rm"}, nil, map[string][]string{"--text": {"8080"}}, true, false)
	var out, errb bytes.Buffer
	rc := cmdMemoryRm(inv, &out, &errb)
	if rc != exitUsage {
		t.Fatalf("歧义档应 rc=2，实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "第 1 条") || !strings.Contains(errb.String(), "第 2 条") {
		t.Fatalf("歧义档应列出两条候选：%q", errb.String())
	}
	if es, _ := memory.Open("").Entries("global", memory.TargetMemory); len(es) != 3 {
		t.Fatalf("歧义档不许删任何一条，实得 %d 条", len(es))
	}

	// 唯一片段 ⇒ 真删
	inv = memoryTInv([]string{"memory", "rm"}, nil, map[string][]string{"--text": {"备用机"}}, true, false)
	out.Reset()
	errb.Reset()
	if rc := cmdMemoryRm(inv, &out, &errb); rc != exitOK {
		t.Fatalf("唯一命中应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if es, _ := memory.Open("").Entries("global", memory.TargetMemory); len(es) != 2 {
		t.Fatalf("唯一命中删后应剩 2 条，实得 %d 条", len(es))
	}

	// 序号与 --text 同给 ⇒ 2（二选一）
	inv = memoryTInv([]string{"memory", "rm"}, []string{"1"}, map[string][]string{"--text": {"8080"}}, true, false)
	out.Reset()
	errb.Reset()
	if rc := cmdMemoryRm(inv, &out, &errb); rc != exitUsage {
		t.Fatalf("序号＋--text 同给应 rc=2，实得 %d", rc)
	}

	// 危险档不吃 posarity 闸（`posarity.go` 闸外棘轮）⇒ rm 自己点名多余的枚数
	inv = memoryTInv([]string{"memory", "rm"}, []string{"1", "2"}, nil, true, false)
	out.Reset()
	errb.Reset()
	if rc := cmdMemoryRm(inv, &out, &errb); rc != exitUsage {
		t.Fatalf("`memory rm 1 2` 应 rc=2（多余位置参数），实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "多余位置参数") || !strings.Contains(errb.String(), `"2"`) {
		t.Fatalf("多余位置参数应逐项点名：%q", errb.String())
	}
	if es, _ := memory.Open("").Entries("global", memory.TargetMemory); len(es) != 2 {
		t.Fatalf("多余位置参数档不许删任何一条，实得 %d 条", len(es))
	}
}

func TestMemoryCmdWritesNeedYes(t *testing.T) {
	mem, state := memoryTEnv(t)

	// ⑤ 缺 --yes ⇒ 2 且一个目录都不建
	inv := memoryTInv([]string{"memory", "add"}, nil, map[string][]string{"--text": {"不该落盘的一条"}}, false, false)
	var out, errb bytes.Buffer
	if rc := cmdMemoryAdd(inv, &out, &errb); rc != exitUsage {
		t.Fatalf("缺 --yes 应 rc=2，实得 %d（stderr=%q）", rc, errb.String())
	}
	if _, err := os.Stat(mem); !os.IsNotExist(err) {
		t.Fatalf("缺 --yes 却建了记忆根（或判不了）：%v", err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("缺 --yes 却写了审计目录：%v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("用法错档 stdout 应零字节，实得 %d 字节", out.Len())
	}

	// 危险档不吃 posarity 闸 ⇒ add 自己点名多余位置参数（正文只认 --text）
	inv = memoryTInv([]string{"memory", "add"}, []string{"随手写成位置参数"}, nil, true, false)
	out.Reset()
	errb.Reset()
	if rc := cmdMemoryAdd(inv, &out, &errb); rc != exitUsage {
		t.Fatalf("`memory add 位置参数` 应 rc=2，实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "多余位置参数") {
		t.Fatalf("add 的多余位置参数应点名：%q", errb.String())
	}
	if _, err := os.Stat(mem); !os.IsNotExist(err) {
		t.Fatalf("多余位置参数档却建了记忆根：%v", err)
	}
}

func TestMemoryFamilyDryRunZeroWrite(t *testing.T) {
	mem, state := memoryTEnv(t)

	inv := memoryTInv([]string{"memory", "add"}, nil, map[string][]string{"--text": {"干跑不写"}}, false, true)
	var out, errb bytes.Buffer
	if rc := cmdMemoryAdd(inv, &out, &errb); rc != exitOK {
		t.Fatalf("干跑应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(out.String(), "planned") {
		t.Fatalf("干跑应报 result=planned：%q", out.String())
	}
	// ⑦ 干跑零写：记忆根与状态目录都不存在
	if _, err := os.Stat(mem); !os.IsNotExist(err) {
		t.Fatalf("干跑建了记忆根：%v", err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("干跑写了审计：%v", err)
	}
}

// memoryTAddSrc —— 走真命令加一条并指定出处（`--source`），断言 rc=0。
func memoryTAddSrc(t *testing.T, text, source string) {
	t.Helper()
	kv := map[string][]string{"--text": {text}}
	if source != "" {
		kv["--source"] = []string{source}
	}
	inv := memoryTInv([]string{"memory", "add"}, nil, kv, true, false)
	var out, errb bytes.Buffer
	if rc := cmdMemoryAdd(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`memory add %q --source %q` 应 rc=0，实得 %d（stderr=%q）", text, source, rc, errb.String())
	}
}

// memoryTLsUsage —— 跑一次 `memory ls --usage`，返回 (stdout, stderr)。
// 旗标直接写进 `inv.kv`（与解析面收下后的形状同：布尔旗标 = `{"true"}`）。
func memoryTLsUsage(t *testing.T) (string, string) {
	t.Helper()
	inv := memoryTInv([]string{"memory", "ls"}, nil, map[string][]string{"--usage": {"true"}}, false, false)
	var out, errb bytes.Buffer
	if rc := cmdMemoryLs(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`memory ls --usage` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	return out.String(), errb.String()
}

// memoryTParseUsageLine —— 解析 `--usage` 汇总行「用量 x/y 字符 · n 条」。
func memoryTParseUsageLine(t *testing.T, out string) (chars, limit, n int) {
	t.Helper()
	line, _, _ := strings.Cut(out, "\n")
	if _, err := fmt.Sscanf(line, "用量 %d/%d 字符 · %d 条", &chars, &limit, &n); err != nil {
		t.Fatalf("`--usage` 首行应是「用量 x/y 字符 · n 条」，实得 %q（%v）", line, err)
	}
	return chars, limit, n
}

// TestMemoryUsageFlagSummaryAndSource —— T3：`--usage` 先出汇总（数字与包内口径同值）、
// 列里带 `source`；add 之后数字确实随动；provenance 里查不到的条目显示 `-`。
func TestMemoryUsageFlagSummaryAndSource(t *testing.T) {
	mem, _ := memoryTEnv(t)
	memoryTAddSrc(t, "alpha", "web")
	memoryTAddSrc(t, "beta", "")

	out, _ := memoryTLsUsage(t)
	chars, limit, n := memoryTParseUsageLine(t, out)

	// ① 汇总数字 = memory 包的现算读数（`Store.Usage`）⇒ 与 `Apply` 的 `Result.Usage` 同一把尺
	wantN, wantChars, wantLimit := memory.Open("").Usage("global", memory.TargetMemory)
	if n != wantN || chars != wantChars || limit != wantLimit {
		t.Fatalf("`--usage` 汇总与包内读数不符：得 %d 条/%d chars/上限 %d，包说 %d/%d/%d",
			n, chars, limit, wantN, wantChars, wantLimit)
	}
	// ② 上限与 `memory.Limits()` 对齐（唯一真源）
	if defLimit, _ := memory.Limits(); limit != defLimit {
		t.Fatalf("上限 %d 与 memory.Limits() 的 %d 不符", limit, defLimit)
	}
	// ③ `source` 列在表头，且两条各自带出处（web / user=add 缺省）
	if !strings.Contains(out, "\tsource\t") {
		t.Fatalf("`--usage` 的列里没有 source：%q", out)
	}
	if !strings.Contains(out, "\tweb\t") {
		t.Fatalf("web 出处没落在行里：%q", out)
	}
	if !strings.Contains(out, "\tuser\t") {
		t.Fatalf("缺省 user 出处没落在行里：%q", out)
	}

	// ④ add 后数字随动（条数 +1 · 字符数变大）
	memoryTAddSrc(t, "gamma", "model")
	out2, _ := memoryTLsUsage(t)
	chars2, limit2, n2 := memoryTParseUsageLine(t, out2)
	if n2 != n+1 {
		t.Fatalf("add 后条数应 %d，实得 %d（%q）", n+1, n2, out2)
	}
	if chars2 <= chars || limit2 != limit {
		t.Fatalf("add 后字符数应变大、上限不变：前 %d/%d · 后 %d/%d", chars, limit, chars2, limit2)
	}
	if got := len(strings.Split(strings.TrimRight(out2, "\n"), "\n")) - 2; got != n2 {
		// 汇总行 1 + 表头 1 ⇒ 明细行数 = 总行数 - 2
		t.Fatalf("明细行数与汇总条数不符：%q（汇总 %d 条 · 明细 %d 行）", out2, n2, got)
	}

	// ⑤ 查不到出处（直接落盘的条目，未经 Apply 记 provenance）⇒ `-`，不猜来源
	p := filepath.Join(mem, "global", "MEMORY.md")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("追加记忆文件失败：%v", err)
	}
	if _, err := f.WriteString("\n§\ndelta\n"); err != nil {
		_ = f.Close()
		t.Fatalf("追加记忆文件失败：%v", err)
	}
	_ = f.Close()
	out3, _ := memoryTLsUsage(t)
	if _, _, n3 := memoryTParseUsageLine(t, out3); n3 != n2+1 {
		t.Fatalf("直接落盘一条后条数应 %d，实得 %d", n2+1, n3)
	}
	if !strings.Contains(out3, "\t-\t") {
		t.Fatalf("provenance 查不到的条目应显示 `-`：%q", out3)
	}

	// ⑥ `show` 的说明行也带出处（正文 stdout 逐字不变）
	inv := memoryTInv([]string{"memory", "show"}, []string{"1"}, nil, false, false)
	var sout, serr bytes.Buffer
	if rc := cmdMemoryShow(inv, &sout, &serr); rc != exitOK {
		t.Fatalf("`memory show 1` 应 rc=0，实得 %d（stderr=%q）", rc, serr.String())
	}
	if got := strings.TrimRight(sout.String(), "\n"); got != "alpha" {
		t.Fatalf("`memory show 1` 的 stdout 应只有正文：%q", got)
	}
	if !strings.Contains(serr.String(), "出处 web") {
		t.Fatalf("`memory show 1` 的说明行没报出处：%q", serr.String())
	}
}

// TestMemoryCmdLsPlainBytesUnchanged —— 兼容面：**不带** `--usage` 时 `memory ls` 的 stdout
// 与改动前逐字相同（固定输入 ⇒ 写死期望字节，不做「形态像不像」的松判）。
func TestMemoryCmdLsPlainBytesUnchanged(t *testing.T) {
	memoryTEnv(t)
	memoryTAddSrc(t, "alpha", "web")
	memoryTAddSrc(t, "beta", "")

	inv := memoryTInv([]string{"memory", "ls"}, nil, nil, false, false)
	var out, errb bytes.Buffer
	if rc := cmdMemoryLs(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`memory ls` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	// 改前那一份：表头 4 列（index/target/chars/text）＋ 每行 TSV，无汇总行、无 source 列。
	const want = "index\ttarget\tchars\ttext\n" +
		"1\tmemory\t5\talpha\n" +
		"2\tmemory\t4\tbeta\n"
	if out.String() != want {
		t.Fatalf("不带 `--usage` 的 stdout 必须逐字不变：\n want=%q\n got =%q", want, out.String())
	}
	if strings.Contains(out.String(), "用量") || strings.Contains(out.String(), "source") {
		t.Fatalf("不带 `--usage` 时不许出现汇总行/source 列：%q", out.String())
	}
	// stderr 的既有说明行也照旧（只报条数，不报用量）
	if !strings.Contains(errb.String(), "2 条") || strings.Contains(errb.String(), "用量") {
		t.Fatalf("不带 `--usage` 的 stderr 说明行变了：%q", errb.String())
	}
}

func TestMemoryCmdIndexAndScopeRejected(t *testing.T) {
	memoryTEnv(t)
	memoryTAdd(t, "只有一条")

	// ⑥ 序号越界 / 非数字 ⇒ 2
	for _, bad := range []string{"0", "9", "x"} {
		inv := memoryTInv([]string{"memory", "show"}, []string{bad}, nil, false, false)
		var out, errb bytes.Buffer
		if rc := cmdMemoryShow(inv, &out, &errb); rc != exitUsage {
			t.Fatalf("`memory show %s` 应 rc=2，实得 %d（stderr=%q）", bad, rc, errb.String())
		}
	}

	// scope 形状不合（`..` / 绝对路径 / 多层级）⇒ 2（不许被 normalize 悄悄吃掉）
	for _, bad := range []string{"../x", "agents/../etc", "/abs", "agents/a/b"} {
		inv := memoryTInv([]string{"memory", "ls"}, nil, map[string][]string{"--scope": {bad}}, false, false)
		var out, errb bytes.Buffer
		if rc := cmdMemoryLs(inv, &out, &errb); rc != exitUsage {
			t.Fatalf("`--scope %s` 应 rc=2，实得 %d（stderr=%q）", bad, rc, errb.String())
		}
	}

	// 合法 scope：agents/<id> 落进自己的目录
	inv := memoryTInv([]string{"memory", "add"}, nil,
		map[string][]string{"--text": {"agent 专属一条"}, "--scope": {"agents/a1"}}, true, false)
	var out, errb bytes.Buffer
	if rc := cmdMemoryAdd(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`--scope agents/a1` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if es, _ := memory.Open("").Entries("agents/a1", memory.TargetMemory); len(es) != 1 {
		t.Fatalf("agents/a1 应有 1 条，实得 %d", len(es))
	}
	if es, _ := memory.Open("").Entries("global", memory.TargetMemory); len(es) != 1 {
		t.Fatalf("global 不该被 agents/a1 的写入污染，实得 %d 条", len(es))
	}
}
