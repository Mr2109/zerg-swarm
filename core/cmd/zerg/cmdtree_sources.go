package main

// 命令树真源的**唯一取数件**（缺口 `GAP-20261011-03` 按族拆件的配套；2026-10-27 提共用）。
//
// 病（两个阶段同一个根）：怎么把命令树读回来，曾经被**每个消费者各写了一遍**。
//
//	① 拆件前：「命令树源码」＝ `core/cmd/zerg/main.go` 里那块 `commands = []*command{…}` 字面量，
//	   读 main.go 就是读全部命令。
//	② 拆件后：表搬进 62 件 `cmdtable_<族>.go`，main.go 只剩**空装配**（`commands = []*command{}`
//	   ＋ 62 行 `commands = append(commands, cmdtable_<族>()...)`）。
//
// 于是同一处病在消费者上各犯一次（2026-10-27 现读）：
//
//	· 照 `main.go` 字面量读（`check_cli_contract` / `check_fields_face_parity`）⇒ 读到 **0 条**：
//	  门在册、在跑、退 2，**一条命令都没看**（`check_cli_contract` 这样空转了一整个月）。
//	· 照 `cmdtable_*.go` **按文件 glob** 读（本件旧实现 `readCmdTreeSynth` ⇒ 5 个消费者）⇒ 装配面
//	  真空（append 全删）时仍读回 305 条 ⇒ **静默绿**（最坏的一种：门说自己全过）。
//
// 治：本件是**唯一**取数面，消费者只委托、不复制判定。真源只有一个 —— `init()` 里命令树**被装配
// 成什么**：
//
//	① 单块字面量：`commands = []*command{ <条目…> }`（拆件前的旧形态 / 老夹具 / 一次性树）；
//	② 逐族装配：`commands = []*command{}` ＋ `commands = append(commands, cmdtable_<族>()...)` 若干行，
//	   每个族件 `cmdtable_<族>.go` 里 `func cmdtable_<族>() []*command { return []*command{ <条目…> } }`。
//
// ★ 为什么以 `init()` 的 **append 序**为真源，而不是 glob `cmdtable_*.go`：
//
//	「文件里有表」≠「表被装配」。照文件扫有两个方向的假：
//	· **死表**（写了族件但没 append）被读成命令 ⇒ 下游追着运行时**不存在**的命令要 case / 要文档（假红）；
//	· **装配面真空**（append 全删、族件都在盘上）被文件面兜成 305 条 ⇒ **静默绿**（本件改前就是这样）。
//
//	⇒ 装配面是唯一判据：没 append 的命令**不存在**；append 了却读不出条目 ⇒ **读面残缺**（不判，✗ 不许
//	  拿剩下的族凑数 —— 少读一族 = 假红与假绿同时发生）。
//
// ★ 牙（三条，都写成「不给结论」而不是「判红」—— 读面跟不上装配形态是**门件自己的病**，不是被检树的病）：
//
//	甲 读面为空 / 残缺 ⇒ `ctwLoad` 返错（判词点名「装配面是空的」/「装配面残缺」）；
//	乙 **自证对拍** `ctwSelfCountDiag`：判的就是本进程自己那棵树时，`静态条目数 == len(commands)`，
//	   不等 ⇒ 非空理由。静态解析器与装配实现是两份东西，只靠「人记得同步」必然再漂一次 ⇒ 这一条是
//	   防复发的锁（本轮漂的代价：门空转一个月而没人发现，rc=2 被当成「缺件」放过）。
//	丙 消费者统一入口 `ctwVerifyReadFace`：甲＋乙合成一句理由，**每个消费者都调一次**（读树之前）。
//
// 纪律：
//  1. 本文件只做**读**：不写盘、不缓存、不重排族序（族序 = init() 的 append 序，与解析无关）；
//  2. 一件都读不到 / 装配面是空的 / 族件缺 ⇒ **返错**（✗ 不许回空串冒充「树是空的」—— 那会让门静默给绿）；
//  3. 表条目之外的代码（旗标册 / 解析面 / 常量）仍在 main.go，读那些面的门**照旧读 main.go**；
//  4. 消费者**只调本件的函数**：`ctwVerifyReadFace`（自证）＋ `readCmdTreeSynth`（合成真源）/ `ctwWalk`
//     （分块）—— ✗ 不许在门件里再抄一份 marker / append / 族件切法（那正是本件要收掉的东西）。

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// ctwAsmHead —— 装配面标记（旧形态 = 带条目的字面量块；新形态 = 空的切片头）。
	ctwAsmHead = "commands = []*command{"
	// ctwFamSig —— 族件里条目块的头（`func cmdtable_<族>() []*command {` 之后的 `return []*command{`）。
	ctwFamSig = "return []*command{"
	// ctwTail —— 字面量块的一字号收尾（条目在 `\t\t` 两字号缩进 ⇒ 首个 `\n\t}` 必是块尾）。
	ctwTail = "\n\t}"
)

var (
	// ctwAsmFamilyRE —— 逐族装配行：`commands = append(commands, cmdtable_<族>()...)`（拆件后**唯一的**装配面）。
	ctwAsmFamilyRE = regexp.MustCompile(`append\s*\(\s*commands\s*,\s*(cmdtable_[A-Za-z0-9_]+)\s*\(\s*\)\s*\.\.\.\s*\)`)
	// ctwPathRE —— 一条命令条目的 `path:` 字段（与各消费者解条目的口径同形）。
	ctwPathRE = regexp.MustCompile(`path:\s*\[\]string\{([^}]*)\}`)
)

// ctwRead —— 一次取数面的完整读数（消费者可能只要 `Segs`，但诊断面要 `Fams`/`Unresolved`）。
type ctwRead struct {
	Src        string   // main.go 原文
	Segs       []string // 每族（或整块字面量）的条目块，按装配序
	Fams       []string // 装配了哪些族（旧形态记 `<main.go 字面量>`）
	Unresolved []string // 装配了但读不出条目块的族（非空 ⇒ 读面残缺）
	legacy     bool     // true = 命中了旧形态（main.go 里的整块字面量）
}

// ctwWalk —— 取数面本体：**只**认「装配成什么」，两种形态现读现判。
func ctwWalk(root, src string) ctwRead {
	// ① 旧形态：main.go 里**带条目**的字面量块（拆件前 / 老夹具 / 一次性树）。
	if seg := ctwLiteralSeg(src); seg != "" && ctwPathRE.MatchString(seg) {
		return ctwRead{Src: src, Segs: []string{seg}, Fams: []string{"<main.go 字面量>"}, legacy: true}
	}
	// ② 现形态：init() 的逐族 append 序（装配了却读不出条目的族进 Unresolved）。
	r := ctwRead{Src: src}
	dir := filepath.Dir(filepath.Join(root, pathCmdMainGo))
	for _, m := range ctwAsmFamilyRE.FindAllStringSubmatch(src, -1) {
		name := m[1]
		r.Fams = append(r.Fams, name)
		seg, why := ctwFamilySeg(dir, name)
		if seg == "" {
			r.Unresolved = append(r.Unresolved, name+"("+why+")")
			continue
		}
		r.Segs = append(r.Segs, seg)
	}
	return r
}

// ctwLiteralSeg —— 旧形态：从 `commands = []*command{` 起到一号字缩进的 `\n\t}`（不含）为止。
//
// ★ 回落规矩（两个方向都踩过）：
//   - 收尾标记找得到 ⇒ 就是这个块（现代形态的空切片头 `commands = []*command{}` 后面紧跟装配行，
//     若把「找不到收尾」的残体也当块，会把 init() 之后的整段文件读成一个巨块，里面任何
//     `path: []string{…` 都会把空装配伪装成「有表」）。
//   - 收尾标记找不到：本文件**没有任何装配行**（老夹具只写 `var commands = []*command{…}`、收尾是
//     零字号的 `}`）⇒ 取到文件尾（与拆件前的取法逐字相同，老夹具照旧能判）；有装配行 ⇒ 回空串，
//     交给 ② 或「装配面是空的」。
func ctwLiteralSeg(src string) string {
	start := strings.Index(src, ctwAsmHead)
	if start < 0 {
		return ""
	}
	rel := strings.Index(src[start:], ctwTail)
	if rel >= 0 {
		return src[start : start+rel]
	}
	if ctwAsmFamilyRE.MatchString(src) {
		return ""
	}
	return src[start:]
}

// ctwFamilySeg —— 读族件 `cmdtable_<族>.go` 里 `func cmdtable_<族>() []*command { return []*command{ … } }` 的条目块。
//
// 只认**按名对上的那一件**（`cmdtable_<族>.go`），✗ 不在全包里搜同名函数：夹具串 / 判词 / 本件自己的
// 自检里也会出现 `func cmdtable_<族>()` 这种写法 ⇒ 全包搜会把**夹具文本**当成族件（2026-10-27 现读实证：
// 删掉 `cmdtable_version.go` 后仍读出 305 条 —— 读到的是自检串）。
// 命名不符 / 件不在 / 不回字面量块 ⇒ 回空串 + 原因（进 `Unresolved`，调用方报「读面残缺」）：
// 宁可判不了，✗ 不猜。
func ctwFamilySeg(dir, name string) (seg, why string) {
	base := strings.TrimPrefix(name, "cmdtable_")
	if base == name || base == "" {
		return "", "装配名不是 `cmdtable_<族>` 形态"
	}
	rel := name + ".go" // 族件命名 = 注册函数名 + `.go`（现读 62/62 一致）
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		return "", "族件 " + rel + " 不在"
	}
	src := string(b)
	head := "func " + name + "()"
	i := strings.Index(src, head)
	if i < 0 {
		return "", rel + " 里没有 `func " + name + "()`"
	}
	open := strings.Index(src[i:], "{")
	if open < 0 || !strings.Contains(src[i:i+open], "[]*command") {
		return "", rel + " 里的 `" + name + "` 不是回 []*command 的注册函数"
	}
	body := src[i+open:]
	lit := strings.Index(body, ctwFamSig)
	if lit < 0 {
		return "", rel + " 里该族不回字面量块（条目可能住在变量/辅助函数里 ⇒ 静态读面读不到）"
	}
	rest := body[lit:]
	end := len(rest)
	if rel2 := strings.Index(rest, ctwTail); rel2 >= 0 {
		end = rel2
	}
	return rest[:end], ""
}

// ctwEntries —— 分块里的条目数（`path: []string{…}` 出现次数）。
func ctwEntries(segs []string) int {
	n := 0
	for _, seg := range segs {
		n += len(ctwPathRE.FindAllString(seg, -1))
	}
	return n
}

// ctwLoad —— 读 main.go 并走一遍取数面；**读面为空 / 残缺 / 一条条目都没有 ⇒ 返错**（fail-closed）。
func ctwLoad(root string) (ctwRead, error) {
	b, err := os.ReadFile(filepath.Join(root, pathCmdMainGo))
	if err != nil {
		return ctwRead{}, fmt.Errorf("读不到 %s（%v）—— 命令树判不了", pathCmdMainGo, err)
	}
	r := ctwWalk(root, string(b))
	if why := ctwDiagStr(r); why != "" {
		return r, fmt.Errorf("%s", why)
	}
	return r, nil
}

// ctwDiagStr —— 读面为空 / 残缺的一句话判词（"" = 读面正常）。
func ctwDiagStr(r ctwRead) string {
	if len(r.Unresolved) > 0 {
		shown := r.Unresolved
		more := ""
		if len(shown) > 6 {
			more = fmt.Sprintf(" … 等 %d 族", len(shown))
			shown = shown[:6]
		}
		return fmt.Sprintf("装配面残缺：装配 %d 族，其中 %d 族读不出条目块（%s%s）",
			len(r.Fams), len(r.Unresolved), strings.Join(shown, " · "), more)
	}
	if len(r.Fams) == 0 {
		return "装配面是空的：" + pathCmdMainGo + " 的 init() 里既没有带条目的 `" + ctwAsmHead +
			"…}` 字面量，也没有 `commands = append(commands, cmdtable_<族>()...)` 任何一行"
	}
	if n := ctwEntries(r.Segs); n == 0 {
		return fmt.Sprintf("装配面读到 %d 族，但一条 `path: []string{…}` 条目都没解出来", len(r.Fams))
	}
	return ""
}

// ctwDiag —— 只要一句话判词时用它（读不到 main.go 也点名理由）；空串 = 读面正常。
func ctwDiag(root string) string {
	_, err := ctwLoad(root)
	if err != nil {
		return err.Error()
	}
	return ""
}

// ctwSelfRepoRoot —— 本进程所属仓根：**只**从可执行件上溯（先 `EvalSymlinks` 解掉 PATH 软链）。
//
// ★ 为什么不回落 cwd（2026-10-27 现撞）：自树判据是「`root` 与自身仓根是同一个 main.go」，
//
//	而所有夹具型单测都是 `os.Chdir(夹具)` 再调入口（`dcmdRunIn` 一类）⇒ 回落 cwd 会让**夹具根
//	冒充自身仓根**，自证对拍立刻把「夹具 4 条 ≠ 运行时 305 条」当成本门读面漂了（实测：
//	`check_doc_cmds` 5 个单测当场红）。⇒ 自身仓根只认「制品住在仓里」这一条路：
//	`./bin/zerg` 在仓内 ⇒ 命中；制品被拷到仓外 / 跑在测试二进制里 ⇒ 取不到 ⇒ 自证对拍**跳过**
//	（失效方向是「不误报」，不是「假绿」—— 读面为空的甲档仍然照判）。
func ctwSelfRepoRoot() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = real
	}
	return ctwFindRoot(filepath.Dir(exe))
}

// ctwFindRoot —— 从 start 上溯 ≤8 层找含 `core/cmd/zerg/main.go` 的目录。
func ctwFindRoot(start string) string {
	d, err := filepath.Abs(start)
	if err != nil {
		d = start
	}
	for i := 0; i < 8; i++ {
		if fi, err := os.Stat(filepath.Join(d, pathCmdMainGo)); err == nil && !fi.IsDir() {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return ""
}

// ctwSelfCountDiag —— **自证对拍**（乙）：判的就是本进程自己那棵树时，`n`（静态读面条目数）必须与
// 运行时命令树 `len(commands)` 逐条对齐。
//
// 只在 `root` 与自身仓根是**同一个 main.go**（`os.SameFile`）时生效：判别棵树（夹具 / 影子副本 /
// 他仓）时静态读面是唯一真源，拿本进程的 `commands` 对拍没有意义。制品被拷到仓外 ⇒ 自动失效，
// 失效方向是「不误报」，不是「假绿」（读面为空的甲档仍然照判）。
func ctwSelfCountDiag(root string, n int) string {
	self := ctwSelfRepoRoot()
	if self == "" {
		return ""
	}
	a, err1 := os.Stat(filepath.Join(root, pathCmdMainGo))
	b, err2 := os.Stat(filepath.Join(self, pathCmdMainGo))
	if err1 != nil || err2 != nil || !os.SameFile(a, b) {
		return ""
	}
	if n == len(commands) {
		return ""
	}
	return fmt.Sprintf("⛔ 装配面读出 %d 条 ≠ 运行时命令树 %d 条（取数面跟不上了 —— 读面残缺一律不判：见 ctwWalk 的两种装配形态）",
		n, len(commands))
}

// ctwVerifyReadFace —— **消费者统一入口**（丙）：读树之前调一次，返回非空理由 ⇒ 一律「不给结论」(rc=2)。
//
//	甲 读面为空 / 残缺（任何 root 都判：空装配 = 判不了，✗ 不许静默绿）；
//	乙 自树对拍（`静态条目数 == len(commands)`，见 `ctwSelfCountDiag`）。
//
// 每个消费者**都调它**、且只经它判 —— 判定只在本件里有一份（✗ 各门自写一份 ⇒ 又回到「六处各犯一次」）。
func ctwVerifyReadFace(root string) string {
	r, err := ctwLoad(root)
	if err != nil {
		return err.Error()
	}
	return ctwSelfCountDiag(root, ctwEntries(r.Segs))
}

// readCmdTreeSynth —— 合成真源：把各族的条目块按装配序拼回拆件前的那一整段字面量。
//
//	commands = []*command{
//		{ path: []string{"..."}, ... },
//		...
//	}
//
// 形状与拆件前**逐字同构** ⇒ 下游按 marker（`commands = []*command{` … `\n\t}\n`）切片的解析器
// **零逻辑改动**。★ 五个消费者仍在用它（`check_doc_cmds` / `check_flag_registry_parity` /
// `check_help_shape` / `check_newcmd_followup` / `gen_cli_reference`）：它们只委托本件，✗ 不许再
// 自己 glob `cmdtable_*.go` 或自己切 marker。
//
// ★ 读面为空 / 残缺 ⇒ **返错**（✗ 不许回空串 —— 消费者会因此静默给绿）。
func readCmdTreeSynth(root string) (string, error) {
	r, err := ctwLoad(root)
	if err != nil {
		return "", err
	}
	return "commands = []*command{" + strings.Join(r.Segs, "") + ctwTail + "\n", nil
}
