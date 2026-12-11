// Package skeleton —— 从**源文件本体**抽结构骨架（符号名 + 行号 + 签名）。
//
// 为什么需要它（设计稿 v0.3 §4.3 / §4.4）：
//
//	对话侧给模型读大文件时，把全文塞进上下文会撑爆预算；退而截断则让模型**看不到自己读过什么**
//	（2026-11-28 夜四路对话零写盘，全部死在这）。正确的形态是给「地图」：这文件有哪些符号、
//	各在第几行、签名长什么样，然后让模型按行号取自己需要的片段。
//
// ★ 两条铁律（违反则整个方案失效）：
//
//	① **行号必须来自传入的 content 本体**，不许从缓存/预处理/格式化后的文本抽
//	   （离线编号系统一旦偏移，取件口 `code show <件>:<行>` 全部错位 —— 设计稿 §4.6 P0 前提）
//	② **漏抽必须自报**：正则不做 AST，漏符号是必然的。所以 Outline 必须给出
//	   Unclassified（进不了骨架的行数），让调用方能在清单里写「另有 N 行未归类」，
//	   堵住「模型把可见的 N 个符号当成文件全部」的错觉（设计稿 §4.3）。
//
// ★ 明确不做 AST：tree-sitter 是后续阶段（若正则误判率实测 > 10%）。理由：漏几个符号的代价，
// 远小于「模型看不到内容」的代价。
package skeleton

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
)

// MaxSymbols —— 骨架按**符号数**上限（不是按行数）。
//
// 为什么按符号数（S2 审阅意见）：5,400 行的 family_gap.go 可能只有 30 个函数（其余是数据/注释），
// 按行数截断是错的轴。截断安全的前提是「检索走全文件」（`code show --match` / `--symbol`
// 搜的是整件，不是这 200 个），所以清单短不影响找得到。
const MaxSymbols = 200

// Symbol 一个符号（函数 / 类型 / 常量 / 标题 / 配置键）。
type Symbol struct {
	Line      int    // 在源文件里的行号（1-based，直接可用于 code show <件>:<行>）
	Kind      string // func / method / type / const / var / heading / key / func-shell
	Name      string // 带接收者，如 "Manager.doStart"
	Signature string // 签名一行（函数含参数与返回；类型只给名字）
}

// Outline 一个文件的结构地图。
type Outline struct {
	Language     string   // go / rust / python / typescript / markdown / yaml / shell / unknown
	TotalLines   int      // 源文件总行数
	Symbols      []Symbol // 骨架（最多 MaxSymbols 个）
	Unclassified int      // 进不了骨架的行数（空行 + 纯注释 + 函数体 …）
	Truncated    bool     // 是否因 MaxSymbols 被截
	TruncatedAt  int      // 截到第几个（== MaxSymbols 时有效）
	TotalSymbols int      // 抽到的符号总数（截断前的真值 —— 清单里要写「共 N 个」）
}

// langRule 一种语言的抽取规则。
type langRule struct {
	kind string
	re   []*regexp.Regexp
}

var (
	// Go
	reGoFunc = regexp.MustCompile(`^func\s+(?:\(\s*\w+\s+\*?(\w+)\s*\)\s+)?(\w+)\s*\(`)
	reGoType = regexp.MustCompile(`^type\s+(\w+)\s`)
	reGoCons = regexp.MustCompile(`^(const|var)\s*\(?$`)

	// Rust
	reRsFn   = regexp.MustCompile(`^\s*(?:pub\s+)?(?:async\s+)?fn\s+(\w+)`)
	reRsType = regexp.MustCompile(`^\s*(?:pub\s+)?(struct|enum|trait)\s+(\w+)`)
	reRsImpl = regexp.MustCompile(`^\s*impl(?:<[^>]*>)?\s+(\w+)`)

	// Python
	rePyDef   = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+(\w+)`)
	rePyClass = regexp.MustCompile(`^(\s*)class\s+(\w+)`)

	// TS / JS
	reTsFunc  = regexp.MustCompile(`^(?:export\s+)?(?:async\s+)?function\s+(\w+)`)
	reTsClass = regexp.MustCompile(`^(?:export\s+)?class\s+(\w+)`)
	reTsConst = regexp.MustCompile(`^(?:export\s+)?const\s+(\w+)\s*[:=]`)

	// Markdown
	reMdHeading = regexp.MustCompile(`^(#{1,3})\s+(.+?)\s*$`)

	// YAML / TOML（顶格键）
	reYamlKey = regexp.MustCompile(`^([A-Za-z_][\w.-]*)\s*:`)
	reTomlSec = regexp.MustCompile(`^\[([^\]]+)\]`)

	// Shell
	reShFunc = regexp.MustCompile(`^(?:function\s+)?([A-Za-z_]\w*)\s*\(\)\s*\{?`)
)

// Extract —— 从 content 抽骨架。path 只用来判语言（按扩展名）。
//
// ★ content 必须是**源文件原样字节**。若上游先做过格式化/裁剪，行号会整体偏移，
// 取件口将全部错位（设计稿 §4.6）。本函数不做任何「标准化后重新编号」的动作。
func Extract(path string, content []byte) Outline {
	// BOM 剥离：不剥的话第一行符号会被前缀污染而漏抽
	content = bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})

	lang := detectLang(path)
	// 按 \n 切分；行号从 1 起。CRLF 在逐行处理里剥 \r（不影响行号计数）
	raw := strings.Split(string(content), "\n")
	// 末尾换行会多出一个空元素，不算一行
	if n := len(raw); n > 0 && raw[n-1] == "" {
		raw = raw[:n-1]
	}
	lines := make([]string, len(raw))
	for i, l := range raw {
		lines[i] = strings.TrimSuffix(l, "\r")
	}

	out := Outline{Language: lang, TotalLines: len(lines)}

	if lang == "unknown" {
		// 未知语言：不给符号，全部算未归类（调用方据此写「本类型无骨架」）
		out.Unclassified = countNonBlank(lines)
		return out
	}

	claimed := make([]bool, len(lines)) // 本行是否已被某符号占据
	for i := range lines {
		sym, ok := matchLine(lang, lines, i)
		if !ok {
			continue
		}
		out.Symbols = append(out.Symbols, sym)
		claimed[i] = true
	}

	out.TotalSymbols = len(out.Symbols)

	// 按符号数截断（不是按行数）
	if len(out.Symbols) > MaxSymbols {
		out.Symbols = out.Symbols[:MaxSymbols]
		out.Truncated = true
		out.TruncatedAt = MaxSymbols
	}

	// 未归类 = 总行 - 被符号占据的行 - 空行
	unclass := 0
	for i, line := range lines {
		if claimed[i] {
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		unclass++
	}
	out.Unclassified = unclass
	return out
}

// matchLine 判该行是不是一个符号；是则返回并补签名。
func matchLine(lang string, lines []string, i int) (Symbol, bool) {
	line := lines[i]
	lineNo := i + 1

	switch lang {
	case "go":
		if m := reGoFunc.FindStringSubmatch(line); m != nil {
			recv, name := m[1], m[2]
			full := name
			kind := "func"
			if recv != "" {
				full = recv + "." + name
				kind = "method"
			}
			return Symbol{Line: lineNo, Kind: kind, Name: full, Signature: joinSignature(lines, i)}, true
		}
		if m := reGoType.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "type", Name: m[1], Signature: strings.TrimSpace(line)}, true
		}
		if reGoCons.MatchString(line) {
			return Symbol{Line: lineNo, Kind: "const", Name: strings.TrimSpace(line), Signature: strings.TrimSpace(line)}, true
		}

	case "rust":
		if m := reRsFn.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "func", Name: m[1], Signature: joinSignature(lines, i)}, true
		}
		if m := reRsType.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: m[1], Name: m[2], Signature: strings.TrimSpace(line)}, true
		}
		if m := reRsImpl.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "impl", Name: m[1], Signature: strings.TrimSpace(line)}, true
		}

	case "python":
		if m := rePyDef.FindStringSubmatch(line); m != nil {
			// 缩进深度 > 0 的是方法；用缩进 + 名字表达层级
			indent := len(m[1])
			name := m[2]
			if indent > 0 {
				name = strings.Repeat(">", indent/4) + name
			}
			return Symbol{Line: lineNo, Kind: "func", Name: name, Signature: strings.TrimSpace(line)}, true
		}
		if m := rePyClass.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "class", Name: m[2], Signature: strings.TrimSpace(line)}, true
		}

	case "typescript":
		if m := reTsFunc.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "func", Name: m[1], Signature: joinSignature(lines, i)}, true
		}
		if m := reTsClass.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "class", Name: m[1], Signature: strings.TrimSpace(line)}, true
		}
		if m := reTsConst.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "const", Name: m[1], Signature: strings.TrimSpace(line)}, true
		}

	case "markdown":
		if m := reMdHeading.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "heading", Name: strings.TrimSpace(m[2]), Signature: strings.TrimSpace(line)}, true
		}

	case "yaml":
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			return Symbol{}, false // 只取顶格键
		}
		if m := reYamlKey.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "key", Name: m[1], Signature: strings.TrimSpace(line)}, true
		}

	case "toml":
		if m := reTomlSec.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "section", Name: m[1], Signature: strings.TrimSpace(line)}, true
		}

	case "shell":
		if m := reShFunc.FindStringSubmatch(line); m != nil {
			return Symbol{Line: lineNo, Kind: "func", Name: m[1], Signature: strings.TrimSpace(line)}, true
		}
	}

	return Symbol{}, false
}

// joinSignature —— 把跨行的函数签名拼成一行。
//
// ★ 2026-11-29 修（实测 manager.go 的签名被截成 `(map[string]interface`）：
// 旧版「遇到 `{` 就停」是错的 —— `map[string]interface{}` / `struct{...}` 这种**类型字面量**
// 里也有 `{`，一遇到就把签名砍断了。
// Go 的 gofmt 强制「函数体的 `{` 必须在本行结尾」，所以判据改成：
// **trim 之后以 `{` 结尾**才是函数体开头（类型里的 `{}` 后面还有字符，不以 `{` 收尾）。
func joinSignature(lines []string, i int) string {
	const maxLines = 12 // 防病态超长签名吃掉骨架（本仓最长的 doStart 也就 1 行）
	var b strings.Builder
	for j := i; j < len(lines) && j < i+maxLines; j++ {
		s := strings.TrimSpace(lines[j])
		if j > i {
			b.WriteString(" ")
		}
		// 函数体开头：本行以 `{` 收尾（gofmt 保证）⇒ 把 `{` 之前的部分收下，到此为止
		if strings.HasSuffix(s, "{") {
			b.WriteString(strings.TrimSpace(strings.TrimSuffix(s, "{")))
			return strings.TrimSpace(b.String())
		}
		b.WriteString(s)
		// 单行完整声明（`func Foo() {}`）：括号已闭合且没有续行迹象 ⇒ 收工
		if j > i && strings.HasSuffix(s, ")") && parenBalanced(b.String()) {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// parenBalanced —— 字符串里的圆/方/花括号是否配平。
func parenBalanced(s string) bool {
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		}
	}
	return depth <= 0
}

func countNonBlank(lines []string) int {
	n := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// detectLang —— 按扩展名判语言（不看内容，避免「同扩展名不同方言」的猜）。
func detectLang(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go":
		return "go"
	case ".rs":
		return "rust"
	case ".py":
		return "python"
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		return "typescript"
	case ".md", ".markdown":
		return "markdown"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".sh", ".bash", ".zsh":
		return "shell"
	}
	return "unknown"
}
