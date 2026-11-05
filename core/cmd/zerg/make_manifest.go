// make_manifest.go —— 清单生成件 `scripts/evals/make-manifest.py`（187 行）的 **Go 真搬**。
//
// 为什么有这件（M2 · AlltoGo · 第一批 · 粒 2）：
//
//	本件是「构建/发布门」唯一真源件之一 —— `zerg build release`（`pack_release.go`）两个档
//	（manifest-only / 组装档）都委派它；`check-manifest-freshness` 一族消费它写出的 manifest.json。
//	它是 49 个 py 里少数**零第三方库 · 零联网 · 零兄弟 py 依赖 · 纯确定性**的一件
//	（唯一随时间变的字段 = `generated_at` 墙钟秒 —— 消费侧本来就不把它算进内容指纹）。
//
// 口径差（逐一声明）：
//
//	① `generated_at`：py 用 `datetime.now(timezone.utc)`，本件用 `time.Now().UTC()` —— 同一秒内
//	   起跑两态 ⇒ 逐字同；跨秒 ⇒ 仅该字段不同（非行为差 · 见 `manifest_sha256` 的口径：易变字段不进指纹）。
//	② 制品名不足四段（`zerg-x`）：py 在 `parts[3]` 抛 IndexError（裸回溯 rc=1）；本件 rc=1 ＋ 具名一行
//	   （stderr 面声明不同 —— 解释器帧不可逐字复刻）。
//	③ `_cmd`/`_git` 起不来：两态一律「如实缺席空串」（同一口径）。
//	④ **参数个数不对（argv ≠ 4 段）的退码**：py 打印 `__doc__` 后退 `64`（Python `EX_USAGE` 惯例）。
//	   `64` 在命令面退码表**之外**，且越出占号纪律的自留区 `3–63` ⇒ 它一旦经 `pack_release.go` 的
//	   `return rc` 冒到命令面，调用方拿到的是表里没有的号。本件为此**退 `exitUsage`（`2` · 主表
//	   「用法错」）**，stdout（用法文档）与 stderr 逐字同 py —— **只有退码这一格不同**，且由
//	   `TestMakeManifestArgcParity` 显式钉住（不许它悄悄漂回 64，也不许 py 那边悄悄改）。
//
// 入口：`makeManifestMain(stdout, stderr, argv)` · argv = **旗标段**（不含脚本名 · 与 inproc 口径一致）。
// py 原件保留在盘（并行期 · ✗ 不删）。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// makeManifestMain —— 入口（本地档由 env `ZERG_MANIFEST_LOCAL=1` 决定 · 与 py 同源）。
func makeManifestMain(stdout, stderr io.Writer, argv []string) int {
	return makeManifestRun(repoRoot(), stdout, stderr, argv, os.Getenv("ZERG_MANIFEST_LOCAL") == "1")
}

// makeManifestExpected —— 发布契约矩阵（逐字照抄 py 的 EXPECTED）。
var makeManifestExpected = []string{
	"zerg-core-darwin-arm64",
	"zerg-agent-darwin-arm64",
	"zerg-ui-darwin-arm64",
	"zerg-core-linux-amd64",
	"zerg-agent-linux-amd64",
	"zerg-wall-darwin-arm64",
	"zerg-wall-linux-amd64",
	"zerg-cli-darwin-arm64",
	"zerg-cli-linux-amd64",
}

// makeManifestCIOnly —— CI-only 件（本机档 = EXPECTED − CI_ONLY）。
var makeManifestCIOnly = []string{"zerg-wall-linux-amd64"}

// mmToolchain / mmArtifact / mmManifest —— 键序 = py dict 插入序（json 靠结构体字段序）。
type mmToolchain struct {
	Go    string `json:"go"`
	Rustc string `json:"rustc"`
}

type mmArtifact struct {
	Name      string `json:"name"`
	Component string `json:"component"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Size      int64  `json:"size"`
	Sha256    string `json:"sha256"`
}

type mmManifest struct {
	Schema         int          `json:"schema"`
	Version        string       `json:"version"`
	Tag            string       `json:"tag"`
	Commit         string       `json:"commit"`
	BuildTime      string       `json:"build_time"`
	ManifestSha256 string       `json:"manifest_sha256"`
	GeneratedAt    string       `json:"generated_at"`
	SourceSha      string       `json:"source_sha"`
	SourceShaShort string       `json:"source_sha_short"`
	Dirty          bool         `json:"dirty"`
	Toolchain      mmToolchain  `json:"toolchain"`
	Host           string       `json:"host"`
	Artifacts      []mmArtifact `json:"artifacts"`
}

// mmGit —— py `_git`：仓内只读 git；任何失败 ⇒ 空串（如实缺席）。
func mmGit(root string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// mmCmd —— py `_cmd`：跑一条只读命令取指纹；失败/缺失 ⇒ 空串。
func mmCmd(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// mmSet —— 把切片收成集合。
func mmSet(names []string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// mmJSONBytes —— `json.dump(..., ensure_ascii=False, indent=2)`：不转义 HTML、不追加尾换行。
func mmJSONBytes(v any) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(strings.TrimSuffix(b.String(), "\n")), nil
}

// makeManifestRun —— 真身（与 py `main()` 同序同文）。
func makeManifestRun(root string, stdout, stderr io.Writer, argv []string, localMode bool) int {
	if len(argv) != 4 {
		fmt.Fprint(stdout, makeManifestDoc+"\n")
		return exitUsage // 口径差 ④：py 退 64（EX_USAGE 惯例 · 不在命令面退码表里）⇒ 归主表「用法错」2
	}
	d, version, commit, buildTime := argv[0], argv[1], argv[2], argv[3]
	if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
		fmt.Fprintf(stdout, "❌ 不是目录: %s\n", d)
		return 1
	}

	// ① 扫目录（zerg- 开头 · 排除 .sha256 · 只算普通文件）。
	ents, err := os.ReadDir(d)
	if err != nil {
		fmt.Fprintf(stdout, "❌ 不是目录: %s\n", d)
		return 1
	}
	var found []string
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, "zerg-") || strings.HasSuffix(n, ".sha256") || e.IsDir() {
			continue
		}
		if fi, err := os.Stat(filepath.Join(d, n)); err != nil || fi.IsDir() {
			continue
		}
		found = append(found, n)
	}
	sort.Strings(found)

	// ② 两档口径自检：CI_ONLY ⊆ EXPECTED（漂了 ⇒ 拒出清单）。
	expSet := mmSet(makeManifestExpected)
	var drift []string
	for _, n := range makeManifestCIOnly {
		if !expSet[n] {
			drift = append(drift, n)
		}
	}
	sort.Strings(drift)
	if len(drift) > 0 {
		fmt.Fprintf(stdout, "❌ CI_ONLY 里有一件不在 EXPECTED 里：%s ⇒ 两档口径漂了（不给结论）\n", strings.Join(drift, " · "))
		return 2
	}
	if localMode {
		for _, n := range makeManifestCIOnly {
			delete(expSet, n)
		}
	}

	// ③ 逐件相合（多一件少一件都拒）。
	foundSet := mmSet(found)
	var missing, extra []string
	for n := range expSet {
		if !foundSet[n] {
			missing = append(missing, n)
		}
	}
	for n := range foundSet {
		if !expSet[n] {
			extra = append(extra, n)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		fmt.Fprintf(stdout, "❌ 制品矩阵与契约不符——拒绝生成清单\n")
		for _, m := range missing {
			fmt.Fprintf(stdout, "  缺少: %s\n", m)
		}
		for _, e := range extra {
			fmt.Fprintf(stdout, "  多余: %s（契约里有吗？改脚本要同步改本文件的 EXPECTED）\n", e)
		}
		return 1
	}

	// ④ 逐件 sha256 + 体积（组件名 = 前两段 · 与 py 的 parts[0]+"-"+parts[1] 同）。
	arts := make([]mmArtifact, 0, len(found))
	for _, name := range found {
		p := filepath.Join(d, name)
		parts := strings.Split(name, "-")
		if len(parts) < 4 {
			fmt.Fprintf(stderr, "IndexError: list index out of range（制品名不足四段：%s）\n", name)
			return 1
		}
		data, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		sum := sha256.Sum256(data)
		fi, _ := os.Stat(p)
		arts = append(arts, mmArtifact{
			Name:      name,
			Component: parts[0] + "-" + parts[1],
			OS:        parts[2],
			Arch:      parts[3],
			Size:      fi.Size(),
			Sha256:    hex.EncodeToString(sum[:]),
		})
	}

	// ⑤ 整包内容指纹：按 name 字典序 · `name\tsize\tsha256\n` 三段。
	fp := sha256.New()
	for _, a := range arts {
		fmt.Fprintf(fp, "%s\t%d\t%s\n", a.Name, a.Size, a.Sha256)
	}
	manifestSha := hex.EncodeToString(fp.Sum(nil))

	// ⑥ 落档。
	m := mmManifest{
		Schema:         1,
		Version:        version,
		Tag:            "v" + version,
		Commit:         commit,
		BuildTime:      buildTime,
		ManifestSha256: manifestSha,
		GeneratedAt:    time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		SourceSha:      mmGit(root, "rev-parse", "HEAD"),
		SourceShaShort: mmGit(root, "rev-parse", "--short", "HEAD"),
		Dirty: mmGit(root, "status", "--porcelain", "--", ".",
			":(exclude)scripts/gates/judge-run-ledger.jsonl") != "",
		Toolchain: mmToolchain{Go: mmCmd("go", "version"), Rustc: mmCmd("rustc", "-V")},
		Host:      mmCmd("uname", "-sm"),
		Artifacts: arts,
	}
	data, err := mmJSONBytes(m)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(d, "manifest.json"), data, 0o644); err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	mode := "严格（EXPECTED）"
	if localMode {
		mode = "本机（EXPECTED−CI_ONLY）"
	}
	fmt.Fprintf(stdout, "   📝 manifest.json: %d 件（版本 %s · 代码 %s · 档=%s）\n", len(arts), version, commit, mode)
	return 0
}

const makeManifestDoc = `make-manifest.py — 生成发布清单 manifest.json（2026-09-11，自动升级模块 P0-b/c）

**本地打包（scripts/build/pack-release.sh）与 CI（.github/workflows/release-agent.yml）共用这一份**，
避免"两个地方各写一份清单生成逻辑、慢慢长歪"——升级器读到的清单必须永远同形。

用法：
    python3 scripts/evals/make-manifest.py <制品目录> <版本> <commit> <build_time>

行为：
    · 扫描目录里的 zerg-<组件>-<os>-<arch>（跳过 .sha256 / manifest.json / checksums.txt）
    · 逐件算 sha256 与体积，写 <目录>/manifest.json
    · 断言：组件×平台矩阵必须与**该档的期望集**完全一致——多一件少一件都**拒绝出清单**
      （宁可让发布失败，也不能发出升级器读不懂的清单）
    · 两档（2026-09-21 修 G1）：
        严格档（默认 · CI/发布）  期望集 = EXPECTED（9 件 · 发布契约）
        本机档（ZERG_MANIFEST_LOCAL=1）期望集 = EXPECTED − CI_ONLY（8 件 · 差集**显式声明**，不是现推）
      详见文件下方 EXPECTED / CI_ONLY 处的口径注释。
`
