// family_egg.go —— 卵族**具名入口**：`zerg egg <info|verify|gc|expand|release|refresh-roster>`（卵开工 · 卵7①；refresh-roster = GAP-20261104-03 后半）。
//
// 出处（✗ 不新造口径）：
//
//	· 任务单 `项目文档/v2.5.15/任务单-卵单文件封装-v2-20261015.md` 卵7①（「卵族 CLI 具名入口」）；
//	· 设计真源 `01-设计/设计-茧壁-统一封闭契约与等级自证.md` —— §9.5 判据 3（逐段 sha256 不符即拒）
//	  与判据 5（二次孵化不再全量校验 ⇒ 校验缓存）· §11.2（不变量）· §16.2（生命周期与体量 ·
//	  引用计数 / GC / df 报数）· §13.1（按卵 sha 建目录并复用）。
//
// 落点口径（★ 照同族先例 `family_core_db.go`，✗ 不新造体例）：一条命令一个动作 ·
// 子动作在 `path` 里（`[]string{"egg", "<动作>"}`）· 转发壳只做「参数 → 已有接口 → 人面/机器面」。
//
// # 本件是**薄壳**（✗ 不在命令层重写任何逻辑）
//
//	info    → `eggstore.Store.Roster`（`Get` / `List`）＋ `eggstore.RefGraph.Count`（只读名册 ＋ 引用格）
//	verify  → `zerg_egg_verify.go` 的 `zegvVerifyEntry`（逐段并行 sha256 ＋ 内容寻址校验缓存）
//	gc      → `eggstore.Store.GC`（引用计数归零才真删 · 报数只认 df）
//	expand  → `eggstore.Store.Expand`（先登记引用 → 再 CoW 整文件落件）
//	release → `eggstore.Store.ReleaseExpansion`（先删件 → 再解引用）
//
// ★ 判据（问题串 / 退码 / 拒执理由）**一律不在这里重写** —— 转发体的 `RefuseError` /
// `problems` / `GCReport` 逐字上抛，命令层只做「取数 ＋ 排版 ＋ 退码投影」。
//
// # 卵库根（`--root`）
//
// `--root <目录>`（**已在名字表上**的值旗标 ⇒ ✗ 不新开旗标）；缺省 `~/.zerg/eggs`（与
// `~/.zerg/state` / `~/.zerg/backup` 同族形态）。★ 解析不出来（既没给 `--root`、也没有 HOME）
// ⇒ fail-closed 退 8，✗ 不回落 cwd（照本包既有口径）。
//
// # 危险档（照 `family_core_db.go` 的族先例 · 三态齐）
//
//	· `gc`      —— **D3**：真删卵件（不可逆 ⇒ `--confirm=<卵库根>` 与 `--yes` **同时到**才执行；
//	               缺任一 ⇒ fail-closed 退 2）；`--dry-run` ⇒ `GC(true)` 计划件 · 零副作用 · 退 0。
//	· `expand`  —— **D2**：写一件（落点）＋ 登记一条引用 ⇒ `--yes` 即可；`--dry-run` ⇒ 只读探针计划件。
//	· `release` —— **D2**：删副本件 ＋ 解引用 ⇒ `--yes` 即可；`--dry-run` ⇒ 只读探针计划件。
//	· `info` / `verify` —— 非危险档（`danger == nil`）；`verify` 另有其**运行态缓存**写面
//	               （`$ZERG_EGG_VERIFY_CACHE` / `<userCache>/zerg/egg-verify-cache`），
//	               ★ 它**不在**卵库面内、✗ 不碰卵一个字节（口径见 `zerg_egg_verify.go` 件头 ⑥）。
//
// 退码：0 成 · 1 判红/动作失败（`problems` 非空 / 转发体报错）· 2 用法错（含确认档缺项）·
// 8 不给结论（卵库打不开 / 名册里没有这枚卵 / 卵库根解析不出来）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/store/eggstore"
)

// eggActions —— 卵库面五动作的闭集（用法错的报面与帮助共用这一份 ⇒ ✗ 不在第二处再判一次）。
var eggActions = []string{"describe", "repo-export", "repo-import", "repo-gc", "info", "verify", "gc", "expand", "release", "refresh-roster"}

// eggUsageErr —— 用法错的统一报面（K14：指出哪里错 ＋ 下一步；✗ 不在五处各写一遍）。
func eggUsageErr(inv *invocation, stderr io.Writer, why string) {
	act := strings.Join(inv.path[1:], " ")
	msg := fmt.Sprintf("`egg %s` 用法错：%s", act, why)
	inv.setErr("usage", "bad_action", msg)
	fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
	fmt.Fprintf(stderr, "卵库面动作闭集 = %s\n", strings.Join(eggActions, " | "))
	fmt.Fprintf(stderr, "先看用法：%s egg %s --help\n", progName, act)
}

// eggStoreRoot —— 卵库根：`--root <目录>` ⇒ 用它；不给 ⇒ `~/.zerg/eggs`。
//
// 返回 (根, 来源说明, 退码)；退码 != 0 ⇒ 调用方直接退（✗ 不猜、✗ 不回落 cwd）。
func eggStoreRoot(inv *invocation, stderr io.Writer) (string, string, int) {
	if p := strings.TrimSpace(inv.flagVal("--root")); p != "" {
		return p, "--root", exitOK
	}
	// ★ 2026-11-21 Mr2109：卵库根必须可配到大容量盘 —— 根盘只有 272G，
	//   一枚 95GB 的蛋就把分区的可用空间吃穿（实测 no space left on device，
	//   且 `eggstore` 拒绝「根是符号链接」⇒ 软链不是解法，只能用真目录 + 显式根）。
	//   优先级：--root > ZERG_EGG_ROOT > ~/.zerg/eggs（与子端 hatch_spec 的 EnvEggRoot 同一变量，
	//   一个变量同时管 CLI 与子端，不再两处真源）。
	if p := strings.TrimSpace(os.Getenv("ZERG_EGG_ROOT")); p != "" {
		return p, "环境变量 ZERG_EGG_ROOT", exitOK
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		msg := "卵库根解析不出来（既没给 `--root`、也取不到 HOME）⇒ 不给结论（退码 8）"
		inv.setErr("blocked", "store_root_unresolved", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return "", "", exitBlocked
	}
	return filepath.Join(home, ".zerg", "eggs"), "缺省 ~/.zerg/eggs", exitOK
}

// eggStoreOpen —— 打开卵库。★ 件不存在 ⇒ **空库**（`eggstore.Open` 定；✗ 本函数不报错、
// ✗ 也不创建 —— 创建只发生在写入路径）。打不开（件在盘但不可解析 / 读不了）⇒ 退 8 出声。
func eggStoreOpen(inv *invocation, stderr io.Writer, root string) (*eggstore.Store, int) {
	st, err := eggstore.Open(root)
	if err != nil {
		msg := fmt.Sprintf("卵库打不开（%s）：%v ⇒ 不给结论（退码 8）", root, err)
		inv.setErr("blocked", "store_open_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return nil, exitBlocked
	}
	return st, exitOK
}

// ── info（只读名册 ＋ 引用格 ＋ 盘上现读 ＋ 声明引用）─────────────────────────────────────

// eggRow —— 名册一行 → 机器面一格（取不到的格**整键略去**，✗ 不落 `0` / 空串）。
func eggRow(e eggstore.Egg, refs int) map[string]string {
	return map[string]string{
		"egg":        e.Name,
		"sha256":     e.SHA256,
		"state":      string(e.State),
		"path":       e.Path,
		"bytes":      strconv.FormatInt(e.Bytes, 10),
		"refs":       strconv.Itoa(refs),
		"complete":   strconv.FormatBool(e.Complete),
		"blocks":     strconv.Itoa(e.Blocks),
		"added_at":   e.AddedAt.UTC().Format("2006-01-02T15:04:05Z"),
		"updated_at": e.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"),
	}
}

// ── 盘上现读核对 ＋ 被模型配置引用（P0 · 2026-11-04）───────────────────────────────────────
//
// 为什么 `egg info` 必须长出这两面（事故链逐环都有现读证据）：
//
//	① `refs` 数的是「`egg expand` / `egg hatch` 发出、尚未回收的**展开租约**」——
//	   **不是**「谁声明要用这枚蛋」。生产路径 `model start` → 子端直展开，从不登记租约
//	   ⇒ 真被模型配置引用的蛋，`refs` 照样是 0。
//	② 名册是**登记声明**：它记 bytes / sha256，却从不 stat 盘上件 ⇒ 件重打过、名册没跟上时，
//	   `egg info` 仍照名册报 `verified` / `ok`。
//
// 2026-11-04 就是照「refs=0 · 名册外」删掉 ornith-1.5-35b（盘上 21725512211 B / sha efa1…，
// 名册还记 21725512008 B / sha 56b1…），随后 `model start` 报 `egg_expand_failed`。
// ⇒ 本命令对名册只作**声明**呈现，结论一律**现读**：
//
//	· identity   ：现 stat 卵件 ＋ 读同名 `.complete`（打包 / 展开时写的**同代**记录）逐项对账；
//	· references ：现扫 `gateway/fleet.yaml`（模型编队）与 `~/agent/agent_models.yaml`（子端注册表）。
//
// ★ 名册过期 ⇒ `state` 降级为 `stale`（原值留在 `state_roster`）、`verdict` 不得为 `ok`；
//   `references: []` 只说明「扫过的源里没人声明用」，**不是**「可以删」。

// eggIdentity —— 一枚蛋的「盘上现读」核对结果（只读 · 零写面）。
type eggIdentity struct {
	Exists     bool      // 盘上有这件（普通文件）
	BytesDisk  int64     // 现读字节
	ModTime    time.Time // 现读 mtime（refresh-roster 的人面要印「哪一代」）
	BytesMatch bool      // 名册 bytes 与现读一致（名册没记 ⇒ false）
	SHA256Disk string    // 盘上同代记录的 sha256（来源见 SHASource）
	SHASource  string    // ".complete" | ""（没有可比的盘上记录）
	SHAMatch   bool      // 名册 sha256 与盘上同代记录一致
	OK         bool      // 逐项都对得上（名册没记 bytes / sha 也算不过）
	Line       string    // 人面一句（含两边的数）
	Problems   []string
}

// eggCompleteRecord —— `<卵库>/<卵名>/.complete` 的读取面（只取核对要用的三格）。
type eggCompleteRecord struct {
	Egg       string `json:"egg"`
	EggSHA256 string `json:"egg_sha256"`
	EggBytes  int64  `json:"egg_bytes"`
}

// eggCompletePath —— 同一枚蛋的展开记录：与 `.egg` **同目录同名**，扩展名换成 `.complete` 目录。
func eggCompletePath(e eggstore.Egg) string {
	p := strings.TrimSpace(e.Path)
	if p == "" {
		return ""
	}
	return filepath.Join(strings.TrimSuffix(p, filepath.Ext(p)), ".complete")
}

// eggReadComplete —— 读同代记录。★ 缺件 / 不成 JSON / 记录指向**别的件** ⇒ 一律"没有可比记录"
// （✗ 不拿别枚蛋的记录冒充这一枚）。
func eggReadComplete(e eggstore.Egg) (eggCompleteRecord, bool) {
	var c eggCompleteRecord
	p := eggCompletePath(e)
	if p == "" {
		return c, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return c, false
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, false
	}
	if strings.TrimSpace(c.Egg) != "" && filepath.Clean(c.Egg) != filepath.Clean(e.Path) {
		return eggCompleteRecord{}, false
	}
	return c, true
}

// eggShortSHA —— 人面只印前 12 位（够判同不同代，又不把一行撑爆）。
func eggShortSHA(s string) string {
	if strings.TrimSpace(s) == "" {
		return "（空）"
	}
	if len(s) <= 12 {
		return s
	}
	return s[:12] + "…"
}

// eggIdentityOf —— 名册一行 ⟷ 盘上现读，逐项对账（**只读**：stat ＋ 读一个小 JSON）。
//
// 判据三项（缺一项就算不过，逐项点名）：
//
//	① 盘上有没有这枚卵件（普通文件）；
//	② 名册 bytes ⟷ 现 stat 的 size；
//	③ 名册 sha256 ⟷ `.complete` 里记的**同代** sha256（没有同代记录 ⇒ 明说"未复算"，
//	   人面不当它有证据 —— 全量重算走 `egg verify`，`egg info` 不啃 20 GB）。
func eggIdentityOf(e eggstore.Egg) eggIdentity {
	var d eggIdentity
	if strings.TrimSpace(e.Path) == "" {
		d.Problems = append(d.Problems, "名册没记 path ⇒ 无处对账")
		d.Line = "✗ 名册没记 path ⇒ 无处对账"
		return d
	}
	fi, err := os.Stat(e.Path)
	if err != nil {
		d.Problems = append(d.Problems, fmt.Sprintf("盘上找不到卵件（%s）", e.Path))
		d.Line = "✗ 盘上找不到卵件（名册有、盘上没有 ⇒ 名册过期 / 件被移走）"
		return d
	}
	if !fi.Mode().IsRegular() {
		d.Problems = append(d.Problems, fmt.Sprintf("盘上不是普通文件（%s）", e.Path))
		d.Line = "✗ 盘上不是普通文件"
		return d
	}
	d.Exists = true
	d.BytesDisk = fi.Size()
	d.ModTime = fi.ModTime()
	var parts []string
	switch {
	case e.Bytes > 0 && e.Bytes == fi.Size():
		d.BytesMatch = true
		parts = append(parts, fmt.Sprintf("名册 %d B = 盘上 %d B", e.Bytes, fi.Size()))
	case e.Bytes > 0:
		s := fmt.Sprintf("名册 %d B ≠ 盘上 %d B（名册过期）", e.Bytes, fi.Size())
		parts = append(parts, s)
		d.Problems = append(d.Problems, s)
	default:
		s := fmt.Sprintf("名册未记 bytes（盘上 %d B）⇒ 无法对账", fi.Size())
		parts = append(parts, s)
		d.Problems = append(d.Problems, s)
	}
	switch {
	case strings.TrimSpace(e.SHA256) == "":
		s := "名册未记 sha256 ⇒ 无法对账"
		parts = append(parts, s)
		d.Problems = append(d.Problems, s)
	default:
		c, has := eggReadComplete(e)
		if !has || strings.TrimSpace(c.EggSHA256) == "" {
			parts = append(parts, "sha256 未复算（无 `.complete` 同代记录；`egg info` 不啃全量，重算走 `egg verify`）")
			break
		}
		d.SHA256Disk = strings.TrimSpace(c.EggSHA256)
		d.SHASource = ".complete"
		d.SHAMatch = strings.EqualFold(d.SHA256Disk, e.SHA256)
		if d.SHAMatch {
			parts = append(parts, fmt.Sprintf("sha256 %s = 盘上 .complete（同代）", eggShortSHA(e.SHA256)))
		} else {
			s := fmt.Sprintf("名册 sha256 %s ≠ 盘上 .complete %s（名册过期）", eggShortSHA(e.SHA256), eggShortSHA(d.SHA256Disk))
			parts = append(parts, s)
			d.Problems = append(d.Problems, s)
		}
		if c.EggBytes > 0 && c.EggBytes != fi.Size() {
			s := fmt.Sprintf(".complete 记 %d B ≠ 现在 %d B（记录与现件不同代）", c.EggBytes, fi.Size())
			parts = append(parts, s)
			d.Problems = append(d.Problems, s)
		}
	}
	d.OK = len(d.Problems) == 0
	mark := "✓ 一致"
	if !d.OK {
		mark = "✗ 不一致"
	}
	d.Line = mark + "（" + strings.Join(parts, "；") + "）"
	return d
}

// eggDeclRef —— 一条「模型配置声明用这枚蛋」。
type eggDeclRef struct {
	Source string // agent_models | fleet_explicit | fleet_implicit
	Host   string
	Model  string
	File   string
	Line   int
	Raw    string
}

// eggDeclIndex —— 现扫两个配置源的命中索引（按卵名归并）＋ 扫描口径说明。
type eggDeclIndex struct {
	ByEgg map[string][]eggDeclRef
	Basis string
	OK    bool // 两个源都读到了（读不到 ⇒ 不敢说"没人用"）
}

// eggRefEggName —— 配置里的 `egg:` 值 → 卵名（去引号 / 去目录 / 去 `.egg`）。
func eggRefEggName(v string) string {
	v = strings.TrimSpace(v)
	v = strings.Trim(v, `"'`)
	v = filepath.Base(filepath.ToSlash(v))
	return strings.TrimSuffix(v, ".egg")
}

// eggYAMLVal —— 在一行 YAML 里取 `key: value` 的值（支持引号与行内 map `{ … }`）。
// ★ 只认「`key:` 前面是行首 / 空白 / `{` / `,`」⇒ `eggs:` / `nested_egg:` 不会被误当 `egg:`。
func eggYAMLVal(line, key string) (string, bool) {
	for i := 0; ; {
		j := strings.Index(line[i:], key+":")
		if j < 0 {
			return "", false
		}
		j += i
		if j == 0 || strings.ContainsRune(" \t{,", rune(line[j-1])) {
			rest := strings.TrimSpace(line[j+len(key)+1:])
			if rest == "" {
				return "", false
			}
			if rest[0] == '"' || rest[0] == '\'' {
				q := rest[0]
				if k := strings.IndexByte(rest[1:], q); k >= 0 {
					return rest[1 : 1+k], true
				}
				return "", false
			}
			if k := strings.IndexAny(rest, ",}\t "); k >= 0 {
				return rest[:k], true
			}
			return rest, true
		}
		i = j + len(key) + 1
	}
}

// eggNameFromEggStorePath —— `file:` 指向卵库展开物（`<…>/eggs/<卵名>/…`）时取出卵名。
func eggNameFromEggStorePath(p string) string {
	p = strings.Trim(strings.TrimSpace(p), `"'`)
	slash := filepath.ToSlash(p)
	i := strings.LastIndex(slash, "/eggs/")
	if i < 0 {
		return ""
	}
	rest := slash[i+len("/eggs/"):]
	seg := rest
	if k := strings.IndexByte(rest, '/'); k >= 0 {
		seg = rest[:k]
	}
	return strings.TrimSuffix(seg, ".egg")
}

// eggRepoRoots —— 找仓库根（`gateway/fleet.yaml` 所在）：`ZERG_REPO_ROOT` → cwd 向上 8 层 → 可执行件所在及其上级。
func eggRepoRoots() []string {
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if a, err := filepath.Abs(p); err == nil {
			p = a
		}
		for _, x := range out {
			if x == p {
				return
			}
		}
		out = append(out, p)
	}
	add(os.Getenv("ZERG_REPO_ROOT"))
	if wd, err := os.Getwd(); err == nil {
		d := wd
		for i := 0; i < 8; i++ {
			add(d)
			nd := filepath.Dir(d)
			if nd == d {
				break
			}
			d = nd
		}
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		add(d)
		add(filepath.Dir(d))
	}
	return out
}

// eggLocalHostName —— 本机名：编队里 `ssh: -` 那条的 `name`（本机）；取不到就短主机名。
func eggLocalHostName(fleetLines []string) string {
	for _, ln := range fleetLines {
		if !strings.Contains(ln, "ssh:") {
			continue
		}
		if v, ok := eggYAMLVal(ln, "ssh"); ok && (v == "-" || v == "'-'" || v == `"-"`) {
			if n, ok := eggYAMLVal(ln, "name"); ok && n != "" {
				return n
			}
		}
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		if i := strings.IndexByte(h, '.'); i > 0 {
			h = h[:i]
		}
		return h
	}
	return "local"
}

// eggScanAgentModels —— 子端注册表：顶层 `模型名:` ＋ 缩进里的 `egg: <卵>.egg`。
func eggScanAgentModels(lines []string, host, file string, out map[string][]eggDeclRef) int {
	models := 0
	cur := ""
	for i, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") && strings.HasSuffix(trim, ":") {
			cur = strings.TrimSuffix(trim, ":")
			models++
			continue
		}
		if cur == "" {
			continue
		}
		if v, ok := eggYAMLVal(trim, "egg"); ok {
			n := eggRefEggName(v)
			out[n] = append(out[n], eggDeclRef{Source: "agent_models", Host: host, Model: cur, File: file, Line: i + 1, Raw: trim})
		}
	}
	return models
}

// eggScanFleetModels —— 主控编队 `models:` 段：`egg:` 显式声明 ＋ `file:` 落在卵库展开物里（隐式）。
func eggScanFleetModels(lines []string, host, file string, out map[string][]eggDeclRef) int {
	models := 0
	inModels := false
	cur := ""
	curHost := ""
	for i, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' && line[0] != '-' {
			inModels = strings.HasPrefix(trim, "models:")
			cur = ""
			curHost = ""
			continue
		}
		if !inModels {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 2 && !strings.HasPrefix(trim, "-") && strings.HasSuffix(trim, ":") {
			cur = strings.TrimSuffix(trim, ":")
			models++
			curHost = ""
			continue
		}
		if strings.HasPrefix(trim, "-") {
			curHost = ""
		}
		if v, ok := eggYAMLVal(trim, "host"); ok {
			curHost = v
		}
		if cur == "" {
			continue
		}
		h := curHost
		if h == "" {
			h = host
		}
		if v, ok := eggYAMLVal(trim, "egg"); ok {
			n := eggRefEggName(v)
			out[n] = append(out[n], eggDeclRef{Source: "fleet_explicit", Host: h, Model: cur, File: file, Line: i + 1, Raw: trim})
			continue
		}
		if v, ok := eggYAMLVal(trim, "file"); ok {
			if n := eggNameFromEggStorePath(v); n != "" {
				out[n] = append(out[n], eggDeclRef{Source: "fleet_implicit", Host: h, Model: cur, File: file, Line: i + 1, Raw: trim})
			}
		}
	}
	return models
}

// eggDeclIndexOf —— 现扫两个「谁声明要用这枚蛋」的源：子端注册表 ＋ 主控编队。
// ★ 读不到某个源 ⇒ `OK=false`（结论只能写 unknown，✗ 不能写"没人用"）。
func eggDeclIndexOf() eggDeclIndex {
	idx := eggDeclIndex{ByEgg: map[string][]eggDeclRef{}, OK: true}
	var basis []string
	host := ""
	if p, ok := eggFleetPath(); ok {
		if b, err := os.ReadFile(p); err == nil {
			host = eggLocalHostName(strings.Split(string(b), "\n"))
		}
	}
	// ① 子端注册表（本机 `~/agent/agent_models.yaml`）。
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		p := filepath.Join(home, "agent", "agent_models.yaml")
		if b, rerr := os.ReadFile(p); rerr != nil {
			basis = append(basis, fmt.Sprintf("~/agent/agent_models.yaml（✗ 读不到：%v）", rerr))
			idx.OK = false
		} else {
			n := eggScanAgentModels(strings.Split(string(b), "\n"), orX(host, "local"), "~/agent/agent_models.yaml", idx.ByEgg)
			basis = append(basis, fmt.Sprintf("~/agent/agent_models.yaml（%s · ✓ 读到 · %d 个模型键）", p, n))
		}
	} else {
		basis = append(basis, "~/agent/agent_models.yaml（✗ 取不到 HOME）")
		idx.OK = false
	}
	// ② 主控编队（`gateway/fleet.yaml` · 仓库根从 cwd / 可执行件 / ZERG_REPO_ROOT 找）。
	if p, ok := eggFleetPath(); !ok {
		basis = append(basis, "gateway/fleet.yaml（✗ 未找到：从 cwd 与可执行件向上找过 8 层，也可用 ZERG_REPO_ROOT 指仓库根）")
		idx.OK = false
	} else if b, rerr := os.ReadFile(p); rerr != nil {
		basis = append(basis, fmt.Sprintf("gateway/fleet.yaml（✗ 读不到：%v）", rerr))
		idx.OK = false
	} else {
		n := eggScanFleetModels(strings.Split(string(b), "\n"), orX(host, "local"), "gateway/fleet.yaml", idx.ByEgg)
		basis = append(basis, fmt.Sprintf("gateway/fleet.yaml（%s · ✓ 读到 · models 段 %d 个模型键）", p, n))
	}
	idx.Basis = "扫 " + strings.Join(basis, " ＋ ") +
		"；命中口径 = 配置里的 `egg:` 基名（去 `.egg`）或 `file:` 落在 `<卵库>/<卵名>/`（★ `refs` 只数展开租约，✗ 与这里不是一回事）"
	return idx
}

// eggFleetPath —— 主控编队件：仓库根候选里第一个真有的 `gateway/fleet.yaml`（普通文件）。
func eggFleetPath() (string, bool) {
	for _, r := range eggRepoRoots() {
		p := filepath.Join(r, "gateway", "fleet.yaml")
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p, true
		}
	}
	return "", false
}

// eggIdentityCell —— 名册清单一行里「身份」格的短标记。
func eggIdentityCell(d eggIdentity) string {
	if !d.Exists {
		return "✗ 缺件"
	}
	if !d.OK {
		return "✗ 不一致"
	}
	return "✓"
}

// eggInfoItem —— 一枚蛋的现读三面（名册行 ＋ 盘上核对 ＋ 声明引用），人面 / 机器面 / --check 共用一份。
type eggInfoItem struct {
	Egg   eggstore.Egg
	Row   map[string]string
	Ident eggIdentity
	Refs  []eggDeclRef
	// Unregistered ★ 名册**没有**这枚蛋、却被模型配置引用（2026-11-04 事故形态）。
	// `egg info` 的名册面必须把它**收录**进来 —— ✗ 不许因为名册里没有，就当「没人用」。
	Unregistered bool
}

// ── 名册外却被模型配置引用（`GAP-20261104-03` 前半）──────────────────────────────────────
//
// 事故链（2026-11-04）：配置写 `ornith-1.5-35b.egg`（小写）、盘上/名册是 `Ornith-1.5-35B.egg`；
// APFS 大小写不敏感 ⇒ 是**同一枚蛋**，但逐字比对认不出 ⇒ `egg info` 报「名册外 / 引用 0」
// ⇒ 照名册清旧蛋把它删了 ⇒ `model start` 报 `egg_expand_failed` / 模型 503。
// ⇒ 三个口径一起收口：
//
//	① 名字归并**大小写不敏感**（`eggModelConfigRefs` / `eggRosterGetFold` / `eggDiskFileByName`）；
//	② 名册面**收录**「被引用但名册没登记」的蛋并点名引用者（`eggInfoRosterExtras`）；
//	③ `gc` / `release` 删前对**被模型配置引用**的蛋拒删并点名（`eggModelRefVeto`）。
//
// ★ 只看**声明面**（配置里的 `egg:` / `file:`），✗ 不看 `refs` 租约 —— 生产路径 `model start`
// 直展开、从不登记租约 ⇒ 正在用的蛋 `refs` 照样是 0（这正是事故判据错的那一格）。

// eggModelConfigRefs —— 这枚蛋被哪些模型配置声明使用（名字**大小写不敏感**归并）。
func eggModelConfigRefs(decl eggDeclIndex, name string) []eggDeclRef {
	n := strings.TrimSpace(name)
	if n == "" {
		return nil
	}
	if rs, ok := decl.ByEgg[n]; ok && len(rs) > 0 {
		return rs
	}
	for k, rs := range decl.ByEgg {
		if strings.EqualFold(k, n) {
			return rs
		}
	}
	return nil
}

// eggModelRefIDs —— 引用者 id（`<host>/<model>`，去重保序）—— 人面 / 机器面共用一份口径。
func eggModelRefIDs(refs []eggDeclRef) []string {
	seen := make(map[string]bool, len(refs))
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		id := orX(strings.TrimSpace(r.Host), "?") + "/" + strings.TrimSpace(r.Model)
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// eggModelRefVeto —— 删前否决：被模型配置声明使用 ⇒ 返回点名串（空串 = 扫过的源里没人声明 ⇒ 放行）。
func eggModelRefVeto(decl eggDeclIndex, name string) string {
	refs := eggModelConfigRefs(decl, name)
	if len(refs) == 0 {
		return ""
	}
	return fmt.Sprintf("%s 被模型配置引用 %d 处（%s）", name, len(refs), strings.Join(eggModelRefIDs(refs), " · "))
}

// eggModelRefVetoes —— 计划真删的卵逐枚对声明面：被引用的一律点名（空 = 本轮没有正在用的蛋）。
func eggModelRefVetoes(decl eggDeclIndex, names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if why := eggModelRefVeto(decl, n); why != "" {
			out = append(out, why)
		}
	}
	return out
}

// eggRosterGetFold —— 名册取一枚：先逐字，再**大小写不敏感**（APFS 上 `Ornith-1.5-35B` 与
// `ornith-1.5-35b` 是同一枚 ⇒ ✗ 不因大小写判「名册外」）。
func eggRosterGetFold(st *eggstore.Store, name string) (eggstore.Egg, bool) {
	if e, ok := st.Roster.Get(name); ok {
		return e, true
	}
	for _, e := range st.Roster.List() {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return eggstore.Egg{}, false
}

// eggDiskFileByName —— 在卵库里按卵名找盘上卵件（**大小写不敏感**：`Ornith-1.5-35B.egg` 与
// `ornith-1.5-35b.egg` 是同一枚）。找不到 / 不是普通文件 ⇒ false（✗ 不猜路径、✗ 不 stat 别的件）。
func eggDiskFileByName(root, name string) (path string, size int64, mod time.Time, ok bool) {
	n := strings.TrimSuffix(strings.TrimSpace(name), ".egg")
	if strings.TrimSpace(n) == "" {
		return "", 0, time.Time{}, false
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		return "", 0, time.Time{}, false
	}
	want := strings.ToLower(n) + ".egg"
	for _, en := range ents {
		if en.IsDir() || strings.ToLower(en.Name()) != want {
			continue
		}
		p := filepath.Join(root, en.Name())
		fi, serr := os.Stat(p)
		if serr != nil || !fi.Mode().IsRegular() {
			return "", 0, time.Time{}, false
		}
		return p, fi.Size(), fi.ModTime(), true
	}
	return "", 0, time.Time{}, false
}

// eggUnregisteredRefItem —— 一枚「名册外却被模型配置引用」的蛋 → 一格（名册面收录 + 单卵面点名）。
// ★ 名册外 ⇒ ✗ 不许自称 verified / ok：`state` 落 `unregistered`，判词也只落 unregistered。
func eggUnregisteredRefItem(st *eggstore.Store, root, name string, decl eggDeclIndex) (eggInfoItem, bool) {
	if _, ok := eggRosterGetFold(st, name); ok {
		return eggInfoItem{}, false
	}
	refs := eggModelConfigRefs(decl, name)
	if len(refs) == 0 {
		return eggInfoItem{}, false
	}
	p, size, mod, found := eggDiskFileByName(root, name)
	eggName := strings.TrimSpace(name)
	if found {
		// 盘上那件的名字才是这名一件的真名（大小写以盘为准）。
		eggName = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	}
	e := eggstore.Egg{Name: eggName, Path: p, Bytes: size}
	if found {
		e.AddedAt, e.UpdatedAt = mod, mod
	}
	it := eggInfoItemOf(e, 0, decl)
	it.Unregistered = true
	it.Refs = refs
	it.Row["egg"] = eggName
	it.Row["path"] = p
	it.Row["bytes"] = strconv.FormatInt(size, 10)
	it.Row["state_roster"] = ""
	it.Row["state"] = "unregistered"
	it.Row["registered"] = "false"
	it.Row["exists"] = strconv.FormatBool(found)
	it.Row["bytes_disk"] = strconv.FormatInt(size, 10)
	it.Row["model_refs"] = strings.Join(eggModelRefIDs(refs), ",")
	if found {
		it.Row["verdict"] = "unregistered"
	} else {
		it.Row["verdict"] = "unregistered-missing"
	}
	return it, true
}

// eggInfoRosterExtras —— 名册态要**收录**的册外蛋（按名字排序 ⇒ 逐次读逐字相同）。
func eggInfoRosterExtras(st *eggstore.Store, root string, decl eggDeclIndex) []eggInfoItem {
	names := make([]string, 0, len(decl.ByEgg))
	for n, rs := range decl.ByEgg {
		if len(rs) > 0 {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	out := make([]eggInfoItem, 0)
	for _, n := range names {
		if it, ok := eggUnregisteredRefItem(st, root, n, decl); ok {
			out = append(out, it)
		}
	}
	return out
}

// eggInfoItemOf —— 名册行 ＋ 两面现读 → 一格（`state` 随盘上结论降级，原值留 `state_roster`）。
func eggInfoItemOf(e eggstore.Egg, refs int, decl eggDeclIndex) eggInfoItem {
	d := eggIdentityOf(e)
	rs := eggModelConfigRefs(decl, e.Name)
	row := eggRow(e, refs)
	row["state_roster"] = string(e.State)
	row["registered"] = "true"
	row["model_refs"] = strings.Join(eggModelRefIDs(rs), ",")
	row["identity_ok"] = strconv.FormatBool(d.OK)
	row["identity_note"] = d.Line
	row["exists"] = strconv.FormatBool(d.Exists)
	row["bytes_disk"] = strconv.FormatInt(d.BytesDisk, 10)
	row["sha256_disk"] = d.SHA256Disk
	row["sha_source"] = orX(d.SHASource, "none")
	row["references_count"] = strconv.Itoa(len(rs))
	row["references_ok"] = strconv.FormatBool(decl.OK)
	row["references_basis"] = decl.Basis
	// ★ 2026-12-08（GAP-20261208-04 · 第二段）：名册行带 `machine` 而本机 stat 不到 ⇒
	//   这枚蛋不在本机，**不是「盘上缺件」**（旧实现一律按本机路径判 ⇒ pc02 的蛋明明 ready 也报缺）。
	//   本机既读不到、名册又没写 machine 的，才维持 missing。
	if e.Machine != "" && !d.Exists {
		row["exists"] = "remote"
		row["verdict"] = "remote"
		row["machine"] = e.Machine
	}
	switch {
	case e.Machine != "" && !d.Exists:
		// 远端行：verdict 已在上方置 remote，这里不再被后续 case 降级
	case !d.Exists:
		row["verdict"] = "missing"
	case !d.OK:
		row["verdict"] = "stale"
	case !decl.OK:
		row["verdict"] = "unknown"
	default:
		row["verdict"] = "ok"
	}
	if !d.OK {
		// ★ 名册过期 ⇒ ✗ 不许再报 verified（原值仍在 `state_roster` 里可查）。
		row["state"] = "stale"
	}
	return eggInfoItem{Egg: e, Row: row, Ident: d, Refs: rs}
}

// eggRefsJSON —— 声明引用 → JSON 数组（**空 = `[]`**，✗ 不写成 `null`）。
func eggRefsJSON(refs []eggDeclRef) string {
	if len(refs) == 0 {
		return "[]"
	}
	parts := make([]string, 0, len(refs))
	for _, r := range refs {
		parts = append(parts, "{"+strings.Join([]string{
			jstr("source") + ":" + jstr(r.Source),
			jstr("host") + ":" + jstr(r.Host),
			jstr("model") + ":" + jstr(r.Model),
			jstr("file") + ":" + jstr(r.File),
			jstr("line") + ":" + strconv.Itoa(r.Line),
			jstr("raw") + ":" + jstr(r.Raw),
		}, ",")+"}")
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// eggInfoEmitJSON —— `egg info` 的机器面：与 `emitSelected` 同一个外层包封与字段裁决，
// ★ 只多一条：`references` / `identity_ok` 之类**不是字符串**的格按真类型出（数组 / 布尔），
// ✗ 不把 `[]` 缝成字符串（那样脚本还得再解一层）。
// eggJSONFieldIsBool —— 机器面里**按真类型出**（`true` / `false`，✗ 不缝成字符串）的字段名。
// 唯一判据口：`egg info` 与 `egg refresh-roster` 共用它 ⇒ 两面的布尔格不会一真一假。
func eggJSONFieldIsBool(f string) bool {
	switch f {
	case "identity_ok", "exists", "references_ok",
		"changed", "dry_run", "identity_ok_before", "identity_ok_after", "written":
		return true
	}
	return false
}

func eggInfoEmitJSON(stdout, stderr io.Writer, inv *invocation, items []eggInfoItem) int {
	if rc := validateSelected(inv, stderr, inv.path, inv.fields); rc != exitOK {
		return rc
	}
	cmd := find(inv.path)
	if cmd == nil {
		// ★ 不可达（`egg info` 在命令表里）；真到了也照出包封，✗ 不新造 error.detail
		//   （`check-error-kinds` 的登记棘轮按「值 → 全部落点」记，新落点也算漂）。
		cmd = &command{kind: "EggInfo"}
	}
	objs := make([]string, 0, len(items))
	for _, it := range items {
		kv := make([]string, 0, len(inv.fields))
		for _, f := range inv.fields {
			if f == "references" {
				kv = append(kv, jstr(f)+":"+eggRefsJSON(it.Refs))
				continue
			}
			v, ok := it.Row[f]
			if !ok {
				kv = append(kv, jstr(f)+":null")
				continue
			}
			if eggJSONFieldIsBool(f) {
				kv = append(kv, jstr(f)+":"+v)
				continue
			}
			kv = append(kv, jstr(f)+":"+jstr(v))
		}
		objs = append(objs, "{"+strings.Join(kv, ",")+"}")
	}
	emitEnvelopeWith(stdout, cmd, "["+strings.Join(objs, ",")+"]", len(items), inv)
	return exitOK
}

// cmdEggInfo —— `zerg egg info [<卵名>] [--root <卵库根>] [--check] [--json <字段>]`（只读）。
//
// 三态：给卵名 ⇒ 该枚的档案；不给 ⇒ 卵库名册态（全册清单）；`--check` ⇒ 只读核对档
// （名册 ⟷ 盘上逐项点名，任一不一致 **rc=1**；引用源读不到且无不一致 ⇒ rc=8）。
// ★ 名册里没有那枚 ⇒ 退 8 **点名**（✗ 不猜、✗ 不凭空造读数、✗ 不顺手登记）。
//
// ★ 为什么名册清单挂在 `info` 而不新开一条 `ls`：`zerg egg ls` 这一格**现读已被占用**
// （`main.go` 的「虫卵 × 设备矩阵」只读投影面，同族自注逐字「`egg` 已被【虫卵（沙箱/容器）投影面】
// 占用」）⇒ 同路径再加一条 ＝ 命令树同路径两条 ✗ ⇒ 按「✗ 不两处各留一套」把名册态落在 `info` 的无参档。
func cmdEggInfo(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
	}
	if len(inv.args) > 1 {
		eggUsageErr(inv, stderr, fmt.Sprintf("多给了位置参数 %q（本命令只收**至多一个**卵名）", inv.args[1]))
		return exitUsage
	}
	check := inv.hasFlag("--check")
	name := ""
	if len(inv.args) == 1 {
		name = strings.TrimSpace(inv.args[0])
	}
	// ★ 案一（GAP-20261019-04）：**先判参数是不是盘上已存在的普通文件** ⇒ 转文件读面。
	// 「同一实现」＝ 直接调 `zegCmdInfo`（它的调用链正是 `zerg cocoon info`：cmdCocoonEgg →
	// zergEggGateMain(["info", …]) → zegCmdInfo）⇒ ✗ 不复制第二套读端。
	// 判据只认「os.Stat 成功且 mode.IsRegular()」：目录 / 不存在 / 打不开 一律回落名册面（零回归）。
	if name != "" {
		if fi, serr := os.Stat(name); serr == nil && fi.Mode().IsRegular() {
			if check {
				// 文件面没有名册，也就没有「名册 ⟷ 盘上」可对 ⇒ ✗ 静默忽略旗标。
				eggUsageErr(inv, stderr, "`--check` 只对**卵库名册**（名册 ⟷ 盘上）；文件面的内容校验走 `"+progName+" egg verify <文件>`")
				return exitUsage
			}
			if inv.jsonGiven {
				// 文件读面只有人面读数（zegCmdInfo 不投影机器面）⇒ ✗ 静默吞 `--json`。
				eggUsageErr(inv, stderr, "参数指向**文件**，而文件读面只有人面读数、没有 `--json` 机器面（要机器面：`"+progName+" egg verify <文件> --json <字段>`）")
				return exitUsage
			}
			fmt.Fprintf(stderr, "%s: 参数指向盘上文件 ⇒ 按文件读（转 `zegCmdInfo`，与 `%s cocoon info` 同一实现；本次不走卵库名册）\n", progName, progName)
			return zegCmdInfo(stdout, name)
		}
	}
	root, src, rc := eggStoreRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	st, rc := eggStoreOpen(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	// ★ 两面现读各算一次：盘上核对随卵走，配置扫描只做一遍（全册共用）。
	decl := eggDeclIndexOf()
	if name == "" {
		return eggInfoRoster(inv, stdout, stderr, st, root, src, decl, check)
	}
	e, ok := eggRosterGetFold(st, name)
	if !ok {
		// ★ 名册外**不等于**没人用（`GAP-20261104-03`）：被模型配置引用 ⇒ 逐条点名引用者。
		//   退码仍是 8（名册里确实没有 ⇒ 不给「已登记」的结论），但 ✗ 不再只丢一句「没有这枚卵」。
		if it, uok := eggUnregisteredRefItem(st, root, name, decl); uok {
			return eggInfoUnregistered(inv, stdout, stderr, st, root, src, it, check)
		}
		msg := fmt.Sprintf("卵库（%s）的名册里没有这枚卵 %q ⇒ 不给结论（退码 8）—— 现读册内 %d 条",
			root, name, st.Roster.Count())
		inv.setErr("blocked", "egg_absent", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "看全册：%s egg info --root %s\n", progName, root)
		fmt.Fprintf(stderr, "下一步：zerg egg info --root <卵库根>（看全册，册外蛋也在内）\n")
		return exitBlocked
	}
	item := eggInfoItemOf(e, st.Refs.Count(e.Name), decl)
	item.Row["action"] = "info"
	item.Row["root"] = root
	item.Row["root_source"] = src
	item.Row["count"] = strconv.Itoa(st.Roster.Count())
	if check {
		return eggInfoCheckItems(inv, stdout, stderr, root, src, []eggInfoItem{item}, decl)
	}
	if inv.jsonGiven {
		return eggInfoEmitJSON(stdout, stderr, inv, []eggInfoItem{item})
	}
	row := item.Row
	fmt.Fprintf(stdout, "卵库      : %s（%s）\n", root, src)
	fmt.Fprintf(stdout, "卵        : %s\n", row["egg"])
	stateNote := ""
	if !item.Ident.OK {
		stateNote = fmt.Sprintf("（★ 名册自称 %s —— 盘上核对不过 ⇒ 降级 stale，见下）", row["state_roster"])
	}
	fmt.Fprintf(stdout, "态 / 完工 : %s / %s（★ 只有 verified 可孵）%s\n", row["state"], row["complete"], stateNote)
	fmt.Fprintf(stdout, "sha256    : %s\n", row["sha256"])
	fmt.Fprintf(stdout, "路径      : %s\n", orX(row["path"], "（空 —— 无源可展开）"))
	fmt.Fprintf(stdout, "引用 / 块 : %s / %s\n", row["refs"], row["blocks"])
	fmt.Fprintf(stdout, "名义字节  : %s（★ 只作登记：报「已释放」只认 df）\n", row["bytes"])
	// ★ 2026-11-01：蛋里记的模型最大上下文（打包时从 GGUF 读）。旧蛋没有这一格 ⇒ 不印（✗ 不印 0 冒充）。
	if p := row["path"]; p != "" {
		if ix, ierr := zegParseIndex(p); ierr == nil && ix != nil && ix.CtxMax > 0 {
			fmt.Fprintf(stdout, "ctx_max   : %d（该模型最大上下文 · 名册不声明 ctx 时起模型默认用它）\n", ix.CtxMax)
		}
	}
	fmt.Fprintf(stdout, "盘上现读  : %s\n", item.Ident.Line)
	fmt.Fprintf(stdout, "身份核对  : identity_ok=%t（bytes / sha256 现读逐项见上）\n", item.Ident.OK)
	fmt.Fprintf(stdout, "模型引用  : %d 处声明（★ 与上「引用」不是一回事：refs 只数展开租约）\n", len(item.Refs))
	for _, r := range item.Refs {
		fmt.Fprintf(stdout, "  · %s/%s · %s:%d（%s）\n", orX(r.Host, "?"), r.Model, r.File, r.Line, r.Source)
	}
	fmt.Fprintf(stdout, "引用扫描  : %s\n", item.Row["references_basis"])
	switch row["verdict"] {
	case "ok":
		fmt.Fprintf(stdout, "判词      : ok\n")
	case "missing":
		fmt.Fprintf(stdout, "判词      : missing（名册有、盘上没有 ⇒ ✗ 别按「引用 0」判无主；先 `%s egg info --check`）\n", progName)
	case "stale":
		fmt.Fprintf(stdout, "判词      : stale（名册与盘上不一致 ⇒ 名册过期；✗ 别照名册删/回收，先重 land）\n")
	default:
		fmt.Fprintf(stdout, "判词      : unknown（引用源读不到 ⇒ 不敢说「没人用」）\n")
	}
	fmt.Fprintf(stderr, "%s: 只读（名册 ＋ 引用图 ＋ 盘上现读 ＋ 配置扫描 —— 一个字节都没写）\n", progName)
	return exitOK
}

// eggInfoUnregistered —— 单卵面：名册外却被模型配置引用的那枚（人面 / `--json` / `--check` 三面都点名）。
//
// 退码 8：名册里**确实没有** ⇒ ✗ 不假装成「已登记」；但要给的结论是「有人在用 ⇒ ✗ 删」，
// 而不是事故里那句「没有这枚卵」（那句话让人以为可以照名册清理）。
func eggInfoUnregistered(inv *invocation, stdout, stderr io.Writer, st *eggstore.Store,
	root, src string, it eggInfoItem, check bool) int {
	it.Row["action"] = "info"
	it.Row["root"] = root
	it.Row["root_source"] = src
	it.Row["count"] = strconv.Itoa(st.Roster.Count())
	msg := fmt.Sprintf("名册（%s）里没有这枚卵 %s，但模型配置声明引用它 %d 处（%s）⇒ 不给「无主」的结论（退码 8）",
		root, it.Row["egg"], len(it.Refs), strings.Join(eggModelRefIDs(it.Refs), " · "))
	if inv.jsonGiven {
		if rc := eggInfoEmitJSON(stdout, stderr, inv, []eggInfoItem{it}); rc != exitOK {
			return rc
		}
		inv.setErr("blocked", "egg_absent", msg)
		fmt.Fprintf(stderr, "下一步：zerg egg info --root <卵库根>（看全册）\n")
		return exitBlocked
	}
	fmt.Fprintf(stdout, "卵库      : %s（%s）\n", root, src)
	fmt.Fprintf(stdout, "卵        : %s（★ 名册外 —— 名册没登记这枚蛋）\n", it.Row["egg"])
	if check {
		fmt.Fprintf(stdout, "核对      : ✗ 名册外却被模型配置引用（名册 ⟷ 配置 不一致 ⇒ 名册不可信）\n")
	}
	fmt.Fprintf(stdout, "状态      : unregistered（✗ 不许当 verified / 没人用）\n")
	fmt.Fprintf(stdout, "路径      : %s（在盘=%s）\n", orX(it.Row["path"], "（盘上也没找到同名卵件）"), it.Row["exists"])
	if it.Row["exists"] == "true" {
		fmt.Fprintf(stdout, "盘上现读  : 盘上 %s B · 名册无此行 ⇒ ✗ 无从对账（≠「一致」；名册里没有，不代表盘上不对，也不代表没人用）\n",
			it.Row["bytes_disk"])
	} else {
		fmt.Fprintf(stdout, "盘上现读  : ✗ 盘上也没找到同名卵件（配置里写着它、盘上却没有 ⇒ 展开必失败）\n")
	}
	fmt.Fprintf(stdout, "引用 / 块 : 0 / 0（名册里没有这行 ⇒ 这两个数不是「没人用」的证据）\n")
	fmt.Fprintf(stdout, "模型引用  : %d 处声明（★ 与「引用」不是一回事：refs 只数展开租约）\n", len(it.Refs))
	for _, r := range it.Refs {
		fmt.Fprintf(stdout, "  · %s/%s · %s:%d（%s）\n", orX(r.Host, "?"), r.Model, r.File, r.Line, r.Source)
	}
	fmt.Fprintf(stdout, "引用扫描  : %s\n", it.Row["references_basis"])
	fmt.Fprintf(stdout, "判词      : unregistered（★ 被模型配置引用、名册没登记 ⇒ ✗ 别按「名册外 / 引用 0」判无主、✗ 别删；"+
		"先 `%s egg land <盘上件>` 收留，或改配置）\n", progName)
	inv.setErr("blocked", "egg_absent", msg)
	fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
	fmt.Fprintf(stderr, "看全册（册外蛋也收录在里面）：%s egg info --root %s\n", progName, root)
	fmt.Fprintf(stderr, "下一步：zerg egg info --root <卵库根>（看全册，册外蛋也在内）\n")
	return exitBlocked
}

// eggInfoRoster —— 名册态（无参）：全册清单（**空册 = 空结论**，✗ 不当「读不到」）。
func eggInfoRoster(inv *invocation, stdout, stderr io.Writer, st *eggstore.Store, root, src string, decl eggDeclIndex, check bool) int {
	eggs := st.Roster.List()
	extras := eggInfoRosterExtras(st, root, decl)
	count := len(eggs) + len(extras)
	items := make([]eggInfoItem, 0, count)
	for _, e := range eggs {
		item := eggInfoItemOf(e, st.Refs.Count(e.Name), decl)
		item.Row["action"] = "info"
		item.Row["root"] = root
		item.Row["root_source"] = src
		item.Row["count"] = strconv.Itoa(count)
		items = append(items, item)
	}
	// ★ 名册面**收录**被模型配置引用、名册却没登记的蛋（`GAP-20261104-03`）——
	//   事故里 `egg info` 只报名册，"名册外" 于是被读成"没人用"。
	for _, it := range extras {
		it.Row["action"] = "info"
		it.Row["root"] = root
		it.Row["root_source"] = src
		it.Row["count"] = strconv.Itoa(count)
		items = append(items, it)
	}
	if check {
		return eggInfoCheckItems(inv, stdout, stderr, root, src, items, decl)
	}
	if inv.jsonGiven {
		return eggInfoEmitJSON(stdout, stderr, inv, items)
	}
	fmt.Fprintf(stdout, "卵库  : %s（%s）\n", root, src)
	if len(extras) > 0 {
		fmt.Fprintf(stdout, "条数  : %d（名册 %d ＋ 名册外被引用 %d）\n", len(items), len(eggs), len(extras))
	} else {
		fmt.Fprintf(stdout, "条数  : %d\n", len(items))
	}
	if len(items) == 0 {
		fmt.Fprintf(stdout, "（名册是空的 —— 空结论，不是「读不到」）\n")
		fmt.Fprintf(stdout, "判词  : ok\n")
		return exitOK
	}
	fmt.Fprintf(stdout, "%-24s %-10s %-6s %-6s %-10s %-6s %s\n", "卵", "态", "完工", "引用", "身份", "声明", "路径")
	bad := 0
	for _, it := range items {
		if it.Unregistered {
			// ★ 名册外的行：身份格明说「册外」（✗ 混进 stale 计数 —— 它连名册行都没有，谈不上过期）。
			fmt.Fprintf(stdout, "%-24s %-12s %-6s %-6s %-10s %-6d %s\n",
				it.Row["egg"], it.Row["state"], it.Row["complete"], it.Row["refs"],
				"★ 册外", len(it.Refs), orX(it.Row["path"], "（盘上缺件）"))
			continue
		}
		if !it.Ident.OK {
			bad++
		}
		pathCell := orX(it.Row["path"], "（空）")
		if it.Row["exists"] == "remote" {
			pathCell = pathCell + " ← 在 " + orX(it.Row["machine"], "别的机") + "（本机不判）"
		}
		fmt.Fprintf(stdout, "%-24s %-10s %-6s %-6s %-10s %-6d %s\n",
			it.Row["egg"], it.Row["state"], it.Row["complete"], it.Row["refs"],
			eggIdentityCell(it.Ident), len(it.Refs), pathCell)
	}
	if len(extras) > 0 {
		fmt.Fprintf(stdout, "名册外  : %d 枚被模型配置引用、名册里却没有（★ 按名册清理会误删正在用的蛋 —— 模型随即 503 / `egg_expand_failed`）\n", len(extras))
		for _, it := range extras {
			disk := "（盘上缺件）"
			if it.Row["exists"] == "true" {
				disk = it.Row["path"]
			}
			fmt.Fprintf(stdout, "  · %-20s %s · 声明 %d 处：%s\n",
				it.Row["egg"], disk, len(it.Refs), strings.Join(eggModelRefIDs(it.Refs), " · "))
		}
		fmt.Fprintf(stdout, "  收留  : %s egg land <盘上件>（✗ 别删 —— 先把名册收留，或改配置）\n", progName)
	}
	switch {
	case bad > 0:
		extra := ""
		if len(extras) > 0 {
			extra = fmt.Sprintf("；另有 %d 枚名册外却被模型配置引用（见「名册外」段）", len(extras))
		}
		fmt.Fprintf(stdout, "判词  : stale（%d 枚名册与盘上不一致 —— 逐行看「身份」格；★「引用」=0 不代表没人用，看「声明」%s）\n", bad, extra)
	case len(extras) > 0:
		fmt.Fprintf(stdout, "判词  : unregistered（%d 枚被模型配置引用的蛋名册里没有 ⇒ 名册不可信；✗ 照名册删/回收，先 `egg land` 收留）\n", len(extras))
	case !decl.OK:
		fmt.Fprintf(stdout, "判词  : unknown（引用源读不到 ⇒ 判不了「有没有人用」；身份面已逐行给）\n")
	default:
		fmt.Fprintf(stdout, "判词  : ok（回收看 `egg gc --dry-run`；报「已释放」只认 df）\n")
	}
	fmt.Fprintf(stderr, "%s: 只读（名册 ＋ 引用图 ＋ 盘上现读 ＋ 配置扫描 —— 一个字节都没写）\n", progName)
	return exitOK
}

// eggInfoCheckRC —— 核对结论 → (退码, 判词)：有身份不一致 ⇒ 1（真结论优先）；
// 名册外的被引用蛋 ⇒ 1（名册不可信）；只有「引用源读不到」⇒ 8（判不了）；全一致 ⇒ 0。
func eggInfoCheckRC(items []eggInfoItem, decl eggDeclIndex) (int, string) {
	bad, missing, unreg := 0, 0, 0
	for _, it := range items {
		if it.Unregistered {
			unreg++
			continue
		}
		if it.Ident.OK {
			continue
		}
		bad++
		if !it.Ident.Exists {
			missing++
		}
	}
	switch {
	case bad > 0:
		extra := ""
		if missing > 0 {
			extra = fmt.Sprintf("，其中 %d 枚盘上缺件", missing)
		}
		if unreg > 0 {
			extra += fmt.Sprintf("；另有 %d 枚名册外却被模型配置引用", unreg)
		}
		return exitFail, fmt.Sprintf("stale（%d 枚名册与盘上不一致%s —— 逐项见上；✗ 别照名册删/回收）", bad, extra)
	case unreg > 0:
		return exitFail, fmt.Sprintf("unregistered（%d 枚被模型配置引用的蛋名册里没有 ⇒ 名册不可信；✗ 别照名册删/回收，先 `egg land` 收留）", unreg)
	case !decl.OK:
		return exitBlocked, "unknown（引用源读不到 ⇒ 判不了「有没有人用」）；下一步：zerg egg info --check"
	}
	return exitOK, "ok（名册 ⟷ 盘上逐项一致；声明引用见上）"
}

// eggInfoCheckItems —— `--check`：只读核对档（逐项点名，人面一句一条；`--json` 仍走机器面）。
func eggInfoCheckItems(inv *invocation, stdout, stderr io.Writer, root, src string, items []eggInfoItem, decl eggDeclIndex) int {
	rc, verdict := eggInfoCheckRC(items, decl)
	if inv.jsonGiven {
		if jrc := eggInfoEmitJSON(stdout, stderr, inv, items); jrc != exitOK {
			return jrc
		}
		return rc
	}
	fmt.Fprintf(stdout, "卵库      : %s（%s）\n", root, src)
	fmt.Fprintf(stdout, "核对      : 名册 bytes/sha256 ⟷ 盘上现读（＋ `.complete` 同代记录）；声明引用 ⟷ 模型配置\n")
	for _, it := range items {
		name := it.Row["egg"]
		if it.Unregistered {
			fmt.Fprintf(stdout, "✗ %-24s 名册外（被模型配置引用 —— 名册里没有这行 ⇒ 名册不可信）：%s\n",
				name, orX(it.Row["path"], "（盘上也没找到同名卵件）"))
		} else if it.Ident.OK {
			fmt.Fprintf(stdout, "✓ %-24s 身份一致（%s）\n", name, it.Ident.Line)
		} else {
			fmt.Fprintf(stdout, "✗ %-24s 身份不一致：\n", name)
			for _, p := range it.Ident.Problems {
				fmt.Fprintf(stdout, "    · %s\n", p)
			}
		}
		if len(it.Refs) == 0 {
			fmt.Fprintf(stdout, "  %-24s 声明引用：0 处（references=[]）\n", "")
		} else {
			fmt.Fprintf(stdout, "  %-24s 声明引用：%d 处\n", "", len(it.Refs))
			for _, r := range it.Refs {
				fmt.Fprintf(stdout, "      · %s/%s · %s:%d（%s）\n", orX(r.Host, "?"), r.Model, r.File, r.Line, r.Source)
			}
		}
	}
	fmt.Fprintf(stdout, "引用扫描  : %s\n", decl.Basis)
	fmt.Fprintf(stdout, "判词      : %s\n", verdict)
	fmt.Fprintf(stderr, "%s: 只读核对（名册 ＋ 盘上现读 ＋ 配置扫描 —— 一个字节都没写）\n", progName)
	return rc
}

// ── verify（转发 `zerg_egg_verify.go` · 逐段并行 ＋ 内容寻址缓存）───────────────────────────

// cmdEggVerify —— `zerg egg verify <卵包.egg> [--json <字段>]`。
//
// ★ 转发体是 `zegvVerifyEntry`（**唯一入口**）：① 命中判定 → ② 并行全量校验 → ③ 绿才落条目。
// 本函数 ✗ 不重写任何判据：`problems` 逐字来自转发体（问题串自带**段名** ⇒ 点名到哪一段）。
func cmdEggVerify(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
	}
	if len(inv.args) != 1 {
		eggUsageErr(inv, stderr, "要**恰好一个**位置参数：卵包 .egg 件")
		return exitUsage
	}
	p := strings.TrimSpace(inv.args[0])
	if p == "" {
		eggUsageErr(inv, stderr, "卵包路径是空的")
		return exitUsage
	}
	// ★ 机器面：转发体的人面观测行走 `io.Discard` ⇒ ✗ 不许污染 stdout 的 JSON 包封。
	// ★ GAP-20261122-02（2026-11-24）：`--baseline` = 底四件（可加载/有契约/可卸载；L2/L3 显式 SKIP）。
	//   走同一份判据核心 `checkEggBaselineGateMain`，✗ 不另写一套；不需仓根 ⇒ 宿主上可直接跑。
	if inv.flagGiven("--baseline") {
		return checkEggBaselineGateMain(stdout, stderr, []string{"--egg", p})
	}
	out := stdout
	if inv.jsonGiven {
		out = io.Discard
	}
	res, err := zegvVerifyEntry(out, p, "", 0)
	if err != nil {
		msg := fmt.Sprintf("校验跑不起来（%s）：%v ⇒ 退码 1", p, err)
		inv.setErr("failed", "verify_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitFail
	}
	row := map[string]string{
		"action":        "verify",
		"path":          p,
		"problems":      strings.Join(res.Problems, " ; "),
		"problem_count": strconv.Itoa(len(res.Problems)),
		"cache_hit":     strconv.FormatBool(res.CacheHit),
		"segments":      "0",
		"data_bytes":    "0",
	}
	if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
		row["size_bytes"] = strconv.FormatInt(st.Size(), 10)
	}
	if res.Index != nil {
		var data int64
		for _, e := range res.Index.Entries {
			data += e.Size
		}
		row["segments"] = strconv.Itoa(len(res.Index.Entries))
		row["data_bytes"] = strconv.FormatInt(data, 10)
		row["align"] = strconv.FormatInt(res.Index.Align, 10)
	}
	rc := exitOK
	if len(res.Problems) > 0 {
		row["verdict"] = "failed"
		rc = exitFail
	} else {
		row["verdict"] = "ok"
	}
	// ★ 机器面也必带**判红退码**：`--json` 只是字段投影，✗ 不许把 rc=1 吞成 0
	// （§九 M1：`--json` 只决定内容与裁剪，与退码不是同一条 —— 判红退 0 就是假绿）。
	if inv.jsonGiven {
		if jrc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); jrc != exitOK {
			return jrc
		}
		return rc
	}
	if len(res.Problems) > 0 {
		fmt.Fprintf(stdout, "✗ 校验失败 %d 项（点名到段）：\n", len(res.Problems))
		for _, pr := range res.Problems {
			fmt.Fprintf(stdout, "   - %s\n", pr)
		}
		fmt.Fprintf(stderr, "%s: 逐段 sha256 与索引不符 ⇒ 拒（§9.5 判据 3）\n", progName)
		return rc
	}
	mark := ""
	if res.CacheHit {
		mark = "（缓存命中 · 未重跑全量 —— §9.5 判据 5）"
	}
	fmt.Fprintf(stdout, "✓ 校验通过（%s 段 · align=%s · 数据 %s 字节）%s\n",
		row["segments"], row["align"], row["data_bytes"], mark)
	// ★ 卵1④：签名槽位行（未签名卵 rc 仍 0，但**逐字印「未签名」** ⇒ ✗ 不许静默当已签）。
	// 只对**盘上真件**印（store 名不是路径 ⇒ 不印，✗ 不编一行出来）。
	if fi, serr := os.Stat(p); serr == nil && !fi.IsDir() {
		fmt.Fprintf(stdout, "  %s\n", eggSigSlotLine(p))
	}
	return exitOK
}

// ── gc（转发 `eggstore.Store.GC` · D3）────────────────────────────────────────────────────

// eggGCRow —— `GCReport` → 机器面（★ 报数口径**逐字取转发体**，✗ 不在这里另算一套）。
//
// ★ 干跑档**没有** df 读数（`GC(true)` 不采样）⇒ 那几个键**整键略去**（✗ 不许落 `0` —— 那会
// 把「没量过」伪装成「量为 0」）。
func eggGCRow(rep eggstore.GCReport) map[string]string {
	row := map[string]string{
		"action":                  "gc",
		"dry_run":                 strconv.FormatBool(rep.DryRun),
		"deleted":                 strings.Join(rep.Deleted, ","),
		"deleted_count":           strconv.Itoa(len(rep.Deleted)),
		"pinned_count":            strconv.Itoa(len(rep.Pinned)),
		"nominal_bytes_not_freed": strconv.FormatInt(rep.NominalBytesNotFreed, 10),
		"nominal_note":            rep.NominalNote,
		"note":                    rep.Note,
	}
	if !rep.DryRun {
		row["df_before"] = strconv.FormatUint(rep.DFBefore, 10)
		row["df_after"] = strconv.FormatUint(rep.DFAfter, 10)
		row["freed_bytes_df"] = strconv.FormatInt(rep.FreedBytesDF, 10)
		row["freed_source"] = rep.FreedSource
	}
	if len(rep.Pinned) > 0 {
		var b []string
		for _, p := range rep.Pinned {
			b = append(b, fmt.Sprintf("%s(refs=%d,state=%s):%s", p.Egg, p.Refs, string(p.State), p.Why))
		}
		row["pinned"] = strings.Join(b, " ; ")
	}
	return row
}

// cmdEggGC —— `zerg egg gc [--root <卵库根>] [--dry-run | --confirm=<卵库根> --yes] [--json <字段>]`。
func cmdEggGC(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) > 0 {
		eggUsageErr(inv, stderr, fmt.Sprintf("不收位置参数（多给了 %q）—— 卵库根走 `--root`", inv.args[0]))
		return exitUsage
	}
	root, src, rc := eggStoreRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	st, rc := eggStoreOpen(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	// ★ 删前对模型配置声明面（`GAP-20261104-03` 前半）：真删不可逆 ⇒ 先算「这一轮会删哪些」
	//   （`GC(true)` 零副作用），逐枚对一遍配置声明 —— 被引用的一枚都不删，并点名引用者。
	//   ✗ 不许只看 `refs` 租约：生产路径 `model start` 直展开、从不登记租约 ⇒ 正在用的蛋 refs 仍是 0
	//   （2026-11-04 就是照 refs=0 删掉了模型正在用的 ornith-1.5-35b）。
	decl := eggDeclIndexOf()
	plan, perr := st.GC(true)
	if perr != nil {
		msg := fmt.Sprintf("回收计划算不出来（`eggstore.Store.GC(true)`）：%v ⇒ 退码 1", perr)
		inv.setErr("failed", "gc_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitFail
	}
	vetoed := eggModelRefVetoes(decl, plan.Deleted)
	if inv.dryRun {
		rep := plan
		row := eggGCRow(rep)
		row["root"] = root
		row["root_source"] = src
		row["model_refused"] = strings.Join(vetoed, " ; ")
		row["model_refused_count"] = strconv.Itoa(len(vetoed))
		row["references_ok"] = strconv.FormatBool(decl.OK)
		row["verdict"] = "planned"
		if len(vetoed) > 0 {
			row["verdict"] = "refused"
		}
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
		}
		fmt.Fprintf(stdout, "计划件（--dry-run · 零副作用 —— 未删任何件、未取 df 读数）\n")
		fmt.Fprintf(stdout, "  卵库     : %s（%s）\n", root, src)
		fmt.Fprintf(stdout, "  将真删   : %d 枚%s\n", len(rep.Deleted), eggMaybeList(rep.Deleted))
		fmt.Fprintf(stdout, "  钉住     : %d 枚（引用计数未归零 / 态不在回收面 —— 删前必须先解引用）\n", len(rep.Pinned))
		for _, p := range rep.Pinned {
			fmt.Fprintf(stdout, "     - %s（refs=%d · %s）：%s\n", p.Egg, p.Refs, p.State, p.Why)
		}
		if len(vetoed) > 0 {
			fmt.Fprintf(stdout, "  模型引用拒删 : %d 枚（真跑会拒 —— 删了正在用的蛋，模型随即 503 model not available）\n", len(vetoed))
			for _, w := range vetoed {
				fmt.Fprintf(stdout, "     - %s\n", w)
			}
			fmt.Fprintf(stdout, "  真跑结论 : 拒（先把配置里的引用解掉，再重跑本命令）\n")
		}
		if !decl.OK {
			fmt.Fprintf(stdout, "  引用扫描 : ⚠ 有源读不到 ⇒ 判不了「有没有人用」（本轮结论只按读到的源出）\n")
		}
		fmt.Fprintf(stdout, "  真跑要   : %s egg gc --root %s --confirm=%s --yes\n", progName, root, root)
		fmt.Fprintf(stdout, "  真删口径 : 引用计数**归零**才删；报「已释放」只认 df（%s）\n", rep.FreedSource)
		return exitOK
	}
	// D3：`--confirm=<卵库根>` 与 `--yes` **同时到**才执行（照 `core db restore` 的三态）。
	if !inv.confirmGiven {
		msg := "`egg gc` 是 D3 档（**真删卵件 · 不可逆**）——**缺确认档 ⇒ 不执行**"
		inv.setErr("usage", "confirm_required", msg)
		guardMarkDecision(inv, guardDecisionApproval)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "要执行得给：--confirm=%s --yes\n", root)
		fmt.Fprintf(stderr, "先看计划件：%s egg gc --root %s --dry-run\n", progName, root)
		fmt.Fprintf(stderr, "error.kind=usage · detail=confirm_required · retryable=false · remedy=fix_usage\n")
		return exitUsage
	}
	if inv.confirm != root {
		msg := fmt.Sprintf("确认值不匹配卵库根（--confirm 给的是 %q，卵库根是 %q）⇒ 不执行", inv.confirm, root)
		inv.setErr("usage", "confirm_mismatch", msg)
		guardMarkDecision(inv, guardDecisionBlock)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "`--confirm` 的值必须与卵库根**逐字相同** —— 给错值一律拒绝，不许「当没给」\n")
		return exitUsage
	}
	if !inv.yes {
		msg := "`egg gc` 是 D3 档 —— **缺 --yes ⇒ 不执行**"
		inv.setErr("usage", "yes_required", msg)
		guardMarkDecision(inv, guardDecisionApproval)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "确认档齐了才真跑：%s egg gc --root %s --confirm=%s --yes\n", progName, root, root)
		fmt.Fprintf(stderr, "先看计划件：%s egg gc --root %s --dry-run\n", progName, root)
		fmt.Fprintf(stderr, "error.kind=usage · detail=yes_required · retryable=false · remedy=fix_usage\n")
		return exitUsage
	}
	if len(vetoed) > 0 {
		msg := fmt.Sprintf("拒删：%d 枚卵被模型配置引用（%s）⇒ 一枚都不删（真删不可逆；删了模型随即 503 model not available）",
			len(vetoed), strings.Join(vetoed, " · "))
		inv.setErr("blocked", "gc_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "先把配置里的引用解掉，再看计划件：%s egg gc --root %s --dry-run\n", progName, root)
		fmt.Fprintf(stderr, "下一步：zerg egg gc --root <卵库根> --dry-run\n")
		return exitBlocked
	}
	rep, err := st.GC(false)
	if err != nil {
		msg := fmt.Sprintf("回收失败（`eggstore.Store.GC(false)`）：%v ⇒ 退码 1", err)
		inv.setErr("failed", "gc_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitFail
	}
	row := eggGCRow(rep)
	row["root"] = root
	row["root_source"] = src
	row["model_refused"] = ""
	row["model_refused_count"] = "0"
	row["references_ok"] = strconv.FormatBool(decl.OK)
	row["verdict"] = "ok"
	if !decl.OK {
		// 删是删了，但「有没有删到正在用的蛋」这一点**判不了** ⇒ ✗ 不许报 ok。
		row["verdict"] = "unknown"
	}
	if inv.jsonGiven {
		if jrc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); jrc != exitOK {
			return jrc
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "卵库      : %s（%s）\n", root, src)
	fmt.Fprintf(stdout, "真删      : %d 枚%s\n", len(rep.Deleted), eggMaybeList(rep.Deleted))
	fmt.Fprintf(stdout, "钉住      : %d 枚\n", len(rep.Pinned))
	for _, p := range rep.Pinned {
		fmt.Fprintf(stdout, "   - %s（refs=%d · %s）：%s\n", p.Egg, p.Refs, p.State, p.Why)
	}
	fmt.Fprintf(stdout, "df 前/后  : %s / %s（来源 %s）\n", row["df_before"], row["df_after"], rep.FreedSource)
	fmt.Fprintf(stdout, "已释放    : %s 字节（**只认 df** —— ✗ 不用 du、✗ 不用名义字节）\n", row["freed_bytes_df"])
	fmt.Fprintf(stdout, "名义字节  : %s（★ 不是已释放读数；%s）\n", row["nominal_bytes_not_freed"], rep.NominalNote)
	if row["verdict"] == "unknown" {
		fmt.Fprintf(stdout, "判词      : unknown（删了 %d 枚，但引用源读不到 ⇒ 不敢说「没删到正在用的蛋」；先补齐配置源再核）\n", len(rep.Deleted))
	} else {
		fmt.Fprintf(stdout, "判词      : ok（%s）\n", rep.Note)
	}
	return exitOK
}

// ── expand（转发 `eggstore.Store.Expand` · D2）───────────────────────────────────────────────

// eggParseKind —— `--kind` 取值闸（闭集 = `eggstore.RefKinds`；非法 ⇒ 用法错 **点名闭集**）。
func eggParseKind(inv *invocation, stderr io.Writer) (eggstore.RefKind, int) {
	k := strings.TrimSpace(inv.flagVal("--kind"))
	if k == "" {
		return eggstore.RefExpansion, exitOK
	}
	kind := eggstore.RefKind(k)
	if !kind.Valid() {
		var names []string
		for _, x := range eggstore.RefKinds {
			names = append(names, string(x))
		}
		eggUsageErr(inv, stderr, fmt.Sprintf("`--kind %s` 不在闭集内（只许 %s）", k, strings.Join(names, " | ")))
		return "", exitUsage
	}
	return kind, exitOK
}

// cmdEggExpand —— `zerg egg expand <卵名> <引用者 id> <落点> [--kind expansion|clone]
// [--root <卵库根>] [--dry-run | --yes] [--json <字段>]`。
func cmdEggExpand(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) != 3 {
		eggUsageErr(inv, stderr, "要**恰好三个**位置参数：<卵名> <引用者 id> <落点>")
		return exitUsage
	}
	egg := strings.TrimSpace(inv.args[0])
	ref := strings.TrimSpace(inv.args[1])
	dst := strings.TrimSpace(inv.args[2])
	if egg == "" || ref == "" || dst == "" {
		eggUsageErr(inv, stderr, "卵名 / 引用者 id / 落点 三者都不许为空（✗ 不猜落点）")
		return exitUsage
	}
	kind, rc := eggParseKind(inv, stderr)
	if rc != exitOK {
		return rc
	}
	root, src, rc := eggStoreRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	st, rc := eggStoreOpen(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	e, inRoster := st.Roster.Get(egg)
	if inv.dryRun {
		// 计划件 = **只读探针**（✗ 不登记引用、✗ 不落件、✗ 不建目录）。
		row := map[string]string{
			"action":       "expand",
			"root":         root,
			"root_source":  src,
			"egg":          egg,
			"ref":          ref,
			"kind":         string(kind),
			"dst":          dst,
			"dst_exists":   strconv.FormatBool(eggPathExists(dst)),
			"egg_known":    strconv.FormatBool(inRoster),
			"egg_state":    eggStateOr(e, inRoster),
			"egg_complete": strconv.FormatBool(inRoster && e.Complete),
			"egg_src":      e.Path,
			"refs_now":     strconv.Itoa(st.Refs.Count(egg)),
			"dry_run":      "true",
			"verdict":      "planned",
			"note":         "计划件：先登记引用 → 再 CoW 整文件落件；真跑要 --yes（✗ 本档未登记、未落件）",
		}
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
		}
		fmt.Fprintf(stdout, "计划件（--dry-run · 零副作用 —— 未登记引用、未落件、未建目录）\n")
		fmt.Fprintf(stdout, "  卵库     : %s（%s）\n", root, src)
		fmt.Fprintf(stdout, "  动作     : expand（先登记引用 → 再 CoW 整文件落件）\n")
		fmt.Fprintf(stdout, "  卵 / 引用 : %s / %s（种类 %s）\n", egg, ref, string(kind))
		fmt.Fprintf(stdout, "  落点     : %s（在盘=%t）\n", dst, eggPathExists(dst))
		fmt.Fprintf(stdout, "  卵在册   : %t（完工=%t · 态=%s · 源=%s）\n", inRoster,
			inRoster && e.Complete, eggStateOr(e, inRoster), orX(e.Path, "（空）"))
		if !inRoster {
			fmt.Fprintf(stdout, "  ★ 现读在册与否：**不在册** ⇒ 真跑会拒（`eggstore.Store.Expand` 的 RefuseError）\n")
		}
		fmt.Fprintf(stdout, "  现引用数 : %d（本动作 = ＋1）\n", st.Refs.Count(egg))
		fmt.Fprintf(stdout, "  真跑要   : %s egg expand %s %s %s --kind %s --root %s --yes\n",
			progName, egg, ref, dst, string(kind), root)
		fmt.Fprintf(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未登记引用、未落件）\n")
		return exitOK
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	rep, err := st.Expand(egg, ref, dst, kind, eggstore.CowOptions{})
	if err != nil {
		msg := fmt.Sprintf("展开未做（`eggstore.Store.Expand`）：%v ⇒ 退码 1（条件不足 ⇒ 拒 · ✗ 不静默降级）", err)
		inv.setErr("failed", "expand_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitFail
	}
	row := map[string]string{
		"action":      "expand",
		"root":        root,
		"root_source": src,
		"egg":         rep.Egg,
		"ref":         rep.Ref,
		"kind":        string(rep.Kind),
		"dst":         rep.Path,
		"tier":        string(rep.Tier),
		"cow":         strconv.FormatBool(rep.CoW),
		"bytes":       strconv.FormatInt(rep.Bytes, 10),
		"refs_after":  strconv.Itoa(rep.RefsAfter),
		"dur_ms":      strconv.FormatFloat(rep.Result.DurMS, 'f', -1, 64),
		"fell_back":   strconv.FormatBool(rep.Result.FellBack),
		"verdict":     "ok",
	}
	if inv.jsonGiven {
		if jrc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); jrc != exitOK {
			return jrc
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "卵        : %s\n", row["egg"])
	fmt.Fprintf(stdout, "引用      : %s（种类 %s）\n", row["ref"], row["kind"])
	fmt.Fprintf(stdout, "落点      : %s\n", row["dst"])
	fmt.Fprintf(stdout, "档        : %s（共享物理块=%s · 回退过=%s · %s ms）\n",
		row["tier"], row["cow"], row["fell_back"], row["dur_ms"])
	fmt.Fprintf(stdout, "真拷贝字节: %s（共享块档 ⇒ 0）\n", row["bytes"])
	fmt.Fprintf(stdout, "引用计数  : %s（展开物 / 克隆副本纳入**同一**引用计数 —— 删前必须先解引用）\n", row["refs_after"])
	fmt.Fprintf(stdout, "判词      : ok\n")
	return exitOK
}

// ── release（转发 `eggstore.Store.ReleaseExpansion` · D2）───────────────────────────────────

// cmdEggRelease —— `zerg egg release <卵名> <引用者 id> [<副本路径>] [--root <卵库根>]
// [--dry-run | --yes] [--json <字段>]`。
func cmdEggRelease(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) < 2 || len(inv.args) > 3 {
		eggUsageErr(inv, stderr, "要**两到三个**位置参数：<卵名> <引用者 id> [<副本路径>]")
		return exitUsage
	}
	egg := strings.TrimSpace(inv.args[0])
	ref := strings.TrimSpace(inv.args[1])
	path := ""
	if len(inv.args) == 3 {
		path = strings.TrimSpace(inv.args[2])
	}
	if egg == "" || ref == "" {
		eggUsageErr(inv, stderr, "卵名 / 引用者 id 都不许为空")
		return exitUsage
	}
	root, src, rc := eggStoreRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	st, rc := eggStoreOpen(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	// ★ 删前否决（`GAP-20261104-03` 前半）：`ReleaseExpansion` 是**先删件、后查名册/引用图** ——
	//   给一枚名册外的蛋传个路径（哪怕就是它的卵件本身），件会先被删掉、再报「引用图里没有」。
	//   事故里正是「名册外 ⇒ 当无主件删」。⇒ 未登记 × 被模型配置引用 × 有删件 ⇒ 拒删并点名。
	decl := eggDeclIndexOf()
	_, registered := eggRosterGetFold(st, egg)
	modelIDs := strings.Join(eggModelRefIDs(eggModelConfigRefs(decl, egg)), ",")
	veto := eggReleaseModelVeto(decl, st, egg, path)
	if inv.dryRun {
		row := map[string]string{
			"action":      "release",
			"root":        root,
			"root_source": src,
			"egg":         egg,
			"ref":         ref,
			"path":        path,
			"path_exists": strconv.FormatBool(path != "" && eggPathExists(path)),
			"refs_now":    strconv.Itoa(st.Refs.Count(egg)),
			"dry_run":     "true",
			"registered":  strconv.FormatBool(registered),
			"model_refs":  modelIDs,
			"verdict":     "planned",
			"note":        "计划件：先删副本件 → 再解引用；真跑要 --yes（✗ 本档未删件、未改引用图）",
		}
		if veto != "" {
			row["verdict"] = "refused"
			row["note"] = veto
		}
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
		}
		fmt.Fprintf(stdout, "计划件（--dry-run · 零副作用 —— 未删任何件、未改引用图、未取 df 读数）\n")
		fmt.Fprintf(stdout, "  卵库     : %s（%s）\n", root, src)
		fmt.Fprintf(stdout, "  动作     : release（先删副本件 → 再解引用）\n")
		fmt.Fprintf(stdout, "  卵 / 引用 : %s / %s\n", egg, ref)
		fmt.Fprintf(stdout, "  副本件   : %s（在盘=%t）\n", orX(path, "（未给 ⇒ 只解引用、不删件）"),
			path != "" && eggPathExists(path))
		fmt.Fprintf(stdout, "  现引用数 : %d（解引用后归零 ⇒ 才允许 `egg gc` 真删）\n", st.Refs.Count(egg))
		if veto != "" {
			fmt.Fprintf(stdout, "  模型引用 : 声明 %s（★ 名册外 ＋ 有删件 ⇒ 真跑会拒）\n", modelIDs)
			fmt.Fprintf(stdout, "  真跑结论 : 拒 —— %s\n", veto)
		}
		fmt.Fprintf(stdout, "  真跑要   : %s egg release %s %s %s --root %s --yes\n",
			progName, egg, ref, path, root)
		fmt.Fprintf(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未删件、未改引用图）\n")
		return exitOK
	}
	if veto != "" {
		msg := fmt.Sprintf("拒删：%s ⇒ `egg release` 会**先删件再解引用**，名册外的这枚蛋删了就回不来", veto)
		inv.setErr("blocked", "release_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "先把它收留进名册（`%s egg land <盘上件>`）或改配置，再谈 release\n", progName)
		fmt.Fprintf(stderr, "下一步：zerg egg info <卵名> --root <卵库根>\n")
		return exitBlocked
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	rep, err := st.ReleaseExpansion(egg, ref, path)
	if err != nil {
		msg := fmt.Sprintf("解引用未做（`eggstore.Store.ReleaseExpansion`）：%v ⇒ 退码 1", err)
		inv.setErr("failed", "release_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitFail
	}
	row := map[string]string{
		"action":         "release",
		"root":           root,
		"root_source":    src,
		"egg":            rep.Egg,
		"ref":            rep.Ref,
		"path":           rep.Path,
		"released":       strconv.FormatBool(rep.Released),
		"registered":     strconv.FormatBool(registered),
		"model_refs":     modelIDs,
		"refs_left":      strconv.Itoa(rep.RefsLeft),
		"zero":           strconv.FormatBool(rep.Zero),
		"df_before":      strconv.FormatUint(rep.DFBefore, 10),
		"df_after":       strconv.FormatUint(rep.DFAfter, 10),
		"freed_bytes_df": strconv.FormatInt(rep.FreedBytesDF, 10),
		"freed_source":   rep.FreedSource,
		"nominal_note":   rep.NominalNote,
		"verdict":        "ok",
	}
	if inv.jsonGiven {
		if jrc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); jrc != exitOK {
			return jrc
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "卵 / 引用 : %s / %s\n", row["egg"], row["ref"])
	fmt.Fprintf(stdout, "副本件    : %s\n", orX(row["path"], "（未给 —— 只解引用）"))
	fmt.Fprintf(stdout, "解掉引用  : %s\n", row["released"])
	fmt.Fprintf(stdout, "引用计数  : %s（归零=%s ⇒ 归零后才允许 `egg gc` 真删）\n", row["refs_left"], row["zero"])
	fmt.Fprintf(stdout, "df 前/后  : %s / %s（来源 %s）\n", row["df_before"], row["df_after"], rep.FreedSource)
	fmt.Fprintf(stdout, "已释放    : %s 字节（**只认 df**）\n", row["freed_bytes_df"])
	fmt.Fprintf(stdout, "判词      : ok\n")
	return exitOK
}

// eggReleaseModelVeto —— `release` 删前的模型声明面否决（`GAP-20261104-03` 前半）。
//
// 触发三件齐：① 要删件（`path` 非空）② 这枚蛋名册里没有（大小写不敏感取）③ 模型配置声明引用它。
// ★ 为什么 release 也要拦：`ReleaseExpansion` 的次序是**先删件、后查名册/引用图** ——
// 名册外的蛋只要给了路径（哪怕那路径就是它的卵件本身），件会先被删掉再报错（事故里正是这种删法）。
func eggReleaseModelVeto(decl eggDeclIndex, st *eggstore.Store, egg, path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	if _, ok := eggRosterGetFold(st, egg); ok {
		return ""
	}
	why := eggModelRefVeto(decl, egg)
	if why == "" {
		return ""
	}
	return why + "，且名册里没有这枚蛋、本次还要删件"
}

// ── 只读小工具 ──────────────────────────────────────────────────────────────────────────────

// eggPathExists —— 路径在盘（只读）。
func eggPathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// eggStateOr —— 人面一格的态（不在册 ⇒ 逐字「（不在册）」）。
func eggStateOr(e eggstore.Egg, ok bool) string {
	if !ok {
		return "（不在册）"
	}
	return string(e.State)
}

// eggMaybeList —— 人面把卵名清单摊成一行（空 ⇒ 「（无）」）。
func eggMaybeList(xs []string) string {
	if len(xs) == 0 {
		return "（无）"
	}
	return "：" + strings.Join(xs, " · ")
}

// cmdEggLand —— `zerg egg land <源.egg>`：把一枚**打好的蛋**落地并登记进卵库名册（GAP-20261030-04）。
//
// 为什么必须有这条：`egg hatch` 的验收口是 `Roster.Get(卵名)`，而名册只有 `Store.Register`
// 能写、`Register` 又要求"完工标记 true ＋ 块数 > 0"，唯一的合法来源是 `LandFile`
// （临时名 → 逐块校验 → 原子 rename）。此前 **CLI 里零调用点** ⇒ 蛋打得出来却永远孵不了。
//
// 口径（照 LandFile 的语义，✗ 不另造一套）：
//   - 先**校验**源蛋（`zegvVerifyEntry`）—— 有问题不落地并逐条点名；
//   - 再 `LandFile` 落进 `<卵库根>/<卵名>.egg`（半成品一律不留）；
//   - 最后 `Register(state=verified)` —— 只有 verified 才可孵（`CheckHatchable`）。
func cmdEggLand(inv *invocation, stdout, stderr io.Writer) int {
	src := ""
	for _, a := range inv.args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		src = strings.TrimSpace(a)
		break
	}
	if src == "" {
		fmt.Fprintf(stderr, "%s: `egg land` 要一个源卵件路径（一枚打好但未入册的 .egg）\n", progName)
		fmt.Fprintf(stderr, "用法：zerg egg land <源.egg> [--root <卵库根>] [--dry-run | --yes]\n")
		inv.setErr("usage", "missing_egg", "缺源卵件路径")
		return exitUsage
	}
	base := filepath.Base(src)
	name := strings.TrimSuffix(base, ".egg")
	if name == base || strings.TrimSpace(name) == "" {
		inv.setErr("usage", "bad_egg_name", "源卵件必须带 .egg 后缀且名字非空")
		fmt.Fprintf(stderr, "%s: 源卵件 %q 必须带 `.egg` 后缀（卵名 = 去后缀的件名）\n", progName, src)
		return exitUsage
	}
	root, _, rc := eggStoreRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	dst := filepath.Join(root, name+".egg")
	if inv.dryRun {
		fmt.Fprintf(stdout, "计划：落地 %s ⇒ %s（胶囊库根 %s）\n", src, dst, root)
		fmt.Fprintln(stdout, "干跑：未校验、未落地、未登记（真跑要 --yes；落地点不产生半成品）")
		return exitOK
	}
	// ① 校验源蛋 —— 有问题一律不落地（✗ 先落地再发现坏）
	vr, verr := zegvVerifyEntry(io.Discard, src, "", 0)
	if verr != nil {
		msg := fmt.Sprintf("校验跑不起来（%s）：%v ⇒ 拒落地", src, verr)
		inv.setErr("failed", "verify_failed", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitFail
	}
	if len(vr.Problems) > 0 {
		inv.setErr("failed", "egg_broken", fmt.Sprintf("卵件不合格（%d 处）：%s", len(vr.Problems), strings.Join(vr.Problems, " ; ")))
		fmt.Fprintf(stderr, "%s: 卵件不合格（%d 处）⇒ 拒落地：\n", progName, len(vr.Problems))
		for _, q := range vr.Problems {
			fmt.Fprintf(stderr, "  · %s\n", q)
		}
		return exitFail
	}
	// ★ E5：选层并入①校验 —— 蛋里有引擎段、但没有本机能跑的 ⇒ 拒落地（禁静默降级到别的后端）。
	// 无引擎段的老蛋/纯权重蛋不受影响（放行 = 兼容地基）。
	if idx, ierr := zegParseIndex(src); ierr == nil {
		pk, all, perr := zegEggPickEngines(idx.Entries, zegEggEngineKey())
		if perr != nil {
			inv.setErr("failed", "engine_platform_missing", perr.Error())
			fmt.Fprintf(stderr, "%s: %v ⇒ 拒落地\n", progName, perr)
			return exitFail
		}
		if len(pk) > 0 {
			fmt.Fprintf(stdout, "本机引擎段 %d 个（蛋内共 %d）：%v\n", len(pk), len(all), pk)
		}
	}
	// ② 落地 —— **一律走 LandFile**（临时名 → 逐块校验 → 原子 rename）。
	//   ★ 不许"源已在库内就跳过"：跳过会让 Blocks/Bytes/sha 全为 0 ⇒ Register 按半成品拒。
	//   （源＝终名时 LandFile 自己也是安全的：先写 `<dst>.part` 再 rename 覆盖，源件全程只读打开。）
	f, oerr := os.Open(src)
	if oerr != nil {
		inv.setErr("failed", "land_open_failed", fmt.Sprintf("源卵件打不开：%v", oerr))
		fmt.Fprintf(stderr, "%s: 源卵件打不开（%s）：%v\n", progName, src, oerr)
		return exitFail
	}
	defer func() { _ = f.Close() }()
	lr, verr := eggstore.LandFile(dst, f, eggstore.LandOptions{})
	if verr != nil {
		inv.setErr("failed", "land_failed", fmt.Sprintf("落地失败：%v（半成品已清）", verr))
		fmt.Fprintf(stderr, "%s: 落地失败（半成品已清）：%v\n", progName, verr)
		return exitFail
	}
	// ③ 登记：只有 verified 才可孵
	st, rc := eggStoreOpen(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	e := eggstore.Egg{
		Name: name, SHA256: lr.SHA256, Path: dst, State: eggstore.StateVerified,
		Bytes: lr.Bytes, Complete: true, Blocks: lr.Blocks, AddedAt: time.Now(),
	}
	if rerr := st.Register(e); rerr != nil {
		inv.setErr("failed", "register_refused", fmt.Sprintf("登记被拒：%v", rerr))
		fmt.Fprintf(stderr, "%s: 登记被拒：%v\n", progName, rerr)
		return exitFail
	}
	fmt.Fprintf(stdout, "已落地并入册 %s\n", name)
	fmt.Fprintf(stdout, "  落点   %s\n", dst)
	fmt.Fprintf(stdout, "  字节   %d（%d 块 · 逐块校验通过）\n", lr.Bytes, lr.Blocks)
	fmt.Fprintf(stdout, "  sha256 %s\n", lr.SHA256)
	fmt.Fprintf(stdout, "  状态   verified（可孵：zerg egg hatch %s）\n", dst)
	return exitOK
}

// ── hatch 的三条输入判据（缺口 `GAP-20261101-03`：一句合并判词 ⇒ 一句一条）──────────────
//
// 为什么单独立成纯函数：三条判据得能**各自单独**被喂进来（三组「只缺一个」各自成句），
// 而命令层拿到的永远是一整组现成参数。⇒ 判据与取参数分开：`eggHatchNeeds` 只判空、不判别的；
// `cmdEggHatch` 只负责把三个值算出来交给它。

// eggHatchNeed —— 一条输入判词。★ 三格形状固定：原因码 · 一句话 · 下一步（可复制）。
type eggHatchNeed struct {
	// Code —— 原因码（稳定标识符 · 人面逐行首格 · 机器面 detail 的同族形状）。
	Code string
	// What —— 一句话：缺的是什么、为什么算缺。
	What string
	// Next —— 下一步（**可复制**的完整命令 · ✗ 不写"请补参数"这种要人再猜的话）。
	Next string
}

const (
	// eggHatchNeedEggName —— 卵名（位置参数的基名去掉 `.egg`）缺。
	eggHatchNeedEggName = "egg_hatch_missing_egg_name"
	// eggHatchNeedRefID —— 引用者 id（`--by`）缺。
	eggHatchNeedRefID = "egg_hatch_missing_ref_id"
	// eggHatchNeedDst —— 落点（`--dst`）缺。
	eggHatchNeedDst = "egg_hatch_missing_dst"
)

// eggHatchNeeds —— hatch 的三条输入判据（★ 纯函数 · 三组「只缺一个」各自成一句）。
//
// 三条**都判、都报**（✗ 不「第一个缺的就停」）：用户一次补齐比来回三次省事，而"到底缺哪个"
// 正是本缺口要回答的问题。顺序固定 = 依赖顺序：卵名 → 引用者 id（缺省由卵名派生）→ 落点。
func eggHatchNeeds(eggName, refID, dst string) []eggHatchNeed {
	var need []eggHatchNeed
	if strings.TrimSpace(eggName) == "" {
		need = append(need, eggHatchNeed{
			Code: eggHatchNeedEggName,
			What: "卵名算不出来（位置参数里没有 `.egg` 路径，或基名去掉 `.egg` 后为空）⇒ 名册那一步点不出名",
			Next: fmt.Sprintf("%s egg hatch <卵件路径>.egg --dst <落点> --yes", progName),
		})
	}
	if strings.TrimSpace(refID) == "" {
		need = append(need, eggHatchNeed{
			Code: eggHatchNeedRefID,
			What: "引用者 id 是空的（`--by` 给了空值，或既没给 `--by`、又没有蛋名可派生 `hatch:<卵名>`）⇒ 展开登记会写成无主引用",
			Next: fmt.Sprintf("%s egg hatch <卵件路径>.egg --by <引用者 id> --dst <落点> --yes", progName),
		})
	}
	if strings.TrimSpace(dst) == "" {
		need = append(need, eggHatchNeed{
			Code: eggHatchNeedDst,
			What: "落点是空的（`--dst` 没给）⇒ 展开那一步没有目标文件路径（✗ 不猜落点；落点是**目标文件路径**（整枚蛋件克隆到该文件），不是目录）",
			Next: fmt.Sprintf("%s egg hatch <卵件路径>.egg --dst <落点文件> --yes", progName),
		})
	}
	return need
}

// eggHatchNeedLine —— 一条判词的**唯一排版口**（人面与测试件共用 ⇒ ✗ 第二处各排一套）。
func eggHatchNeedLine(n eggHatchNeed) string {
	return fmt.Sprintf("%s · %s · 下一步：%s", n.Code, n.What, n.Next)
}

// eggHatchRefuseNeeds —— 缺输入的统一报面：一句一条 ＋ 用法 ＋ 退码 2（★ 与 `exitUsage` 同一档）。
//
// ★ 报话分两段：第一行说"缺几项"，下面逐条判词。✗ 不把三条压成一句（那正是本缺口要治的病）。
func eggHatchRefuseNeeds(inv *invocation, stderr io.Writer, need []eggHatchNeed) int {
	act := strings.Join(inv.path[1:], " ")
	if act == "" {
		act = "hatch"
	}
	// ★ detail 取**字面量**（三枚都已在基线件登记）：`check-error-kinds` 对非字面量形态另有一套
	// 登记口径 ⇒ 这里按原因码走字面量，✗ 不用变量（那会让门判「未登记的 detail 形态」）。
	msg := fmt.Sprintf("`egg %s` 缺 %d 项输入（逐条判词见 stderr）", act, len(need))
	switch need[0].Code {
	case eggHatchNeedEggName:
		inv.setErr("usage", "missing_egg", msg)
	case eggHatchNeedRefID:
		inv.setErr("usage", "missing_by", msg)
	default:
		inv.setErr("usage", "missing_path", msg)
	}
	fmt.Fprintf(stderr, "%s: `egg %s` 缺 %d 项输入 —— 一句一条，逐条可复制：\n", progName, act, len(need))
	for _, n := range need {
		fmt.Fprintf(stderr, "  %s\n", eggHatchNeedLine(n))
	}
	fmt.Fprintf(stderr, "用法：%s egg hatch <卵件路径> --dst <落点文件> [--by <引用者 id>] [--root <卵库根>] [--dry-run | --yes]\n", progName)
	return exitUsage
}

// eggHatchNeedsWithoutDst —— 干跑档用：落点缺不算「孵不了」（干跑零落盘 · 计划里标"未给"即可）。
func eggHatchNeedsWithoutDst(need []eggHatchNeed) []eggHatchNeed {
	out := make([]eggHatchNeed, 0, len(need))
	for _, n := range need {
		if n.Code == eggHatchNeedDst {
			continue
		}
		out = append(out, n)
	}
	return out
}

// cmdEggHatch —— `zerg egg hatch <卵件路径> --dst <落点>`：**从一枚蛋孵化**的正门（装配①，2026-10-30）。
//
// ★ 本函数是**薄壳**：孵化闸六道前置（卵库 → 名册 → 完工标记 → CheckHatchable → 水线/硬线 →
// 硬盘闸）、展开、去写位、交接全在 hatchFromEgg 里 —— 这里只解析参数、组 hfeOptions、按
// hfeExitCode 退码。✗ 不在这里补任何"顺手"的检查（那会造出第二份判据）。
//
// ★ 唯一的例外只判「输入在不在」，不判「卵能不能孵」（后者的判据仍然只有一份，在闸里）：
// 蛋名 / 引用者 id / 落点这三条一旦缺，原样传下去只会在 `eggstore.Expand` 深处撞成
// 「卵名 / 引用者 id / 目标路径 三者都不许为空」—— 用户看不出到底缺哪个（`GAP-20261101-03`）。
// ⇒ 在命令层一句一条点名（`eggHatchNeeds`），✗ 不改闸的任何判法。
func cmdEggHatch(inv *invocation, stdout, stderr io.Writer) int {
	eggPath := ""
	for _, a := range inv.args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		eggPath = strings.TrimSpace(a)
		break
	}
	// 蛋名：从件名派生（`x.egg` ⇒ `x`）—— 只影响判词点名与在册核对，✗ 不改变闸的判法。
	eggName := ""
	if eggPath != "" {
		eggName = strings.TrimSpace(strings.TrimSuffix(filepath.Base(eggPath), ".egg"))
	}
	// 引用者 id：`--by` 显式给 ⇒ 用它的值（**显式空 = 缺** · ✗ 不静默回落派生）；
	// 没给 ⇒ 派生 `hatch:<卵名>`（蛋名空 ⇒ 派不出 ⇒ 判缺）。与 `egg expand <卵名> <引用者 id> <落点>`
	// 同一个参数，缺省值仍是本命令自己的身份。
	refID := strings.TrimSpace(inv.flagVal("--by"))
	if refID == "" && !inv.hasFlag("--by") && eggName != "" {
		refID = "hatch:" + eggName
	}
	dst := strings.TrimSpace(inv.flagVal("--dst"))
	need := eggHatchNeeds(eggName, refID, dst)
	if inv.dryRun {
		need = eggHatchNeedsWithoutDst(need)
	}
	if len(need) != 0 {
		return eggHatchRefuseNeeds(inv, stderr, need)
	}
	if inv.dryRun {
		where := dst
		if where == "" {
			where = "<未给（真跑必填 --dst）>"
		}
		fmt.Fprintf(stdout, "计划：孵化 %s ⇒ 落点 %s\n", eggPath, where)
		fmt.Fprintln(stdout, "干跑：未校验、未展开、未落盘（真跑要 --yes；落盘后展开物一律去掉写位）")
		return exitOK
	}
	// 卵库：闸的「名册在册 / 完工标记」两道前置都读它 ⇒ 必须先把库交进去（✗ 无库不孵）。
	root, _, rc := eggStoreRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	st, rc := eggStoreOpen(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	// 蛋名 / 引用者 id 在上面就已算定（判词与入参**同一份**取值 ⇒ ✗ 两处各算一次）：
	// `eggName` 来自卵件件名，`refID` 是 `--by` 或派生的 `hatch:<卵名>`。
	h, err := hatchFromEgg(hfeOptions{EggPath: eggPath, EggName: eggName, RefID: refID, Dst: dst, Store: st, Stdout: stdout})
	if err != nil {
		code, known := hfeExitCode(err)
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		if !known {
			fmt.Fprintln(stderr, "（这一档不是孵化闸的分档判词 —— 按通用失败退码）")
		}
		return code
	}
	fmt.Fprintf(stdout, "已孵化 %s\n", h.Egg)
	fmt.Fprintf(stdout, "  落点    %s\n", h.Expanded)
	fmt.Fprintf(stdout, "  只读    %v（mode=%o）\n", h.ReadOnly, h.ExpandedMode)
	fmt.Fprintf(stdout, "  档位    %s · CoW=%v\n", h.Tier, h.CoW)
	// ★ 2026-10-31：落点是**只读蛋件克隆**（`eggstore.Expand` 的语义），不是解包目录 ——
	//   解包（取权重/引擎文件）在装载面（`eggpkg.Expand`），别把这一格当成能直接喂 -m 的路径。
	fmt.Fprintln(stdout, "  说明    落点是**只读的蛋件克隆**（CoW）；解包取权重由装载面做（✗ 别直接当 -m 用）")
	return exitOK
}

// ── refresh-roster（名册 ⟷ 盘上现读的**对齐动作** · 缺省干跑 · 只改名册）──────────────────────
//
// 病（`GAP-20261104-03` 的后半）：`egg info` 已经能把「名册过期」判红（`state=stale` /
// `identity_ok=false` / 判词点名），但**没有修复路径** —— 名册那一行永远停在旧代，除非手改 JSON。
// 本动作补的正是这条路径，并把「改成什么、改前是什么、什么时候改的」都留在盘上：
//
//	① 现读（stat ＋ 读同代 `.complete`）→ 与名册**逐项对拍** → 只列差（缺省 = 干跑 ⇒ 零写）；
//	② `--yes` 才改写：先把被覆盖的 `{bytes, sha256, at}` 存进 `<卵库根>/egg-roster-prev.json`
//	   （同目录临时件 + rename 原子落盘），再 `Roster.Upsert`（`eggstore` 的原子写：临时件 + rename）；
//	③ 写完**立刻回读名册**并重跑 `eggIdentityOf` —— 回读不一致 ⇒ rc=8（不给结论）。
//
// ★ **只改名册，✗ 不动卵件一个字节**：本命令没有任何写卵件的分支（卵件只被 `os.Stat` / `os.ReadFile`）。
// ★ sha256 的来源**只有**「同代 `.complete`」：没有它 ⇒ 该枚**不改**（只凭 bytes 改写会留下一个
//   没依据的 sha，`egg info` 的下一次核对仍然对不上）；全量重算走 `egg verify`，本命令不啃 20 GB
//   （与 `egg info` 同一口径：stat ＋ 读一个小 JSON）。
// ★ 三态退码：全一致 ⇒ 0（「无需改写」）· 有差异且干跑 ⇒ 0（逐项列差）· `--yes` 回读不一致 ⇒ 8；
//   真跑档里遇到「判不了」（盘上缺件 / 无同代记录却要改 bytes）⇒ 8，且**没有一枚被静默跳过**。

// eggRefreshFields —— `egg refresh-roster --json` 的字段表（与 `cmdtable_egg.go` 里那条 fields 同源同序）。
var eggRefreshFields = []string{
	"action", "root", "root_source", "egg", "count", "mode", "dry_run",
	"roster_bytes", "roster_sha256", "roster_updated_at",
	"disk_bytes", "disk_sha256", "sha_source", "disk_mtime",
	"changed", "changed_fields", "identity_ok_before", "identity_ok_after",
	"state", "state_after", "written", "verdict", "note", "prev_file",
}

// eggRosterPrevFileName —— 被覆盖值的存档（**只存名册那一行**，✗ 不复制卵件）。
const eggRosterPrevFileName = "egg-roster-prev.json"

// eggRosterPrevSchema —— 存档件的形状版本（读旧档时只认这一版；认不出 ⇒ 不覆盖）。
const eggRosterPrevSchema = "zerg/egg-roster-prev/1"

// eggRosterPrev —— `egg-roster-prev.json` 的形状：每枚蛋一格 = **最后一次被覆盖**的那一组值。
type eggRosterPrev struct {
	Schema  string                        `json:"schema"`
	Entries map[string]eggRosterPrevEntry `json:"entries"`
}

// eggRosterPrevEntry —— 一枚蛋被覆盖前的 `{bytes, sha256, at}`（`at` = 那一组值在册的时点）。
// 另外三格是「覆盖发生时的盘上读数」，回溯时能直接看出这一改是拿什么换什么。
type eggRosterPrevEntry struct {
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
	At         string `json:"at"`
	CapturedAt string `json:"captured_at"`
	DiskBytes  int64  `json:"disk_bytes"`
	DiskSHA256 string `json:"disk_sha256"`
	SHASource  string `json:"sha_source"`
	By         string `json:"by"`
}

// eggRefreshItem —— 一枚蛋的对拍结果（人面 / 机器面 / 退码共用这一份，✗ 不各算一次）。
type eggRefreshItem struct {
	Egg     eggstore.Egg
	Ident   eggIdentity
	DiskSHA string // 盘上同代 sha256（`.complete`）
	SHAFrom string // ".complete" | ""
	SHAWhy  string // 拿不到盘上 sha 的原因（人面逐字印）

	PrevBytes int64
	PrevSHA   string
	PrevAt    string

	Changes       []string // 逐项人面：「bytes 1 → 2」「sha256 abc… → def…」
	ChangedFields []string
	Writable      bool

	Verdict string // same | stale | missing | blocked | written | write-verify-failed
	Note    string

	Written  bool
	HasAfter bool
	AfterOK  bool
}

// eggRefreshDiskSHA —— 盘上**同代** sha256（只认 `.complete`；无它 ⇒ 不给依据，✗ 不猜）。
func eggRefreshDiskSHA(e eggstore.Egg, d eggIdentity) (sha, from, why string) {
	c, has := eggReadComplete(e)
	if !has {
		return "", "", "无 `.complete` 同代记录"
	}
	if strings.TrimSpace(c.EggSHA256) == "" {
		return "", "", "`.complete` 里没有 egg_sha256"
	}
	if c.EggBytes > 0 && c.EggBytes != d.BytesDisk {
		return "", "", fmt.Sprintf("`.complete` 记 %d B ≠ 现件 %d B（记录与现件不同代）", c.EggBytes, d.BytesDisk)
	}
	return strings.TrimSpace(c.EggSHA256), ".complete", ""
}

// eggRFC3339Or —— 时间格（零值 ⇒ 给兜底串，✗ 不印 `0001-01-01`）。
func eggRFC3339Or(t time.Time, or string) string {
	if t.IsZero() {
		return or
	}
	return t.Local().Format(time.RFC3339)
}

// eggRefreshItemOf —— 现读对拍一枚（**只读**：stat ＋ 读 `.complete` ＋ 读名册行）。
func eggRefreshItemOf(e eggstore.Egg) *eggRefreshItem {
	it := &eggRefreshItem{
		Egg:       e,
		PrevBytes: e.Bytes,
		PrevSHA:   e.SHA256,
		PrevAt:    eggRFC3339Or(e.UpdatedAt, ""),
	}
	it.Ident = eggIdentityOf(e)
	if !it.Ident.Exists {
		it.Verdict = "missing"
		it.Note = "名册有、盘上没有 ⇒ ✗ 不猜、不删、不改写（先查件被移到哪 / 重新 land）"
		return it
	}
	it.DiskSHA, it.SHAFrom, it.SHAWhy = eggRefreshDiskSHA(e, it.Ident)
	if e.Bytes != it.Ident.BytesDisk {
		it.ChangedFields = append(it.ChangedFields, "bytes")
		it.Changes = append(it.Changes, fmt.Sprintf("%d → %d", e.Bytes, it.Ident.BytesDisk))
	}
	if it.DiskSHA != "" && !strings.EqualFold(strings.TrimSpace(e.SHA256), it.DiskSHA) {
		it.ChangedFields = append(it.ChangedFields, "sha256")
		it.Changes = append(it.Changes, eggShortSHA(e.SHA256)+" → "+eggShortSHA(it.DiskSHA))
	}
	switch {
	case len(it.ChangedFields) == 0 && it.DiskSHA == "":
		// 与 `egg info` 同口径：bytes 对得上、sha 没有同代记录 ⇒ 它不是「过期」，只是「未复算」。
		it.Verdict = "same"
		it.Note = "bytes 一致（sha256 未复算：" + it.SHAWhy + "；与 `egg info` 同口径）⇒ 无需改写"
	case len(it.ChangedFields) == 0:
		it.Verdict = "same"
		it.Note = "逐项一致（bytes / sha256 都对得上）⇒ 无需改写"
	case it.DiskSHA == "":
		it.Verdict = "blocked"
		it.Note = "bytes 不一致，但 sha256 没有盘上依据（" + it.SHAWhy + "）⇒ 不改（只改 bytes 会留下一个没依据的 sha；先 `" + progName + " egg verify " + e.Path + "`）"
	default:
		it.Verdict = "stale"
		it.Writable = true
		it.Note = "名册过期 ⇒ 盘上现读为准（" + it.SHAFrom + "）"
	}
	return it
}

// eggRosterPrevLoad —— 读 prev 存档（缺件 ⇒ 空底；**认不出的旧档 ⇒ 报错**，✗ 不覆盖）。
func eggRosterPrevLoad(path string) (*eggRosterPrev, error) {
	p := &eggRosterPrev{Schema: eggRosterPrevSchema, Entries: map[string]eggRosterPrevEntry{}}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return p, nil
		}
		return nil, err
	}
	if strings.TrimSpace(string(b)) == "" {
		return p, nil
	}
	if err := json.Unmarshal(b, p); err != nil {
		return nil, fmt.Errorf("prev 存档不成 JSON（%s）：%w", path, err)
	}
	if p.Schema != eggRosterPrevSchema {
		return nil, fmt.Errorf("prev 存档 schema=%q ≠ %q（✗ 不覆盖看不懂的档）", p.Schema, eggRosterPrevSchema)
	}
	if p.Entries == nil {
		p.Entries = map[string]eggRosterPrevEntry{}
	}
	return p, nil
}

// eggRosterPrevSave —— 原子落盘（同目录临时件 → 写全 → fsync → rename → fsync 目录；0600）。
func eggRosterPrevSave(path string, p *eggRosterPrev) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return err
	}
	if f, err := os.Open(dir); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
	return nil
}

// eggRefreshEmitJSON —— 机器面：与 `egg info` **同一个发射器**（`eggInfoEmitJSON`）⇒ 外层包封、
// 字段裁决、布尔真类型三件事只有一处口径。
func eggRefreshEmitJSON(stdout, stderr io.Writer, inv *invocation, items []*eggRefreshItem, root string, write bool) int {
	mode := "dry-run"
	if write {
		mode = "write"
	}
	rows := make([]eggInfoItem, 0, len(items))
	for _, it := range items {
		stateAfter := ""
		if it.HasAfter {
			if it.AfterOK {
				stateAfter = "verified"
			} else {
				stateAfter = "stale"
			}
		}
		stateBefore := string(it.Egg.State)
		if !it.Ident.OK {
			stateBefore = "stale"
		}
		row := map[string]string{
			"action":             "refresh-roster",
			"mode":               mode,
			"dry_run":            strconv.FormatBool(mode == "dry-run"),
			"egg":                it.Egg.Name,
			"roster_bytes":       strconv.FormatInt(it.PrevBytes, 10),
			"roster_sha256":      it.PrevSHA,
			"roster_updated_at":  it.PrevAt,
			"disk_bytes":         strconv.FormatInt(it.Ident.BytesDisk, 10),
			"disk_sha256":        it.DiskSHA,
			"sha_source":         orX(it.SHAFrom, "none"),
			"disk_mtime":         eggRFC3339Or(it.Ident.ModTime, ""),
			"prev_file":          filepath.Join(root, eggRosterPrevFileName),
			"changed":            strconv.FormatBool(len(it.ChangedFields) > 0),
			"changed_fields":     orX(strings.Join(it.ChangedFields, ","), "-"),
			"identity_ok_before": strconv.FormatBool(it.Ident.OK),
			"state":              stateBefore,
			"written":            strconv.FormatBool(it.Written),
			"verdict":            it.Verdict,
			"note":               it.Note,
		}
		if it.HasAfter {
			row["identity_ok_after"] = strconv.FormatBool(it.AfterOK)
			row["state_after"] = stateAfter
		}
		rows = append(rows, eggInfoItem{Egg: it.Egg, Row: row})
	}
	return eggInfoEmitJSON(stdout, stderr, inv, rows)
}

// cmdEggRefreshRoster —— `zerg egg refresh-roster [<卵名>] [--root <卵库根>] [--dry-run | --yes] [--json <字段>]`。
//
//	不给卵名 ⇒ 全册逐枚对拍（`--all` 的语义；✗ 不新开旗标 —— `--all` 不在旗标名字表上）。
//	缺省（与显式 `--dry-run` 同）⇒ 只列差、一个字节都不写；`--yes` ⇒ 存 prev ＋ 原子改写 ＋ 回读核对。
func cmdEggRefreshRoster(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
	}
	// ★ 标准写闸（`guard.go` 的 `writeGuardYes` · 全仓唯一一处写面闸 · 排在唯一写盘点之前）：
	//   本命令登记 `gated_by:["--yes"]` ⇒ 真写的授权判定必须走它 —— 自建的 `inv.yes` 判定不算闸
	//   （写盘点判据：「登记了 --yes、实现面却没有 writeGuardYes」＝ 声明与代码不符）。
	//   三态由它统一裁：`--dry-run` 与 `--yes` 同给 ⇒ 共享判定 `dryRunYesConflict` 退 2（先于任何
	//   盘面动作）；干跑档放行；`--yes` 齐 ⇒ 放行真写。
	//   ★ 本命令**缺省即干跑**（登记 `default_writes=false` · `readonly_flag=--dry-run`）⇒ 未给
	//   `--yes` 时先把「干跑」落到解析字段上：`writeGuardYes` 读的是 `inv.dryRun`/`inv.yes`，✗ 不看
	//   `hasFlag` —— `--yes` 是全局布尔（`parseInvocation` 只置 `inv.yes`、✗ 不进 `kv`）。
	if !inv.yes {
		inv.dryRun = true
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) > 1 {
		eggUsageErr(inv, stderr, fmt.Sprintf("多给了位置参数 %q（本命令只收**至多一个**卵名；不给 ⇒ 全册逐枚对拍）", inv.args[1]))
		return exitUsage
	}
	name := ""
	if len(inv.args) == 1 {
		name = strings.TrimSpace(inv.args[0])
	}
	if name != "" {
		if fi, err := os.Stat(name); err == nil && fi.Mode().IsRegular() {
			eggUsageErr(inv, stderr, "只收**名册里的卵名**（参数指向盘上一个文件；文件面校验走 `"+progName+" egg verify <文件>`）")
			return exitUsage
		}
	}
	root, src, rc := eggStoreRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	st, rc := eggStoreOpen(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	var eggs []eggstore.Egg
	if name == "" {
		eggs = st.Roster.List()
	} else {
		e, ok := st.Roster.Get(name)
		if !ok {
			msg := fmt.Sprintf("卵库（%s）的名册里没有这枚卵 %q ⇒ 不给结论（退码 8）—— 现读册内 %d 条",
				root, name, st.Roster.Count())
			inv.setErr("blocked", "egg_absent", msg)
			fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
			fmt.Fprintf(stderr, "看全册：%s egg info --root %s\n", progName, root)
			fmt.Fprintf(stderr, "下一步：zerg egg info --root <卵库根>（看全册，册外蛋也在内）\n")
			return exitBlocked
		}
		eggs = []eggstore.Egg{e}
	}
	items := make([]*eggRefreshItem, 0, len(eggs))
	for _, e := range eggs {
		items = append(items, eggRefreshItemOf(e))
	}
	// ★ 写档只认 `inv.yes`（授权已由上面那道 `writeGuardYes` 判过）：`--yes` 是**全局布尔**
	//   （`parseInvocation` 只置 `inv.yes`、✗ 不进 `kv`）—— 用 `hasFlag("--yes")` 判会永远判成
	//   「干跑」：真跑档**静默变干跑**，`--yes` 形同虚设。
	write := inv.yes
	prevPath := filepath.Join(root, eggRosterPrevFileName)

	writeErr := ""
	var prev *eggRosterPrev
	if write {
		p, err := eggRosterPrevLoad(prevPath)
		if err != nil {
			writeErr = fmt.Sprintf("prev 存档读不了 ⇒ 没动名册：%v", err)
		} else {
			prev = p
		}
	}
	// ★ 逐枚「先存 prev → 再改行」：prev 落下的是**正要被覆盖**的那一组值；反过来做则一旦
	//   prev 写失败就没有回溯依据。
	if write && writeErr == "" {
		now := time.Now()
		for _, it := range items {
			if !it.Writable || it.Verdict != "stale" {
				continue
			}
			prev.Entries[it.Egg.Name] = eggRosterPrevEntry{
				Bytes: it.PrevBytes, SHA256: it.PrevSHA, At: it.PrevAt,
				CapturedAt: eggRFC3339Or(now, ""),
				DiskBytes:  it.Ident.BytesDisk, DiskSHA256: it.DiskSHA, SHASource: it.SHAFrom,
				By: "egg refresh-roster",
			}
			if err := eggRosterPrevSave(prevPath, prev); err != nil {
				writeErr = fmt.Sprintf("%s：prev 存档写不进去 ⇒ 这一枚没动（后面的也没动）：%v", it.Egg.Name, err)
				break
			}
			e := it.Egg
			e.Bytes = it.Ident.BytesDisk
			e.SHA256 = it.DiskSHA
			if err := st.Roster.Upsert(e); err != nil {
				writeErr = fmt.Sprintf("%s：名册改写失败（prev 已存，可按 prev 回滚）：%v", it.Egg.Name, err)
				break
			}
			it.Written = true
		}
	}
	// ★ 回读：不信内存里的那份 roster —— 现读盘上的名册件，再跑同一枚 `eggIdentityOf`。
	if write && writeErr == "" {
		fresh, err := eggstore.OpenRoster(filepath.Join(root, eggstore.RosterFileName))
		if err != nil {
			writeErr = fmt.Sprintf("改写后回读名册失败 ⇒ 不给结论：%v", err)
		} else {
			for _, it := range items {
				if !it.Written {
					continue
				}
				fe, ok := fresh.Get(it.Egg.Name)
				if !ok {
					it.HasAfter = true
					it.AfterOK = false
					it.Verdict = "write-verify-failed"
					it.Note = "回读时这枚卵从名册里消失了 ⇒ 不给结论"
					continue
				}
				d := eggIdentityOf(fe)
				it.HasAfter = true
				it.AfterOK = d.OK
				if d.OK {
					it.Verdict = "written"
					it.Note = "已改写 ＋ 回读核对通过（identity_ok=true）"
				} else {
					it.Verdict = "write-verify-failed"
					it.Note = "回读核对不过：" + d.Line
				}
			}
		}
	}
	if writeErr != "" {
		fmt.Fprintf(stderr, "%s: %s\n", progName, writeErr)
		inv.setErr("blocked", "roster_write_failed", writeErr)
	}

	// ── 人面 ───────────────────────────────────────────────────────────────────
	nSame, nStale, nMissing, nBlocked, nWritten, nBad := 0, 0, 0, 0, 0, 0
	for _, it := range items {
		if it.Writable || it.Written {
			nStale++ // 「需改写」按**可改写的差异**数，不按改写后的 verdict（改写成功会把 verdict 改成 written）
		}
		switch it.Verdict {
		case "same":
			nSame++
		case "missing":
			nMissing++
		case "blocked":
			nBlocked++
		case "written":
			nWritten++
		case "write-verify-failed":
			nBad++
		}
	}
	// `meta.changed` 是硬要求，且必须与「真写了几枚」一致（✗ 跟着「有没有列出条目」走）。
	changedFlag := nWritten > 0
	inv.changed = &changedFlag

	if !inv.jsonGiven {
		fmt.Fprintf(stdout, "卵库      : %s（%s）\n", root, src)
		if write {
			fmt.Fprintf(stdout, "动作      : refresh-roster（真跑档：`--yes`）\n")
		} else {
			fmt.Fprintf(stdout, "动作      : refresh-roster（只读对拍 · 本档 = 干跑 ⇒ 一个字节都没写）\n")
		}
		fmt.Fprintf(stdout, "改写闸    : 缺省干跑；真跑要 --yes（★ 只改名册，✗ 不动卵件一个字节）\n")
		for _, it := range items {
			fmt.Fprintf(stdout, "卵        : %s\n", it.Egg.Name)
			fmt.Fprintf(stdout, "  名册    : %d B · sha256 %s", it.PrevBytes, eggShortSHA(it.PrevSHA))
			if it.PrevAt != "" {
				fmt.Fprintf(stdout, "（updated_at %s）", it.PrevAt)
			}
			fmt.Fprintf(stdout, "\n")
			if !it.Ident.Exists {
				fmt.Fprintf(stdout, "  盘上    : ✗ 找不到 %s\n", orX(it.Egg.Path, "（名册没记 path）"))
				fmt.Fprintf(stdout, "  判词    : %s（%s）\n", it.Verdict, it.Note)
				continue
			}
			shownSHA := "未复算"
			if it.DiskSHA != "" {
				shownSHA = eggShortSHA(it.DiskSHA)
			}
			fmt.Fprintf(stdout, "  盘上    : %d B · mtime %s · sha256 %s（%s）\n",
				it.Ident.BytesDisk, eggRFC3339Or(it.Ident.ModTime, "?"),
				shownSHA, orX(it.SHAFrom, "无同代记录"))
			if len(it.Changes) == 0 {
				fmt.Fprintf(stdout, "  对拍    : ✓ 逐项一致 ⇒ 无需改写\n")
			} else {
				fmt.Fprintf(stdout, "  对拍    : ✗ %d 项不一致\n", len(it.Changes))
				for i, f := range it.ChangedFields {
					fmt.Fprintf(stdout, "            · %-6s %s\n", f, it.Changes[i])
				}
			}
			if it.HasAfter {
				fmt.Fprintf(stdout, "  回读    : identity_ok=%t（盘上现读复跑 ⇒ %s）\n", it.AfterOK, it.Note)
			} else {
				fmt.Fprintf(stdout, "  判词    : %s（%s）\n", it.Verdict, it.Note)
			}
		}
		fmt.Fprintf(stdout, "汇总      : %d 枚对拍 · 一致 %d · 需改写 %d · 实改 %d · 缺件 %d · 判不了 %d · 回读不过 %d\n",
			len(items), nSame, nStale, nWritten, nMissing, nBlocked, nBad)
		if !write {
			if nStale+nMissing+nBlocked == 0 {
				fmt.Fprintf(stdout, "下一步    : 无需改写（名册已是盘上真值 ⇒ 零写）\n")
			} else {
				cmdline := progName + " egg refresh-roster"
				if name != "" {
					cmdline += " " + name
				}
				fmt.Fprintf(stdout, "下一步    : %s --yes（先存 prev → 原子改名册 → 回读核对）\n", cmdline)
				if name == "" {
					fmt.Fprintf(stdout, "            （不给卵名 = 全册逐枚；真跑只改「判词 stale」的那几枚）\n")
				}
			}
		} else if nWritten > 0 {
			fmt.Fprintf(stdout, "prev 存档 : %s（每枚蛋一格：{bytes, sha256, at} ＋ 本次盘上读数）\n", prevPath)
		}
		if nBad > 0 {
			fmt.Fprintf(stdout, "判词      : ✗ 回读不过 %d 枚 ⇒ 不给结论（rc=8；名册已改，可按 prev 回滚）\n", nBad)
		}
		switch {
		case !write:
			fmt.Fprintf(stderr, "%s: 只读（stat ＋ 读 `.complete` ＋ 读名册 —— 一个字节都没写）\n", progName)
		case nWritten == 0:
			fmt.Fprintf(stderr, "%s: 零写（逐项一致 ⇒ 连名册都没打开写；卵件只被 stat / 读取）\n", progName)
		default:
			fmt.Fprintf(stderr, "%s: 已写（只改名册；卵件只被 stat / 读取，✗ 没动一个字节）\n", progName)
		}
	}

	if inv.jsonGiven {
		if rc := eggRefreshEmitJSON(stdout, stderr, inv, items, root, write); rc != exitOK {
			return rc
		}
	}

	// ── 退码（三态齐）───────────────────────────────────────────────────────────
	if !write {
		return exitOK // 干跑：列出差异即目的（缺件 / 判不了也照列，不当失败）
	}
	if writeErr != "" || nBad > 0 || nMissing > 0 || nBlocked > 0 {
		fmt.Fprintf(stderr, "下一步：zerg egg info --root <卵库根>（看全册）\n")
		return exitBlocked // 真跑档：没改成的 / 回读不过的 ⇒ 不给结论
	}
	return exitOK
}
