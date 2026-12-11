package main

// commit_closure.go —— 提交面：门报 `undefined: X` 时，把「提供 X 的、已改动但未点名的件」
// 补进**临时索引**（只给门看，不进本笔提交）。
//
// 病（2026-12-07 实测）：`repo commit --only core/internal/api` 只把点名件放进临时索引，
// 未点名件回落到 **HEAD 旧版** ⇒ 点名件引用了 HEAD 里还没有的新符号（`store.SnapshotStale`），
// 门当场编译红，报错指向**调用方行号**，读起来像"我改错了"，实际是"门看不见我同时改的依赖件"。
//
// 处置（设计稿《提交门减负》§4.2 B 案）：门只跑一次不够 ⇒ 允许**补一次闭包**后重跑；
// 补进去的件**只在临时索引里**，`git commit --only` 的 paths 不含它们 ⇒ 绝不顺手带走别人的改动。

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// ccUndefinedRE —— 只认 Go 编译器的这一句（✗ 不做语义分析）。
var ccUndefinedRE = regexp.MustCompile(`undefined: ([A-Za-z_][A-Za-z0-9_]*)`)

// ccImportRE —— 同仓 import 的路径后缀（`github.com/Mr2109/zerg-swarm/core/internal/store` ⇒ `core/internal/store`）。
var ccImportRE = regexp.MustCompile(`"github\.com/Mr2109/zerg-swarm/((?:core|agent|shared)/[^"]+)"`)

// ccSymbolDeclRE —— "这个符号在哪定义"的宽松判据：`func X(` / `func (r T) X(` / `type X ` / `var X ` / `const X `。
func ccSymbolDeclRE(sym string) string {
	return `(^|[^A-Za-z0-9_])(func|type|var|const)[[:space:]]+(\([^)]*\)[[:space:]]*)?` + sym + `([^A-Za-z0-9_]|$)`
}

// ccAllowedDirs —— 允许补件的目录集合：点名件**自己所在的包** ＋ 它们**直接 import 的同仓包**。
//
// 为什么要有它（2026-12-08 · 车道 V1 复核指出）：`git grep` 找"谁定义了符号 X"是**全仓**扫描，
// 不同包里完全可以有同名函数/类型 ⇒ 只按名字补件会补错包，把无关的脏件塞进门跑面。
// 判据：Go 的可见性只来自 import ⇒ 只有「点名件 import 的包」才可能是它缺的符号来源。
func ccAllowedDirs(root string, named []string) map[string]bool {
	allowed := map[string]bool{}
	for _, f := range named {
		if !strings.HasSuffix(f, ".go") {
			continue
		}
		dir := path.Dir(f)
		allowed[dir] = true // 同包：包内同目录的件天然可见
		data, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue
		}
		for _, m := range ccImportRE.FindAllStringSubmatch(string(data), -1) {
			allowed[m[1]] = true
		}
	}
	return allowed
}

// commitClosureAdds —— 从门输出反查需要补进临时索引的件（按出现顺序、去重）。
//
// 只收三条件同时成立的件：① 它定义了缺的那个符号（`git grep` 命中）② 它**已跟踪且已改动**
// （`git status --porcelain` 非空、且不是删除）③ 它不在本笔命名集里。
// 三条任一不成立就不补 —— 宁可让门照旧红（人看得到），也不把来路不明的件塞进门跑面。
func commitClosureAdds(root string, named []string, gateOut string) []string {
	if gateOut == "" {
		return nil
	}
	isNamed := map[string]bool{}
	for _, n := range named {
		isNamed[n] = true
	}
	allowed := ccAllowedDirs(root, named)
	seenSym := map[string]bool{}
	seenFile := map[string]bool{}
	var out []string

	for _, m := range ccUndefinedRE.FindAllStringSubmatch(gateOut, -1) {
		sym := m[1]
		if seenSym[sym] {
			continue
		}
		seenSym[sym] = true

		// ① 谁定义了这个符号（只扫 Go 源）
		hit, err := gitRun(root, "grep", "-l", "-E", ccSymbolDeclRE(sym), "--", "*.go")
		if err != nil && strings.TrimSpace(hit) == "" {
			continue
		}
		for _, f := range strings.Split(strings.TrimSpace(hit), "\n") {
			f = strings.TrimSpace(f)
			if f == "" || isNamed[f] || seenFile[f] {
				continue
			}
			// ② 已跟踪且已改动（删除态不补：那件在门跑面本来就没有，补不回来）
			st, err := gitRun(root, "status", "--porcelain", "--", f)
			if err != nil {
				continue
			}
			st = strings.TrimSpace(st)
			if st == "" || strings.HasPrefix(st, "D") || strings.HasPrefix(st, " D") {
				continue
			}
			if len(allowed) > 0 && !allowed[path.Dir(f)] {
				continue // 不在「点名件自己/它 import 的包」里 ⇒ 名字对上也可能是别的包的同名符号
			}
			seenFile[f] = true
			out = append(out, f)
		}
	}
	return out
}

// ccUndefinedSymbols —— 从门输出里抽出所有「缺的符号名」（去重保序）。
//
// V3（设计稿 §4.2 第 4 条）：定位不到提供者时，报错要**点名缺的是哪个符号**，
// 而不是把调用方行号抛回去 —— 后者会让人以为"我改错了"，实际是少点名了一件。
func ccUndefinedSymbols(gateOut string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range ccUndefinedRE.FindAllStringSubmatch(gateOut, -1) {
		if s := m[1]; !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) > 12 {
		out = append(out[:12], "…")
	}
	return out
}
