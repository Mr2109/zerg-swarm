package main

// egg_v3_pack.go —— 蛋格式 v3：**单个 EROFS 镜像直挂**（设计稿 `设计稿-蛋格式-v3-EROFS.md` · T1）。
//
// 与 v2 的差别（一句话）：v2 是「段表 + 逐段偏移」，孵化时要**展开**成一棵树；
// v3 是「一个 EROFS 镜像 + 一个 1MiB 对齐的偏移」，孵化时内核直接 `mount -t erofs -o
// ro,directio,fsoffset=<off>` 挂成目录 —— 零展开、零拷贝。
//
// 文件布局（写死，可机检）：
//
//	[0,32)          固定前缀：magic(4)="ZEGG" ver(u32le)=3 align(u64le) index_len(u64le) 补零到 32
//	[32, 32+n)      索引 JSON（layout/fsOff/payload 摘要 + 条目表，便于 info/verify 不挂载也能看）
//	[32+n, fsOff)   补零
//	[fsOff, …]      EROFS 镜像本体（**不压缩**；§14 拍板）
//
// 三条硬约束（都来自实测，不许改）：
//  1. fsOff 必须 **≥1MiB 且 2 的幂**（fsoffset 的 1MiB 对齐要求，§16）；
//  2. 挂载必须带 `directio`（否则 page cache 翻倍：512MB 实测 1024MB vs 514MB，§17.1）；
//  3. 引擎段必须是 `engine/<平台键>/…`（闭集 `darwin-arm64|linux-amd64|linux-amd64-rocm`），
//     老布局 `engine/bin/…` 只作读端兼容，**打包时拒**（§18）。

import (
	"crypto/sha256"
	"encoding/binary"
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

const (
	zegV3Version  = 3
	zegV3MinAlign = int64(1) << 20 // 1 MiB
	zegV3Layout   = "erofs-v3"
)

// zegV3IndexJSON —— v3 索引。字段只增不改；读端按 `layout` 分辨 v2/v3。
type zegV3IndexJSON struct {
	Magic         string         `json:"magic"`
	Version       int            `json:"version"`
	Align         int64          `json:"align"`
	Layout        string         `json:"layout"`
	FsOff         int64          `json:"fsoffset"`
	PayloadSize   int64          `json:"payload_size"`
	PayloadSHA256 string         `json:"payload_sha256"`
	Compression   string         `json:"compression"`
	Tool          zegToolJSON    `json:"tool"`
	CreatedAt     string         `json:"created_at"`
	Entries       []zegEntryJSON `json:"entries"`
	CtxMax        int            `json:"ctx_max,omitempty"`
	Extra         map[string]any `json:"extra,omitempty"`
}

// zegV3EngineKeys —— 打包时允许的引擎平台键（闭集，与读端 `zegEggEngineKeys` 同源）。
func zegV3EngineKeys() map[string]bool {
	m := map[string]bool{}
	for _, k := range zegEggEngineKeys {
		m[k] = true
	}
	return m
}

// zegV3EngineLayoutProblems —— 打包前的布局体检：`engine/` 下每个条目必须是平台键目录。
// 返回空 ⇒ 合规。老布局 `engine/bin/…` 在这里**必须被拒**（读端只为存量兼容）。
func zegV3EngineLayoutProblems(src string) []string {
	var probs []string
	engRoot := filepath.Join(src, "engine")
	st, err := os.Stat(engRoot)
	if err != nil || !st.IsDir() {
		return probs // 无引擎段 ⇒ 纯权重蛋，放行
	}
	ents, err := os.ReadDir(engRoot)
	if err != nil {
		return []string{fmt.Sprintf("读 engine/ 失败: %v", err)}
	}
	keys := zegV3EngineKeys()
	for _, e := range ents {
		if !e.IsDir() {
			probs = append(probs, fmt.Sprintf("engine/%s 不是目录（v3 要求 engine/<平台键>/…）", e.Name()))
			continue
		}
		if !keys[e.Name()] {
			probs = append(probs, fmt.Sprintf("engine/%s 不是平台键（闭集: %s）",
				e.Name(), strings.Join(zegV3SortedKeys(keys), " | ")))
		}
	}
	return probs
}

func zegV3SortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// zegV3CollectEntries —— 走源目录收条目（不读内容、不算段偏移；内容在 EROFS 里）。
func zegV3CollectEntries(src string) ([]zegEntryJSON, error) {
	var out []zegEntryJSON
	err := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		mode := fi.Mode().Perm()
		e := zegEntryJSON{Path: rel, Size: fi.Size(), Mode: int(mode)}
		if fi.Mode()&os.ModeSymlink != 0 {
			tgt, err := os.Readlink(p)
			if err != nil {
				return err
			}
			e.LinkTarget = tgt
			e.Size = 0
		}
		out = append(out, e)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

// zegPackV3 —— 打一枚 v3 蛋：mkfs.erofs 造镜像 → 写前缀+索引 → 1MiB 对齐拼接。
func zegPackV3(src, egg string, align int64, now string) (string, error) {
	if align <= 0 {
		align = zegV3MinAlign
	}
	if !zegIsPow2(align) || align < zegV3MinAlign {
		return "", fmt.Errorf("v3 的 align 必须是 ≥1MiB 的 2 的幂（给的是 %d）", align)
	}
	st, err := os.Stat(src)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("源目录不可用: %s", src)
	}
	if probs := zegV3EngineLayoutProblems(src); len(probs) > 0 {
		return "", fmt.Errorf("引擎段布局不合 v3 要求：\n  - %s", strings.Join(probs, "\n  - "))
	}
	// ★ 安装语义归一（与 v2 打包器的 `mode 归一` 同源）：EROFS 镜像把宿主 mode 原样带进去，
	// 引擎件若不是 0755 ⇒ 蛋内 `llama-server` 无执行位 ⇒ 孵起必 `permission denied`
	// （这正是 v1 蛋作废的原因，2026-11-06 踩过一次）。这里在打包前就把它掰正，
	// 且**数出改了多少件**如实回报（✗ 不静默改）。
	// ★ 空间预检（2026-11-22 实测教训）：v3 打包要写「镜像 + 蛋」两份（镜像先落临时件再拼），
	// 目标盘不够就会写出**截断蛋**——而截断的 EROFS **前段是有效镜像，还能挂上**，
	// 孵化时才炸（比直接失败危险得多）。所以宁可提前拒。
	if needErr := zegV3CheckFreeSpace(src, egg, align); needErr != nil {
		return "", needErr
	}
	norm, nerr := zegV3NormalizeEngineModes(src)
	if nerr != nil {
		return "", nerr
	}
	if norm > 0 {
		fmt.Printf("  ★ 引擎件执行位归一：%d 件 0644 → 0755\n", norm)
	}
	mkfs, err := exec.LookPath("mkfs.erofs")
	if err != nil {
		return "", fmt.Errorf("v3 打包需要 mkfs.erofs（apt-get install -y erofs-utils）: %w", err)
	}

	tmpImg := egg + ".payload.tmp"
	defer os.Remove(tmpImg)
	// -b 4096：块大小硬要求（§13.1）；--all-root：蛋内权限统一为 root（读端按 0755/0644 落）。
	cmd := exec.Command(mkfs, "-b", "4096", "--all-root", tmpImg, src)
	cmd.Stdout = io.Discard
	var errBuf strings.Builder
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("mkfs.erofs 失败: %v (%s)", err, strings.TrimSpace(errBuf.String()))
	}
	imgStat, err := os.Stat(tmpImg)
	if err != nil {
		return "", fmt.Errorf("镜像未生成: %w", err)
	}
	payloadSHA, err := zegSha256File(tmpImg)
	if err != nil {
		return "", err
	}

	entries, err := zegV3CollectEntries(src)
	if err != nil {
		return "", fmt.Errorf("收集条目失败: %w", err)
	}
	if now == "" {
		now = time.Now().UTC().Format(time.RFC3339)
	}
	idx := zegV3IndexJSON{
		Magic:         "ZEGG",
		Version:       zegV3Version,
		Align:         align,
		Layout:        zegV3Layout,
		FsOff:         align,
		PayloadSize:   imgStat.Size(),
		PayloadSHA256: payloadSHA,
		Compression:   "none",
		Tool:          zegToolJSON{Name: "zerg-egg", Version: "3.0.0"},
		CreatedAt:     now,
		Entries:       entries,
	}
	idxJSON, err := json.Marshal(idx)
	if err != nil {
		return "", err
	}
	if int64(32+len(idxJSON)) > align {
		return "", fmt.Errorf("索引过大（%d 字节）超过对齐区 %d", len(idxJSON), align)
	}

	prefix := make([]byte, 32)
	copy(prefix[0:4], "ZEGG")
	binary.LittleEndian.PutUint32(prefix[4:8], zegV3Version)
	binary.LittleEndian.PutUint64(prefix[8:16], uint64(align))
	binary.LittleEndian.PutUint64(prefix[16:24], uint64(len(idxJSON)))

	out, err := os.OpenFile(egg, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := out.Write(prefix); err != nil {
		return "", err
	}
	if _, err := out.Write(idxJSON); err != nil {
		return "", err
	}
	pad := align - int64(32+len(idxJSON))
	if pad > 0 {
		if _, err := out.Write(make([]byte, pad)); err != nil {
			return "", err
		}
	}
	img, err := os.Open(tmpImg)
	if err != nil {
		return "", err
	}
	defer img.Close()
	n, err := io.Copy(out, img)
	if err != nil {
		return "", err
	}
	if n != imgStat.Size() {
		return "", fmt.Errorf("镜像拷贝不完整: %d / %d", n, imgStat.Size())
	}
	if err := out.Sync(); err != nil {
		return "", err
	}
	sum := sha256.Sum256(prefix)
	return fmt.Sprintf("v3 蛋已生成: %s · 镜像 %d 字节 · fsoffset=%d · 索引 %d 字节 · payload_sha256=%s · 头 sha=%s",
		egg, imgStat.Size(), align, len(idxJSON), payloadSHA[:16], hex.EncodeToString(sum[:4])), nil
}

// zegV3NormalizeEngineModes —— 把 `engine/<平台键>/{bin,lib,…}` 下的**可执行件**归一成 0755，
// 数据件保持 0644。判据：`bin/` 下的文件一律可执行；`lib/` 下若是 `*.so*` 保持 0644。
//
// 为什么必须做：EROFS 忠实记录宿主 mode，而卷内文件没有执行位时 exec 直接 EACCES
// （v1 蛋就是死在这一步）。返回改动的件数。
func zegV3NormalizeEngineModes(src string) (int, error) {
	root := filepath.Join(src, "engine")
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return 0, nil
	}
	changed := 0
	err := filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return err
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		inBin := strings.Contains("/"+filepath.ToSlash(rel), "/bin/")
		if !inBin {
			return nil
		}
		if fi.Mode().Perm()&0o111 != 0 {
			return nil
		}
		if cerr := os.Chmod(p, 0o755); cerr != nil {
			return fmt.Errorf("引擎件 %s 无执行位且改不动（%v）⇒ 拒（EROFS 会忠实记录 0644，孵起必 permission denied）", p, cerr)
		}
		changed++
		return nil
	})
	return changed, err
}

// zegV3CheckFreeSpace —— 打包前空间预检：目标目录所在盘必须有 ≥「源总字节 + align」可用。
//
// 不做这块的后果是**静默产出截断蛋**（EROFS 前段有效 ⇒ 还能挂），比失败更坏。
func zegV3CheckFreeSpace(src, egg string, align int64) error {
	var total int64
	err := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			total += fi.Size()
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("统计源大小失败: %w", err)
	}
	dir := filepath.Dir(egg)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("建目标目录失败: %w", err)
	}
	free, err := zegFreeBytes(dir)
	if err != nil {
		return fmt.Errorf("读目标盘可用空间失败（拒在未知空间上打包）: %w", err)
	}
	need := total + align + (16 << 20) // 镜像 + 头部对齐区 + 余量
	if free < need {
		return fmt.Errorf("目标盘空间不够：需要 ≥ %.1f GiB（源 %.1f GiB + 对齐与余量），可用 %.1f GiB ⇒ 拒打包\n  换个落点：`egg pack <源> /data/…/x.egg --format erofs`（%s）",
			float64(need)/(1<<30), float64(total)/(1<<30), float64(free)/(1<<30), dir)
	}
	return nil
}
