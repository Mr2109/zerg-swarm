package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// taskPrefetch —— 任务开跑前的**系统预检索**（Mr2109 2026-11-16 定：「系统要帮模型快速找到它需要的内容」）。
//
// 背景：执行器只给模型 `zerg` / `doc_search` / `write_file` / `patch_file` 四个工具，
// 模型开局没有地图 ⇒ 一轮轮 `zerg code show` 整文件（实测单次回执 9.5K 字、单任务 100+ 轮）。
// 方案 A（Mr2109 2026-11-16 拍）：**不猜自然语言**，只用任务自带的结构化字段——
// slice_id、steps[].Text 里反引号包住的串、acceptance[] 里的 ASCII 标识符。
// 抽不出标识符 ⇒ **不注入**（宁缺勿滥，不拿猜测的噪声占上下文）。
//
// 上限（防拖慢）：命中 ≤12 条 / 扫 ≤6000 件 / 单件 ≤256KB。
func taskPrefetch(sliceID string, steps []TaskStep, acceptance []string) string {
	return taskPrefetchUntil(sliceID, steps, acceptance, time.Now().Add(2*time.Second))
}

func taskPrefetchUntil(sliceID string, steps []TaskStep, acceptance []string, deadline time.Time) string {
	kws := structuredKeywords(sliceID, steps, acceptance)
	if len(kws) == 0 {
		return ""
	}
	root := detectRepoRoot()
	if root == "" {
		return ""
	}
	type hit struct {
		file string
		line int
		text string
	}
	var hits []hit
	files := 0
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return filepath.SkipAll // 预算到：不再扫（慢盘上这一步能省几分钟）
		}
		if info.IsDir() {
			base := filepath.Base(path)
			if base == ".git" || base == "tmp" || base == "vendor" || base == "node_modules" || base == ".zerg" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || info.Size() > 256<<10 {
			return nil
		}
		files++
		if files > 6000 || len(hits) >= 12 {
			return filepath.SkipDir
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		for i, ln := range strings.Split(string(data), "\n") {
			for _, kw := range kws {
				if strings.Contains(ln, kw) {
					hits = append(hits, hit{file: rel, line: i + 1, text: strings.TrimSpace(truncateRunes(ln, 120))})
					break
				}
			}
			if len(hits) >= 12 {
				return filepath.SkipDir
			}
		}
		return nil
	})
	if len(hits) == 0 {
		return ""
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].file != hits[j].file {
			return hits[i].file < hits[j].file
		}
		return hits[i].line < hits[j].line
	})
	// ★ 2026-11-29（设计稿 v1.0 §2.1 落点A · 切片5 增强）：
	//   原来的输出只有「件:行 + 原文」，模型拿到还得自己判断这一行属于哪个函数、
	//   然后翻整件（实测这就是它扑向 code show 整件读的起点）。
	//   现在把**所在符号**标出来：模型据此可以直接 `zerg code context --symbol <名>`，
	//   一次拿到函数全文 + 调用点 + 类型定义（这三段就是「工作面」）。
	//
	//   为什么只标符号名、不直接注入全文：定稿落点A 的口径是「注入 + 标注」，不是灌正文 ——
	//   灌正文会让 prompt 体积随命中数线性膨胀，与「宁可少给」冲突。
	var b strings.Builder
	b.WriteString("\n\n## 相关位置（系统预检索 · 取自任务自带字段）\n")
	b.WriteString("取片段：`zerg code show <件>:<起>-<止>`　取工作面：`zerg code context --symbol <名>`\n")
	// ★ 2026-12-14（Mr2109 拍板 · 双保险第一道）：**大文件先看索引**。
	//   实测三条会话 126 次 code 调用里 `--outline` 0 次 ⇒ 模型不知道有索引面，
	//   只能一次一个符号地刨（单件被查 12 次、29.7 分钟）。这里把索引写成**纪律条款**，
	//   与 `code show` 自己的 stderr 提示（第二道）配套：一处教「该用」，一处教「怎么用」。
	b.WriteString("★ 大文件（>400 行）**先看索引**：`zerg code show <件> --outline`（符号+签名+行号，一行一条），再按行段取；✗ 不要对 >2000 行的件整件读（会被硬顶，只看到前 2000 行）。\n")
	for _, h := range hits {
		sym := enclosingSymbol(h.file, h.line)
		if sym != "" {
			b.WriteString("- " + h.file + ":" + strconv.Itoa(h.line) + "  〔在 " + sym + " 内〕  " + h.text + "\n")
			continue
		}
		b.WriteString("- " + h.file + ":" + strconv.Itoa(h.line) + "  " + h.text + "\n")
	}
	return b.String()
}

// prefetchWithBudget —— 带硬预算的预检索：慢盘/大仓扫不完就**放弃**（返回空），绝不阻塞任务。
// 2026-11-16 实测教训：无预算的 filepath.Walk 在 AHZ 卷上能把持锁段卡死 2.5 小时。
func prefetchWithBudget(sliceID string, steps []TaskStep, acceptance []string, budget time.Duration) string {
	ch := make(chan string, 1)
	go func() { ch <- taskPrefetch(sliceID, steps, acceptance) }()
	select {
	case out := <-ch:
		return out
	case <-time.After(budget):
		return ""
	}
}

// structuredKeywords —— 只从结构化字段抽**标识符**（不猜自然语言）。
func structuredKeywords(sliceID string, steps []TaskStep, acceptance []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if !isIdentifierToken(s) || seen[s] || len(out) >= 8 {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	add(sliceID)
	for _, st := range steps {
		for _, seg := range quotedSegments(st.Text) {
			add(seg)
		}
	}
	for _, a := range acceptance {
		for _, tok := range identTokens(a) {
			add(tok)
		}
	}
	return out
}

// quotedSegments —— 反引号/双引号包住的片段。
func quotedSegments(s string) []string {
	var out []string
	for _, q := range []string{"`", "\""} {
		parts := strings.Split(s, q)
		for i := 1; i < len(parts); i += 2 {
			out = append(out, parts[i])
		}
	}
	return out
}

// identTokens —— 从一段文本里挑「像标识符」的词。
func identTokens(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(s, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.' || r == '/' || r == ':')
	}) {
		if isIdentifierToken(w) {
			out = append(out, w)
		}
	}
	return out
}

// isIdentifierToken —— 只看 ASCII 主体：≥4 个 ASCII 字母/数字/下划线，且不含非 ASCII（中文一律不猜）。
func isIdentifierToken(s string) bool {
	if s == "" {
		return false
	}
	ascii := 0
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			ascii++
		}
	}
	return ascii >= 4
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// detectRepoRoot —— 仓根。三路找，任何一路命中即可，全不中返回空（安全降级）。
//
//	① 当前工作目录向上找（服务/worktree 里跑时最先命中）
//	② 本文件编译期路径向上找（`runtime.Caller(0)`；跨机部署时该路径不存在 ⇒ 自然跳过）
//	③ 可执行文件所在目录向上找（装在 <repo>/bin/ 下时命中）
//
// ★ 2026-11-29：去掉原来的第三个分支「固定 /Volumes/AHZ/… 路径」——那是开发机专有，
// 换台机器就永远返回空；而且它是**静默**的（调用方拿到 "" 只退化成不带符号标注，
// 没人会发现仓根根本没找到）。现在三路都失败才返回空，且不再有任何本机绝对路径。
func detectRepoRoot() string {
	probe := func(start string) string {
		if start == "" {
			return ""
		}
		for d := start; d != "/" && d != "." && d != ""; d = filepath.Dir(d) {
			// 命中 `<d>/core/go.mod` ⇒ d 就是仓根（仓里 core/ 是一个子模块）
			if _, err := os.Stat(filepath.Join(d, "core", "go.mod")); err == nil {
				return d
			}
			// 命中 `<d>/go.mod`：若 d 本身叫 core（= 站在 core 里），仓根是它的父目录。
			// ★ 这一条不能省：测试在 core/internal/api 下跑，向上第一处 go.mod 就是 core/go.mod，
			//   直接返回 d 会把「core」当成仓根，拼出的路径变成 core/agent/... 而全落空。
			if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
				if filepath.Base(d) == "core" {
					return filepath.Dir(d)
				}
				return d
			}
		}
		return ""
	}
	// ① 工作目录
	if wd, err := os.Getwd(); err == nil {
		if r := probe(wd); r != "" {
			return r
		}
	}
	// ② 本文件编译期路径
	if _, thisFile, _, ok := runtime.Caller(0); ok {
		if r := probe(filepath.Dir(thisFile)); r != "" {
			return r
		}
	}
	// ③ 可执行件目录
	if exe, err := os.Executable(); err == nil {
		if resolved, err2 := filepath.EvalSymlinks(exe); err2 == nil {
			exe = resolved
		}
		if r := probe(filepath.Dir(exe)); r != "" {
			return r
		}
	}
	return ""
}

// enclosingSymbol —— 给「件:行」，返回包含该行的函数名（`Type.Method` 或裸函数名）。
//
// 用途：让预检索的命中点能直接对接 `zerg code context --symbol <名>`。
// 解析失败/不在任何函数体内（如包级 var/const）就返回空 —— 空不等于错，
// 渲染层据此退化成不带符号标注的普通指针。
//
// 只 parse 单个文件（调用方已按 ≤12 条命中、单件 ≤256KB 限制过），代价可忽略。
func enclosingSymbol(relFile string, line int) string {
	root := detectRepoRoot()
	if root == "" {
		return ""
	}
	abs := filepath.Join(root, filepath.FromSlash(relFile))
	src, err := os.ReadFile(abs)
	if err != nil {
		return ""
	}
	fset := token.NewFileSet()
	// ★ parser.ParseComments 必需：不带它 `fd.Doc` 恒为 nil，
	//   紧贴函数的说明注释就落不进该函数的行范围（实测 manager.go:815 就是这么漏的）。
	f, perr := parser.ParseFile(fset, abs, src, parser.ParseComments)
	if perr != nil {
		return ""
	}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		start := fset.Position(fd.Pos()).Line
		// ★ 2026-11-29：把**紧贴其上的 doc 注释**也算进该函数的范围。
		//
		// 理由：`code callers` / `code show` 报的位置常落在 `func` 上一行的注释上
		// （实测 manager.go 的 CurrentModel：816 是 func 行、815 是它的说明行），
		// 而模型拿到的是 815。只按 `FuncDecl.Pos()` 算，这类命中会返回空 —— 空=不标注，
		// 模型就丢了「该去 code context --symbol Manager.CurrentModel」这条线。
		if fd.Doc != nil {
			if d := fset.Position(fd.Doc.Pos()).Line; d < start {
				start = d
			}
		}
		end := fset.Position(fd.End()).Line
		if line < start || line > end {
			continue
		}
		name := fd.Name.Name
		if fd.Recv != nil && len(fd.Recv.List) > 0 {
			if t := recvTypeName(fd.Recv.List[0].Type); t != "" {
				name = t + "." + name
			}
		}
		return name
	}
	return ""
}

// recvTypeName —— `*Manager` / `Manager` ⇒ `Manager`。
func recvTypeName(e ast.Expr) string {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.Ident:
			return t.Name
		case *ast.IndexExpr: // 泛型 receiver：Box[T]
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		default:
			return ""
		}
	}
}
