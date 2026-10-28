// check_artifact_source_parity_srcfp.go —— 门74 面B 的**内容指纹**取数面（P4 · `src_fp` · 2026-10-28）。
//
// 病根（现读坐实 · 设计稿 §177.2 第 1 条）：面B 原来拿「制品建构时刻 ⟷ 输入面磁盘 mtime」判落后，
// 而 **mtime 只是「输入面变没变」的近似信号**，跨树就不成立 —— 34 号提交闸把索引物化到
// `<仓外同级>/.zerg-gate-idx-*`（`family_repo_commit.go::materializeIndex`），物化树里**每件 mtime
// 都是物化时刻** ⇒ 旧面B 在物化树下**永远**判「落后」（实测假红：`shared/resources/*` / `core/monitor.go`
// 报「源码 07:26 > 制品 06:27」，而这些件 git 干净、磁盘 mtime 是昨天）。普通模式（工作树）实测是绿的。
//
// 修法（§123 拍定的 P4 指纹分层）：构建侧把**建构那一刻输入面**的逐件 blob sha 摘要写进
// `bin/build-info.json`（键 `src_fp`），门74 面B 改成**逐字比内容指纹**：
//
//	build-info 有 `src_fp` ⇒ `现算 src_fp == 记录 src_fp` 即「制品已包含现读输入面」（**不看 mtime**）；
//	build-info **无** `src_fp`（旧制品）⇒ 回退 mtime，并在输出里**明写「回退：制品无 src_fp」**（✗ 不许静默）。
//
// ★ 判据强度只换信号、不放宽：内容比对比 mtime 更严（mtime 相等而内容不同、mtime 全新而内容相同，两种都判对）。
//
// 指纹口径（两侧**逐字节同构** · 构建侧 `scripts/build/cmd/zerg-build-all/src_fp.go` 是同一算法的另一份实现）：
//
//	输入面 = 门74 现用的那张清单（`core` / `shared` 下非 `*_test.go` 的 `*.go` + `go.mod`/`go.sum`
//	         + 源码嵌入口径点到的资产），逐件取 `git hash-object` 的 blob sha；
//	条目 = `<相对仓根的 posix 路径>` + NUL + `<blob sha>`，按条目**字节序**排序，`\n` 连接（无尾换行）；
//	`src_fp` = `sha256:` + 该串的 sha256 十六进制小写。
//
// ★ 为什么两侧各写一份实现：`scripts/build` 是独立 module（决-06：✗ 不 import core / shared ⇒ 鸡生蛋深度 1），
//
//	拿不到本包的遍历器。⇒ 两份实现的**逐字一致**由「正控」自证：`make build` 之后在同树现算 fp 与
//	构建侧写下的 `src_fp` 逐字相等（不一致 ⇒ 面B 判红，正是负控一那一格）。
//
// ★ 本件只提供取数原语，判据落点仍在 `aspJudge`（面B），面A/面C 一格未动。
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// build-info.json 里的两枚键（构建侧同名字段见 `scripts/build/cmd/zerg-build-all/main.go`）。
const aspSrcFPKey = "src_fp"
const aspSrcFPFilesKey = "src_fp_files"

// aspSrcFPPrefix —— 指纹串前缀（与裸 sha256 十六进制区分，防「拿别处的哈希来凑」）。
const aspSrcFPPrefix = "sha256:"

// aspNoFPFallback —— 回退说明的**逐字**前缀（要求③：输出里必须出现这一串，✗ 不许静默回退）。
const aspNoFPFallback = "回退：制品无 src_fp"

// aspSrcFingerprint 对输入面逐件取 blob sha ⇒ 摘要串。
// 返回 (指纹, 件数, 错误)；错误 ⇒ 调用方按「算不出 ⇒ 回退 mtime + 明写原因」处置（✗ 静默）。
func aspSrcFingerprint(root string, face []aspFileMT) (string, int, error) {
	if len(face) == 0 {
		return "", 0, fmt.Errorf("输入面空转（0 件）")
	}
	rels := make([]string, 0, len(face))
	for _, fm := range face {
		rels = append(rels, aspPyRelpath("", fm.path, root))
	}
	sort.Strings(rels)
	for i := 1; i < len(rels); i++ { // 去重（输入面本来就 uniq；防御性，保持与件数一致）
		if rels[i] == rels[i-1] {
			return "", 0, fmt.Errorf("输入面路径重复：%s", rels[i])
		}
	}
	blobs, err := aspBlobSHAs(root, rels)
	if err != nil {
		return "", 0, err
	}
	items := make([]string, len(rels))
	for i := range rels {
		items[i] = rels[i] + "\x00" + blobs[i]
	}
	sort.Strings(items)
	sum := sha256.Sum256([]byte(strings.Join(items, "\n")))
	return aspSrcFPPrefix + hex.EncodeToString(sum[:]), len(items), nil
}

// aspBlobSHAs 逐件取 `git hash-object` 的 blob sha（一次 `--stdin-paths` 批量 ⇒ 输入面 900+ 件不逐个起进程）。
//
// ★ 返回顺序与 rels 逐位对应（`--stdin-paths` 按输入行序逐行回一行）。
// ★ 路径含换行 ⇒ 退回逐件调用（批量形态按行切，含换行的路径会被拆成两条 ⇒ 静默错位）。
func aspBlobSHAs(root string, rels []string) ([]string, error) {
	for _, r := range rels {
		if strings.ContainsAny(r, "\r\n") {
			return aspBlobSHAsOneByOne(root, rels)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), aspGitTimeout*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", root, "hash-object", "--stdin-paths")
	cmd.Stdin = strings.NewReader(strings.Join(rels, "\n") + "\n")
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git hash-object 失败：%v（%s）", err, aspPyStrip(se.String()))
	}
	out := so.String()
	out = strings.TrimSuffix(out, "\n")
	if out == "" {
		return make([]string, len(rels)), nil
	}
	lines := strings.Split(out, "\n")
	if len(lines) != len(rels) {
		return nil, fmt.Errorf("git hash-object 回 %d 行 ≠ 输入 %d 件（批量形态不可信 ⇒ 不拿错位的 sha 当指纹）",
			len(lines), len(rels))
	}
	return lines, nil
}

// aspBlobSHAsOneByOne —— 含换行路径的退路（一进程一件）。
func aspBlobSHAsOneByOne(root string, rels []string) ([]string, error) {
	out := make([]string, 0, len(rels))
	for _, r := range rels {
		ctx, cancel := context.WithTimeout(context.Background(), aspGitTimeout*time.Second)
		cmd := exec.CommandContext(ctx, "git", "-C", root, "hash-object", "--", r)
		var so, se bytes.Buffer
		cmd.Stdout, cmd.Stderr = &so, &se
		err := cmd.Run()
		cancel()
		if err != nil {
			return nil, fmt.Errorf("git hash-object %q 失败：%v（%s）", r, err, aspPyStrip(se.String()))
		}
		out = append(out, aspPyStrip(so.String()))
	}
	return out, nil
}

// aspRecordSrcFP 读 `<root>/bin/build-info.json` 的 `src_fp` / `src_fp_files`（只读）。
// 返回 (指纹, 件数, 记录件路径, 记录 build_time, 错误)；指纹空串 = 记录里没有该键（旧制品）。
//
// ★ 为什么要回 `build_time`：`src_fp` 只对**它那一趟全量档产出的制品**有效。件与记录不同代时
//
//	（`--only-cli` 只换件 / 有人把别的件喂进来）拿这份指纹去比 = 拿**别人的**指纹判**这件** ⇒
//	又是一枚假红（正是本修要治的那一类）。⇒ 判据侧见 `aspJudge` 的「记录与制品非同代」分格：
//	那时**不用**内容面，回退时点面并明写原因（与面D 混代判据的分工：面D 管「件/记录是不是一趟」，
//	面B 只管「制品含不含现读输入面」）。
func aspRecordSrcFP(root string) (string, int, string, string, error) {
	p := aspPyJoin(root, "bin", "build-info.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return "", 0, p, "", err
	}
	var rec struct {
		SrcFP      string `json:"src_fp"`
		SrcFPFiles int    `json:"src_fp_files"`
		BuildTime  string `json:"build_time"`
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return "", 0, p, "", fmt.Errorf("build-info.json 解不动：%v", err)
	}
	return aspPyStrip(rec.SrcFP), rec.SrcFPFiles, p, aspPyStrip(rec.BuildTime), nil
}

// aspWriteSrcFPRecord —— **自检专用**：在夹具里造一枚 `bin/build-info.json`（`src_fp` = 该夹具**当下**
// 现算值）。withFP=false ⇒ 造一枚**旧制品**的记录（无 `src_fp` 键）⇒ 钉「回退 mtime 且明写回退」那一格。
// ★ 真构建侧写这枚记录的是 `scripts/build/cmd/zerg-build-all`（`writeBuildInfo`）；本函数只服务自检，
// ✗ 不参与判据（判据只读盘上的记录，✗ 不接受"自己造一个对的记录"来放行）。
func aspWriteSrcFPRecord(root, buildISO string, withFP bool) (string, string) {
	p := aspPyJoin(root, "bin", "build-info.json")
	_ = os.MkdirAll(aspPyJoin(root, "bin"), 0o755)
	fp, n := "", 0
	if withFP {
		if face, _, _, _ := aspCollectInputFace(root); len(face) > 0 {
			if got, gotN, err := aspSrcFingerprint(root, face); err == nil {
				fp, n = got, gotN
			}
		}
	}
	body := "{\n  \"version\": \"2.5.12\",\n  \"commit\": \"test\",\n  \"build_time\": \"" + buildISO + "\",\n"
	if fp != "" {
		body += "  \"src_fp\": \"" + fp + "\",\n  \"src_fp_files\": " + strconv.Itoa(n) + ",\n"
	}
	body += "  \"builder_host\": \"test\"\n}\n"
	_ = os.WriteFile(p, []byte(body), 0o644)
	return p, fp
}
