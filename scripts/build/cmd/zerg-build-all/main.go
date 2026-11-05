// Command zerg-build-all — 虫族自研构建器（批-6 自举链 · **第二步**：`scripts/build/build-all.sh` 的 Go 化对等体）。
//
// 设计依据：`~/.zerg/state/设计-批6-自举链-谁编谁-20261007.md` §四（落地序）· §三（硬约束）。
// 拍板：决-06（同一独立 module `zerg-build` · ✗ 不进 core）· 决-07（签名面并入 Go 包 `internal/sign`）·
// 决-08（保留命令面自举环；环内引导器＝**已装** `bin/zerg` 或 Go 工具链，✗ 不依赖刚产出的新件）。
//
// 落点 / 形态（决-06）：独立 module = `scripts/build/go.mod`（试点已建）；现编现跑：
//
//	cd scripts/build && go run ./cmd/zerg-build-all [旗标]
//
// ✗ 不 import 任何被它构建的模块（core / agent / shared）⇒ 鸡生蛋深度 = 1。
//
// ★ 硬约束（一块不许丢 · 设计稿 §三）：
//
//	① 稳定身份签名：走 `internal/sign`（`lib-sign.sh` 的唯一 Go 对等体）—— stable/adhoc 两态；
//	   找不到身份回退 ad-hoc 并告警（与 .sh 逐字同）；✗ 不因搬而退回 adhoc。
//	② 身份双份注入：`-ldflags -X …version.{Commit,BuildTime}` ＋ `-tags commit=…,build_time=…`
//	   （后者进**嵌入段**，`go version -m` 可读 —— 因 GOFLAGS 带 `-trimpath` 时 ldflags 不进嵌入段，
//	   见 build-all.sh:152-161 / go.dev/issue/52372）。两条形态逐字保留。
//	③ 留档 `archive_prev_piece`：落点只许 `bin/_history/<件>.bak-<stamp>` · sha256 去重只留不删 ·
//	   `cp -p` 后回读 sha 校验 · 失败 ⇒ 拒换件。**调用点 2 处**：`bin/zerg-agentd`（--only-agentd）·
//	   `bin/zerg`（全量 / --only-cli · ✗ --dist 档不挂）。
//	④ 自净化：启动即对子进程剔除 `ZERG_STATE_DIR / ZERG_REPO / ZERG_PROPOSAL_DIR` ＋ TMPDIR 落仓外。
//
// ★ 沿用试点经验（②条血证）：仓根误判 —— `wall/` 与 `scripts/wall/` 同名 ⇒ 上溯 ＋ 双标记判定（见 zgb.IsRepoRoot）。
//
// 落地序（设计稿 §四 · 第二步）：
//
//	① 茧壁 `build-wall.sh`（试点 · 已完成）→ ② `build-all.sh`（本件）。
//	茧壁段本件**委派** **Go 真身** `cmd/zerg-build`（`build-wall.sh` 的 Go 化对等体 · 落 :338 那一行
//	现编现跑 `<仓>/scripts/build`）—— 该 .sh 按硬约束保留作两态基线，试点 Go 茧壁器已接线（2026-10-09）。
//
// 退出码（与 .sh 同口径）：0 成功 · 64 用法错 · 1 硬失败（读不到版本 / 自净化失败 / 留档失败 / 编不出）。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"zerg-build/internal/sign"
	"zerg-build/internal/zgb"
)

const usage = `用法: go run ./cmd/zerg-build-all [旗标]（与 scripts/build/build-all.sh 同口径）
  --dist        产出到 dist/<版本>/（打包发布用；只写 dist/，一个字都不写 bin/、不重签 bin/）
  --no-ui       只建 Go 件（快）
  --public      UI 用 --no-default-features（对齐公开快照形态）
  --with-cocoons UI 装仓外虫茧（--features cocoons：示例虫茧｜文档）；缺兄弟仓 ⇒ 直接失败（✗ 静默降级）
  --no-sign     跳过 codesign（非 macOS / 调试）
  --only-cli    只出命令面 bin/zerg（薄壳开发用）
  --sync-build-info  只配 --only-cli：把 bin/build-info.json 的 build_time 前移到本趟时刻
                ＋ 同批重算 src_fp 全套（src_fp / src_fp_files / src_fp_names_sha256 /
                src_fp_names_files ＋ 清单件 build-info.src-fp-names.txt）
                ＋ 写 synced{at,reason,from} 留痕；version/commit/origin 与未知键一字不动。
                不给这枚旗标 ⇒ --only-cli 行为逐字节不变（记录一个字节未动）
  --only-core   只出主控 bin/zerg-core（换件专用）
  --only-compat 只出兼容层 bin/zerg-compat（回滚前置校验用）
  --only-agentd 只出子端 bin/zerg-agentd（子端换件专用）
  --repo-root <仓根>  覆盖仓根（默认由本源码编译期路径上溯推出）
  --help | -h   印本用法
环境: SOURCE_DATE_EPOCH（可选 · 业界可复现口径）冻结 BUILD_TIME；缺省 = 现时 UTC（与 .sh 逐字同）`

// buildInfo 的字段顺序与 `build-all.sh:465-472` 的 heredoc 逐字一致（version/commit/build_time/builder_host）。
type buildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"build_time"`
	// Origin —— 源提交（同源判定可比键 · 与注入进制品的 `-X …Origin=` 同一个值）。
	// `omitempty`：判不了（不是 git 仓）时**不写假值也不写空串**，老键一字不动，旧消费者零影响。
	Origin      string `json:"origin,omitempty"`
	BuilderHost string `json:"builder_host"`
	// SrcFP / SrcFPFiles —— 制品输入面的**内容指纹**（P4 · 2026-10-28 · 口径见 `src_fp.go`）。
	// 门74 面B 拿它与现算值**逐字比**：相等即「制品已包含现读输入面」，**不看 mtime**
	// （mtime 跨树不成立：索引物化树 `.zerg-gate-idx-*` 里每件 mtime 都是物化时刻 ⇒ 旧面B 恒判落后）。
	// `omitempty`：算不出（不是 git 仓 / git 不可用）时**不写假值**，门74 据此回退 mtime 并在输出
	// 明写「回退：制品无 src_fp」（✗ 不许静默 —— 静默 = 让人以为内容面已判过）。老键一字不动。
	SrcFP      string `json:"src_fp,omitempty"`
	SrcFPFiles int    `json:"src_fp_files,omitempty"`
	// SrcFPNamesSHA256 / SrcFPNamesFiles —— 输入面**清单**（P4b · 2026-10-29 · 口径见 `src_fp.go`）：
	// `src_fp` 只记摘要与件数，**记不下「该是哪 915 件」** ⇒ 门74 在索引物化树
	// （`repo commit --only` 的 `.zerg-gate-idx-*`，只带索引里的件）少一件时无法分辨
	// 「物化器没带」与「输入面真删」，只能报假红（件数 914 ≠ 记录 915）。
	// ⇒ 清单单独落一件 `bin/build-info.src-fp-names.txt`（`<blob sha>	<路径>`，按路径升序），
	// 这里只记**它的 sha256** 与件数（`build-info.json` 被 shell / 升级器整读，不塞 900+ 行数组）。
	// `omitempty`：清单算不出 ⇒ 不写假值，门74 明写「回退：记录无清单」。老键一字不动。
	SrcFPNamesSHA256 string `json:"src_fp_names_sha256,omitempty"`
	SrcFPNamesFiles  int    `json:"src_fp_names_files,omitempty"`
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// runSignOnly —— `--sign-only <文件>…`：**只**走签名面（`internal/sign` 的唯一实现），
// 不编译、不打包、不碰进程。两个 shell 消费者（`build-all.sh` / `pack-release.sh`）用它替代
// 「`source lib-sign.sh` + resolve_sign_identity + sign_one」——两态（rc/stdout/stderr）与 shell 件逐字同。
//
// 与 `.sh` 逐字同口径（`lib-sign.sh:22-84`）：
//
//	· `SIGN`（环境变量 · 缺省 1）：`0` ⇒ 两个函数都直接返回（不签、不打印）；
//	· 无 `codesign` ⇒ 同样直接返回（静默）；身份解析走 `ZERG_SIGN_ID`（缺省 `Zerg Local Signing`）；
//	· 探针落点 = 环境变量 `TMPDIR`（缺省 `/tmp`）—— 与 shell 的 `${TMPDIR:-/tmp}` 同；
//	· 逐件 fail-open：`codesign` 非 0 不阻断（Linux ELF 一类签不上不算构建失败），退码恒 0。
func runSignOnly(files []string, stdout io.Writer) int {
	enabled := os.Getenv("SIGN") != "0"
	logf := func(format string, a ...any) { fmt.Fprintf(stdout, format+"\n", a...) }
	r := sign.Resolve(enabled, os.Getenv("TMPDIR"), logf)
	for _, f := range files {
		sign.One(r, f, logf)
	}
	return 0
}

func run(args []string, stdout, stderr io.Writer) int {
	// 签名面入口（构建模块的私有档 · ✗ 不进 CLI 命令树）：**最先判**，不吃下面的旗标表。
	if len(args) > 0 && args[0] == "--sign-only" {
		return runSignOnly(args[1:], stdout)
	}
	var (
		dist, noUI, public, noSign                bool
		onlyCLI, onlyCore, onlyCompat, onlyAgentd bool
		// withCocoons —— `--with-cocoons`：UI 编入仓外虫茧（`--features cocoons`）。
		// ★ 缺省 false ⇒ 标准 `make build` 不含茧，也不因兄弟仓缺失/编不过而失败（GAP-20261025-01）。
		withCocoons bool
		// syncBuildInfo —— `--sync-build-info`：只配 `--only-cli`（见 sync_build_info.go 文件头）。
		// ★ 缺省 false ⇒ 旗标不给时本件行为**逐字节不变**（`--only-cli` 仍不写记录）。
		syncBuildInfo    bool
		repoRootOverride string
	)
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dist":
			dist = true
		case "--no-ui":
			noUI = true
		case "--public":
			public = true
		case "--with-cocoons":
			withCocoons = true
		case "--no-sign":
			noSign = true
		case "--only-cli":
			onlyCLI = true
		case "--sync-build-info":
			syncBuildInfo = true
		case "--only-core":
			onlyCore = true
		case "--only-compat":
			onlyCompat = true
		case "--only-agentd":
			onlyAgentd = true
		case "--repo-root":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "❌ --repo-root 缺路径参数（本件不静默忽略）")
				return 2
			}
			i++
			repoRootOverride = args[i]
		case "--help", "-h":
			fmt.Fprintln(stdout, usage)
			return 0
		default:
			fmt.Fprintf(stderr, "未知参数: %s\n", args[i])
			return 64
		}
	}
	// 四个「只出一件」档指向不同制品 ⇒ 同时给是用法错（不猜谁优先：猜错就编错东西）。
	nOnly := 0
	for _, b := range []bool{onlyCLI, onlyCore, onlyCompat, onlyAgentd} {
		if b {
			nOnly++
		}
	}
	if nOnly > 1 {
		fmt.Fprintln(stderr, "✗ --only-cli / --only-core / --only-compat / --only-agentd 互斥（各只写一件：bin/zerg · bin/zerg-core · bin/zerg-compat · bin/zerg-agentd）⇒ 用法错")
		return 64
	}
	// `--dist` 与 `--only-agentd` 靶子自相矛盾（--dist 的边界逐字是「只落 bin/ 的那三件一个都不产」）。
	if dist && onlyAgentd {
		fmt.Fprintln(stderr, "✗ --dist 与 --only-agentd 互斥（--dist 只写 dist/<版本>/、不产也不签 bin/ 的部署件）⇒ 用法错")
		return 64
	}
	// `--sync-build-info` 只配 `--only-cli`（它不是「顺手也同步一下」的万能开关）：
	//
	//	· 全量档本来就会**整份重写**记录（build_time + src_fp 全套 + commit/origin 都是本趟现算）
	//	  ⇒ 再给这枚旗标是同义反复，且会把「记录是本趟全量档写的」冒充成「被前移过」（`synced` 留痕骗人）；
	//	· `--only-core` / `--only-compat` / `--only-agentd` 按设计**不写记录**（各档自印「其余制品与
	//	  build-info.json 一个字节未动」）⇒ 给这枚旗标等于「想改记录却没那个档的口子」；
	//	· 猜谁优先就一定会有人以为「我给的是 A 档、它偷偷按 B 档写了」⇒ 一律**拒跑**（用法错 64）。
	if syncBuildInfo && !onlyCLI {
		fmt.Fprintln(stderr, "✗ --sync-build-info 只配 --only-cli 档（它只前移 bin/build-info.json 的 build_time ＋ 同批重算 src_fp 全套；其它档不写记录 / 全量档本就整份重写）⇒ 用法错")
		return 64
	}
	// --with-cocoons 要的是「把茧编进去」：与 --no-ui 互斥（后者根本不编 UI），
	// 与 --public 互斥（公开快照本就不含茧代码）⇒ 同给属用法错，✗ 静默忽略其中一枚。
	if withCocoons && noUI {
		fmt.Fprintln(stderr, "✗ --with-cocoons 与 --no-ui 互斥（--no-ui 不编 UI ⇒ 茧无处可装）⇒ 用法错")
		return 64
	}
	if withCocoons && public {
		fmt.Fprintln(stderr, "✗ --with-cocoons 与 --public 互斥（公开快照不含茧代码；--public 恒走 --no-default-features）⇒ 用法错")
		return 64
	}
	buildUI := !noUI
	signOn := !noSign

	root := repoRootOverride
	if root == "" {
		root = zgb.DiscoverRepoRoot()
	}
	if root == "" {
		fmt.Fprintln(stderr, "❌ 推不出仓根（源码路径与工作目录上溯都找不到仓标记）⇒ 请给 --repo-root（本件不静默猜测）")
		return 2
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}

	// ── 自净化（`build-all.sh:82-93`）：在解析参数与一切仓内读写之前 ──
	baseEnv, tmpdir, ok := zgb.SelfClean(root, stdout, stderr)
	if !ok {
		return 1
	}

	version := readVersion(root)
	if version == "" {
		fmt.Fprintln(stderr, "❌ 无法从 core/internal/version/version.go 读到版本号")
		return 1
	}
	sha := gitSha(root, baseEnv)
	origin := gitOrigin(root, baseEnv)
	buildTime := buildTimeNow()

	out := filepath.Join(root, "bin")
	if dist {
		out = filepath.Join(root, "dist", version)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		fmt.Fprintf(stderr, "❌ 建输出目录失败 %s：%v\n", out, err)
		return 1
	}

	// 身份注入**第一份**：-ldflags（core 模块的 version 包）。
	// Origin（源提交）与 Commit/BuildTime 同一行注入：它是主控「同源判定」唯一的基准键，
	// 不注入 ⇒ `MasterOriginSHA()` 恒空串 ⇒ 全表 `same_origin` 永远 `unknown`（GAP-20261021-08）。
	ldflags := withOriginFlag("-s -w -X github.com/Mr2109/zerg-swarm/core/internal/version.Commit="+sha+
		" -X github.com/Mr2109/zerg-swarm/core/internal/version.BuildTime="+buildTime,
		"github.com/Mr2109/zerg-swarm/core/internal/version", origin)
	// 身份注入**第二份**：进嵌入段（`-tags`）—— 不执行该件也能 `go version -m <件>` 读到。
	gotags := "commit=" + sha + ",build_time=" + buildTime
	if origin != "" {
		// 第三格：源提交（与 -X 那一份同值，两个独立读法取或）。★ 必须**接在尾部**：
		// 全量收口互检按 `-tags=commit=<sha>,` 这个子串比（见下方四件互检），换顺序即假红。
		gotags += ",origin=" + origin
	}
	// agent 模块自己的 version 包（Version/Commit/BuildTime/Origin 四格，与全量档那一行逐字同源）。
	agentLDFLAGS := withOriginFlag("-s -w -X github.com/Mr2109/zerg-swarm/agent/internal/version.Version="+version+
		" -X github.com/Mr2109/zerg-swarm/agent/internal/version.Commit="+sha+
		" -X github.com/Mr2109/zerg-swarm/agent/internal/version.BuildTime="+buildTime,
		"github.com/Mr2109/zerg-swarm/agent/internal/version", origin)

	logf := func(format string, a ...any) { fmt.Fprintf(stdout, format+"\n", a...) }

	// ── GAP-20260927-311：--only-* 换件前置比对（fail-closed）─────────────────────
	// 盘上 bin/build-info.json 的 commit ≠ 本次算出的 sha ⇒ 拒跑任何 --only-* 换件档：
	// 那些档不写 build-info.json（逐字「其余制品与 build-info.json 一个字节未动」）⇒ 缺省
	// 一趟全量档对齐身份之前，--only-* 只会在混身份的 bin/ 上再叠一件。
	if onlyCLI || onlyCore || onlyCompat || onlyAgentd {
		if b, err := os.ReadFile(filepath.Join(root, "bin", "build-info.json")); err == nil {
			var bi buildInfo
			if err := json.Unmarshal(b, &bi); err == nil && bi.Commit != sha {
				fmt.Fprintf(stderr, "!! build-info.json 的 commit=%s ≠ 本次代码 %s ⇒ 拒换件（--only-* 不写 build-info.json；先跑一趟缺省全量 build-all 对齐身份再换）\n", bi.Commit, sha)
				return 1
			}
		} // build-info.json 读不到/解不动 ⇒ 不拦（全新仓首趟本来就没有它）
	}

	fmt.Fprintf(stdout, "🏷  版本 %s · 代码 %s · 构建 %s\n", version, sha, buildTime)
	fmt.Fprintf(stdout, "📁 输出 %s\n", out)
	hasCodesign := lookPath("codesign")
	hasCargo := lookPath("cargo")

	// goBuild 跑 `go build`：Dir=模块目录，env=自净化后 baseEnv ＋ GOFLAGS=-mod=mod / GOSUMDB=off（＋ extra）。
	goBuild := func(dir string, args []string, extra ...string) int {
		env := zgb.EnvAdd(baseEnv, "GOFLAGS=-mod=mod", "GOSUMDB=off")
		env = zgb.EnvAdd(env, extra...)
		cmd := exec.Command("go", append([]string{"build"}, args...)...)
		cmd.Dir = dir
		cmd.Env = env
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
		return runRC(cmd)
	}
	coreOut := func(name string) string { return filepath.Join(out, name) }
	coreBuild := func(dir, outBin, pkg string) int {
		return goBuild(filepath.Join(root, dir),
			[]string{"-trimpath", "-buildvcs=false", "-tags", gotags, "-ldflags", ldflags, "-o", outBin, pkg})
	}

	// ── --only-agentd：子端换件专用档（只写 bin/zerg-agentd 一个文件）─────────────────
	if onlyAgentd {
		fmt.Fprintln(stdout, "→ 子端 zerg-agentd（--only-agentd：只写 bin/zerg-agentd 一件）")
		if sha == "unknown" {
			fmt.Fprintln(stderr, "!! 仓根不是 git 仓 ⇒ 无法核对 build-info.json 身份 ⇒ 拒换件（--only-agentd；在 git 仓内跑，或改用缺省全量档）")
			return 1
		}
		if err := archivePrevPiece(root, filepath.Join(root, "bin", "zerg-agentd"), stdout, stderr); err != nil {
			reportArchiveFailure(root, filepath.Join(root, "bin", "zerg-agentd"), err, stderr)
			return 1
		}
		if rc := goBuild(filepath.Join(root, "agent"),
			[]string{"-trimpath", "-buildvcs=false", "-tags", gotags, "-ldflags", agentLDFLAGS, "-o", filepath.Join(root, "bin", "zerg-agentd"), "./cmd/zerg-agentd"}); rc != 0 {
			return rc
		}
		sign.One(sign.Resolve(signOn, tmpdir, logf), filepath.Join(root, "bin", "zerg-agentd"), logf)
		fmt.Fprintln(stdout, "✅ 构建完成（--only-agentd：只写 bin/zerg-agentd；bin/zerg-core / bin/zerg / build-info.json 一个字节未动）")
		fmt.Fprintf(stdout, "   %-14s %d 字节\n", "zerg-agentd", sizeOf(filepath.Join(root, "bin", "zerg-agentd")))
		printAgentdSwapHint(stdout)
		return 0
	}

	// ── --only-core：换主控专用档（只写 bin/zerg-core 一个文件）──────────────────────
	if onlyCore {
		fmt.Fprintln(stdout, "→ 主控 zerg-core（--only-core）")
		if rc := coreBuild("core", coreOut("zerg-core"), "./cmd/zerg-core"); rc != 0 {
			return rc
		}
		sign.One(sign.Resolve(signOn, tmpdir, logf), coreOut("zerg-core"), logf)
		fmt.Fprintln(stdout, "✅ 构建完成（--only-core：只写 bin/zerg-core；其余制品与 build-info.json 一个字节未动）")
		fmt.Fprintf(stdout, "   %-14s %d 字节\n", "zerg-core", sizeOf(coreOut("zerg-core")))
		return 0
	}

	// ── --only-compat：只出兼容层一件（回滚前置校验用）──────────────────────────────
	if onlyCompat {
		fmt.Fprintln(stdout, "→ 兼容层 zerg-compat（--only-compat）")
		if rc := coreBuild("core", coreOut("zerg-compat"), "./cmd/zerg-compat"); rc != 0 {
			return rc
		}
		sign.One(sign.Resolve(signOn, tmpdir, logf), coreOut("zerg-compat"), logf)
		fmt.Fprintln(stdout, "✅ 构建完成（--only-compat：只写 bin/zerg-compat；其余制品与 build-info.json 一个字节未动）")
		fmt.Fprintf(stdout, "   %-14s %d 字节\n", "zerg-compat", sizeOf(coreOut("zerg-compat")))
		return 0
	}

	// ── 命令面 zerg（薄壳 · 独立客户端二进制 · §6.1）─────────────────────────────────
	// 留档只挂这一处（`--only-cli` 与全量档共用同一行 `go build … -o "$OUT/zerg"`）；
	// --dist 档不挂：它写 dist/<版本>/，不是换生产件。
	if !dist {
		if err := archivePrevPiece(root, filepath.Join(out, "zerg"), stdout, stderr); err != nil {
			reportArchiveFailure(root, filepath.Join(out, "zerg"), err, stderr)
			return 1
		}
	}
	fmt.Fprintln(stdout, "→ 命令面 zerg（薄壳 · core/cmd/zerg）")
	if rc := coreBuild("core", coreOut("zerg"), "./cmd/zerg"); rc != 0 {
		return rc
	}
	if onlyCLI {
		sign.One(sign.Resolve(signOn, tmpdir, logf), coreOut("zerg"), logf)
		// ── `--sync-build-info`（只配本档 · 2026-10-29）─────────────────────────────
		// ★ 位置：**构建之后**（本趟 `bin/zerg` 已按本趟 `build_time/src` 编出）、**成功收尾之前**。
		//   记录必须与本趟制品的 `build_time` 对齐（门74 面B 的「同代」前提），所以只能在这里。
		// ★ 不给旗标 ⇒ 这一段整个跳过 ⇒ `--only-cli` 行为与改前**逐字节相同**（记录一个字节未动）：
		//   `--only-cli` 的原设计就是「只写 bin/zerg 一件」，本旗标是**显式开启的第二件事**。
		if syncBuildInfo {
			if rc := syncBuildInfoRecord(root, out, buildTime, stdout, stderr); rc != 0 {
				fmt.Fprintln(stderr, "!! --sync-build-info 未完成 ⇒ 本次**不宣告成功**（bin/zerg 已重编，但记录没对齐：照旧那一枚 build_time ⇒ 门74 面B 会回退时点面）")
				return rc
			}
			fmt.Fprintf(stdout, "✅ 构建完成（--only-cli --sync-build-info：只写 bin/zerg ＋ 就地前移 %s 的 build_time、同批重算 src_fp 全套；其余制品一个字节未动）\n",
				zgb.RelTo(root, filepath.Join(out, "build-info.json")))
			fmt.Fprintf(stdout, "   %-14s %d 字节\n", "zerg", sizeOf(coreOut("zerg")))
			return 0
		}
		fmt.Fprintln(stdout, "✅ 构建完成（--only-cli：只写 bin/zerg；其余制品与 build-info.json 一个字节未动）")
		fmt.Fprintf(stdout, "   %-14s %d 字节\n", "zerg", sizeOf(coreOut("zerg")))
		return 0
	}

	fmt.Fprintln(stdout, "→ 主控 zerg-core")
	if rc := coreBuild("core", coreOut("zerg-core"), "./cmd/zerg-core"); rc != 0 {
		return rc
	}
	fmt.Fprintln(stdout, "→ 子端 zerg-agent")
	if rc := coreBuild("core", coreOut("zerg-agent"), "./cmd/zerg-agent"); rc != 0 {
		return rc
	}
	fmt.Fprintln(stdout, "→ 兼容层 zerg-compat")
	if rc := coreBuild("core", coreOut("zerg-compat"), "./cmd/zerg-compat"); rc != 0 {
		return rc
	}

	// ── 只落 bin/ 的三件（zerg-agentd · cocoon-docs-service · zerg-wall）：--dist 一档整块不跑 ──
	if dist {
		fmt.Fprintf(stdout, "→ 跳过 zerg-agentd / cocoon-docs-service / zerg-wall（--dist：本档只写 %s，不写 bin/、不重签 bin/）\n", out)
	} else {
		fmt.Fprintln(stdout, "→ 守护进程 zerg-agentd（agent 模块，注入 agent 自己的 version 包）")
		if rc := goBuild(filepath.Join(root, "agent"),
			[]string{"-trimpath", "-buildvcs=false", "-tags", gotags, "-ldflags", agentLDFLAGS, "-o", filepath.Join(root, "bin", "zerg-agentd"), "./cmd/zerg-agentd"}); rc != 0 {
			return rc
		}
		printAgentdSwapHint(stdout)
		fmt.Fprintln(stdout, "→ 跨架构件 zerg-agentd-linux-amd64（linux/amd64）")
		if rc := goBuild(filepath.Join(root, "agent"),
			[]string{"-trimpath", "-buildvcs=false", "-tags", gotags, "-ldflags", agentLDFLAGS, "-o", filepath.Join(root, "bin", "zerg-agentd-linux-amd64"), "./cmd/zerg-agentd"},
			"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOTOOLCHAIN=local"); rc != 0 {
			return rc
		}
		fmt.Fprintln(stdout, "→ 跨架构件 zerg-agentd-darwin-amd64（darwin/amd64 · 实测可编、Rosetta 2 可跑）")
		if rc := goBuild(filepath.Join(root, "agent"),
			[]string{"-trimpath", "-buildvcs=false", "-tags", gotags, "-ldflags", agentLDFLAGS, "-o", filepath.Join(root, "bin", "zerg-agentd-darwin-amd64"), "./cmd/zerg-agentd"},
			"GOOS=darwin", "GOARCH=amd64", "CGO_ENABLED=0", "GOTOOLCHAIN=local"); rc != 0 {
			return rc
		}

		// 文档茧自带 Go 服务（**独立仓** `zerg-cocoon/文档/service`）：只构建不启动、只落 bin/、
		// 绝不交叉编译（非 darwin-arm64 直接跳过）；<container-repo>不在 / 无 go ⇒ 打印原因后跳过，**不阻断**。
		// ★ 2026-11-05（GAP-20261025-01 · 方案 A 补齐）：**茧件一律只在显式茧档编**。
		//   病根同 UI 那条：兄弟仓有在途改动时，它的编译错会把整仓 `make build` 拖成 rc=1
		//   —— 而它是**可选茧件**，不是本仓的构建前提。
		//   ① 默认档（--with-cocoons 未给）⇒ **跳过并出声**（✗ 静默：下一个人要分得清「没编」与「没装」）；
		//   ② 显式茧档 ⇒ 编不过时 rc 原样传出（fail-closed：要的是茧，缺了/坏了就是失败，✗ 降级成瘦件＝假绿）。
		//   决策抽成纯函数 `cocoonDocsPlan`（四档逐格由 cocoons_test.go 的 TestCocoonDocsPlan 钉住）。
		cocoonDir := filepath.Join(root, "..", "zerg-cocoon", "文档", "service")
		if buildSvc, why := cocoonDocsPlan(withCocoons, zgb.UnameOS(), zgb.UnameArch(), cocoonDir, lookPath("go")); !buildSvc {
			fmt.Fprintf(stdout, "→ 跳过 cocoon-docs-service（%s）\n", why)
		} else {
			fmt.Fprintln(stdout, "→ 文档茧自带服务 cocoon-docs-service（独立仓 · --with-cocoons 档）")
			if rc := goBuild(cocoonDir,
				[]string{"-trimpath", "-buildvcs=false", "-o", filepath.Join(root, "bin", "cocoon-docs-service"), "."}); rc != 0 {
				fmt.Fprintln(stderr, "   本趟是 --with-cocoons 档（茧必须编进去）⇒ 不降级：把兄弟仓修好再来")
				return rc
			}
		}

		// 茧壁 zerg-wall（批 2'.6）：**随卵分发**的沙箱外壳。委派 **Go 真身** `cmd/zerg-build`
		// （`build-wall.sh` 的 Go 化对等体 · 现编现跑 · 与 build-all.sh:426 同一块茧壁接线）。
		if hasCargo {
			fmt.Fprintln(stdout, "→ 茧壁 zerg-wall（随卵分发；不进 dist 制品矩阵）")
			wall := exec.Command("go", "run", "./cmd/zerg-build")
			wall.Dir = filepath.Join(root, "scripts", "build")
			wall.Env = baseEnv
			wall.Stdin, wall.Stdout, wall.Stderr = os.Stdin, stdout, stderr
			if rc := runRC(wall); rc != 0 {
				return rc
			}
		} else {
			fmt.Fprintln(stdout, "→ 跳过茧壁 zerg-wall（本机无 cargo）")
		}
	}

	// ── UI zerg-ui（cargo release）────────────────────────────────────────────────
	if buildUI {
		// ★ 2026-10-26（P0-5）：cargo 不在 PATH 时原先照样 exec.Command("cargo", ...) ⇒
		//   失败后走降级重试又失败，最后打出「不是跨仓依赖的问题，见上面编译器输出」，
		//   而上面根本没有编译输出（只有 exec 的 file not found）⇒ 查了很久才定位。
		//   现在先判在不在，直说缺什么、怎么补。
		if !hasCargo {
			fmt.Fprintln(stderr, "❌ UI 需要 cargo，但 PATH 里找不到（构建器自检 hasCargo=false）")
			fmt.Fprintf(stderr, "   当前 PATH=%s\n", os.Getenv("PATH"))
			fmt.Fprintln(stderr, "   ⇒ 装了 rust：export PATH=\"$HOME/.cargo/bin:$PATH\" 后重跑")
			fmt.Fprintln(stderr, "   ⇒ 或显式跳过 UI：make build ARGS='--no-ui'")
			return 2
		}
		// ★ 2026-10-26（P0-4）：仓外兄弟仓（`zerg-cocoon/示例虫茧` / `文档`）是 **path 依赖** ⇒
		//   **即便 optional 且 feature 没启用，Cargo 也要求路径存在**（实测：最小探针 cargo metadata
		//   报 `no matching package named ...`）。所以「改 default」与「--no-default-features 重试」都救不了。
		//   治法：兄弟仓不在盘时，把 ui/ **复制**到临时目录、在副本里删掉这两条依赖与 default feature 再编；
		//   工作树零改动（改仓内 manifest 会让制品身份变 +dirty）。兄弟仓都在盘时**原路一字不变**。
		uiSrcDir := filepath.Join(root, "ui")
		uiBuildDir := uiSrcDir
		uiEnv := baseEnv
		missing := cocoonSiblingsMissing(root)
		// ★ 2026-11-05（GAP-20261025-01 · 方案 A）：茧是**可选特性**（`cocoons` 档）⇒ 缺兄弟仓不再等于构建失败。
		//   ① 显式要茧（--with-cocoons）却缺仓 ⇒ **fail-closed**（要的是茧，缺了就是失败；✗ 降级成瘦件＝假绿）；
		//   ② 默认档（不要茧）缺仓 ⇒ 出声跳过 + 走瘦身副本摘掉 path 依赖
		//      （Cargo 即便 feature 未启用也**要解析** optional path 依赖 —— 实测缺路径时 `cargo metadata`
		//       报 `no matching package named ...`，所以「只改 default」救不了缺仓）。
		if withCocoons && len(missing) > 0 {
			fmt.Fprintf(stderr, "❌ --with-cocoons 要装虫茧，但仓外兄弟仓不在盘：%s\n", strings.Join(missing, "｜"))
			fmt.Fprintf(stderr, "   （找的是 %s/zerg-cocoon/<茧名>/Cargo.toml）\n", filepath.Dir(root))
			fmt.Fprintln(stderr, "   ⇒ 把兄弟仓装回后重跑；只编宿主 UI 就去掉 --with-cocoons（标准 make build 本就不含茧）")
			return 2
		}
		if len(missing) > 0 {
			bd, err := stageUISlimCopy(uiSrcDir)
			if err != nil {
				fmt.Fprintf(stderr, "❌ 缺仓外兄弟仓时准备 UI 构建副本失败：%v\n", err)
				return 1
			}
			defer os.RemoveAll(bd)
			uiBuildDir = bd
			// 复用原 target ⇒ 依赖不重编、产物仍落在 <root>/ui/target/release（下面的拷贝与重签逻辑不动）
			uiEnv = append(append([]string{}, baseEnv...), "CARGO_TARGET_DIR="+filepath.Join(uiSrcDir, "target"))
			fmt.Fprintf(stderr, "→ 已跳过可选特性 cocoons（原因：仓外兄弟仓不在盘：%s）\n", strings.Join(missing, "｜"))
			fmt.Fprintln(stderr, "   做法：复制 ui/ 到构建副本并摘掉两条 path 依赖与 cocoons 档（**工作树零改动**）；面板显示未装载形态")
		}
		fmt.Fprintln(stdout, "→ UI zerg-ui（cargo release）")
		uiArgs := []string{"build", "--release", "-p", "zerg-ui"}
		if public {
			uiArgs = append(uiArgs, "--no-default-features")
		}
		if withCocoons {
			uiArgs = append(uiArgs, "--features", "cocoons")
			fmt.Fprintln(stdout, "   ↳ 虫茧档：--features cocoons（示例虫茧｜文档）")
		}
		cmd := exec.Command("cargo", uiArgs...)
		cmd.Dir = uiBuildDir
		cmd.Env = uiEnv
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
		if rc := runRC(cmd); rc != 0 {
			// ★ 2026-11-05（GAP-20261025-01 · 方案 A）：**删掉「编不过就 --no-default-features 重试」**。
			//   茧已从 default 摘到显式 `cocoons` 档 ⇒ 默认档本就不编茧（用不上降级）；
			//   而 --with-cocoons 是「我要茧」的显式承诺 ⇒ 降级成功＝假绿（以为编了茧其实没编）。
			fmt.Fprintf(stderr, "❌ UI 构建失败（rc=%d）—— 见上方 cargo 报错\n", rc)
			if withCocoons {
				fmt.Fprintln(stderr, "   本趟是 --with-cocoons 档（茧必须编进去）⇒ 不降级重试：缺/坏哪一枚就修哪一枚")
			} else {
				fmt.Fprintln(stderr, "   本趟是默认档（不含茧）⇒ 编译图里没有仓外虫茧；报错若指向示例虫茧/文档，先核 ui/Cargo.toml 的 default 是否被改回含茧")
			}
			return rc
		}
		if err := zgb.CopyPreserve(filepath.Join(root, "ui", "target", "release", "zerg-ui"), coreOut("zerg-ui")); err != nil {
			fmt.Fprintf(stderr, "❌ 拷贝 UI 失败：%v\n", err)
			return 1
		}
	} else {
		// ★ 2026-11-05（GAP-20261025-01）：--no-ui 是合法档（改 Go 面 / 图坏了自举）⇒ **不报死**，
		//   但要出声说明「这一趟茧没编」，✗ 静默 —— 否则下一个人分不清「没编」与「编了没装」。
		fmt.Fprintln(stdout, "→ 跳过 UI（--no-ui）· 已跳过可选特性 cocoons（原因：本趟只编 Go 件）")
	}

	// ── 收尾批量重签（稳定身份 + 固定 identifier）──────────────────────────────────
	if signOn && hasCodesign {
		list := []string{coreOut("zerg"), coreOut("zerg-core"), coreOut("zerg-agent"), coreOut("zerg-compat"), coreOut("zerg-ui")}
		if !dist {
			list = append(list,
				filepath.Join(root, "bin", "zerg-agentd"),
				filepath.Join(root, "bin", "cocoon-docs-service"),
				filepath.Join(root, "bin", "zerg-wall"),
				filepath.Join(root, "bin", "zerg-agentd-linux-amd64"),
				filepath.Join(root, "bin", "zerg-agentd-darwin-amd64"))
		}
		r := sign.Resolve(signOn, tmpdir, logf)
		for _, b := range list {
			sign.One(r, b, logf)
		}
	}

	// ── 构建身份落盘（打包 / 升级器读它 —— 不靠二进制自报，因为交叉编译的 linux 件跑不起来）──
	// ★ 本件是**派生件 · 非身份真源**（设计 §5 `O-12` 取（乙）· 2026-09-24 待拍清单终版 条 4/5）：
	//	- 全量档的**聚合**生成物（`version` ＋ provenance：`commit` / `build_time` / `builder_host`），
	//	  供打包 / 升级器读「这批制品是谁产的」—— 它是**记录**，✗ 不是身份。
	//	- **只有全量档写它**：`--only-cli` / `--only-core` / `--only-compat` / `--only-agentd` 各档
	//	  在本行之前 `return`（逐字「其余制品与 build-info.json 一个字节未动」）⇒ 那四档不碰它。
	//	- ✗ **勿手改**（下次全量档会被覆写）；✗ **勿当身份真源** —— 身份真源 = **制品自身嵌入段**
	//	  （`-tags commit=…,build_time=…`；读法 `zerg version --build-info`）。
	// ★ `src_fp`（P4 · 2026-10-28）：全量档在写记录之前**现读制品输入面**逐件取 blob sha 作内容摘要。
	//   算不出 ⇒ **不写该键 + 明写告警**（门74 面B 据此回退 mtime，且输出必带「回退：制品无 src_fp」）。
	// ★ `src_fp_names_*`（P4b · 2026-10-29）：同一趟再落**清单件**（`build-info.src-fp-names.txt`）。
	//   算不出 / 写不出 ⇒ 只丢这两枚指针（`src_fp` 照写），告警明写「门74 将回退：记录无清单」。
	//   ★ 顺序：**先写清单、再写记录** —— 反序会出现「指针在、件不在」的悬空记录。
	fpDetail, srcFPErr := computeSrcFPDetail(root)
	srcFP, srcFPN := "", 0
	namesSHA, namesN := "", 0
	if srcFPErr != nil {
		fmt.Fprintf(stderr, "⚠️ src_fp 算不出（%v）⇒ build-info.json **不写** src_fp；门74 面B 将回退 mtime 并明写「回退：制品无 src_fp」\n", srcFPErr)
	} else {
		srcFP, srcFPN = fpDetail.FP, fpDetail.Files
		nsha, n, werr := writeSrcFPNames(filepath.Dir(coreOut("build-info.json")), fpDetail)
		if werr != nil {
			fmt.Fprintf(stderr, "⚠️ 输入面清单写不出（%v）⇒ build-info.json **不写** src_fp_names_*；门74 面B 将明写「回退：记录无清单」（只能比整串摘要 · 判树缺件与内容变化分不开）\n", werr)
		} else {
			namesSHA, namesN = nsha, n
		}
	}
	if err := writeBuildInfo(coreOut("build-info.json"), version, sha, buildTime, origin, srcFP, srcFPN, namesSHA, namesN); err != nil {
		fmt.Fprintf(stderr, "❌ 写 build-info.json 失败：%v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "   📝 build-info.json: version=%s commit=%s origin=%s\n", version, sha, originOrUnknownWord(origin))
	if srcFP != "" {
		fmt.Fprintf(stdout, "   📝 build-info.json: src_fp=%s（输入面 %d 件 · 内容指纹 · 门74 面B 比它不比 mtime）\n", srcFP, srcFPN)
	}
	if namesSHA != "" {
		fmt.Fprintf(stdout, "   📝 build-info.json: src_fp_names_sha256=%s（清单 %d 件 ⇒ %s · 门74 面B 按它逐件取判树的内容）\n",
			namesSHA, namesN, srcFPNamesFileName)
	}

	// ── GAP-20260927-311：全量收口四件互检（fail-closed）────────────────────────
	// 四件制品内嵌身份（`-tags` 嵌入段，`go version -m` 可读）逐件 == 本次 sha —— 不齐 ⇒ 非零退：
	// 说明某件是旧趟残留（coreBuild/签名中途失败续跑、手放件等），✗ 不许当一趟齐的制品交出去。
	for _, name := range []string{"zerg", "zerg-core", "zerg-agent", "zerg-compat"} {
		b := coreOut(name)
		cmd := exec.Command("go", "version", "-m", b)
		cmd.Dir, cmd.Env = root, baseEnv
		outb, err := cmd.Output()
		want := "-tags=commit=" + sha + ","
		if err != nil || !strings.Contains(string(outb), want) {
			fmt.Fprintf(stderr, "❌ 四件互检失败：%s 内嵌 Commit ≠ 本次 %s（或读不出嵌入段）⇒ 非零退\n", name, sha)
			return 1
		}
	}

	if dist {
		fmt.Fprintln(stdout, "→ 生成校验和（sha256）")
		if rc := writeChecksums(out, stdout, stderr); rc != 0 {
			return rc
		}
	}

	fmt.Fprintln(stdout, "✅ 构建完成")
	matches, _ := filepath.Glob(filepath.Join(out, "zerg-*"))
	sort.Strings(matches)
	for _, m := range matches {
		fmt.Fprintf(stdout, "   %-14s %d 字节\n", filepath.Base(m), sizeOf(m))
	}
	if !dist {
		cs := filepath.Join(root, "bin", "cocoon-docs-service")
		if zgb.FileExists(cs) {
			fmt.Fprintf(stdout, "   %-14s %d 字节（文档茧自带服务）\n", "cocoon-docs-service", sizeOf(cs))
		}
	}
	return 0
}

// ── 换件留档（`build-all.sh:186-248` 逐字同源）──────────────────────────────────
//
// history_drop_ok：留档落点必须落 `bin/_history/` 之下（产出面根里平铺 *.bak-* ⇒ 判红）。
func historyDropOK(rel string, stderr io.Writer) bool {
	if strings.HasPrefix(rel, "bin/_history/") {
		return true
	}
	fmt.Fprintf(stderr, "   ✗ 留档落点 %s 不在 bin/_history/ 之下（产出面根里平铺 *.bak-* ⇒ 判红）\n", rel)
	return false
}

// errPrevConcurrent：留档窗口内旧件被**另一进程**改写（不是写坏）⇒ 稍后重试即可。
// errPrevCorrupt：留档件落盘后回读与快照不符（真写坏）⇒ 必须拒换。
var (
	errPrevConcurrent = errors.New("留档窗口内旧件被另一进程改写")
	errPrevCorrupt    = errors.New("留档件回读与快照不符（真写坏）")
)

// 测试缝（生产恒 nil）：分别插在「首次读定」之后、「归档件写完待回读」之前。
var (
	prevSnapAfterFirstRead  func(path string)
	archiveBeforeReadbackFn func(path string)
)

// prevSnapshot：一次读定的旧件字节 + 读定那刻的元数据。留档回读的**唯一基准**。
type prevSnapshot struct {
	data []byte
	sha  string
	size int64
	mode os.FileMode
	mod  time.Time
}

func shaHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// snapPrevPiece 把旧件读成一份**稳定快照**（连读两遍逐字节同 ⇒ 才认）。
// 盘上件在窗口里被换 ⇒ errPrevConcurrent（并发写，非写坏）。
func snapPrevPiece(p string) (*prevSnapshot, error) {
	read := func() ([]byte, os.FileInfo, error) {
		f, err := os.Open(p)
		if err != nil {
			return nil, nil, err
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil {
			return nil, nil, err
		}
		b, err := io.ReadAll(f)
		if err != nil {
			return nil, nil, err
		}
		fi2, err := f.Stat()
		if err != nil {
			return nil, nil, err
		}
		if fi2.Size() != fi.Size() || !fi2.ModTime().Equal(fi.ModTime()) || int64(len(b)) != fi.Size() {
			return nil, nil, errPrevConcurrent // 读的窗口里盘上件在变 ⇒ 这遍字节不可当基准
		}
		return b, fi2, nil
	}
	b1, fi, err := read()
	if err != nil {
		return nil, err
	}
	if prevSnapAfterFirstRead != nil {
		prevSnapAfterFirstRead(p)
	}
	b2, _, err := read()
	if err != nil {
		return nil, err
	}
	h1 := shaHex(b1)
	if shaHex(b2) != h1 {
		return nil, errPrevConcurrent // 两遍读定不同 ⇒ 有进程正在写这枚件
	}
	return &prevSnapshot{data: b1, sha: h1, size: int64(len(b1)), mode: fi.Mode().Perm(), mod: fi.ModTime()}, nil
}

// writeArchiveFromSnap 由**快照字节**写出留档件（cp -p 语义：留权限/时间戳），
// 临时件 + 原子 rename ⇒ 绝不留半截留档。
func writeArchiveFromSnap(dst string, snap *prevSnapshot) error {
	f, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".tmp-zergbuild-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // rename 成功后已不存在，Remove 无副作用
	if _, err := f.Write(snap.data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, snap.mode); err != nil {
		return err
	}
	if err := os.Chtimes(tmp, snap.mod, snap.mod); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// archivePrevPiece 覆盖前留档旧件（**从不删任何留档**：只有 mkdir + 写新留档，没有 rm/mv/truncate 口）。
//
// ★ 基准 = **快照**，不是「再读一次盘上件」（2026-11-05 夜间误伤定案）：
// 旧口径先算 src sha、再 `cp -p` 盘上件、再拿两者比 ⇒ 中间窗口里另一路
// `make build`/`--only-cli` 的 `go build -o bin/zerg` 把 bin/zerg 换掉，就报
// 「留档回读 sha 与旧件不同」并拒换件 —— 合法重编被自己的防呆闸误伤（夜间多次重编必撞）。
// 新口径：旧件只读**一次**成快照（连读两遍对拍）⇒ 快照 sha 是唯一基准；留档件由快照字节写、
// 回读只与快照比 ⇒ 盘上件之后被谁换都不影响判据。真写坏（落盘 ≠ 快照）**照样拒换**。
func archivePrevPiece(root, b string, stdout, stderr io.Writer) error {
	if !zgb.FileExists(b) {
		return nil // 目标还没有件（首建）⇒ 无可留档
	}
	base := filepath.Base(b)
	hist := filepath.Join(root, "bin", "_history")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		fmt.Fprintf(stderr, "   ✗ 留档目录建不起来：%s ⇒ 拒换件\n", hist)
		return fmt.Errorf("留档目录建不起来 %s：%w", hist, err)
	}
	snap, err := snapPrevPiece(b)
	if err != nil {
		if errors.Is(err, errPrevConcurrent) {
			fmt.Fprintf(stderr, "   ✗ 留档快照读不稳：%s 在读取窗口里被改写（另一进程正在写 bin）⇒ 本次不换件\n", zgb.RelTo(root, b))
		} else {
			fmt.Fprintf(stderr, "   ✗ 留档前读不到旧件 %s：%v ⇒ 拒换件\n", zgb.RelTo(root, b), err)
		}
		return err
	}
	src := snap.sha
	hits, _ := filepath.Glob(filepath.Join(hist, base+".bak-*"))
	for _, hit := range hits {
		// 尺寸不同 ⇒ 字节必不同（sha 相等的前提），先 stat 挡掉，免得把 800+ 枚历史留档整枚重算
		// —— 这一步曾在 47MB×843 枚（≈34GB · 外置盘）上耗掉整分钟，把「留档」拖成构建的最慢一格。
		if fi, err := os.Stat(hit); err != nil || fi.IsDir() || fi.Size() != snap.size {
			continue
		}
		if _, hsha := zgb.SizeAndSHA(hit); hsha == src {
			fmt.Fprintf(stdout, "   🗄  留档跳过：%s 与已有留档 %s 逐字节相同（sha256 %s）—— 不重复留、不覆盖\n", base, filepath.Base(hit), src)
			return nil
		}
	}
	stamp := time.Now().Format("20060102-150405")
	newp := filepath.Join(hist, base+".bak-"+stamp)
	if _, err := os.Stat(newp); err == nil { // 同一秒内二次调用 ⇒ 追加 pid，绝不覆盖已有留档
		newp = newp + "." + strconv.Itoa(os.Getpid())
	}
	if !historyDropOK(zgb.RelTo(root, newp), stderr) {
		return fmt.Errorf("留档落点越界：%s", zgb.RelTo(root, newp))
	}
	if err := writeArchiveFromSnap(newp, snap); err != nil {
		fmt.Fprintf(stderr, "   ✗ 留档失败（写 %s）：%v ⇒ 拒换件\n", filepath.Base(newp), err)
		return fmt.Errorf("写留档件 %s：%w", zgb.RelTo(root, newp), err)
	}
	if archiveBeforeReadbackFn != nil {
		archiveBeforeReadbackFn(newp)
	}
	_, sha := zgb.SizeAndSHA(newp) // 回读判据只与**快照**比（不拿盘上旧件的现值比）
	if sha != snap.sha {
		fmt.Fprintf(stderr, "   ✗ 留档件回读 sha 与快照不同（%s ≠ 快照 %s）：%s ⇒ 拒换件（真写坏）\n", sha, snap.sha, filepath.Base(newp))
		return fmt.Errorf("%w：%s（回读 %s ≠ 快照 %s）", errPrevCorrupt, filepath.Base(newp), sha, snap.sha)
	}
	fmt.Fprintf(stdout, "   🗄  已留档旧件：bin/_history/%s（%d 字节 · sha256 %s）\n", filepath.Base(newp), snap.size, src)
	return nil
}

// reportArchiveFailure：两种留档失败**分开点名**（并发写 ≠ 写坏），都拒换件。
func reportArchiveFailure(root, target string, err error, stderr io.Writer) {
	rel := zgb.RelTo(root, target)
	if errors.Is(err, errPrevConcurrent) {
		fmt.Fprintf(stderr, "!! 另一进程正在写 %s（留档快照读不稳）⇒ 本次不换件，**稍后重试**即可（目标件一个字节未动 · 不是写坏）\n", rel)
		return
	}
	fmt.Fprintf(stderr, "!! 留档失败 ⇒ 拒换件（%s 尚未被覆盖，一个字节未动）：%v\n", rel, err)
}

// ── 读版本 / 代码 / 构建时间 ─────────────────────────────────────────────────
func readVersion(root string) string {
	b, err := os.ReadFile(filepath.Join(root, "core", "internal", "version", "version.go"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "const Version = ") {
			continue
		}
		start := strings.Index(line, "\"")
		end := strings.LastIndex(line, "\"")
		if start < 0 || end <= start {
			return ""
		}
		return line[start+1 : end]
	}
	return ""
}

// runLedgerRel：跑门台账 —— 「每跑一趟门就追加一行」的运行期落点，**不是制品输入**。
//
// 制品身份（`zerg version` 第三格）只认**源码面**：把它算成脏，会让每一趟门之后的
// 重编都产出一枚 `+dirty` 制品，而正式面（命令页身份行 `Q-211`）按规矩拒收脏树产物
// —— 即「跟踪一个跑门就变动的日志」= 制品结构性判不了绿（2026-10-09 实测：四页 drift
// 全「无」、源码面「自 X 起无改动」，唯一红格就是后缀 `+dirty`）。
const runLedgerRel = "scripts/gates/judge-run-ledger.jsonl"

func gitSha(root string, env []string) string {
	rev := exec.Command("git", "rev-parse", "--short", "HEAD")
	rev.Dir, rev.Env = root, env
	out, err := rev.Output()
	sha := strings.TrimSpace(string(out))
	if err != nil || sha == "" {
		return "unknown"
	}
	// ★ 排除 runLedgerRel：台账每跑一趟门就追加 ⇒ 若计入，制品永远带 `+dirty`（见上方注）。
	st := exec.Command("git", "status", "--porcelain", "--", ".", ":(exclude)"+runLedgerRel)
	st.Dir, st.Env = root, env
	if o, _ := st.Output(); len(strings.TrimSpace(string(o))) > 0 {
		sha += "+dirty"
	}
	return sha
}

// buildTimeNow：缺省 = 现时 UTC（与 `build-all.sh:140` 逐字同）；给了 SOURCE_DATE_EPOCH 则冻结
// （业界可复现口径 —— 未签名件可争取逐字节同；见设计稿 §四 订正）。
func buildTimeNow() string {
	if sde := os.Getenv("SOURCE_DATE_EPOCH"); sde != "" {
		if n, err := strconv.ParseInt(sde, 10, 64); err == nil {
			return time.Unix(n, 0).UTC().Format("2006-01-02T15:04:05Z")
		}
	}
	return time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

// originShortLen —— 源提交（`version.Origin`）的**规范长度**，也是「两侧逐字可比」的唯一前提。
//
// 病灶形状：trailer 里写的是 **40 位全 sha**（`publish/mirror-public.sh` 的 `GitOrigin-RevId`），
// 而 `rev-parse --short HEAD` 给 **7~8 位** —— 主控（私有树 ⇒ HEAD）与节点（镜像树 ⇒ trailer）
// 不归一化就必然比成 `mixed`（假红），而假红会把「同源」这件事又变成判不了。
// 12 位：git 常用的「够区分」长度，又短到能进日志/心跳体。
const originShortLen = 12

// gitOrigin —— 读**源提交**（同源判定可比键 · GAP-20261013-09；注入面 GAP-20261021-08）：
//
//	① HEAD 带 `GitOrigin-RevId` trailer（镜像/中继树逐笔都带）⇒ 取 trailer 值 = 私有图源提交；
//	② 不带（私有权威树）⇒ 取 HEAD 本身；
//	③ 不是 git 仓 / 读不出 ⇒ 空串 = **判不了**（✗ 回落成 sha：镜像 tip 冒充源提交就是假判决）。
//
// ★ 一律截成 originShortLen 位；✗ 不带 `+dirty` —— 脏是**内容**不同（Digest 那格答），源提交仍是
// 那一笔，带上它会把同源判成 `mixed`。★ 两侧（core / agent）都由本函数注入 ⇒ 同一形状。
func gitOrigin(root string, env []string) string {
	if v := gitOriginTrailer(root, env); v != "" {
		return originShort(v)
	}
	return originShort(gitHeadSHA(root, env))
}

// gitOriginTrailer 读 HEAD 的 `GitOrigin-RevId` trailer（读不到 / 无该 trailer ⇒ 空串）。
// 多行（同名 trailer 出现多次）⇒ 取**第一条非空**，与 `%(trailers:key=…)` 的取值序一致。
func gitOriginTrailer(root string, env []string) string {
	cmd := exec.Command("git", "log", "-1", "--format=%(trailers:key=GitOrigin-RevId,valueonly)", "HEAD")
	cmd.Dir, cmd.Env = root, env
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if v := strings.TrimSpace(line); v != "" {
			return v
		}
	}
	return ""
}

// gitHeadSHA 取 HEAD 的**定长短** sha（`--short=12`；不是默认的 7~8）—— 与 trailer 那侧同长。
func gitHeadSHA(root string, env []string) string {
	cmd := exec.Command("git", "rev-parse", "--short="+strconv.Itoa(originShortLen), "HEAD")
	cmd.Dir, cmd.Env = root, env
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// originShort 把源提交截成 originShortLen 位（短于该长度 ⇒ 原样；空 ⇒ 空 = 判不了）。
func originShort(v string) string {
	v = strings.TrimSpace(v)
	if len(v) <= originShortLen {
		return v
	}
	return v[:originShortLen]
}

// withOriginFlag 把 `-X <pkg>.Origin=<值>` 接到一串 ldflags 后面。
// 值为空 ⇒ **一个字节也不接**（未注入 = 空串 = 判不了；不写一处看着像「配了」的 `Origin=`）。
func withOriginFlag(flags, pkgPath, origin string) string {
	if origin == "" {
		return flags
	}
	return flags + " -X " + pkgPath + ".Origin=" + origin
}

// originOrUnknownWord 人面词：空 ⇒ `unknown`（机器面仍写空串/省略，见 buildInfo.Origin）。
func originOrUnknownWord(origin string) string {
	if origin == "" {
		return "unknown"
	}
	return origin
}

func writeBuildInfo(path, version, sha, buildTime, origin, srcFP string, srcFPFiles int, namesSHA string, namesFiles int) error {
	b, err := json.MarshalIndent(buildInfo{
		Version: version, Commit: sha, BuildTime: buildTime, Origin: origin,
		BuilderHost: zgb.UnameOS() + "/" + zgb.UnameArch(),
		SrcFP:       srcFP, SrcFPFiles: srcFPFiles,
		SrcFPNamesSHA256: namesSHA, SrcFPNamesFiles: namesFiles,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func writeChecksums(out string, stdout, stderr io.Writer) int {
	matches, _ := filepath.Glob(filepath.Join(out, "zerg-*"))
	sort.Strings(matches)
	var sb strings.Builder
	for _, m := range matches {
		_, sha := zgb.SizeAndSHA(m)
		line := fmt.Sprintf("%s  %s\n", sha, filepath.Base(m))
		sb.WriteString(line)
		fmt.Fprintf(stdout, "   %s", line)
	}
	if err := os.WriteFile(filepath.Join(out, "checksums.txt"), []byte(sb.String()), 0o644); err != nil {
		fmt.Fprintf(stderr, "❌ 写 checksums.txt 失败：%v\n", err)
		return 1
	}
	return 0
}

// ── 小工具 ───────────────────────────────────────────────────────────────────
func runRC(cmd *exec.Cmd) int {
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return 1
	}
	return 0
}

func sizeOf(p string) int64 {
	fi, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return fi.Size()
}

// cocoonSiblingsMissing —— 逐枚列出**不在盘**的仓外虫茧（示例虫茧 / 文档）；空 = 两枚都在。
// ★ 构建器据此出声（默认档跳过）或 fail-closed（--with-cocoons 档点名缺哪枚），✗ 不再只说「缺」。
func cocoonSiblingsMissing(root string) []string {
	parent := filepath.Dir(root)
	var missing []string
	for _, rel := range []string{"示例虫茧", "文档"} {
		if _, err := os.Stat(filepath.Join(parent, "zerg-cocoon", rel, "Cargo.toml")); err != nil {
			missing = append(missing, rel)
		}
	}
	return missing
}

// cocoonSiblingsPresent —— 两个仓外兄弟仓（示例虫茧 / 文档）是否都在盘（各要有 Cargo.toml）。
func cocoonSiblingsPresent(root string) bool { return len(cocoonSiblingsMissing(root)) == 0 }

// stageUISlimCopy —— 把 ui/ 复制到临时目录，并在副本 manifest 里删去两条仓外 path 依赖与其 feature。
// ★ 只复制源码面（跳过 target/ 与 .git/）：target 由 CARGO_TARGET_DIR 复用原目录，避免依赖重编。
func stageUISlimCopy(uiDir string) (string, error) {
	dst, err := os.MkdirTemp("", "zerg-ui-slim-")
	if err != nil {
		return "", err
	}
	err = filepath.Walk(uiDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(uiDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if info.IsDir() {
			if info.Name() == "target" || info.Name() == ".git" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, info.Mode())
	})
	if err != nil {
		os.RemoveAll(dst)
		return "", err
	}
	mt := filepath.Join(dst, "Cargo.toml")
	b, err := os.ReadFile(mt)
	if err != nil {
		os.RemoveAll(dst)
		return "", err
	}
	if werr := os.WriteFile(mt, []byte(uiSlimManifest(string(b))), 0o644); werr != nil {
		os.RemoveAll(dst)
		return "", werr
	}
	return dst, nil
}

// uiSlimManifest —— 删去两条仓外 path 依赖、它们的 feature 定义、`cocoons` 汇总档，并把 default 收成空。
func uiSlimManifest(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "zerg-roundtable") && strings.Contains(t, "path ="):
			continue
		case strings.HasPrefix(t, "zerg-cocoon-docs") && strings.Contains(t, "path ="):
			continue
		case strings.HasPrefix(t, "zerg-roundtable") && strings.Contains(t, "dep:zerg-roundtable"):
			continue
		case strings.HasPrefix(t, "zerg-cocoon-docs") && strings.Contains(t, "dep:zerg-cocoon-docs"):
			continue
		case strings.HasPrefix(t, "cocoons ="):
			// ★ 缺仓副本里必须连汇总档一起摘：留着它 cargo 会报
			//   「feature `cocoons` includes `zerg-roundtable` which is neither a dependency nor another feature」。
			continue
		case strings.HasPrefix(t, "default =") && strings.Contains(t, "zerg-roundtable"):
			out = append(out, "default = []")
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func lookPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// cocoonDocsPlan 决定「文档茧自带服务」这趟编不编（纯函数 · 四档逐格由 TestCocoonDocsPlan 钉住）。
// 返回 (编?, 出声短语)。跳过时短语**必非空** —— 跳过必须出声（✗ 静默：下一个人要分得清
// 「没编」与「编了没装」）。显式茧档下真去编而编不过 ⇒ 调用方 fail-closed（本函数只管「编不编」）。
// 口径（缺口 GAP-20261025-01）：茧件**只在显式茧档**编 —— 默认档即便兄弟仓完好也不编，
// 因为它不是本仓的构建前提；兄弟仓有在途改动时它的编译错会拖死整仓 `make build`。
func cocoonDocsPlan(withCocoons bool, osName, arch, dir string, hasGo bool) (bool, string) {
	switch {
	case !withCocoons:
		return false, "本趟是默认档，不含茧 · 要它用 `make build-full` / `--with-cocoons`"
	case osName != "Darwin" || arch != "arm64":
		return false, "非 darwin-arm64 本机 · 茧件绝不交叉编译"
	case !zgb.DirExists(dir):
		return false, "<container-repo>不在：" + dir
	case !hasGo:
		return false, "PATH 里没有 go"
	}
	return true, ""
}

// printAgentdSwapHint —— 换件面提示（2026-11-06）。
// 换完 bin/zerg-agentd，**活进程仍是旧件**：本档只落盘、不替你重启（「换件必须重启 agentd」这条不变）。
// 重启期的引擎不再静默丢失：agentd 退出前把在跑引擎（model id ＋ 端口 ＋ 真 argv）记进
// engine-resume.json，新进程 Ready 后自动重新驻留；续驻不成会明写 `zerg model start <id>`。
// 判据一律看命令面：`zerg agent engines <机器名>`（不是本行的成功字样）。
func printAgentdSwapHint(stdout io.Writer) {
	fmt.Fprintln(stdout, "→ 换件已落盘；活进程仍是旧件 ⇒ 重启托管才生效（本档不替你重启）")
	fmt.Fprintln(stdout, "   launchctl kickstart -k gui/$(id -u)/com.zerg.agent-<机器名>   # 例：机名 node-a ⇒ com.zerg.agent-node-a")
	fmt.Fprintln(stdout, "   重启前在跑的引擎会被记下并在新进程里自动续驻；续驻不成的行会明写「已卸载：<id>，请跑 zerg model start <id>」")
	fmt.Fprintln(stdout, "   判据：zerg agent engines <机器名>（重启前后对一眼，不是看本行的成功字样）")
}
