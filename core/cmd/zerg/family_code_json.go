package main

// family_code_json.go —— `zerg code json <件> <路径表达式>`（只读 · 结构取数正门）
//
// 为什么要有它：`code show` 只给行窗口、`code find` 输出 8000 字硬截断 ⇒ 大件（实测 148 KB 的
// `core/internal/contract/error-detail-baseline.json`）整件读不进上下文、只能猜字段名。
// 本命令按**结构**取数：只取点名的那个位置（`counts.literals` / `件[0].value`），
// 既不整件倒进上下文、也**不静默截断**（`--len` 真裁时明说「已截断 + 总量」）。
//
// 退码三态（与 `code` 族同规）：
//
//	0 取到（含 `--list` 列键、含 `--len` 真裁后的前 N 字节 —— 裁是真事，读数照给）
//	2 用法错：缺参 / 路径表达式写坏 / 路径不存在 / `--len` 不是非负整数 / 对标量 `--list`
//	8 不给结论：仓根解析不到 / 件出仓 / 件不在 / 件读不了 / 件不是合法 JSON
//
// ★ 零写盘（L0 只读）：只 `os.ReadFile` + `json.Decode`，不碰状态目录、不写任何件。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// codeJSONFields —— `--json` 可取的全部字段（与 `cmdtable_code.go` 的 `fields:` 同一份真源）。
//
// `value` 的口径：未截断时是**原样 JSON**（数字是真数字，不是字符串）；`--len` 真裁了则是
// 前 N 字节的**字符串** —— `truncated` 同批为 true，机器面不许把半截文本冒充整值。
var codeJSONFields = []string{"file", "path", "type", "value", "keys", "truncated", "shown_bytes", "total_bytes"}

// cjsStep —— 路径表达式的一段：对象键 或 数组下标。
type cjsStep struct {
	key   string
	idx   int
	isIdx bool
}

// cjsPathSyntax —— 写坏时的可照抄语法说明（与 usage 串同口径）。
const cjsPathSyntax = "路径表达式：键用 `.` 连（counts.literals）· 数组下标用 `[N]`（items[0].id）· 键名含 `.`/`[` 时用 [\"键名\"]"

// cjsParsePath —— 把 `counts.literals` / `items[0].value` / `a["b.c"]` 解成段序列。
func cjsParsePath(expr string) ([]cjsStep, error) {
	s := strings.TrimSpace(expr)
	s = strings.TrimPrefix(s, "$")
	s = strings.TrimPrefix(s, ".")
	if s == "" {
		return nil, fmt.Errorf("路径表达式是空的")
	}
	steps := make([]cjsStep, 0, 4)
	needSeg := true
	i := 0
	for i < len(s) {
		switch s[i] {
		case '.':
			if needSeg {
				return nil, fmt.Errorf("第 %d 字节有多余的点或点相连", i+1)
			}
			needSeg = true
			i++
		case '[':
			j := i + 1
			if j >= len(s) {
				return nil, fmt.Errorf("第 %d 字节的 `[` 没有收尾的 `]`", i+1)
			}
			if s[j] == '"' || s[j] == '\'' {
				q := s[j]
				k := j + 1
				for k < len(s) && s[k] != q {
					k++
				}
				if k >= len(s) {
					return nil, fmt.Errorf("第 %d 字节的引号键名没有收尾的 %c", j+1, q)
				}
				if k+1 >= len(s) || s[k+1] != ']' {
					return nil, fmt.Errorf("第 %d 字节的引号键名后面缺 `]`", k+2)
				}
				steps = append(steps, cjsStep{key: s[j+1 : k]})
				i = k + 2
			} else {
				k := j
				for k < len(s) && s[k] != ']' {
					k++
				}
				if k >= len(s) {
					return nil, fmt.Errorf("第 %d 字节的 `[` 没有收尾的 `]`", i+1)
				}
				num := strings.TrimSpace(s[j:k])
				n, err := strconv.Atoi(num)
				if err != nil || n < 0 {
					return nil, fmt.Errorf("方括号里要非负整数下标或引号键名，这发的是 %q", num)
				}
				steps = append(steps, cjsStep{idx: n, isIdx: true})
				i = k + 1
			}
			needSeg = false
		default:
			if !needSeg {
				return nil, fmt.Errorf("第 %d 字节：段与段之间要有点（`.`）或下标（`[N]`）", i+1)
			}
			j := i
			for j < len(s) && s[j] != '.' && s[j] != '[' {
				j++
			}
			seg := strings.TrimSpace(s[i:j])
			if seg == "" {
				return nil, fmt.Errorf("第 %d 字节是空键名", i+1)
			}
			steps = append(steps, cjsStep{key: seg})
			i = j
			needSeg = false
		}
	}
	if needSeg {
		return nil, fmt.Errorf("表达式以点结尾（缺最后一段键名）")
	}
	return steps, nil
}

// cjsMiss —— 取不到时**卡在哪一段**、那个容器里有什么可用键。
type cjsMiss struct {
	expr      string
	stepNo    int
	step      cjsStep
	container string
	keys      []string
	arrLen    int
}

func (m *cjsMiss) describe() string {
	if m.step.isIdx {
		return fmt.Sprintf("%s —— 第 %d 段 [%d] 越界：该处是数组，长度 %d（可用下标 0..%d）",
			m.expr, m.stepNo, m.step.idx, m.arrLen, m.arrLen-1)
	}
	return fmt.Sprintf("%s —— 第 %d 段 %q 不在%s里（可用键 %d 个）",
		m.expr, m.stepNo, m.step.key, m.container, len(m.keys))
}

// cjsResolve —— 沿段序列走下去；取不到就回一支带可用键的 miss（**不吞错**）。
func cjsResolve(doc any, steps []cjsStep, expr string) (any, *cjsMiss) {
	cur := doc
	for i, st := range steps {
		if st.isIdx {
			arr, ok := cur.([]any)
			if !ok {
				return nil, &cjsMiss{expr: expr, stepNo: i + 1, step: st, container: cjsTypeName(cur)}
			}
			if st.idx >= len(arr) {
				return nil, &cjsMiss{expr: expr, stepNo: i + 1, step: st, container: "数组", arrLen: len(arr)}
			}
			cur = arr[st.idx]
			continue
		}
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, &cjsMiss{expr: expr, stepNo: i + 1, step: st, container: cjsTypeName(cur)}
		}
		v, has := obj[st.key]
		if !has {
			return nil, &cjsMiss{expr: expr, stepNo: i + 1, step: st, container: "对象", keys: cjsKeysOf(obj)}
		}
		cur = v
	}
	return cur, nil
}

// cjsTypeName —— 解析后的 JSON 类型名（人面/机器面同一口径）。
func cjsTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "bool"
	case json.Number, float64:
		return "number"
	}
	return "unknown"
}

// cjsKeysOf —— 对象的键（字典序；判词确定性不靠 map 遍历顺序）。
func cjsKeysOf(obj map[string]any) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// cjsKeysShown —— 报错/列键时最多印 40 个（大对象不至于再倒一次整件），超了明说总数。
func cjsKeysShown(keys []string) string {
	const capN = 40
	if len(keys) <= capN {
		return strings.Join(keys, " · ")
	}
	return strings.Join(keys[:capN], " · ") + fmt.Sprintf(" …（共 %d 个，只印前 %d 个）", len(keys), capN)
}

// cjsRender —— 值 → 紧凑 JSON 文本（不转义 HTML 实体：读的是码面文本，不是网页）。
func cjsRender(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// cmdCodeJSON —— `zerg code json <件> <路径表达式> [--len <N>] [--list] [--json <字段>]`。
func cmdCodeJSON(inv *invocation, stdout, stderr io.Writer) int {
	if bad := foreignFlag(inv, "--len"); bad != "" {
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}
	if len(inv.args) != 2 || strings.TrimSpace(inv.args[0]) == "" || strings.TrimSpace(inv.args[1]) == "" {
		inv.setErr("usage", "missing_target", "要 <件> 与 <路径表达式> 两个位置参数")
		fmt.Fprintf(stderr, "%s: `code json` 要给 <件> 与 <路径表达式> 两个位置参数（例：%s code json core/internal/contract/error-detail-baseline.json counts.literals）⇒ 退码 %d\n",
			progName, progName, exitUsage)
		fmt.Fprintf(stderr, "用法：zerg code json <件> <路径表达式> [--len <N>] [--list] [--json <字段>]\n")
		fmt.Fprintf(stderr, "%s\n", cjsPathSyntax)
		return exitUsage
	}

	// `--len`：0/不给 = 不限；给了就必须是非负整数（负数是用法错，不悄悄当 0）。
	limit := 0
	if s := strings.TrimSpace(inv.flagVal("--len")); s != "" {
		n, nerr := strconv.Atoi(s)
		if nerr != nil || n < 0 {
			inv.setErr("usage", "bad_limit", "--len 不是非负整数")
			fmt.Fprintf(stderr, "%s: --len 要是非负整数（0 = 不限）：%q ⇒ 退码 %d\n", progName, s, exitUsage)
			return exitUsage
		}
		limit = n
	}

	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 读不了件（不给结论 · 退码 %d）\n", progName, exitBlocked)
		fmt.Fprintf(stderr, "在仓内跑，或设 ZERG_REPO=<仓根>\n")
		return exitBlocked
	}

	raw := strings.TrimSpace(inv.args[0])
	abs := filepath.Clean(filepath.FromSlash(raw))
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	rel, rerr := filepath.Rel(root, abs)
	if rerr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		inv.setErr("usage", "path_outside_repo", "件出仓了")
		fmt.Fprintf(stderr, "%s: 件出仓了（%s 跑到了 %s 外面）⇒ 退码 %d\n", progName, raw, root, exitUsage)
		return exitUsage
	}
	rel = filepath.ToSlash(rel)

	st, serr := os.Stat(abs)
	if serr != nil {
		inv.setErr("blocked", "file_absent", "件不在")
		fmt.Fprintf(stderr, "%s: 件不存在：%s（%v）⇒ 不给结论（退码 %d）\n", progName, rel, serr, exitBlocked)
		return exitBlocked
	}
	if st.IsDir() {
		inv.setErr("usage", "bad_target", "件是目录")
		fmt.Fprintf(stderr, "%s: %s 是目录，不是 JSON 件 ⇒ 退码 %d\n", progName, rel, exitUsage)
		return exitUsage
	}
	data, rerr2 := os.ReadFile(abs)
	if rerr2 != nil {
		inv.setErr("blocked", "file_unreadable", "件读不了")
		fmt.Fprintf(stderr, "%s: 件读不了：%s（%v）⇒ 不给结论（退码 %d）\n", progName, rel, rerr2, exitBlocked)
		return exitBlocked
	}

	// UseNumber：整数原样保留（`936` 不许漂成 `936.0` / `9.36e+02`）。
	var doc any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if jerr := dec.Decode(&doc); jerr != nil {
		inv.setErr("blocked", "bad_json", "件不是合法 JSON")
		fmt.Fprintf(stderr, "%s: %s 不是合法 JSON（%v）⇒ 不给结论（退码 %d）\n", progName, rel, jerr, exitBlocked)
		return exitBlocked
	}

	expr := strings.TrimSpace(inv.args[1])
	steps, perr := cjsParsePath(expr)
	if perr != nil {
		inv.setErr("usage", "bad_target", perr.Error())
		fmt.Fprintf(stderr, "%s: 路径表达式写坏了：%q —— %v ⇒ 退码 %d\n", progName, expr, perr, exitUsage)
		fmt.Fprintf(stderr, "%s\n", cjsPathSyntax)
		return exitUsage
	}

	val, miss := cjsResolve(doc, steps, expr)
	if miss != nil {
		inv.setErr("usage", "bad_target", "路径不存在")
		fmt.Fprintf(stderr, "%s: 路径不存在：%s\n", progName, miss.describe())
		if len(miss.keys) > 0 {
			fmt.Fprintf(stderr, "可用键（%d）：%s\n", len(miss.keys), cjsKeysShown(miss.keys))
		}
		fmt.Fprintf(stderr, "提示：%s\n", cjsPathSyntax)
		return exitUsage
	}

	// `--list`：列**本层**的键（对象）或下标（数组）—— 只列名字，不倒值。
	var listKeys []any
	if inv.list {
		switch v := val.(type) {
		case map[string]any:
			for _, k := range cjsKeysOf(v) {
				listKeys = append(listKeys, k)
			}
		case []any:
			for i := range v {
				listKeys = append(listKeys, i)
			}
		default:
			inv.setErr("usage", "bad_target", "标量没有键可列")
			fmt.Fprintf(stderr, "%s: 取到的是 %s（标量），没有键可列 —— `--list` 只对对象/数组有意义 ⇒ 退码 %d\n",
				progName, cjsTypeName(val), exitUsage)
			return exitUsage
		}
	}

	full, merr := cjsRender(val)
	if merr != nil {
		inv.setErr("blocked", "bad_json", "值渲染不成 JSON")
		fmt.Fprintf(stderr, "%s: 值渲染不成 JSON（%v）⇒ 不给结论（退码 %d）\n", progName, merr, exitBlocked)
		return exitBlocked
	}
	shown := full
	if limit > 0 && len(full) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(full[cut]) {
			cut--
		}
		shown = full[:cut]
	}

	if inv.jsonGiven {
		if r := requireFields(inv, stderr); r != exitOK {
			return r
		}
		for _, f := range inv.fields {
			if !cjsFieldKnown(f) {
				inv.setErr("usage", "json_field_unknown:"+f, fmt.Sprintf("未知字段 %q", f))
				return reportBadField(stderr, inv.path, f)
			}
		}
		obj := cjsJSONObj(inv.fields, rel, expr, val, listKeys, shown, len(full), inv.list)
		cmd := find(inv.path)
		if cmd == nil {
			return exitUsage
		}
		inv.metaAddStr("file", rel)
		inv.metaAddStr("path", expr)
		inv.metaAddJSON("total_bytes", strconv.Itoa(len(full)))
		inv.metaAddJSON("shown_bytes", strconv.Itoa(len(shown)))
		emitEnvelopeWith(stdout, cmd, "["+obj+"]", 1, inv)
		return exitOK
	}

	if inv.list {
		for _, k := range listKeys {
			if s, ok := k.(string); ok {
				fmt.Fprintln(stdout, s)
			} else {
				fmt.Fprintf(stdout, "[%v]\n", k)
			}
		}
	} else {
		fmt.Fprintln(stdout, shown)
	}

	if shown != full {
		inv.markTruncated()
		inv.warnf("已截断：显示前 %d 字节 / 全文 %d 字节", len(shown), len(full))
		fmt.Fprintf(stderr, "%s: 已截断：显示前 %d 字节 / 全文 %d 字节（--len 0 = 不限 · 没有静默截断）\n",
			progName, len(shown), len(full))
	}
	return exitOK
}

// cjsFieldKnown —— `--json` 字段是否在登记面（与命令树 `fields:` 同一份 `codeJSONFields`）。
func cjsFieldKnown(f string) bool {
	for _, x := range codeJSONFields {
		if x == f {
			return true
		}
	}
	return false
}

// cjsJSONObj —— 机器面：**只投影点名的格**；`value` 未截断时原样 JSON、真裁时是字符串。
func cjsJSONObj(fields []string, file, expr string, val any, listKeys []any, shown string, total int, listMode bool) string {
	var b strings.Builder
	b.WriteString("{")
	n := 0
	put := func(k, raw string) {
		if n > 0 {
			b.WriteString(",")
		}
		b.WriteString(jstr(k))
		b.WriteString(":")
		b.WriteString(raw)
		n++
	}
	for _, f := range fields {
		switch f {
		case "file":
			put("file", jstr(file))
		case "path":
			put("path", jstr(expr))
		case "type":
			put("type", jstr(cjsTypeName(val)))
		case "value":
			put("value", cjsRenderRaw(val, shown, total))
		case "keys":
			if !listMode {
				put("keys", "null")
				break
			}
			parts := make([]string, 0, len(listKeys))
			for _, k := range listKeys {
				if s, ok := k.(string); ok {
					parts = append(parts, jstr(s))
				} else {
					parts = append(parts, fmt.Sprintf("%v", k))
				}
			}
			put("keys", "["+strings.Join(parts, ",")+"]")
		case "truncated":
			put("truncated", strconv.FormatBool(len(shown) < total))
		case "shown_bytes":
			put("shown_bytes", strconv.Itoa(len(shown)))
		case "total_bytes":
			put("total_bytes", strconv.Itoa(total))
		}
	}
	b.WriteString("}")
	return b.String()
}

// cjsRenderRaw —— `value` 那一格：未截断给原样 JSON，截断给前 N 字节的字符串（不冒充整值）。
func cjsRenderRaw(val any, shown string, total int) string {
	raw, err := cjsRender(val)
	if err != nil {
		return "null"
	}
	if len(shown) < total {
		return jstr(shown)
	}
	return raw
}
