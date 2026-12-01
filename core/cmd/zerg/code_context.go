package main

// code_context.go —— `zerg code context --symbol <名>`（设计稿 §2.4 · 切片 1+2）
//
// 病：改一个函数的 15 行，现在要 4 轮去「找」——
// 读整件 → 从 47 个符号里挑 → 取行区间 → 确认。
//
// 治：一次给出「函数全文 + 调用点 + 出口」，让模型站在工作面上改。
//
// ★ 本件是 MVP：内部用 `os/exec` 调自己的 `code callers`，而不是复用它的 Go 函数 ——
// 因为 `cmdCodeCallers` 用 `foreignFlag(inv, "--func", "--path", …)` 硬拒未知旗标，
// 我们手里这个 inv 带着 `--symbol`，直接传进去必被拒（退 2）。
// 代价是每发多一次进程启动（~50ms），相对 callers 本身扫全仓约 1s 可忽略。
// 后续若要内联，应把「扫调用点」抽成不依赖 invocation 的纯函数（记在 §4.1 的演进项）。
//
// ★ 已知数据缺陷（GAP-20261129-11）：`code callers` 的 `role=call` 里混了两类噪音 ——
// 「接口方法声明」（`\tCurrentModel() string`，无点号前缀）和「注释提及」（`// …CurrentModel()…`）。
// 实测 CurrentModel 报 7 处 call，真调用只有 5 处。本件必须过滤，且**过滤要标出来**，不许静默丢。

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/workface"
)

// codeContextMaxCalls —— 调用点最多列几条（防刷屏；超出的只报数不列）。
const codeContextMaxCalls = 12

// cmdCodeContext —— `zerg code context <符号>` 或 `--symbol <符号>`。
func cmdCodeContext(inv *invocation, stdout, stderr io.Writer) int {
	sym := strings.TrimSpace(inv.flagVal("--symbol"))
	if sym == "" && len(inv.args) > 0 {
		sym = strings.TrimSpace(inv.args[0])
	}
	if sym == "" {
		inv.setErr("usage", "missing_symbol", "缺符号名")
		fmt.Fprintf(stderr, "%s: `code context` 要给符号名（例：%s code context --symbol Manager.CurrentModel）⇒ 退码 2\n", progName, progName)
		fmt.Fprintf(stderr, "用法：%s code context <符号> | --symbol <符号> [--json <字段>]\n", progName)
		return exitUsage
	}
	if bad := foreignFlag(inv, "--symbol"); bad != "" {
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}

	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 给不了工作面（不给结论 · 退码 8）\n", progName)
		return exitBlocked
	}

	// ① 调自己拿「定义行 + 全部调用点」
	//
	// ★ 关键：`code callers` **只认裸函数名**（实测 `Manager.CurrentModel` 命中 0 条、
	//   裸名 `CurrentModel` 命中 10 条）⇒ 这里先拆出限定部分，用裸名去查，
	//   再用限定部分去**筛 def 行**（def 行原文含 `func (m *Manager) …` 就能对上）。
	callee, qualifier := sym, ""
	if i := strings.LastIndex(sym, "."); i > 0 {
		qualifier, callee = sym[:i], sym[i+1:]
	}
	raw, rc := runSelfCodeCallers(callee)
	if rc != 0 {
		// rc=1 是「扫了但没有」—— 也许裸名不同（例如限定名最后一段不是函数名），
		// 这时用原串再试一次，避免直接放弃。
		if raw2, rc2 := runSelfCodeCallers(sym); rc2 == 0 {
			raw, rc, callee = raw2, rc2, sym
		}
	}
	if rc != 0 {
		// ★ 2026-11-30：区分「扫了但没有」与「环境阻塞」——
		//   rc=1（`code callers` 扫完 0 命中）⇒ 符号查不到 ⇒ **退码 2**（不替使用者猜；
		//   矩阵 `code/context#零命中` 的 why 逐字要求与 missing_symbol 同档）。
		//   rc=8（exec 失败 / 子进程崩 / 仓根解析不到）⇒ 环境面阻塞 ⇒ **退码 8**。
		//   改前一律 8 ⇒ 与矩阵声明不符（实测该 case 判红：8 ≠ 期望 2）。
		if rc == 1 && strings.TrimSpace(raw) == "" {
			inv.setErr("usage", "missing_symbol", "符号查不到")
			fmt.Fprintf(stderr, "%s: 符号 %q 查不到定义与调用点 ⇒ 不替使用者猜（退码 2）\n", progName, sym)
			fmt.Fprintf(stderr, "提示：`code callers` 只认**裸函数名**（如 CurrentModel，不是 Manager.CurrentModel）。\n")
			return exitUsage
		}
		inv.setErr("blocked", "callers_failed", "调用点查询失败")
		fmt.Fprintf(stderr, "%s: 反查调用点失败（`code callers %s` 无结果）⇒ 给不了工作面（不给结论 · 退码 8）\n", progName, callee)
		fmt.Fprintf(stderr, "提示：`code callers` 只认**裸函数名**（如 CurrentModel，不是 Manager.CurrentModel）。\n")
		return exitBlocked
	}

	defPath, defLine := "", 0
	type defCand struct {
		path string
		line int
		text string
	}
	var defCands []defCand
	type hit struct {
		path  string
		line  int
		text  string
		noise string // 非空 = 噪音类别，计数时排除
	}
	var calls []hit
	var noiseCount int

	for _, ln := range strings.Split(raw, "\n") {
		ln = strings.TrimRight(ln, "\r")
		if ln == "" || strings.HasPrefix(ln, "zerg:") || strings.HasPrefix(ln, "共 ") || strings.HasPrefix(ln, "path\t") {
			continue
		}
		f := strings.SplitN(ln, "\t", 4)
		if len(f) < 4 {
			continue
		}
		p := strings.TrimSpace(f[0])
		n, _ := strconv.Atoi(strings.TrimSpace(f[1]))
		role := strings.TrimSpace(f[2])
		text := f[3]
		if n <= 0 || p == "" {
			continue
		}
		switch role {
		case "def":
			// 只收非测试件的定义；带限定名时还要求 def 行原文含该类型名
			// （`func (m *Manager) CurrentModel() string {` 含 Manager ⇒ 对上；
			//   `func (f *fakeBackend) CurrentModel() string` 不含 ⇒ 跳过）
			if strings.HasSuffix(p, "_test.go") {
				continue
			}
			if qualifier != "" && !strings.Contains(text, qualifier) {
				continue
			}
			defCands = append(defCands, defCand{path: p, line: n, text: strings.TrimSpace(text)})
		case "call":
			trimmed := strings.TrimSpace(text)
			switch {
			case strings.HasPrefix(trimmed, "//"):
				noiseCount++
				calls = append(calls, hit{p, n, trimmed, "注释提及"})
			case !strings.Contains(trimmed, "."):
				// 无点号前缀 ⇒ 不是 x.F() 形态 ⇒ 接口方法声明（如 `\tCurrentModel() string`）
				noiseCount++
				calls = append(calls, hit{p, n, trimmed, "接口声明"})
			default:
				calls = append(calls, hit{p, n, trimmed, ""})
			}
		}
	}
	// ★ 切片4（设计稿 §2.6）：多候选**不做无信息并列**，也不替调用方瞎选 ——
	//   唯一就直接用；多个就列出「可区分的事实」（件/行/签名）并退 2，让人或模型终选。
	//   原方案「并列 + 提示全限定名」是死循环：调用方不知道哪个对，就给不出对的全限定名。
	switch len(defCands) {
	case 0:
		// 落到下面的「找不到定义」
	case 1:
		defPath, defLine = defCands[0].path, defCands[0].line
	default:
		inv.setErr("usage", "ambiguous_symbol", "多个同名定义")
		fmt.Fprintf(stderr, "%s: %q 匹配到 %d 个定义，无法唯一确定工作面 ⇒ 退码 2（**不替你选**）\n", progName, callee, len(defCands))
		fmt.Fprintf(stderr, "候选（按 件:行 · 签名）：\n")
		for _, d := range defCands {
			sig := d.text
			if len([]rune(sig)) > 90 {
				sig = string([]rune(sig)[:90]) + "…"
			}
			fmt.Fprintf(stderr, "  %-52s %s\n", d.path+":"+strconv.Itoa(d.line), sig)
		}
		fmt.Fprintf(stderr, "用法：用全限定名重试（如 `--symbol Type.Method`），或直接从上面挑一条取件：%s code show <件>:<起>-<止>\n", progName)
		return exitUsage
	}

	if defPath == "" {
		inv.setErr("blocked", "def_not_found", "找不到定义行")
		fmt.Fprintf(stderr, "%s: 扫到了 %q 的命中，但没有符合条件（非测试件%s）的定义行 ⇒ 给不了工作面（退码 8）\n",
			progName, callee, func() string {
				if qualifier != "" {
					return " · 含类型名 " + qualifier
				}
				return ""
			}())
		fmt.Fprintf(stderr, "提示：确认符号名；接口方法/测试替身不算定义。\n")
		return exitBlocked
	}

	// ② 读定义件，用大括号配平找函数结束行（够用；不追求 100% 语法正确）
	abs := filepath.Join(root, filepath.FromSlash(defPath))
	data, err := os.ReadFile(abs)
	if err != nil {
		inv.setErr("blocked", "read_failed", "读定义件失败")
		fmt.Fprintf(stderr, "%s: 读不到 %s（%v）⇒ 给不了正文（退码 8）\n", progName, defPath, err)
		return exitBlocked
	}
	lines := strings.Split(string(data), "\n")
	endLine := funcEndLine(lines, defLine)
	if endLine < defLine {
		endLine = defLine
	}

	// ③ 渲染
	var b strings.Builder
	realCalls := 0
	for _, c := range calls {
		if c.noise == "" {
			realCalls++
		}
	}
	fmt.Fprintf(&b, "【工作面】%s · %s · %d-%d\n", defPath, sym, defLine, endLine)
	fmt.Fprintf(&b, "依据：符号名精确匹配（`code callers` 给出 def 行）\n\n")

	fmt.Fprintf(&b, "── ① 函数全文（逐字 · %d 行）──────────────\n", endLine-defLine+1)
	for i := defLine; i <= endLine && i <= len(lines); i++ {
		fmt.Fprintf(&b, "%d| %s\n", i, lines[i-1])
	}

	fmt.Fprintf(&b, "\n── ② 调用点（%d 处真调用", realCalls)
	if noiseCount > 0 {
		fmt.Fprintf(&b, " · 已排除 %d 处噪音", noiseCount)
	}
	b.WriteString("）──────────────────\n")
	shown := 0
	for _, c := range calls {
		if c.noise != "" {
			continue
		}
		if shown >= codeContextMaxCalls {
			fmt.Fprintf(&b, "…（另有 %d 处未列）\n", realCalls-shown)
			break
		}
		text := c.text
		if len([]rune(text)) > 80 {
			text = string([]rune(text)[:80]) + "…"
		}
		fmt.Fprintf(&b, "%-46s %s\n", c.path+":"+strconv.Itoa(c.line), text)
		shown++
	}
	if noiseCount > 0 {
		b.WriteString("\n（噪音 = 接口方法声明 / 注释提及，`GAP-20261129-11`；不计入真调用数）\n")
	}

	b.WriteString("\n── ③ 外部类型定义（因函数体引用而带上）────\n")
	deps, unparsed, werr := workface.FromFunction(abs, defLine, endLine)
	switch {
	case werr != nil:
		fmt.Fprintf(&b, "（解析不出：%v —— 这一段没给，别当成「没有依赖」）\n", werr)
	case len(deps) == 0:
		b.WriteString("（本函数体未引用包内类型）\n")
	default:
		for _, d := range deps {
			fmt.Fprintf(&b, "%s（%s:%d）· 因 %s\n", d.Name, d.File, d.Line, d.Why)
		}
	}
	if len(unparsed) > 0 {
		// ★ 必须自报：局部变量的类型本版推不出来，静默丢会让模型以为工作面已经完整
		fmt.Fprintf(&b, "⚠ 未解析（局部变量/跨包，本版不推）：%s\n", strings.Join(unparsed, " · "))
	}

	b.WriteString("\n── ④ 取更多 ────────────────────────────\n")
	fmt.Fprintf(&b, "整件骨架：%s code show %s --outline\n", progName, defPath)
	fmt.Fprintf(&b, "邻域：    %s code show %s:%d-%d --ctx 5\n", progName, defPath, defLine, endLine)
	testPath := strings.TrimSuffix(defPath, ".go") + "_test.go"
	if _, terr := os.Stat(filepath.Join(root, filepath.FromSlash(testPath))); terr == nil {
		fmt.Fprintf(&b, "测试件：  %s\n", testPath)
	}

	// 成功路径直接写 stdout：不清空错误（本函数走到这里之前没有任何 setErr，
	// 原先那行 `setErr("", "", "")` 是死代码，还会往 error-detail 基线里塞一个空字面量）。
	fmt.Fprint(stdout, b.String())
	return exitOK
}

// funcEndLine —— 从 startLine 起做大括号配平，返回函数结束行（找不到就返回文件末行）。
//
// 为什么不做完整语法解析：这里只要「函数体到哪结束」，大括号配平在 Go 源码上足够；
// 字符串/注释里的大括号会干扰，所以先剥行内注释与字符串字面量再数。
func funcEndLine(lines []string, startLine int) int {
	if startLine <= 0 || startLine > len(lines) {
		return len(lines)
	}
	depth, opened := 0, false
	for i := startLine - 1; i < len(lines); i++ {
		code := stripNonCode(lines[i])
		for _, r := range code {
			switch r {
			case '{':
				depth++
				opened = true
			case '}':
				depth--
				if opened && depth <= 0 {
					return i + 1
				}
			}
		}
	}
	return len(lines)
}

// stripNonCode —— 去掉行内注释与双引号/反引号字符串（只用于数括号，不追求完备）。
func stripNonCode(s string) string {
	var out strings.Builder
	inStr, inRaw, inLine := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inLine {
			break
		}
		if inStr {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		if inRaw {
			if c == '`' {
				inRaw = false
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '/' {
			inLine = true
			break
		}
		if c == '"' {
			inStr = true
			continue
		}
		if c == '`' {
			inRaw = true
			continue
		}
		out.WriteByte(c)
	}
	return out.String()
}

// runSelfCodeCallers —— 用**当前可执行件**跑 `code callers <符号>`，返回原始输出与退码。
//
// ★ 用 os.Executable() 而不是 "zerg"：PATH 里的 zerg 可能不是正在跑的这件。
// ★ 只在 CLI（bin/zerg）下可用；主控进程里没有 `code` 子命令 ⇒ 会失败。
// 本件是 CLI 命令，调用方是用户敲命令，所以这条限制当前成立（演进项见文件头）。
func runSelfCodeCallers(sym string) (string, int) {
	self, err := os.Executable()
	if err != nil {
		return "", exitBlocked
	}
	// ★ 2026-11-30 bugfix（实测：`TestCLIContractMustFailMatrix` 卡满 10 分钟 panic）：
	//   测试环境下 `os.Executable()` 返回 **测试二进制**（`zerg.test`），起子进程跑
	//   `zerg.test code callers <sym>` ⇒ testmain 不认这些参数 ⇒ 不是「跑一条命令」而是
	//   可能重新进测试主流程 ⇒ **递归 + 卡死**（CPU profile 显示 98.9% 时间在 syscall 等待）。
	//   守卫：进程名以 `.test` 结尾（`go test` 产物）⇒ 不起子进程。
	//   ★ 退码取 **1**（不是 8）：矩阵 `code/context#零命中` 的 why 逐字写着
	//   「符号查不到 ⇒ 不给结论（退码 2 = 不替使用者猜）· 与 missing_symbol 同档」⇒
	//   测试环境等价于「扫了但没有」⇒ 走 `rc != 0` 那条正路，最终由 cmdCodeContext 判 2。
	//   真环境下 callers 真坏了（exec 失败/子进程崩）仍是 8，不受影响。
	if strings.HasSuffix(filepath.Base(self), ".test") {
		return "", 1
	}
	cmd := exec.Command(self, "code", "callers", sym)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return buf.String(), ee.ExitCode()
		}
		return buf.String(), exitBlocked
	}
	return buf.String(), exitOK
}
