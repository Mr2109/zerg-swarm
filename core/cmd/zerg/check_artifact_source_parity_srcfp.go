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
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// build-info.json 里的两枚键（构建侧同名字段见 `scripts/build/cmd/zerg-build-all/main.go`）。
const aspSrcFPKey = "src_fp"
const aspSrcFPFilesKey = "src_fp_files"

// aspSrcFPPrefix —— 指纹串前缀（与裸 sha256 十六进制区分，防「拿别处的哈希来凑」）。
const aspSrcFPPrefix = "sha256:"

// aspNoFPFallback —— 回退说明的**逐字**前缀（要求③：输出里必须出现这一串，✗ 不许静默回退）。
const aspNoFPFallback = "回退：制品无 src_fp"

// ═══════════════════════ 清单面（P4b · `src_fp_names_*` · 2026-10-29） ═══════════════════════
//
// 病（实测 · 本修要治的那一格）：`src_fp` 只记「摘要 + 件数」，**记不下「该是哪 915 件」**。
// `repo commit --only` 把索引物化到 `<仓外同级>/.zerg-gate-idx-*`（`materializeIndex` 跑
// `git checkout-index -a` ⇒ **只带索引里的件**）⇒ 在盘未入库的那件不在物化树里。门侧拿
// 「判树自己的名单」现算 ⇒ 件数 914 ≠ 记录 915 ⇒ 判「分离（内容面不符）」= **假红**
// （同一棵树在工作树上 rc=0）。门侧无从分辨「物化器没带」与「输入面真删」—— 因为记录没给名单。
//
// 修法（只换枚举口径、✗ 不放宽判据）：构建侧除 `src_fp`/`src_fp_files` 外再落清单件
// `bin/build-info.src-fp-names.txt`（每行 `<blob sha>\t<posix 路径>`，按路径升序；`build-info.json`
// 记两枚指针 `src_fp_names_sha256` / `src_fp_names_files`）。门侧据此**按清单在判树逐件取数**：
//
//	① 清单件与 `src_fp` 必须自洽：拿清单重算指纹必须**逐字等于** `src_fp`（否则清单不可信 ⇒ 回退，明写原因）。
//	   ★ 这一条是「不许拿短名单糊过去」的闸：名单被截断 / 篡改 ⇒ 重算对不上 ⇒ 不采信。
//	② 清单里的件在判树里**读得到** ⇒ 逐件比 blob：任一件内容变了 ⇒ **仍判分离并点名**（强度不降）。
//	③ 清单里的件在判树里**读不到** ⇒ 「**判树缺件**」，单独报一格、**不算分离**（物化器的已知行为）。
//	   ★ 但只在**物化树形态**（`<判树>/.git` 是符号链接 · `materializeIndex` 的指纹）下豁免；
//	   工作树形态下「清单有、盘上无」= **件已删** ⇒ 照旧判分离（删件也是输入面变了，✗ 不许被这一修放过去）。
//	④ 判树里有、清单里没有的件 ⇒ 「新增件未进制品」⇒ 判分离并点名（输入面变大了同样是分离）。
//	⑤ 记录**无**清单（旧记录）⇒ 仍按旧行为（现算整串摘要 ⟷ 记录摘要 + 件数），并**明写「回退：记录无清单」**。
//
// 指纹口径不变：条目仍是「路径 \x00 blob sha」，排序后 `\n` 连接取 sha256。区别只在**取哪些件**：
// 清单模式下按**记录的名单**取（缺件按记录 blob 代入 ⇒ 与 `src_fp` 可比），不再按判树自己的名单取。
// 键名 `src_fp_names_sha256` / `src_fp_names_files` 的**唯一解**在下面 `aspRecordFPNamesPointers` 的 struct tag 里
// （Go 的 tag 不能引用常量 ⇒ 这里只留文件名一枚常量，键名以 tag 为准）。
const aspSrcFPNamesFile = "build-info.src-fp-names.txt"

// 回退说明的**逐字**前缀（✗ 不许静默回退；要求④：旧记录必须印出「回退：记录无清单」）。
const aspNoNamesFallback = "回退：记录无清单"
const aspBrokenNamesFallback = "回退：清单不可回放"

// aspFPNameList 记录里的清单三态：ok / absent（旧记录，无该键）/ broken（有指针但重放不出）。
type aspFPNameList struct {
	Status string // "ok" / "absent" / "broken"
	Why    string
	Names  []string // 与 Blobs 逐位对应（记录值 · 已按路径升序）
	Blobs  []string
	SHA    string
}

// aspFPNamesAnalysis 一次判定所需的全部取数结果（判树侧 + 记录侧对照）。
type aspFPNamesAnalysis struct {
	List         aspFPNameList
	Present      []string // 清单有 · 判树读得到
	PresentBlobs []string // 与 Present 逐位对应（判树现读）
	Missing      []string // 清单有 · 判树读不到 ⇒ 判树缺件
	Changed      []string // 内容与记录不符（点名用）
	Extras       []string // 判树有 · 清单没有
	Materialized bool     // 判树形态 = 物化索引树（`.git` 是符号链接）
	Digest       string   // 清单基准指纹（缺件按记录 blob 代入）
	Items        int      // 参与摘要的件数（清单件数 + 判树多出件数）
	DeletedRed   bool     // 工作树形态下出现「清单有 · 盘上无」⇒ 按删件判分离
}

// aspFPNamesMemo —— `aspSrcFingerprint` 刚算过的分析结果（同一次 `aspJudge` 的下一格直接复用，
// 免得为一格输出把 900+ 件的 blob 再取一遍）。★ 每次 `aspSrcFingerprint` 都会覆写它。
// ★ 加锁：现在门步是串行跑的，但判据件将来被并行调用时，这枚 memo 是**唯一**的进程级可变状态 ⇒ 先守住。
var aspFPNamesMemo struct {
	sync.Mutex
	valid    bool
	root     string
	recFP    string
	recFiles int
	a        aspFPNamesAnalysis
}

func aspFPNamesMemoSet(root, recFP string, recFiles int, a aspFPNamesAnalysis) {
	aspFPNamesMemo.Lock()
	defer aspFPNamesMemo.Unlock()
	aspFPNamesMemo.valid = true
	aspFPNamesMemo.root = root
	aspFPNamesMemo.recFP = recFP
	aspFPNamesMemo.recFiles = recFiles
	aspFPNamesMemo.a = a
}

// aspRecordFPNamesPointers 读 `<root>/bin/build-info.json` 的清单两键（只读）。
func aspRecordFPNamesPointers(root string) (sha string, files int) {
	b, err := os.ReadFile(aspPyJoin(root, "bin", "build-info.json"))
	if err != nil {
		return "", 0
	}
	var rec struct {
		SHA   string `json:"src_fp_names_sha256"`
		Files int    `json:"src_fp_names_files"`
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return "", 0
	}
	return aspPyStrip(rec.SHA), rec.Files
}

// aspLoadFPNameList 读并**校验**清单：指针在 ⇒ 清单件必须在盘、sha 必须对、行必须有序、件数必须对、
// **并且拿清单重算的指纹必须逐字等于记录 `src_fp`**（否则采信它 = 拿一份残缺名单放松判据）。
func aspLoadFPNameList(root, recFP string, recFiles int) aspFPNameList {
	sha, files := aspRecordFPNamesPointers(root)
	if sha == "" {
		return aspFPNameList{Status: "absent"}
	}
	rel := aspPyJoin("bin", aspSrcFPNamesFile)
	b, err := os.ReadFile(aspPyJoin(root, "bin", aspSrcFPNamesFile))
	if err != nil {
		return aspFPNameList{Status: "broken", Why: fmt.Sprintf("%s 读不出：%v", rel, err), SHA: sha}
	}
	sum := sha256.Sum256(b)
	if got := aspSrcFPPrefix + hex.EncodeToString(sum[:]); got != sha {
		return aspFPNameList{Status: "broken", Why: fmt.Sprintf("%s 的 sha 不符（现读 %s ⟷ 记录 %s）", rel, got, sha), SHA: sha}
	}
	var names, blobs []string
	for _, ln := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if ln == "" {
			continue
		}
		blob, name, ok := strings.Cut(ln, "\t")
		if !ok || blob == "" || name == "" || strings.ContainsAny(name, "\r") {
			return aspFPNameList{Status: "broken", Why: fmt.Sprintf("%s 有一行解不动（%q）", rel, ln), SHA: sha}
		}
		if strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, "/../") {
			return aspFPNameList{Status: "broken", Why: fmt.Sprintf("%s 有可疑路径（%q · 只收仓内相对路径）", rel, name), SHA: sha}
		}
		if len(blobs) > 0 && name <= names[len(names)-1] {
			return aspFPNameList{Status: "broken", Why: fmt.Sprintf("%s 未按路径严格升序（%q ⟷ %q）", rel, names[len(names)-1], name), SHA: sha}
		}
		names = append(names, name)
		blobs = append(blobs, blob)
	}
	if len(names) == 0 {
		return aspFPNameList{Status: "broken", Why: fmt.Sprintf("%s 是空清单", rel), SHA: sha}
	}
	if files > 0 && files != len(names) {
		return aspFPNameList{Status: "broken", Why: fmt.Sprintf("件数对不上（记录 src_fp_names_files=%d ⟷ 清单 %d 行）", files, len(names)), SHA: sha}
	}
	if recFiles > 0 && recFiles != len(names) {
		return aspFPNameList{Status: "broken", Why: fmt.Sprintf("件数对不上（记录 src_fp_files=%d ⟷ 清单 %d 行）", recFiles, len(names)), SHA: sha}
	}
	if got := aspSrcFingerprintOf(names, blobs); got != recFP {
		return aspFPNameList{Status: "broken", Why: fmt.Sprintf("清单重算的指纹与记录 src_fp 不符（%s ⟷ %s）", got, recFP), SHA: sha}
	}
	return aspFPNameList{Status: "ok", Names: names, Blobs: blobs, SHA: sha}
}

// aspSrcFingerprintOf 清单折叠（口径与 `aspSrcFingerprint` 逐字同：路径 0 字节 blob、条目字节序、`\n` 连接）。
func aspSrcFingerprintOf(rels, blobs []string) string {
	items := make([]string, len(rels))
	for i := range rels {
		items[i] = rels[i] + "\x00" + blobs[i]
	}
	sort.Strings(items)
	sum := sha256.Sum256([]byte(strings.Join(items, "\n")))
	return aspSrcFPPrefix + hex.EncodeToString(sum[:])
}

// aspJudgeTreeMaterialized —— 判树是不是 `materializeIndex` 造出来的物化索引树（`.git` 是**符号链接**）。
// ★ 这一格就是「判树缺件」豁免的边界：物化树只带索引里的件 ⇒ 少件是物化器的已知行为；
// 工作树（`.git` 是目录）少件 = 件被删了 ⇒ 判分离（✗ 不许被本修放过去）。
func aspJudgeTreeMaterialized(root string) bool {
	li, err := os.Lstat(aspPyJoin(root, ".git"))
	return err == nil && li.Mode()&os.ModeSymlink != 0
}

// aspAnalyzeFPNames 按清单在**判树**逐件取数（清单不可用时 Status 非 ok，调用方走旧路）。
func aspAnalyzeFPNames(root string, face []aspFileMT, recFP string, recFiles int) aspFPNamesAnalysis {
	list := aspLoadFPNameList(root, recFP, recFiles)
	a := aspFPNamesAnalysis{List: list}
	if list.Status != "ok" {
		return a
	}
	a.Materialized = aspJudgeTreeMaterialized(root)
	inList := make(map[string]int, len(list.Names))
	for i, n := range list.Names {
		inList[n] = i
		if st, err := os.Stat(aspPyJoin(root, n)); err == nil && !st.IsDir() {
			a.Present = append(a.Present, n)
		} else {
			a.Missing = append(a.Missing, n)
		}
	}
	judgeBlob := make(map[string]string, len(a.Present))
	if len(a.Present) > 0 {
		blobs, err := aspBlobSHAs(root, a.Present)
		if err != nil {
			a.List = aspFPNameList{Status: "broken", Why: fmt.Sprintf("判树逐件取 blob 失败：%v", err), SHA: list.SHA}
			return a
		}
		a.PresentBlobs = blobs
		for i, n := range a.Present {
			judgeBlob[n] = blobs[i]
			if blobs[i] != list.Blobs[inList[n]] {
				a.Changed = append(a.Changed, n)
			}
		}
	}
	// 判树有、清单没有 ⇒ 输入面在建构之后**多出了件**（同样没进制品）。
	var extraRels []string
	for _, fm := range face {
		r := aspPyRelpath("", fm.path, root)
		if _, ok := inList[r]; !ok {
			extraRels = append(extraRels, r)
		}
	}
	sort.Strings(extraRels)
	a.Extras = extraRels
	var extraBlobs []string
	if len(extraRels) > 0 {
		if b, err := aspBlobSHAs(root, extraRels); err == nil {
			extraBlobs = b
		}
	}
	// 摘要按**记录的名单**取（缺件按记录 blob 代入 ⇒ 与 src_fp 可比）；多出的件计入 ⇒ 摘要必变。
	items := make([]string, 0, len(list.Names)+len(extraRels)+len(a.Missing))
	for i, n := range list.Names {
		blob := list.Blobs[i]
		if jb, ok := judgeBlob[n]; ok {
			blob = jb
		}
		items = append(items, n+"\x00"+blob)
	}
	for i, n := range extraRels {
		blob := ""
		if i < len(extraBlobs) {
			blob = extraBlobs[i]
		}
		items = append(items, n+"\x00"+blob)
	}
	// ★ 工作树形态下的缺件 = 件已删 ⇒ 摘要里插一条记号 ⇒ 必与 src_fp 不符 ⇒ 判分离。
	if len(a.Missing) > 0 && !a.Materialized {
		a.DeletedRed = true
		for _, n := range a.Missing {
			items = append(items, "\x01deleted\x00"+n)
		}
	}
	sort.Strings(items)
	sum := sha256.Sum256([]byte(strings.Join(items, "\n")))
	a.Digest = aspSrcFPPrefix + hex.EncodeToString(sum[:])
	a.Items = len(list.Names) + len(extraRels)
	return a
}

// ── 三格输出：`内容面` / `回退` / `判树缺件`（要求②：三格必须分开写，✗ 混成一句）──

// aspFPNamesLast 取「刚刚算过的那一份」分析（同 root / 同记录 ⇒ 命中 memo，否则现算）。
// ★ 判据与输出必须看**同一份**取数结果（✗ 输出格与 rc 各算一遍 —— 两次取数之间盘上可以变）。
func aspFPNamesLast(root string, face []aspFileMT, recFP string, recFiles int) aspFPNamesAnalysis {
	aspFPNamesMemo.Lock()
	if aspFPNamesMemo.valid && aspFPNamesMemo.root == root &&
		aspFPNamesMemo.recFP == recFP && aspFPNamesMemo.recFiles == recFiles {
		a := aspFPNamesMemo.a
		aspFPNamesMemo.Unlock()
		return a
	}
	aspFPNamesMemo.Unlock()
	return aspAnalyzeFPNames(root, face, recFP, recFiles)
}

// aspFaceBListGrid 产出面B 的清单三格（在 `aspJudge` 的「面B 内容面/时点面」那一行之后追加）。
// ★ 只在内容模式（记录有可用 `src_fp`）下调用 ⇒ 时点面那两档（旧制品 / 非同代）不受影响。
func aspFaceBListGrid(root string, face []aspFileMT, recFP string, recFiles int, recPath string) []string {
	a := aspFPNamesLast(root, face, recFP, recFiles)
	recRel := aspPyRelpath("", recPath, root)
	switch a.List.Status {
	case "absent":
		return []string{fmt.Sprintf("  面B %s（%s 只记了 src_fp + 件数 ⇒ 按判树自己的名单比整串摘要；"+
			"**判树缺件与内容变化分不开** —— 物化索引树少一件就报「件数不符」假红 · 旧记录口径）",
			aspNoNamesFallback, recRel)}
	case "broken":
		return []string{fmt.Sprintf("  面B %s（%s）⇒ 按判树自己的名单比整串摘要（✗ 不采信不可回放的清单）",
			aspBrokenNamesFallback, a.List.Why)}
	}
	out := []string{fmt.Sprintf("  面B 回退：无（清单在手 · %s · %d 件 · 按清单逐件取判树的内容）",
		aspSrcFPNamesFile, len(a.List.Names))}
	// ① 内容面
	head := fmt.Sprintf("  面B 内容面（清单 · src_fp_names · 逐件）：记录 %d 件 · 判树读得到 %d 件",
		len(a.List.Names), len(a.Present))
	switch {
	case len(a.Changed) > 0 || len(a.Extras) > 0:
		out = append(out, head+fmt.Sprintf(" · **%d 件内容变了 · %d 件判树多出** ⇒ 不符（任一件变了即分离 · 强度不降）",
			len(a.Changed), len(a.Extras)))
		for i, n := range a.Changed {
			if i >= 10 {
				out = append(out, fmt.Sprintf("      · …另 %d 件内容变了（同一判据，此处只列前 10）", len(a.Changed)-10))
				break
			}
			out = append(out, fmt.Sprintf("      · %s（内容变了：记录 %s ⟷ 判树 %s）",
				n, aspShortBlob(a.List.Blobs[blobIndex(a.List.Names, n)]), aspShortBlob(a.PresentBlobs[presentIndex(a.Present, n)])))
		}
		for i, n := range a.Extras {
			if i >= 10 {
				out = append(out, fmt.Sprintf("      · …另 %d 件判树多出", len(a.Extras)-10))
				break
			}
			out = append(out, fmt.Sprintf("      · %s（判树多出 · 记录清单无此件 ⇒ 新增件没进制品）", n))
		}
	default:
		out = append(out, head+" · 内容逐件相符 ⇒ 相符（不看 mtime）")
	}
	// ② 判树缺件（单列 · 只有物化树形态才豁免）
	if len(a.Missing) == 0 {
		out = append(out, "  面B 判树缺件：0 件")
	} else if a.Materialized {
		out = append(out, fmt.Sprintf("  面B 判树缺件：%d 件（判树是**物化索引树**形态：`<判树>/.git` 是符号链接 ⇒ "+
			"`checkout-index` 只带索引里的件 · 物化器的已知行为 ⇒ **不算分离**、单列；摘要按记录 blob 代入）", len(a.Missing)))
		for i, n := range a.Missing {
			if i >= 10 {
				out = append(out, fmt.Sprintf("      · …另 %d 件（同一格）", len(a.Missing)-10))
				break
			}
			out = append(out, fmt.Sprintf("      · %s（清单有 · 判树读不到 · 按记录 blob %s 代入）",
				n, aspShortBlob(a.List.Blobs[blobIndex(a.List.Names, n)])))
		}
	} else {
		out = append(out, fmt.Sprintf("  面B 判树缺件：%d 件（判树是**工作树**形态：`.git` 不是符号链接 ⇒ "+
			"「清单有 · 盘上无」= **件已删** ⇒ 按分离判，✗ 不算物化缺件）", len(a.Missing)))
		for i, n := range a.Missing {
			if i >= 10 {
				out = append(out, fmt.Sprintf("      · …另 %d 件（同一格）", len(a.Missing)-10))
				break
			}
			out = append(out, fmt.Sprintf("      · %s（清单有 · 判树读不到 · 记录 blob %s）",
				n, aspShortBlob(a.List.Blobs[blobIndex(a.List.Names, n)])))
		}
	}
	return out
}

func blobIndex(names []string, s string) int {
	for i, n := range names {
		if n == s {
			return i
		}
	}
	return 0
}

func presentIndex(xs []string, s string) int {
	for i, x := range xs {
		if x == s {
			return i
		}
	}
	return 0
}

// aspShortBlob 人面短号（前 12 位；够看「是不是同一件的内容」）。
func aspShortBlob(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// aspSrcFingerprint 对输入面逐件取 blob sha ⇒ 摘要串。
// 返回 (指纹, 件数, 错误)；错误 ⇒ 调用方按「算不出 ⇒ 回退 mtime + 明写原因」处置（✗ 静默）。
//
// ★ 清单模式下（记录带可用清单）指纹改按**记录的名单**折叠：清单里的件在判树读得到就取判树的 blob，
// 读不到（判树缺件）就按**记录 blob** 代入 —— 于是「只少件、内容未变」⇒ 摘要与 `src_fp` 逐字相等
// （不判分离，正是本修要治的假红），而「任一件内容变了 / 多了件 / 工作树下少了件」⇒ 摘要必变（照旧红）。
func aspSrcFingerprint(root string, face []aspFileMT) (string, int, error) {
	if len(face) == 0 {
		return "", 0, fmt.Errorf("输入面空转（0 件）")
	}
	// ── 清单面优先（记录带 `src_fp_names_*`）：按**记录名单**在判树逐件取数 ──
	recFP, recFiles, _, _, _ := aspRecordSrcFP(root)
	a := aspAnalyzeFPNames(root, face, recFP, recFiles)
	aspFPNamesMemoSet(root, recFP, recFiles, a)
	if a.List.Status == "ok" {
		return a.Digest, a.Items, nil
	}
	// ── 旧路（记录无清单 / 清单不可回放 / 无记录）：按判树自己的名单比整串摘要 ──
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
	return aspSrcFingerprintOf(rels, blobs), len(rels), nil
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
// ★ withFP=true 时**连清单一起落**（`bin/build-info.src-fp-names.txt` + 两枚指针）—— 与真构建侧同形，
// 于是 ⑩a-⑩e 那几格走的就是「清单模式」那条路（✗ 不是只测旧路）。
// ★ 真构建侧写这两件的是 `scripts/build/cmd/zerg-build-all`（`writeBuildInfo` + `writeSrcFPNames`）；
// 本函数只服务自检，✗ 不参与判据（判据只读盘上的记录，✗ 不接受"自己造一个对的记录"来放行）。
func aspWriteSrcFPRecord(root, buildISO string, withFP bool) (string, string) {
	p := aspPyJoin(root, "bin", "build-info.json")
	_ = os.MkdirAll(aspPyJoin(root, "bin"), 0o755)
	_ = os.Remove(aspPyJoin(root, "bin", aspSrcFPNamesFile))
	fp, n := "", 0
	namesSHA, namesN := "", 0
	if withFP {
		if face, _, _, _ := aspCollectInputFace(root); len(face) > 0 {
			rels := make([]string, 0, len(face))
			for _, fm := range face {
				rels = append(rels, aspPyRelpath("", fm.path, root))
			}
			sort.Strings(rels)
			if blobs, err := aspBlobSHAs(root, rels); err == nil {
				fp, n = aspSrcFingerprintOf(rels, blobs), len(rels)
				namesSHA, namesN = aspWriteNameList(root, rels, blobs)
			}
		}
	}
	body := "{\n  \"version\": \"2.5.12\",\n  \"commit\": \"test\",\n  \"build_time\": \"" + buildISO + "\",\n"
	if fp != "" {
		body += "  \"src_fp\": \"" + fp + "\",\n  \"src_fp_files\": " + strconv.Itoa(n) + ",\n"
	}
	if namesSHA != "" {
		body += "  \"src_fp_names_sha256\": \"" + namesSHA + "\",\n  \"src_fp_names_files\": " + strconv.Itoa(namesN) + ",\n"
	}
	body += "  \"builder_host\": \"test\"\n}\n"
	_ = os.WriteFile(p, []byte(body), 0o644)
	return p, fp
}

// aspWriteNameList —— **自检专用**：把清单件写进夹具（`<root>/bin/build-info.src-fp-names.txt`）。
// 口径与构建侧 `writeSrcFPNames`（`scripts/build/cmd/zerg-build-all/src_fp.go`）逐字同
// （`<blob sha>	<路径>`、按路径升序、LF 结尾）。
func aspWriteNameList(root string, names, blobs []string) (string, int) {
	var b strings.Builder
	for i, n := range names {
		b.WriteString(blobs[i] + "	" + n + "\n")
	}
	_ = os.MkdirAll(aspPyJoin(root, "bin"), 0o755)
	_ = os.WriteFile(aspPyJoin(root, "bin", aspSrcFPNamesFile), []byte(b.String()), 0o644)
	sum := sha256.Sum256([]byte(b.String()))
	return aspSrcFPPrefix + hex.EncodeToString(sum[:]), len(names)
}

// aspWriteSrcFPRecordNoNames —— **自检专用**：造一枚「有 `src_fp` 但**没有清单**」的记录
// （= 本修之前产出的制品）⇒ 钉「回退：记录无清单」那一格。
func aspWriteSrcFPRecordNoNames(root, buildISO string) (string, string) {
	p := aspPyJoin(root, "bin", "build-info.json")
	_ = os.MkdirAll(aspPyJoin(root, "bin"), 0o755)
	_ = os.Remove(aspPyJoin(root, "bin", aspSrcFPNamesFile))
	fp, n := "", 0
	if face, _, _, _ := aspCollectInputFace(root); len(face) > 0 {
		rels := make([]string, 0, len(face))
		for _, fm := range face {
			rels = append(rels, aspPyRelpath("", fm.path, root))
		}
		sort.Strings(rels)
		if blobs, err := aspBlobSHAs(root, rels); err == nil {
			fp, n = aspSrcFingerprintOf(rels, blobs), len(rels)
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

// ═══════════════════════ 清单面的自检（回归牙 · P4b） ═══════════════════════
//
// 五格（都是本修要钉住的判据，✗ 不测「实现细节」）：
//
//	⑩f 物化索引树形态（`.git` 是符号链接）少带 1 件 ⇒ **rc=0**（旧行为在这一格必判「分离」= 假红）；
//	⑩g 同一棵物化树上改一件内容（不重建）⇒ **rc=1 并点名**（强度不降）；
//	⑩h 工作树形态删一件 ⇒ **rc=1**（「清单有 · 盘上无」= 件已删，✗ 不许被「判树缺件」豁免放过去）；
//	⑩i 旧记录（有 src_fp · 无清单）⇒ 走回退并**明写「回退：记录无清单」**；
//	⑩j 清单件被改坏（指针还在 · sha 不付）⇒ **明写「回退：清单不可回放」**且仍按整串摘要判（✗ 静默放行）。
func aspSrcFPNamesSelfTest(stdout io.Writer, tmp string) (int, int) {
	total, bad := 0, 0
	chk := func(name string, got, want any) {
		total++
		if !aspAnyEq(got, want) {
			bad++
			fmt.Fprintf(stdout, "  ✗ 断言失败：%s —— 得到 %s，期望 %s\n", name, aspRepr(got), aspRepr(want))
		}
	}
	const iso = "2026-09-28T10:00:00Z"

	// 夹具：真仓（core/a.go 已入库）＋ 在盘**未入库**的 core/b.go ⇒ 记录里 2 件。
	// `repo commit --only` 的物化树只会带索引里的那 1 件 —— 正是实测假红的那棵树。
	r := aspMkRepo(tmp, "srcfpnames", "// v1")
	_ = os.WriteFile(aspPyJoin(r, "core", "b.go"), []byte("package main\n// b\n"), 0o644)
	h, _ := aspGit(r, "rev-parse", "HEAD")
	art := aspFakeArtifact(r, "artn", aspFirst16(h), iso, false)
	_, recFP := aspWriteSrcFPRecord(r, iso, true)

	// ⑩f ★ matRoot 探针：同内容 · 少带 1 件 ⇒ rc=0（本修要治的病）
	mat := aspPyJoin(tmp, "srcfpnames-mat", ".zerg-gate-idx-selftest")
	_ = os.MkdirAll(aspPyJoin(mat, "core"), 0o755)
	if b, err := os.ReadFile(aspPyJoin(r, "core", "a.go")); err == nil {
		_ = os.WriteFile(aspPyJoin(mat, "core", "a.go"), b, 0o644)
	}
	_ = os.Symlink(aspPyJoin(r, ".git"), aspPyJoin(mat, ".git")) // 物化树的指纹：.git → 真仓
	_ = os.Symlink(aspPyJoin(r, "bin"), aspPyJoin(mat, "bin"))   // materializeIndex 同款补链（记录随 bin 过来）
	rcF, linesF, _ := aspJudge(mat, art)
	chk("⑩f 物化树少带 1 件（清单 2 · 判树 1）⇒ rc=0（旧行为≡分离=假红）", rcF, 0)
	chk("⑩f 走清单内容面（印「内容面（清单」且**不**判分离）",
		aspCountContains(linesF, "面B 内容面（清单 · src_fp_names · 逐件）")+aspCountContains(linesF, "分离（内容面不符）"), 1)
	chk("⑩f 判树缺件**单列** 1 件（✗ 混进分离）", aspCountContains(linesF, "面B 判树缺件：1 件"), 1)
	chk("⑩f 点名缺的那一件（core/b.go）", aspCountContains(linesF, "core/b.go（清单有 · 判树读不到"), 1)
	chk("⑩f 三格里「回退」那格写的是「无」（✗ 静默回退）", aspCountContains(linesF, "面B 回退：无"), 1)
	chk("⑩f 记录指纹没被改（判的是判树侧，不是记录侧）", recFP != "" && aspCountContains(linesF, recFP) == 1, true)

	// ⑩g 负控一：改一个输入面件的内容（不重建）⇒ rc=1 并点名那一件
	_ = os.WriteFile(aspPyJoin(mat, "core", "a.go"), []byte("package main\n// a 改了\n"), 0o644)
	rcG, linesG, _ := aspJudge(mat, art)
	chk("⑩g 负控一：物化树里改一件内容（不重建）⇒ rc=1", rcG, 1)
	chk("⑩g 判的是「内容面不符」", aspCountContains(linesG, "分离（内容面不符）"), 1)
	chk("⑩g 点名改的那一件（core/a.go · 记录 ⟷ 判树）", aspCountContains(linesG, "core/a.go（内容变了：记录"), 1)

	// ⑩h 工作树形态删一件 ⇒ 仍判分离（「判树缺件」豁免只给物化树形态）
	_ = os.Remove(aspPyJoin(r, "core", "b.go"))
	rcH, linesH, _ := aspJudge(r, art)
	chk("⑩h 工作树删一件（清单有 · 盘上无）⇒ rc=1（件已删 = 输入面变了）", rcH, 1)
	chk("⑩h 判树缺件那格写明「件已删 · 按分离判」", aspCountContains(linesH, "= **件已删** ⇒ 按分离判"), 1)

	// ⑩i 旧记录（有 src_fp · 无清单）⇒ 回退并明写
	r2 := aspMkRepo(tmp, "srcfpnames-old", "// v1")
	_ = os.WriteFile(aspPyJoin(r2, "core", "b.go"), []byte("package main\n// b\n"), 0o644)
	h2, _ := aspGit(r2, "rev-parse", "HEAD")
	art2 := aspFakeArtifact(r2, "artn2", aspFirst16(h2), iso, false)
	aspWriteSrcFPRecordNoNames(r2, iso)
	rcI, linesI, _ := aspJudge(r2, art2)
	chk("⑩i 旧记录（无清单）⇒ 明写「回退：记录无清单」", aspCountContains(linesI, aspNoNamesFallback), 1)
	chk("⑩i 旧记录仍按整串摘要判（同内容 ⇒ rc=0 · 判据没被放宽）", rcI, 0)

	// ⑩j 清单件被改坏（指针还在）⇒ 明写「清单不可回放」，按整串摘要判
	r3 := aspMkRepo(tmp, "srcfpnames-bad", "// v1")
	_ = os.WriteFile(aspPyJoin(r3, "core", "b.go"), []byte("package main\n// b\n"), 0o644)
	h3, _ := aspGit(r3, "rev-parse", "HEAD")
	art3 := aspFakeArtifact(r3, "artn3", aspFirst16(h3), iso, false)
	aspWriteSrcFPRecord(r3, iso, true)
	if b, err := os.ReadFile(aspPyJoin(r3, "bin", aspSrcFPNamesFile)); err == nil && len(b) > 0 {
		_ = os.WriteFile(aspPyJoin(r3, "bin", aspSrcFPNamesFile), b[:len(b)-1], 0o644) // 少一个字节 ⇒ sha 不符
	}
	_, linesJ, _ := aspJudge(r3, art3)
	chk("⑩j 清单件被改坏 ⇒ 明写「回退：清单不可回放」（✗ 拿坏清单判）",
		aspCountContains(linesJ, aspBrokenNamesFallback), 1)
	chk("⑩j 回退档仍印「时点面/内容指纹」之一，不冒充逐件结论",
		aspCountContains(linesJ, "面B 内容面（清单 · src_fp_names · 逐件）"), 0)
	return total, bad
}
