// family_build.go —— 构建族（K 族）+ 「服务并入 `core`」（§3.5 · §7.1 `P11` · §17.2 ③ 建环）。
//
// 三条口径（照定稿，不自造）：
//
//	① **不新立 `svc` 族**（§7.1 `P11` 的推荐）：服务脚本面走 `zerg core daemon ls`
//	   （现跑覆盖 `scripts/svc/` 5 件）；构建面才叫 `build`。
//	② **制品矩阵的真源是构建器**：Go 真身 `scripts/build/cmd/zerg-build-all/main.go`（真搬自壳脚本 `scripts/build/build-all.sh`）是「怎么造出这些件」的唯一入口，
//	  本族**不复制**它的清单 —— `build ls` 只做**现读**（`bin/` 逐件 sha256 + **逐件**身份
//	  （读制品自身嵌入段 `commit`/`build_time`）＋ 整批版本（`bin/build-info.json`）），并写明「清单真源 = 那个构建器」。
//	③ `build all` / `build release` 会**覆盖正在跑的制品**（主控/子端）⇒ 那是**换件档**
//	   （不可逆动作的邻居）：本版**只登记形状、不执行**；判据「逐件同 sha」要**真跑一遍**才成立
//	   ⇒ 记为待拍（跑一次 = 覆盖 `bin/zerg-core` 等在跑的件）。
package main

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// buildArtifactRow —— `build ls` 的一行（现读值，不缓存、不估计）。
type buildArtifactRow struct {
	name string
	row  map[string]string
}

// cmdBuildLs —— `zerg build ls`（只读本机面）：`bin/` 逐件 sha256 + **逐件**身份（读制品自身嵌入段
// `commit`/`build_time`）＋ 整批版本（`bin/build-info.json`）。
//
// 口径诚实说明：**这一条不等于「逐件同 sha」判据已经过** —— 它给的是**对拍用的现读值**；
// 判据要的是「`zerg build all` 产出的件与 `build-all.sh` 逐件同 sha」，那要**跑一次**，
// 而跑一次 = 覆盖在跑的制品（换件档）⇒ 待拍。
// buildArtifactIdentityText —— 缺口 GAP-20260927-311（批⑤ · 2026-10-13）：逐件**身份串**的机读直读口。
//
// 值 = 制品自身嵌入段两格的合成（`code@built`）；读不到嵌段时两格已是如实的「（无嵌入标签）」⇒
// 本格**不回落**成 `bin/build-info.json` 的同名值（与 `artifactEmbeddedIdentity` 同一条铁律）。
func buildArtifactIdentityText(code, built string) string {
	return code + "@" + built
}

func cmdBuildLs(inv *invocation, stdout, stderr io.Writer) int {
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 列不出制品（不给结论 · 退码 8）\n", progName)
		return exitBlocked
	}
	binDir := filepath.Join(root, "bin")
	ents, err := os.ReadDir(binDir)
	if err != nil {
		inv.setErr("blocked", "bin_absent", "bin/ 读不到")
		fmt.Fprintf(stderr, "%s: `bin/` 读不到（%v）⇒ 不给结论（退码 8）\n", progName, err)
		return exitBlocked
	}
	// version = **整批聚合版本**（嵌入段不含 version —— 见 `buildIdentity` 注）；逐件的 code/built
	// 在下面对每一件**各自现读**（✗ 不套同一份）。
	version := buildIdentity(binDir)["version"]
	rows := []map[string]string{}
	for _, e := range ents {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(binDir, e.Name())
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().IsDir() {
			continue
		}
		sum := ""
		if fi.Mode()&0o111 != 0 { // 可执行件才算「制品」；数据件（build-info.json 等）只列不签
			sum = fileSHA256(p)
		} else {
			sum = "（非可执行件 · 不计入制品）"
		}
		code, built := artifactEmbeddedIdentity(p)
		row := map[string]string{
			"name":    e.Name(),
			"sha256":  sum,
			"bytes":   fmt.Sprintf("%d", fi.Size()),
			"mtime":   fi.ModTime().Format("2006-01-02T15:04:05Z07:00"),
			"version": version,
			"code":    code,
			"built":   built,
			// ★ 缺口 GAP-20260927-311（批⑤ · 2026-10-13）：逐件身份串（合成视图 · 供四件同源复核一眼对拍）。
			"identity": buildArtifactIdentityText(code, built),
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["name"] < rows[j]["name"] })
	if len(rows) == 0 {
		inv.setErr("blocked", "no_artifacts", "bin/ 里一件都没有")
		fmt.Fprintf(stderr, "%s: `bin/` 里没扫到件 ⇒ 不给结论（退码 8）\n", progName)
		return exitBlocked
	}
	fmt.Fprintf(stderr, "%s: 制品矩阵的**真源是构建器** Go 真身 `scripts/build/cmd/zerg-build-all/main.go`（真搬自壳脚本 `scripts/build/build-all.sh`；本命令只现读 `bin/`，不复制清单）\n", progName)
	fmt.Fprintf(stderr, "%s: 身份**读制品自身**（设计 §5 `O-12` 取（乙） · 2026-09-24 待拍清单终版 条 4/5）：`code`/`built` 逐件读制品自身嵌入段 `commit=<sha>` / `build_time=<ts>`（`debug/buildinfo` 只读文件头 ⇒ **不执行该件**也读得到）⇒ 「逐件同 sha」判据不再需要（甲）档那条「跑一次 = 覆盖在跑的制品（换件档）」；读它**只读**（负控：制品 `sha256` 跑前跑后不变）。读不到嵌入段（非 Go 制品 / 无该二标签的老件）⇒ 如实示「（无嵌入标签）」（✗ 不回落成 `bin/build-info.json` 的同名值）；`version` 是**整批聚合**版本，仍取 `bin/build-info.json`（嵌入段不含 version）\n", progName)
	return listCmd(inv, stdout, stderr, []string{"name", "sha256", "bytes", "version", "code", "built"}, rows)
}

// buildIdentity 读身份件（`bin/build-info.json`）——**只读**，取不到就留空（不猜版本）。
//
// ★ 2026-10-05（缺口 `GAP-20261005-24`）：本函数**只**供 `version` 用（整批聚合版本）。
//
//	`code`/`built` 已改由 `artifactEmbeddedIdentity` **逐件**读制品自身嵌入段 ——
//	`build-info.json` 是**整批**的聚合描述（只有一个值），套到每件上会让老备份/异批次件「读错代」
//	（拿它做「换件后验：在跑的件 == 盘上件」会读到错的代）。
func buildIdentity(binDir string) map[string]string {
	out := map[string]string{"version": "", "code": "", "built": ""}
	b, err := os.ReadFile(filepath.Join(binDir, "build-info.json"))
	if err != nil {
		return out
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return out
	}
	for _, k := range []string{"version", "code", "built", "built_at", "build_time", "commit", "git_sha", "sha"} {
		if v, ok := m[k].(string); ok {
			switch k {
			case "version":
				out["version"] = v
			case "code", "commit", "git_sha", "sha":
				if out["code"] == "" {
					out["code"] = v
				}
			case "built", "built_at", "build_time":
				if out["built"] == "" {
					out["built"] = v
				}
			}
		}
	}
	return out
}

// fileSHA256 现算一份件的 sha256（只读 · 不缓存）。
func fileSHA256(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return "（读不到）"
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "（读失败）"
	}
	return hex.EncodeToString(h.Sum(nil))
}

// buildEmbeddedNone —— 读不到嵌入段时 `code`/`built` 的**如实**落点（✗ 不回落成同名值）。
const buildEmbeddedNone = "（无嵌入标签）"

// artifactEmbeddedIdentity 读**该件自身**的嵌入段身份（`-tags commit=<sha>,build_time=<ts>`）。
//
// 真源 = 制品自身（设计 §5 `O-12` 取（乙） · 缺口 `GAP-20261005-24`）：
//   - 用 `debug/buildinfo` 读**文件头**（不执行该件 · 只读 · 制品 `sha256` 不变）；
//   - 标签形态与 `go version -m <件>` 同源（`build\t-tags=commit=…,build_time=…`）；
//   - 读不到（非 Go 制品 / 无该二标签的老件）⇒ 两格都如实示 `buildEmbeddedNone`
//     （✗ **不回落成** `bin/build-info.json` 的同名值 —— 那正是本缺口「读错代」的病根）。
func artifactEmbeddedIdentity(p string) (code, built string) {
	code, built = buildEmbeddedNone, buildEmbeddedNone
	bi, err := buildinfo.ReadFile(p)
	if err != nil {
		return code, built
	}
	for _, s := range bi.Settings {
		if s.Key != "-tags" {
			continue
		}
		for _, part := range strings.Split(s.Value, ",") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) != 2 {
				continue
			}
			switch kv[0] {
			case "commit":
				code = kv[1]
			case "build_time":
				built = kv[1]
			}
		}
	}
	return code, built
}

// buildOnlyOpen —— 本版**唯一开放执行**的 `--only` 档：`cli`（只写 `bin/zerg` 一件）。
//
// 为什么只开这一档（窄口子，不是把闸拆了）：`zerg build all --only cli` 的件是**命令面自己的二进制**
// —— 不常驻、不绑端口、不在跑（`build-all.sh:34-35` 逐字：本档「只写 `bin/zerg` 一个文件，
// 其余制品与本脚本写的 `build-info.json` **一个字节都不动** ✓」）⇒ 它不是换件，是**自举**
// （改命令树要能重编命令面，否则「只走命令面」这条铁律在**改命令面自己**时会当场死锁）。
// `core`（覆盖**正在跑**的主控件）与 `compat` 仍是不可逆档 ⇒ 照旧**未开放**，要跑请 Mr2109 拍。
const buildOnlyOpen = "cli"

// buildOnlyLevels —— `--only` 的档闭集（**唯一真源**：用法串、错误文案、执行面都读它）。
// 档名逐字对齐 `scripts/build/build-all.sh` 的**四枚**旗标（`--only-cli` / `--only-core` / `--only-compat` / `--only-agentd`）。
// ★ 2026-09-24（待拍清单终版 条 8 · `Q-206`）：`agentd` **收进闭集** —— 依据 = 脚本已正式有 `--only-agentd`
//
//	（批六① · 主仓 `e6d9830f`，逐字「子端换件专用档」），而命令面闭集只有三档 ⇒ **两侧名单不同源**
//	正是本条病根。档数（下面文案里的「四」）与闭集**同处一处**改，别只改一半。
var buildOnlyLevels = []string{"cli", "core", "compat", "agentd"}

// buildSyncBILevelGuard —— `--sync-build-info` 的**档位口径**（唯一实现 · 两个调用点同一份）：
//
//	· 派发层（`main.go` · `enforceNodeRules` **之前**）—— 不先收口的话，`zerg build all --sync-build-info`
//	  （缺 `--only cli`）会被 `P-066`「对象是某台机 · 本轮没有目标」先拦下，报的话**一个字不提**这枚
//	  旗标（负控要的是「usage 退码 ＋ 点名旗标」）；
//	· 命令实现（`cmdBuildPassthrough`）—— 进程内直调（`go test` / 别处 in-proc 调用）那条路上没有派发层。
//
// 三条边界（✗ 别放宽）：
//
//	① **只认 `build all`**：别的命令的 usage 不列这枚旗标 ⇒ 由派发层的「全族共用收口」报
//	   `未知旗标 "--sync-build-info"`（2）；本函数不抢那条判词（不猜「它想干什么」）。
//	② **只认自举档**（`--only cli`）：全量档 / `--only core|compat|agentd` 给了 ⇒ 拒跑
//	   （理由见 `cmdBuildPassthrough` 件内注释：全量档本就整份重写记录、其余三档不写记录）。
//	   ★ `only` 由**调用方**给（本函数自己**不读**旗标值）：派发层传 `buildOnlySlug(inv)`、
//	   命令实现传它已经算好的那一枚 —— 否则门73 面⑤ 的「可达闭包」会把派发层这颗读点算到
//	   **每一条能走到 `run()` 的命令**头上（实测 12 条别族命令当场判红）。
//	③ 退码取 `exitUsage`（2）：与全树用法错**同一个码**，✗ 不新造码（构建器壳层的 64 是它自己的
//	   外部口径，搬进命令树就等于加一个没人认得的码）。
//	   ✗ 不调 `setErr`：本命令无字段表（`--json` 早在派发层拒收 ⇒ 不存在等 `inv.err` 的包封），
//	   且新增 `setErr` 落点要登记 `error-detail` 基线 —— 本单只上户口、不扩那条账。
//
// 返回 (rc, done)：done=true ⇒ 调用方直接返回 rc（已经报过话了）。
func buildSyncBILevelGuard(inv *invocation, path []string, only string, stderr io.Writer) (int, bool) {
	if !inv.hasFlag("--sync-build-info") {
		return exitOK, false
	}
	if len(path) != 2 || path[0] != "build" || path[1] != "all" {
		return exitOK, false // ① 不归本函数判 —— 派发层的「未知旗标」收口接手
	}
	if strings.TrimSpace(only) == buildOnlyOpen {
		return exitOK, false
	}
	fmt.Fprintf(stderr, "%s: `--sync-build-info` 只配自举档 `build all --only %s`（这里给的是 `build all%s`）⇒ 用法错（退码 %d）\n",
		progName, buildOnlyOpen, onlyNote(strings.TrimSpace(only)), exitUsage)
	fmt.Fprintf(stderr, "口径（与构建器同处判定）：只前移 `bin/build-info.json` 的 `build_time` ＋ 同批重算 `src_fp` 全套；全量档本就整份重写记录、其余三档不写记录 ⇒ 给了也跑不了\n")
	fmt.Fprintf(stderr, "要同步就写：%s build all --only %s --sync-build-info --confirm=<主机名> --yes\n", progName, buildOnlyOpen)
	return exitUsage, true
}

// buildOnlySlug —— `--only` 的现值（**取 `kv` 的末值** · 与 `flagVal` 逐字同义：`flagVal` 的实现
// 就是「`kv` 取末值」）。
//
// 为什么派发层不写 `inv.flagVal("--only")`：门73 面⑤（「实现按取值读了某旗标 ⇒ 该命令 usage 必列它」）
// 取数走**函数可达闭包** —— 派发层 `run()` 里出现一颗 `inv.flagVal("--only")`，凡名字上能走到
// `run()` 的命令都会被算成「读了 `--only`」（实测：12 条别族命令当场判红、全是假红）。
//
// 为什么不是 `inv.flagGiven("--only")`（门73/given 判据的唯一实现 · 门 `TestFlagGivenSingleImplementation`）：
// 它只答「给没给」(`bool`)，**答不出值** —— 在它眼里 `--only core` / `--only compat` / `--only agentd` /
// 裸形 `--only` / `--only=` 全是 `true`（只有「没给」是 `false`），而这些形态**要的值各不相同**
// （`core` / `compat` / `agentd` / "" / ""）⇒ 换成它就等于把「给了哪一档」压成「给了」。
// 本函数的调用方要的是**档名**（`buildSyncBILevelGuard` 拿它比 `buildOnlyOpen`，还要原样回显给用户），
// 故取值这一路仍走**取值读器** `flagVals`（`main.go:1384` 的体就是「`kv` 取这枚键的切片」那一行 —— 同一份
// `kv`，不是第二份口径）；同时 `flagVals`/`hasFlag` 在门73 面⑤ 被归为「存在性读 ⇒ 不计」，不会像
// `flagVal` 那样把 12 条别族命令拖成假红。✗ 别为此在命令面另造一个「given 且带值」的判据。
//
// ★ 2026-10-29（`--sync-build-info` 接进命令树 · 本单）：原先直读 `kv` 的 `--only` 键 —— 那正是被收敛掉的
// 口径 ②（`TestFlagGivenSingleImplementation` ③ 非测试件零处直读 `kv`）。改调取值读器后行为**逐字不变**
// （`flagVals` 与 `kv` 是同一个 map 的同一份切片）。
func buildOnlySlug(inv *invocation) string {
	vs := inv.flagVals("--only")
	if len(vs) == 0 {
		return ""
	}
	return vs[len(vs)-1]
}

// cmdBuildPassthrough —— `zerg build all` / `zerg build release`：登记形状 + **窄执行面**。
//
// 口径（与 D3b 前的唯一差别就是那一个窄口子）：
//
//	① `--dry-run`（默认三态里的第一态）：出计划件，零副作用 —— 不论哪一档一律 rc=0；
//	② **真跑只开一档**：`build all --only cli`（自举档 · 只写 `bin/zerg`）⇒
//	   D3 档确认（`--confirm=<主机名>` 与 `--yes` **同时到**），退码**直通脚本**（不翻译）；
//	③ 其余形态（`build all`（默认全套）· `--only core` · `--only compat` · `build release`）
//	   仍是换件/发布档 ⇒ **未开放**（rc=2 · 不给结论）。
//
// ★ 2026-10-29（`--sync-build-info` **接进命令树** · 本单）：自举档多一枚**显式**旗标
// `--sync-build-info` —— 重编 `bin/zerg` 之后**同批**把记录 `bin/build-info.json` 的 `build_time`
// 前移到本趟、重算 `src_fp` 全套、写 `synced` 留痕（语义真源 = 构建器
// `scripts/build/cmd/zerg-build-all/sync_build_info.go`，本面**只转发**、一个字节的语义都不在这里判）。
//
//	· **只配自举档**：非 `--only cli` 的形态真给了这枚 ⇒ **用法错**（`exitUsage` = 2 · 与全树用法错
//	  同一个码；判定与构建器「`syncBuildInfo && !onlyCLI` ⇒ 用法错」**同一条口径**，只是提前到派发前
//	  收口 —— 先说明白，不让它白跑一趟）；
//	· **✗ 不改制品来历**：sync 只动 `build_time` + `src_fp` 全套 + `synced`，`commit`/`origin`/
//	  `version`/`builder_host` 一字不动；提交路径（`family_repo_commit.go`）**不加调用点**
//	  （否则一次提交就静默改写「这批制品是谁产的」）。
func cmdBuildPassthrough(inv *invocation, stdout, stderr io.Writer) int {
	action := ""
	if len(inv.path) > 1 {
		action = inv.path[1]
	}
	only := strings.TrimSpace(inv.flagVal("--only"))
	if only != "" && !containsStr(buildOnlyLevels, only) {
		inv.setErr("usage", "bad_only_level", "`--only` 的档不在闭集里")
		fmt.Fprintf(stderr, "%s: `--only` 只认四档：%s（给了 %q）\n", progName, strings.Join(buildOnlyLevels, "|"), only)
		fmt.Fprintf(stderr, "档名逐字对齐构建脚本：--only-cli / --only-core / --only-compat / --only-agentd\n")
		return exitUsage
	}
	// ★ 2026-10-29（本单）：`--sync-build-info` **只配自举档**（`build all --only cli`）。
	//   判定与构建器**同一条口径**（`scripts/build/cmd/zerg-build-all/main.go`：
	//   「`syncBuildInfo && !onlyCLI` ⇒ 用法错」），本面只是把它提到**派发前**收口。
	//   为什么只配自举档：全量档本来就**整份重写**记录（`build_time` + `src_fp` 全套都是本趟现算）
	//   ⇒ 再给是同义反复，还会把「全量档写的记录」冒充成「被前移过」（`synced` 留痕骗人）；
	//   `--only core|compat|agentd` 按设计**不写记录**（各档自印「其余制品与 build-info.json 一个
	//   字节未动」）⇒ 给这枚等于「想改记录却没那个档的口子」。猜谁优先一定会让人以为「给了 A 档、
	//   它按 B 档写了」⇒ 一律拒跑。
	//   ★ 判定只有**一份实现**（`buildSyncBILevelGuard`）：派发层在对象级作用域判定**之前**调它
	//   （否则 `zerg build all --sync-build-info` 会先被 `P-066`「没有目标」拦下、报的话不点名旗标），
	//   本函数在进程内直调时也调它（那条路上没有派发层）。
	syncBI := inv.hasFlag("--sync-build-info")
	if rc, done := buildSyncBILevelGuard(inv, inv.path, only, stderr); done {
		return rc
	}
	script, effect := "scripts/build/build-all.sh", "重编**全部制品**（含正在跑的 zerg-core / zerg-agentd）并重签"
	if action == "release" {
		script, effect = prScriptRel, "打包发布件（布局三件：dist 目录 + 校验 + 清单）"
	}
	scriptArgs := []string{}
	openForExec := false
	// ★ 2026-10-29（本单 · `--sync-build-info` 接进命令树）：自举档真给了这枚 ⇒ **同批**把它交给构建器
	//   （`--only-cli --sync-build-info`）—— 计划件与真跑**同一条 `scriptArgs`**（展示串 `buildCallShow`
	//   也读它 ⇒ 「计划件说的」与「真跑跑的」不会分家）。✗ 语义不在本面转写一份：构建器才是真源。
	if action == "all" && only == buildOnlyOpen {
		scriptArgs = []string{"--only-" + buildOnlyOpen}
		openForExec = true
		effect = "只写 `bin/zerg` 一件（命令面自举档）—— 其余制品与 `build-info.json` 一个字节不动"
		if syncBI {
			scriptArgs = append(scriptArgs, "--sync-build-info")
			effect = "只写 `bin/zerg` 一件（命令面自举档）＋ **同批**把记录 `bin/build-info.json` 的 `build_time` 前移到本趟、重算 `src_fp` 全套、写 `synced` 留痕（`--sync-build-info`）—— 其余制品一个字节不动，`version`/`commit`/`origin` 一字不动"
		}
	}
	// ★ 2026-09-24（待拍清单终版 条 8）：`agentd` 收进闭集后，**执行面同批随动** —— 计划件给**逐字脚本档**
	//   `--only-agentd`（子端换件专用档 · 批六①），档说明也按该档写。
	// ★ 2026-10-10（Mr2109 拍板「开子端换件档」）：**真跑本版开放**（见下 `openForExec`）。
	//   为什么开：`--only-agentd` 只覆盖 `bin/zerg-agentd` **一件**、其余制品与 `build-info.json`
	//   一个字节不动（爆炸半径 = 在跑的子端一件，属「换件直换」授权面）—— 与 `core`/`compat`
	//   （覆盖主控件、连带在跑制品）**不同档**，那两档仍一律拒执。
	//   ✗ 只开 `agentd` 这一条：`build all`（默认全套）/`--only core`/`--only compat` 仍一律拒执。
	if action == "all" && only == "agentd" {
		scriptArgs = []string{"--only-agentd"}
		openForExec = true
		effect = "只写 `bin/zerg-agentd` 一件（**子端换件专用档** · 批六①）—— 其余制品与 `build-info.json` 一个字节不动"
	}
	// ★ 缺口 `Q-226`（2026-09-26 · ★★/P1 · 决策单第 7 条「**单开一档**」）：`build release --manifest-only`
	//   = **清单档**，只重写 `dist/<版本>/release/` 的清单与目录内逐件 sha256。与换件档**解耦**：
	//   · 不编译（不调 `build-all.sh`）· 不交叉编 linux 三件 · 不 `rm -rf` 重打包 · 不编茧壁；
	//   · **不拷进 `bin/`、不重签、不重启** ⇒ 碰不到正在跑的件（爆炸半径 = `dist/` 一个目录）。
	//   为什么必须有这一档：闸⑥（清单新鲜度 · 公开制品档 = **阻断**）读 `manifest.json` 的
	//   `source_sha` 与 `dirty`；清单过期 ⇒ 预检判红、发布链无路可走 —— 而此前 CLI 里**没有**这条路
	//   （唯一相关命令 `build release` 是换件档 ⇒ 真跑拒执退 2）⇒ 只能手搓 `pack-release.sh`（违「CLI 为主」）。
	//   档名与语义照设计稿 `设计-发布清单重生成档-v1.0-20260925.md`（§3 推荐「加子档、不新开命令」）。
	if action == "release" && inv.manifestOnly {
		scriptArgs = []string{"--manifest-only"}
		openForExec = true
		effect = "只重写 `dist/<版本>/release/` 的**清单与逐件 sha256** —— 不编译、不重打包、不拷进 `bin/`、不重签、不重启（碰不到正在跑的件）"
	}
	// ★ 2026-10-10（Mr2109 拍板「开 build release 换件档」）：换件档真跑本版**开放**。
	//   为什么开：它是发布链的**唯一出口** —— `dist/<版本>/release/` 成品包只有这一条正门能出，
	//   而 publish preflight 的闸④/⑥ 判的就是那个目录（判不了 ⇒ 不给结论 ⇒ 发布链无路可走）。
	//   风险面 = 覆盖 `bin/` 里的在跑制品（属既定「换件直换、重启主控不必问」的授权面）。
	//   ✗ 只开 `release` 这一条：`build all`（默认全套）/`--only core`/`--only compat` 仍一律拒执。
	// ★ 门98（`check-dryrun-yes-conflict-coverage`）调用点粒度：`--dry-run` 与 `--yes` 同给 ⇒ 共享判定
	//   必须在任何盘面动作**之前**跑（同给时先早退/先写 ⇒ `--yes` 被静默吞或 `--dry-run` 被无视）。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if action == "release" && !inv.manifestOnly {
		openForExec = true
		effect = "打包发布件（布局三件：dist 目录 + 校验 + 清单）—— 内含全量构建，会覆盖 `bin/` 里的在跑制品"
	}
	if inv.dryRun {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
		fmt.Fprintf(stdout, "  动作     : %s build %s%s%s\n", progName, action, onlyNote(only), syncBINote(syncBI))
		// 缺口 `Q-226`：清单档的计划件**逐条明写**「会跑哪几步 / 会写哪些件」——
		//   本档会写 `publish/` 外的落点（`dist/<版本>/release/` 三处）⇒ 必须在计划件里点名 ✗ 不许静默重打包。
		if action == "release" && inv.manifestOnly {
			fmt.Fprintf(stdout, "  危险档   : D2（清单档：只写 `dist/<版本>/release/` 一个目录 —— **不碰 `bin/` 里的在跑件**）\n")
			fmt.Fprintf(stdout, "  它会调   : %s\n", buildCallShow(script, scriptArgs))
			fmt.Fprintf(stdout, "  它会动   : %s\n", effect)
			fmt.Fprintf(stdout, "  会跑哪几步:\n")
			fmt.Fprintf(stdout, "    ① 前置检查 `dist/<版本>/release/` 存在且内有 zerg-* 制品（不在 ⇒ 退 8 · 不给结论）\n")
			fmt.Fprintf(stdout, "    ② 逐件重算 `dist/<版本>/release/<件>.sha256` 与 `checksums.txt`\n")
			fmt.Fprintf(stdout, "    ③ ZERG_MANIFEST_LOCAL=1 python3 scripts/evals/make-manifest.py <release 目录> <版本> <commit> <build_time>\n")
			fmt.Fprintf(stdout, "       （版本 / commit / build_time 取**既有清单**，退而取 `build-info.json` —— 保住「这批制品是谁产的」）\n")
			fmt.Fprintf(stdout, "    ④ 复跑脚本自带校验段：manifest 逐件 sha256 / 体积必须与文件一致\n")
			fmt.Fprintf(stdout, "  会写哪些件（**全在 `publish/` 外** —— 只此三处）:\n")
			fmt.Fprintf(stdout, "    dist/<版本>/release/manifest.json\n")
			fmt.Fprintf(stdout, "    dist/<版本>/release/<逐件>.sha256\n")
			fmt.Fprintf(stdout, "    dist/<版本>/release/checksums.txt\n")
			fmt.Fprintf(stdout, "  不会动   : `bin/`（在跑的件）· `wall/target/` · 不重编译 · 不拷贝二进制 · 不重签 · 不重启\n")
			fmt.Fprintf(stdout, "  执行要   : --confirm=<主机名> 与 --yes 同时到\n")
			fmt.Fprintf(stdout, "  本版状态 : **已开放**（Mr2109 2026-09-26 决策单第 7 条「单开一档」）\n")
			fmt.Fprintf(stdout, "  下一步   : %s publish preflight <产物目录>（只读复核 · 闸⑥ 应转绿）\n", progName)
			fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
			return exitOK
		}
		fmt.Fprintf(stdout, "  危险档   : D3（换件档：会覆盖 `bin/` 里的在跑制品）\n")
		fmt.Fprintf(stdout, "  它会调   : %s\n", buildCallShow(script, scriptArgs))
		fmt.Fprintf(stdout, "  它会动   : %s\n", effect)
		// ★ 2026-10-29（本单）：`--sync-build-info` 的计划件要把**记录面**单列 —— 那正是这枚旗标的
		//   全部效果面（计划件不许只说「只写 bin/zerg 一件」而漏掉记录那一半）。
		if syncBI && action == "all" && only == buildOnlyOpen {
			fmt.Fprintf(stdout, "  记录面   : 只前移 `bin/build-info.json` 的 `build_time`（只许往前）＋ 同批重算 `src_fp` / `src_fp_files` / `src_fp_names_sha256` / `src_fp_names_files` 与清单件 `build-info.src-fp-names.txt` ＋ 写 `synced{at,reason,from}` 留痕\n")
			fmt.Fprintf(stdout, "  语义边界 : `version`/`commit`/`origin`/`builder_host` 一字不动（不改制品来历）· ✗ 不重建其它制品 · ✗ 不动 `bin/` 另外四件 · 提交路径**不加调用点**\n")
		}
		fmt.Fprintf(stdout, "  执行要   : --confirm=<主机名> 与 --yes 同时到\n")
		if openForExec && action == "release" {
			fmt.Fprintf(stdout, "  本版状态 : **已开放**（Mr2109 2026-10-10 拍板「开 build release 换件档」—— 发布链唯一出口）\n")
			fmt.Fprintf(stdout, "  下一步   : %s publish preflight dist/<版本>/release（只读复核 · 闸④/⑥ 应转绿）\n", progName)
		} else if openForExec && only == "agentd" {
			fmt.Fprintf(stdout, "  本版状态 : **已开放**（Mr2109 2026-10-10 拍板「开子端换件档」—— 只覆盖 `bin/zerg-agentd` 一件 · 其余制品不动）\n")
		} else if openForExec {
			fmt.Fprintf(stdout, "  本版状态 : **已开放**（自举档 —— 只写 bin/zerg，不是换件）\n")
		} else {
			fmt.Fprintf(stdout, "  更小的档 : `%s build all --only cli`（只写 bin/zerg 一件 · **本版唯一开放执行**的档）\n", progName)
			fmt.Fprintf(stdout, "  本版状态 : **未开放** —— 换件/发布属不可逆档；要跑请 Mr2109 拍（§6.3 S5/S7）\n")
		}
		fmt.Fprintf(stdout, "  来源     : §3.5 K 族 · §7.1 P11 · §17.2 ③ 建环 · 开工单 T-48 · 缺口面 P1（B1）\n")
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		return exitOK
	}
	if !openForExec {
		inv.setErr("usage", "not_opened", "换件/发布档本版未开放")
		fmt.Fprintf(stderr, "%s: `build %s%s` 会覆盖 `bin/` 里**正在跑**的制品（换件档）⇒ 本版**未开放**（退码 2）\n",
			progName, action, onlyNote(only))
		fmt.Fprintf(stderr, "先看计划件：%s build %s%s --dry-run\n", progName, action, onlyNote(only))
		fmt.Fprintf(stderr, "本版唯一开放执行的档：`%s build all --only cli`（只写 bin/zerg 一件 · 自举档）\n", progName)
		return exitUsage
	}
	// ② 真跑（自举档 / 清单档）：D 档三态 —— `--confirm=<主机名>`（值必须与主机名逐字相同）与 `--yes` 同时到。
	//   缺口 `Q-226`：清单档写的是 `dist/`（**不碰 `bin/` 里的在跑件**）⇒ 与写 `bin/` 的自举档**风险档不同**，
	//   判词与退码同表（`2`），但错话不许把两件事说成一件 ⇒ 两档各给逐字判词。
	host := planHost()
	gateLevel, gateSubject, gateHint := "D3", fmt.Sprintf("`build all --only %s` 会写 `bin/`", buildOnlyOpen),
		fmt.Sprintf("%s build all --only %s --dry-run", progName, buildOnlyOpen)
	if action == "release" && inv.manifestOnly {
		gateLevel = "D2"
		gateSubject = "`build release --manifest-only` 会写 `dist/<版本>/release/`（**不碰 `bin/` 里的在跑件**）"
		gateHint = fmt.Sprintf("%s build release --manifest-only --dry-run", progName)
	}
	if action == "release" && !inv.manifestOnly {
		gateLevel = "D3"
		gateSubject = "`build release` 换件档会**全量构建并覆盖 `bin/` 里的在跑制品**，再打包 `dist/<版本>/release/`"
		gateHint = fmt.Sprintf("%s build release --dry-run", progName)
	}
	if action == "all" && only == "agentd" {
		gateLevel = "D3"
		gateSubject = "`build all --only agentd` 子端换件档会**只覆盖 `bin/zerg-agentd` 一件**（其余制品与 `build-info.json` 不动）"
		gateHint = fmt.Sprintf("%s build all --only agentd --dry-run", progName)
	}
	// ★ 2026-10-29（本单）：自举档 + `--sync-build-info` ⇒ 确认档的**受事面**多一条记录写面
	//   （`bin/build-info.json`）—— 确认话不许只说「会写 bin/」而漏掉它（那正是这枚旗标要人拍的半）。
	if action == "all" && only == buildOnlyOpen && syncBI {
		gateLevel = "D3"
		gateSubject = "`build all --only cli --sync-build-info` 会写 `bin/zerg`，并把记录 `bin/build-info.json` 的 `build_time` 前移、重算 `src_fp` 全套、写 `synced` 留痕"
		gateHint = fmt.Sprintf("%s build all --only %s --sync-build-info --dry-run", progName, buildOnlyOpen)
	}
	if !inv.confirmGiven {
		msg := fmt.Sprintf("%s ⇒ 按 %s 档：**缺确认 ⇒ 不执行**", gateSubject, gateLevel)
		inv.setErr("usage", "confirm_required", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "要执行得给：--confirm=%s --yes\n", host)
		fmt.Fprintf(stderr, "先看计划件：%s\n", gateHint)
		return exitUsage
	}
	if !devEditHostAccept(inv.confirm) {
		msg := fmt.Sprintf("确认值不匹配目标（--confirm 给的是 %q，本机主机名是 %q）⇒ 不执行", inv.confirm, host)
		inv.setErr("usage", "confirm_mismatch", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "`--confirm` 的值必须与目标**逐字相同**（§4.1 K7）—— 给错值一律拒绝，不许「当没给」\n")
		return exitUsage
	}
	if !inv.yes {
		msg := fmt.Sprintf("%s 是 %s 档 —— **缺 --yes ⇒ 不执行**", gateSubject, gateLevel)
		inv.setErr("usage", "yes_required", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		printNomination(stderr,
			"补 `--yes` 重发同一条命令（先确认改的是哪个件/哪一步）",
			"先看计划：同一条命令加 `--dry-run`（零副作用）",
			"不确定当前档位：`zerg help dangerous` 看三档定义",
		)
		return exitUsage
	}
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 跑不动构建（不给结论 · 退码 8）\n", progName)
		return exitBlocked
	}
	// ③ 执行面**真身**前置闸（fail-closed 保留 —— 只是把「件必须在盘」换成「能力可用」）。
	//   ① `build all` 的真跑执行面早改走**源码在仓的 Go 构建器**（下 ④：`cd scripts/build && go run ./cmd/zerg-build-all …`）
	//   ⇒ 闸看的**真身** = 「Go 工具链可用 ＋ `scripts/build/cmd/zerg-build-all/main.go` 在盘」；
	//   ✗ 不再是壳脚本 `scripts/build/build-all.sh` 在盘 —— 它一退役，真命令毫无影响、此闸却先假红（绑错了对象）。
	//   ② `build release` 已于**批B1 真搬**（`core/cmd/zerg/pack_release.go` · 2026-10-08）⇒ 执行真身是
	//      进程内 Go，✗ 不再是 `scripts/build/pack-release.sh`；保留的 fail-closed 面 = 它仍委派的
	//      **外部真身** `scripts/evals/make-manifest.py`（清单生成器 · 别件）在盘。
	if err := buildExecPrereq(root, script); err != nil {
		inv.setErr("blocked", "exec_prereq_absent", err.Error())
		fmt.Fprintf(stderr, "%s: %s ⇒ 不给结论（退码 8）\n", progName, err.Error())
		return exitBlocked
	}
	execNote := "只写 bin/zerg 一件"
	if action == "release" && inv.manifestOnly {
		execNote = "只写 `dist/<版本>/release/` 的清单与逐件 sha256 —— 不碰 `bin/` 里的在跑件"
	}
	// ★ 批-6 第三步（调用点接线 · 决-08 旧环护栏）：`build all` 的正门指到**源码在仓的 Go 构建器**
	//   （现编现跑 `cd scripts/build && go run ./cmd/zerg-build-all …`）—— 环内引导器 = Go 工具链 ＋
	//   仓内构建器源码，✗ 不 exec 刚产出的 `bin/*` ⇒ 「改命令面 ⇒ 编不出命令面」这条死锁当场解开。
	//   ★ 批B1（2026-10-08）：`build release` 已**真搬**（`core/cmd/zerg/pack_release.go`）⇒ 进程内
	//   直调，✗ 不再 `bash scripts/build/pack-release.sh …`（壳转账 → 真搬）。
	fmt.Fprintf(stderr, "%s: %s执行 —— %s（%s）\n", progName, gateLevel, buildCallShow(script, scriptArgs), execNote)
	if script == prScriptRel {
		// 退码**原样直通**（与旧壳同一口径 · §4.3 U1 · ✗ 不翻译）。
		return packReleaseRun(root, stdout, stderr, scriptArgs)
	}
	cmdName, cmdDir := "go", filepath.Join(root, "scripts", "build")
	cmdArgs := append([]string{"run", "./cmd/zerg-build-all"}, scriptArgs...)
	cmd := armChildGroup(exec.Command(cmdName, cmdArgs...))
	runningChild = cmd
	defer func() { runningChild = nil }()
	cmd.Dir = cmdDir
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			// ★ 只转发、不翻译：脚本的码原样返回（与 gate 族同一条口径 · §4.3 U1）。
			fmt.Fprintf(stderr, "%s: 构建脚本退 %d（原样转发，不翻译）\n", progName, ee.ExitCode())
			return ee.ExitCode()
		}
		inv.setErr("failed", "build_script_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 跑不动构建脚本：%v\n", progName, err)
		return exitFail
	}
	return exitOK
}

// onlyNote —— 把 `--only <档>` 写成可读后缀（空档 ⇒ 空串）。
func onlyNote(only string) string {
	if only == "" {
		return ""
	}
	return " --only " + only
}

// syncBINote —— 把 `--sync-build-info` 写成可读后缀（没给 ⇒ 空串）。与 `onlyNote` 同形：
// 计划件的「动作」行与真跑的 `scriptArgs` 都由同一处 `syncBI` 派生（✗ 两处各判一次）。
func syncBINote(given bool) string {
	if !given {
		return ""
	}
	return " --sync-build-info"
}

// buildCallShow —— 「正门 ↔ 构建器」接线（批-6 第三步）的**展示串**：与 cmdBuildPassthrough 真正
// exec 的形态**同源**（同一处判定），两处不许各写各的。
//
//	build all     ⇒ `cd scripts/build && go run ./cmd/zerg-build-all …`（源码在仓 · 现编现跑）
//	build release ⇒ **进程内 Go 真身** `core/cmd/zerg/pack_release.go`（批B1 真搬 · 2026-10-08）
//	                —— ✗ 不再是 `bash scripts/build/pack-release.sh …`（该壳已真搬）。
//
// ★ 旧环护栏（决-08）：展示串里出现的是**构建器源码路径**，✗ 不是刚产出的 `bin/*`。
func buildCallShow(script string, args []string) string {
	if script == prScriptRel {
		return "core/cmd/zerg/pack_release.go（进程内 Go 真身 · 真搬自 " + prScriptRel + "）" + prArgsSuffix(args)
	}
	return "cd scripts/build && go run ./cmd/zerg-build-all " + strings.Join(args, " ")
}

// buildExecPrereq —— 真跑档的**执行真身**可用性闸（fail-closed：不满足 ⇒ 出声 · 退码 8）。
//
// 与 `buildCallShow` 同源（都按同一个 `script` 判真身形态），✗ 不许两处各判各的：
//
//	`build release` ⇒ 执行面 = **进程内 Go 真身**（`core/cmd/zerg/pack_release.go` · 批B1 真搬）⇒
//	                  真身恒在；保留的 fail-closed 面 = 它仍要委派的**外部真身**
//	                  `scripts/evals/make-manifest.py`（清单生成器 · 别件）在盘。
//	`build all`     ⇒ 执行面 = **源码在仓的 Go 构建器**（`go run ./cmd/zerg-build-all`，
//	                  工作目录 `scripts/build`）⇒ 看**两样都可用**：
//	                  ① `go` 工具链在 PATH（能力可用）；② `scripts/build/cmd/zerg-build-all/main.go` 在盘（真身在）。
//
// ★ 2026-10-08（退役 build 簇）：✗ 不再看 `scripts/build/build-all.sh` —— `build all` 的执行面
// 早已不是它（见 `cmdBuildPassthrough` ④，走 `go run ./cmd/zerg-build-all`）。该壳脚本一退役，
// 真命令照跑，此闸若仍盯它就是**假红**；故换看「能力可用」（同旧语义的 fail-closed）。
// ★ 2026-10-08（批B1）：同理 ✗ 不再看 `scripts/build/pack-release.sh` —— 它已被真搬，脚本离盘
// 真命令照跑，再看它就是假红。
func buildExecPrereq(root, script string) error {
	if script == prScriptRel {
		if _, err := os.Stat(filepath.Join(root, prMakeManifestRel)); err != nil {
			return fmt.Errorf("发布清单生成器不在（%s ⇒ 清单档/组装档跑不动）", prMakeManifestRel)
		}
		return nil
	}
	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("Go 工具链不可用（go 不在 PATH ⇒ 跑不动 `go run ./cmd/zerg-build-all`）")
	}
	if _, err := os.Stat(filepath.Join(root, "scripts", "build", "cmd", "zerg-build-all", "main.go")); err != nil {
		return fmt.Errorf("构建器真身不在（scripts/build/cmd/zerg-build-all/main.go）")
	}
	return nil
}

// ---------------------------------------------------------------------------
// 缺口 `GAP-20261003-12`：`zerg build doctor` —— 构建签名**身份体检**（只读面）。
//
// 病征：构建脚本的签名身份解析（`build-all.sh:173-205` 的 `resolve_sign_identity`；现真源 =
// `scripts/build/internal/sign/sign.go` 的 `Resolve`）此前**没有任何 CLI 出口** —— `build` 族
// 只有 `all/ls/release/show/wall`，判据打不着它（门 B7b 只验「件有没有签名」，不跑身份解析），
// 只能抽源件到仓外手搓探针，与「任何判据都必须从 CLI 打得着」相悖。
//
// 治法（照该族既有只读面形态 · ✗ 不改构建脚本 `scripts/build/build-all.sh`、✗ 不造第二份
// 「施加签名」实现）：只读地**复现身份解析**，出三格 —— 解析身份 · 两态标记 · 最终 SIGN_MODE。
//
// 只读边界（与构建脚本的差别**明写**，别当逐字对齐）：
//
//	① 两态判定用**钥匙串真源** `security find-identity`（正是 `sign.Resolve` 的第一支）⇒
//	   stable（身份在钥匙串）/ adhoc（找不到 ⇒ 回落 ad-hoc）；
//	② **不造探针件、不调 `codesign -s` 签名** ⇒ 零写、纯只读（构建脚本的探针兜底支
//	   `sign.Resolve` 第二支不在本面复现 —— 见件尾遗留）。
func cmdBuildDoctor(inv *invocation, stdout, stderr io.Writer) int {
	identity, marker, mode := resolveSignIdentityOverview()
	fmt.Fprintf(stderr, "%s: 只读复现构建脚本的签名身份解析（真源 = scripts/build/internal/sign/sign.go 的 Resolve · 本面只读钥匙串 `security find-identity` 判两态 · 零写）\n", progName)
	fmt.Fprintf(stderr, "%s: 遗留：构建脚本的探针兜底支（可签但未列入 `find-identity` 的身份）不在本面复现 —— 本命令不造探针件、不签名\n", progName)
	rows := []map[string]string{{
		"identity":  identity,
		"marker":    marker,
		"sign_mode": mode,
	}}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	// 人面：逐格一行（格名 ⟷ 值）—— 三格：解析身份 · 两态标记 · 最终 SIGN_MODE。
	cells := []struct{ key, label string }{
		{"identity", "解析身份"},
		{"marker", "两态标记"},
		{"sign_mode", "最终 SIGN_MODE"},
	}
	for _, c := range cells {
		fmt.Fprintf(stdout, "  %s : %s\n", c.label, rows[0][c.key])
	}
	fmt.Fprintln(stderr, "口径（构建脚本 `resolve_sign_identity` · 现真源 sign.Resolve）：身份取 `ZERG_SIGN_ID`，缺省 `Zerg Local Signing`；两态 = stable（身份在钥匙串）/ adhoc（回落 ad-hoc —— 本机 TCC 授权会随重编静默失效）")
	return exitOK
}

// resolveSignIdentityOverview —— 只读复现构建脚本的身份解析，返回三格：解析身份 · 两态标记 · SIGN_MODE。
//
// 与 `scripts/build/internal/sign/sign.go:Resolve` 同判的**前置档**：无 `codesign` 或 `SIGN=0`
// ⇒ 本档不签名（那一支 `Resolved{Enabled:false}`，三格如实示「不适用」）。
func resolveSignIdentityOverview() (identity, marker, mode string) {
	if _, err := exec.LookPath("codesign"); err != nil {
		return "（本机没有 codesign）", "（不适用：本档不签名）", "disabled"
	}
	if os.Getenv("SIGN") == "0" {
		return "（SIGN=0 ⇒ 本档不签名）", "（不适用：本档不签名）", "disabled"
	}
	id := os.Getenv("ZERG_SIGN_ID")
	if id == "" {
		id = "Zerg Local Signing"
	}
	// 钥匙串真源（`sign.Resolve` 第一支：`security find-identity | grep -q`）。
	out, _ := exec.Command("security", "find-identity").CombinedOutput()
	found, notTrusted := false, false
	for _, ln := range strings.Split(string(out), "\n") {
		if strings.Contains(ln, id) {
			found = true
			if strings.Contains(ln, "CSSMERR_TP_NOT_TRUSTED") {
				notTrusted = true
			}
		}
	}
	if !found {
		return "-", "⚠️ 未找到签名身份 ⇒ 回落 ad-hoc（本机 TCC 授权会随重编失效）", "adhoc"
	}
	if notTrusted {
		return id, "🔏 稳定身份（在钥匙串但不受信任 —— 不影响签名）", "stable:" + id
	}
	return id, "🔏 稳定身份（在钥匙串）", "stable:" + id
}
