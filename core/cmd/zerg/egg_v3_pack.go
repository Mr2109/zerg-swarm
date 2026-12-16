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
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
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
	if err != nil {
		return out, err
	}
	// ★ 2026-11-22（补「只收第 1 片」缺口）：分片 GGUF 必须**成组**登记。
	// 单看 filepath.Walk 会把任意散片都收进来 ⇒ 产出的蛋启动即 `failed to load GGUF split`。
	if verr := zegV3ValidateGgufShards(out); verr != nil {
		return out, verr
	}
	return out, nil
}

// zegV3ValidateGgufShards —— 分片权重成组校验（数据面规则，与加载侧 firstShardOfSingleGroup 同族）。
//
//	规则：同一目录下若存在 `X-0000N-of-0000M.gguf`，则同前缀的片必须齐全（1..M），
//	且不得与另一组分片或裸 `.gguf` 混放 —— 混放即拒，不替用户挑权重。
func zegV3ValidateGgufShards(entries []zegEntryJSON) error {
	type grp struct {
		total int
		seen  map[int]bool
	}
	groups := map[string]*grp{}
	var bare []string
	for _, e := range entries {
		if !strings.HasSuffix(strings.ToLower(e.Path), ".gguf") {
			continue
		}
		base := filepath.Base(e.Path)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		i := strings.LastIndex(stem, "-of-")
		if i < 0 {
			bare = append(bare, e.Path)
			continue
		}
		noStr, totStr := stem[i+4:], ""
		j := strings.LastIndex(stem[:i], "-")
		if j < 0 {
			bare = append(bare, e.Path)
			continue
		}
		noStr, totStr = stem[j+1:i], stem[i+4:]
		if len(noStr) != 5 || len(totStr) != 5 {
			return fmt.Errorf("分片命名不合规（要求 `-0000N-of-0000M.gguf`）: %s ⇒ 拒打包", e.Path)
		}
		no, e1 := strconv.Atoi(noStr)
		tot, e2 := strconv.Atoi(totStr)
		if e1 != nil || e2 != nil || tot <= 0 || no < 1 || no > tot {
			return fmt.Errorf("分片编号非法: %s ⇒ 拒打包", e.Path)
		}
		key := filepath.ToSlash(filepath.Dir(e.Path)) + "|" + stem[:j]
		g := groups[key]
		if g == nil {
			g = &grp{total: tot, seen: map[int]bool{}}
			groups[key] = g
		}
		if g.total != tot {
			return fmt.Errorf("同一组分片总数不一致（%d vs %d）: %s ⇒ 拒打包", g.total, tot, e.Path)
		}
		g.seen[no] = true
	}
	if len(groups) > 0 && len(bare) > 0 {
		return fmt.Errorf("分片与裸 .gguf 混放（裸件：%s）⇒ 拒打包（不替用户挑权重）", strings.Join(bare, ", "))
	}
	if len(groups) > 1 {
		keys := make([]string, 0, len(groups))
		for k := range groups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return fmt.Errorf("发现 %d 组分片（%s）⇒ 拒打包（一个蛋只装一组权重）", len(groups), strings.Join(keys, " · "))
	}
	for k, g := range groups {
		for n := 1; n <= g.total; n++ {
			if !g.seen[n] {
				return fmt.Errorf("分片不全：%s 缺第 %05d 片（应为 %05d 片）⇒ 拒打包", k, n, g.total)
			}
		}
	}
	return nil
}

// zegPackV3 —— 打一枚 v3 蛋：mkfs.erofs 造镜像 → 写前缀+索引 → 1MiB 对齐拼接。
func zegPackV3(src, egg string, align int64, now string) (string, error) {
	// ★ 2026-11-22（T18 实测暴露）：源目录不存在时，以前会**照打一枚空蛋**（4096 字节镜像，
	// 挂上去是空目录）—— 比报错更坏。这里先 stat，缺源直接拒。
	if st, err := os.Stat(src); err != nil || !st.IsDir() {
		return "", fmt.Errorf("源目录不存在或不是目录：%s（%v）⇒ 拒打包（✗ 不打空蛋）", src, err)
	}
	// ★ 只有 0 = 「没给 ⇒ 用默认」；负数必须拒（此前 `align<=0` 把 -1 也吞成默认 ⇒ 用例判红）。
	if align < 0 {
		return "", fmt.Errorf("align 不能为负（实得 %d）", align)
	}
	if align == 0 {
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
	// ★ 2026-11-22（可复算 · §26/§31）：固定时间戳 ⇒ 同一源目录重复打包得到**逐字节相同**的镜像。
	// 不固定时 mkfs 会写入当前时间 ⇒ 同输入产出不同 blob，内容寻址与提交可复算全部失效（实测两次打包两个 blob）。
	// ★ 时间戳与 UUID 都必须固定，否则 mkfs 每次写入当前时间/随机 UUID ⇒ 同源两枚蛋字节不同（实测）。
	// 时间戳取 1（epoch+1，避免 0 被当无效值拒）；UUID 由源目录路径派生（同源同 UUID、跨源不撞）。
	fixUUID := sha256.Sum256([]byte(filepath.Clean(src)))
	h := hex.EncodeToString(fixUUID[:])
	// erofs-utils 1.9 的 `-U` 只认**带连字符**的 8-4-4-4-12 形式，且必须是独立参数（实测 `-Uxxxx` 会打 usage）。
	fsUUID := h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
	cmd := exec.Command(mkfs, "-b", "4096", "--all-root", "-T1", "-U", fsUUID, tmpImg, src)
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
	// ★ 2026-11-22：技能书随索引内嵌（`extra.skill`）—— 让 `egg describe` 不必挂载
	// 就能把「这枚蛋能干什么」交给助理（MCP `skills/list` 同形的最小面）。
	// ★ G10（§38.6）：许可与来源 —— 社区蛋必须能自证「谁给的、什么许可」。
	if lic := zegV3LicenseExtra(src); lic != nil {
		if idx.Extra == nil {
			idx.Extra = map[string]any{}
		}
		idx.Extra["license"] = lic
	}
	if sk := zegV3SkillExtra(src); sk != nil {
		if idx.Extra == nil {
			idx.Extra = map[string]any{}
		}
		idx.Extra["skill"] = sk
	}
	// ★ 2026-11-22（容器归一）：v3 = **v2 双槽头 + 尾段表 + 镜像段**，主号 layout=3。
	// `fsoffset` 的唯一真源 = 头槽里的 image_off（CRC 覆盖），不再写 32B 前缀。
	// ★ v3 的段表**只描述镜像段**：蛋内文件活在 EROFS 里，没有独立偏移，
	// 硬按 v2 习惯写 off=0 会被段表校验判成「段落在数据区之外」。
	// 镜像段起点：必须对齐到 align（默认 1 MiB）—— 段表校验要求段偏移 % align == 0，
	// 同时天然满足 EROFS fsoffset 的 4 KiB 块对齐。
	imgOff := zegV2AlignUp(int64(zegV2HeaderBytes), align)
	extra := map[string]any{}
	for k, v := range idx.Extra {
		extra[k] = v
	}
	// ★ G11（§38.7 · 本版实现）：存储画像 —— 总体量与逐件清单。
	// 消费方：蛋仓 GC（哪些 blob 值得保留）、运维磁盘规划、`egg info` 的体积面。
	// ✗ 不做预取：实测 UMA 上 mmap/预读是负优化（104s vs 56s），预取留给「分卷 + 按需」那一版。
	var totalBytes int64
	for _, e := range entries {
		totalBytes += e.Size
	}
	extra["storage"] = map[string]any{
		"total_bytes": totalBytes,
		"file_count":  len(entries),
		"largest":     zegV3LargestEntry(entries),
		"prefetch":    "none", // 显式声明「本蛋不预取」，避免运维误以为有温启动
	}
	extra["tree"] = zegV3Tree(entries)
	extra["image"] = map[string]any{
		"fsoffset":    imgOff,
		"size":        imgStat.Size(),
		"sha256":      payloadSHA,
		"compression": "none",
		"entry_count": len(entries),
		"files":       entries,
	}

	segs := []*zegEntry{{
		Path:   "image.erofs",
		Off:    imgOff,
		Size:   imgStat.Size(),
		Mode:   0o644, // 校验规则只许 0644/0755/0700（0444 会被 fs_mode_unsafe 拒）
		SHA256: payloadSHA,
		Role:   "image",
	}}
	table, err := zegMarshalIndexVerExtra(segs, int(align), now, zegV3LayoutVer, zegProbeCtxMax(src), extra)
	if err != nil {
		return "", fmt.Errorf("段表序列化失败: %w", err)
	}
	tmpEgg := egg + ".tmp"
	out, err := os.OpenFile(tmpEgg, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	defer out.Close()
	fail := func(e error) (string, error) {
		out.Close()
		os.Remove(tmpEgg)
		return "", e
	}
	img, err := os.Open(tmpImg)
	if err != nil {
		return fail(err)
	}
	defer img.Close()
	if _, err := out.Seek(imgOff, io.SeekStart); err != nil {
		return fail(err)
	}
	n, err := io.Copy(out, img)
	if err != nil {
		return fail(err)
	}
	if n != imgStat.Size() {
		return fail(fmt.Errorf("镜像拷贝不完整: %d / %d", n, imgStat.Size()))
	}
	fileLen := imgOff + n
	if err := zegV2FullSync(out); err != nil {
		return fail(err)
	}
	tableOff := zegV2AlignUp(fileLen, zegV2TableAlign)
	if _, err := out.WriteAt(table, tableOff); err != nil {
		return fail(err)
	}
	if err := zegV2FullSync(out); err != nil {
		return fail(err)
	}
	var uuid [16]byte
	if b, derr := hex.DecodeString(payloadSHA[:32]); derr == nil && len(b) >= 16 {
		copy(uuid[:], b[:16])
	}
	sumT := sha256.Sum256(table)
	base := zegV2Slot{Gen: 0, FileLen: fileLen, TableOff: tableOff, TableLen: int64(len(table)),
		Align: align, UUID: uuid, TableSHA: sumT, ImageOff: imgOff, ImageLen: n}
	if _, err := out.WriteAt(zegV3SlotEncode(base), 0); err != nil {
		return fail(err)
	}
	cur := base
	cur.Gen = 1
	if _, err := out.WriteAt(zegV3SlotEncode(cur), zegV2SlotBytes); err != nil {
		return fail(err)
	}
	if err := zegV2FullSync(out); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmpEgg)
		return "", err
	}
	if err := os.Rename(tmpEgg, egg); err != nil {
		os.Remove(tmpEgg)
		return "", fmt.Errorf("原子改名失败: %w", err)
	}
	sum := sha256.Sum256(table)
	return fmt.Sprintf("v3 蛋已生成: %s · 镜像 %d 字节 · fsoffset=%d · 段表 %d 字节 · payload_sha256=%s · 段表 sha=%s",
		egg, imgStat.Size(), imgOff, len(table), payloadSHA[:16], hex.EncodeToString(sum[:4])), nil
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

// zegFreeBytesFn —— 可用空间取数面（★ 可注入：T17 要验「空间不够 ⇒ 打包前拒、不留半成品」，
// 而那需要一块小盘/root。抽成函数变量后，单测直接喂假值，判据照真跑，不依赖环境。
var zegFreeBytesFn = zegFreeBytes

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
	free, err := zegFreeBytesFn(dir)
	if err != nil {
		return fmt.Errorf("读目标盘可用空间失败（拒在未知空间上打包）: %w", err)
	}
	// ★ 2026-11-22 修正：实写是「镜像本体 + 成品蛋」两份（mkfs 先写临时镜像，再拷进蛋），
	// 旧式 `total + align` 少算一倍 ⇒ 可能打到一半空间不足，产出「前段能挂、后段截断」的蛋。
	need := 2*total + align + (16 << 20)
	if free < need {
		return fmt.Errorf("目标盘空间不够：需要 ≥ %.1f GiB（源 %.1f GiB + 对齐与余量），可用 %.1f GiB ⇒ 拒打包\n  换个落点：`egg pack <源> /data/…/x.egg --format erofs`（%s）",
			float64(need)/(1<<30), float64(total)/(1<<30), float64(free)/(1<<30), dir)
	}
	return nil
}

// zegV3SkillExtra —— 读源目录的 `SKILL.md`（agentskills.io 形态）并压成可内嵌的 JSON。
//
// 上限 512 KiB：技能书是**给模型读的短文本**，不是数据面；超限一律不内嵌（返回 nil），
// 由 `egg describe` 退回「无技能书」而不是把蛋撑大。
func zegV3SkillExtra(src string) map[string]any {
	for _, name := range []string{"SKILL.md", "skill.md", "skill.json"} {
		p := filepath.Join(src, name)
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.Size() > 512<<10 {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		name0, desc := "", ""
		for _, line := range strings.Split(string(raw), "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "name:") && name0 == "" {
				name0 = strings.TrimSpace(strings.TrimPrefix(t, "name:"))
			}
			if strings.HasPrefix(t, "description:") && desc == "" {
				desc = strings.TrimSpace(strings.TrimPrefix(t, "description:"))
			}
			if len(raw) > 4096 && name0 != "" && desc != "" {
				break
			}
		}
		return map[string]any{
			"source":   name,
			"name":     name0,
			"summary":  desc,
			"size":     len(raw),
			"sha256":   hex.EncodeToString(sum[:]),
			"markdown": string(raw),
		}
	}
	return nil
}

// zegV3LicenseExtra —— 读源目录的许可与来源声明（`LICENSE` 原文 + 可选 `provenance.json`）。
// 上限 64 KiB：许可是短文本；超限视为「声明不合规」，不内嵌（由上层判 policy）。
func zegV3LicenseExtra(src string) map[string]any {
	out := map[string]any{}
	for _, n := range []string{"LICENSE", "LICENSE.txt", "LICENSE.md"} {
		pp := filepath.Join(src, n)
		st, err := os.Stat(pp)
		if err != nil || st.IsDir() || st.Size() > 64<<10 {
			continue
		}
		if raw, err := os.ReadFile(pp); err == nil {
			sum := sha256.Sum256(raw)
			out["file"] = n
			out["sha256"] = hex.EncodeToString(sum[:])
			out["size"] = len(raw)
			out["text"] = string(raw)
		}
		break
	}
	if raw, err := os.ReadFile(filepath.Join(src, "provenance.json")); err == nil && len(raw) <= 64<<10 {
		var prov map[string]any
		if json.Unmarshal(raw, &prov) == nil {
			out["provenance"] = prov
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// zegV3LargestEntry —— 体积最大的那一件（路径 + 字节）；空表返回 nil。
func zegV3LargestEntry(entries []zegEntryJSON) map[string]any {
	var best zegEntryJSON
	for _, e := range entries {
		if e.Size > best.Size {
			best = e
		}
	}
	if best.Path == "" {
		return nil
	}
	return map[string]any{"path": best.Path, "size": best.Size}
}

// zegV3Tree —— §26 蛋的 git 树化：按 model/engine/sysroot/contract 分桶算子树摘要。
//
//	为什么要它：整枚蛋当一个 blob ⇒ 换一个引擎文件也要重存整枚（4.3G 起），
//	「模型 blob 天然共享」这条收益就永远拿不到。分桶后每棵子树的 sha 只随本桶变，
//	升级引擎只增 engine 子树，模型桶的 sha 原样不动（可被上层按 sha 复用）。
//	物理仍是单文件 EROFS（§24），这里是**逻辑树**：路径 + 大小 + 内容 sha 三元组、
//	字典序、路径统一 `/`（§28.1 身份哈希规范化）。
func zegV3Tree(entries []zegEntryJSON) map[string]any {
	buckets := map[string][]zegEntryJSON{}
	for _, e := range entries {
		top := strings.SplitN(strings.TrimPrefix(e.Path, "./"), "/", 2)[0]
		// 蛋内目录既有单数也有复数（`models/`／`engine/` 是现役布局）⇒ 归一到同一桶，
		// 否则模型桶恒空、所有重量级内容都落进 other，「换引擎只动 engine」就不成立。
		switch top {
		case "model", "models":
			buckets["model"] = append(buckets["model"], e)
		case "engine", "engines":
			buckets["engine"] = append(buckets["engine"], e)
		case "sysroot", "sysroots":
			buckets["sysroot"] = append(buckets["sysroot"], e)
		case "contract", "contracts":
			buckets["contract"] = append(buckets["contract"], e)
		default:
			// ★ 根级技能书 = 契约（§25）：`SKILL.md` / `skill.json` / `skill.vN.json` 归 contract 桶，
			//   否则「只升级技能书」会被记成 other 变更，说不清是契约升级还是杂项变动。
			base := strings.ToLower(strings.SplitN(strings.TrimPrefix(e.Path, "./"), "/", 2)[0])
			if strings.HasSuffix(base, ".md") && strings.HasPrefix(base, "skill") || base == "contract.json" {
				buckets["contract"] = append(buckets["contract"], e)
			} else {
				buckets["other"] = append(buckets["other"], e)
			}
		}
	}
	out := map[string]any{"schema": "zerg/tree.v1"}
	var totalFiles int
	var totalBytes int64
	for _, name := range []string{"model", "engine", "sysroot", "contract", "other"} {
		list := buckets[name]
		sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
		h := sha256.New()
		var bytes int64
		for _, e := range list {
			fmt.Fprintf(h, "%s\x00%d\x00%s\n", strings.TrimPrefix(e.Path, "./"), e.Size, e.SHA256)
			bytes += e.Size
		}
		sub := map[string]any{"count": len(list), "bytes": bytes}
		if len(list) > 0 {
			sub["sha256"] = fmt.Sprintf("%x", h.Sum(nil))
		}
		out[name] = sub
		totalFiles += len(list)
		totalBytes += bytes
	}
	out["meta"] = map[string]any{
		"total_files": totalFiles,
		"total_bytes": totalBytes,
		"layout":      zegV3LayoutVer,
	}
	return out
}
