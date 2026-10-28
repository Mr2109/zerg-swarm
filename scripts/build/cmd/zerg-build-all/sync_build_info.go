// sync_build_info.go —— `--sync-build-info`（只配 `--only-cli` 档）· 2026-10-29。
//
// 病（实测）：`--only-cli` 按设计**不写** `bin/build-info.json`（逐字「其余制品与 build-info.json
// 一个字节未动」）⇒ 它重编出的 `bin/zerg` 内嵌 `build_time` 是**本趟**时刻，而记录里的 `build_time`
// 还是上一趟**全量档**那一枚。门74 面B 有一条硬前提：
//
//	`记录 build_time` ≠ `制品自报 build_time` ⇒ 判「记录与制品非同代」⇒ 回退时点面（明写原因）
//	（`check_artifact_source_parity.go` · fpNote「回退：记录与制品非同代」）
//
// ⇒ 只要走自举档（改命令面 → 只想重编命令面），面B 就从**内容指纹**掉回 **mtime 面**：mtime 面
// 在索引物化树（`.zerg-gate-idx-*`）里恒判落后（P4 的老病），且删件/同秒改都看不见。
//
// 修法（本件）：给自举档一枚**显式**旗标 `--sync-build-info`，把记录**就地**对齐到本趟：
//
//	① `build_time` 前移到本趟时刻（只许往前 —— 本趟时刻不晚于记录时**不动**，见 syncOnlyForward）；
//	② **同批重算 `src_fp` 全套**（`src_fp` / `src_fp_files` / `src_fp_names_sha256` /
//	   `src_fp_names_files` ＋ 清单件 `build-info.src-fp-names.txt`）—— 口径与全量档**同一份实现**
//	   （`src_fp.go` 的 `computeSrcFPDetail` / `writeSrcFPNames`）。
//	   ★ 为什么必须同批：只前移 `build_time` 不动 `src_fp` ⇒ 记录与制品的 `build_time` 对上了、
//	   内容指纹却是上一趟的 ⇒ 门74 面B 会**真红**（把红从「时点面回退」搬到「内容面不符」）。
//	③ 写 `synced{at, reason, from}` 留痕（`from` = 原 `build_time`）—— 谁都能看出这枚记录被前移过；
//	④ `version` / `commit` / `origin` / `builder_host` **一字不动**：sync 不改身份（改了就是伪造制品来历）；
//	⑤ **键集用「读入—合并—写回」**，不是固定闭集：读旧记录 ⇒ 只覆盖本件管的键 ⇒ 其余键（含本件
//	   不认识的键）**原样保留**。★ 血证：原设计（38 号补丁）的 `known` 闭集只有 6 键，而真记录是
//	   9 键（多 4 个 `src_fp*`）⇒ 原样落会拒掉**每一份**真记录（rc=1）。
//	   本件走 `biOrdered`（有序键值对 · 值保原始字节）⇒ 未知键不只「还在」，连**字节**都没换。
//	⑥ **fail-closed**：`src_fp` 算不出 / 清单写不出 ⇒ **不写 `synced`、不改 `build_time`**，
//	   明写告警并 rc=1（半套记录比不动更坏：记录指向一份算不出内容的指纹 = 门侧只能回退）。
//
// ★ 边界（与 `--only-cli` 原设计的关系）：
//
//	· **不加旗标** ⇒ 本文件一个函数都不被调用（flag 缺省 false）⇒ `--only-cli` 行为**逐字节不变**
//	  （含「build-info.json 一个字节未动」那句原话）；全量档 / `--only-core` / `--only-compat` /
//	  `--only-agentd` 一律**不认**这枚旗标（给了 ⇒ 用法错 rc=64，不猜谁优先）。
//	· 加旗标 ⇒ 记录**只**动这两类：`build_time` + `src_fp` 全套 + `synced`。不重建任何其它制品、
//	  不动 `commit`/`origin`、不碰 `bin/` 里的另外四件。
//
// ★ 与门74 的关系：本件**只保证数据面自洽**（记录 ⟷ 本趟重编的命令面同代、内容指纹新鲜）。
// 判据面一格未动 —— 输入面真变了（而制品没含）时面B 照旧**必红并点名**（负控见验收）。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"zerg-build/internal/zgb"
)

const (
	// syncBIKey —— 留痕键名（门74 今天**不读**它；它只是给人看的账，✗ 不进任何判据）。
	syncBIKey = "synced"
	// syncBIReason —— `synced.reason` 的定值：一句话说清「为什么这枚记录被前移」。
	syncBIReason = "--only-cli 重编命令面后同步记录（只前移 build_time + 同批重算 src_fp 全套）"
	// syncBIRecordName —— 记录件名（与 `writeBuildInfo` 同一份落点口径）。
	syncBIRecordName = "build-info.json"
)

// biField —— 记录里的**一个键**：键名 + 值的**原始字节**。
//
// 为什么不反序列化成 `map[string]any` 再 Marshal 回去：
//
//	① 数字会掉精度（`map[string]any` 把整数解成 float64）⇒ 本件「原样保留未知键」就可能改掉别人的数；
//	② 对象键序会变成字典序 ⇒ 一份「只该动 4 个键」的改写把整份记录的字节顺序也重排了（diff 面骗人）。
//
// 保原始字节 ⇒ 未触及的键**逐字节**不变（验收里 key 集合差集为空 + 值字节相同）。
type biField struct {
	Key string
	Raw json.RawMessage
}

// biOrdered —— 有序、值保原始字节的顶层对象（记录只有顶层键这一层需要保序）。
type biOrdered struct{ Fields []biField }

// get 取一个键的原始值（不存在 ⇒ ok=false）。
func (r *biOrdered) get(key string) (json.RawMessage, bool) {
	for _, f := range r.Fields {
		if f.Key == key {
			return f.Raw, true
		}
	}
	return nil, false
}

// set 覆盖已有键（**原位**，键序不变）或把新键**追加到尾部**（✗ 插中间：老消费者按行读）。
func (r *biOrdered) set(key string, raw []byte) {
	for i := range r.Fields {
		if r.Fields[i].Key == key {
			r.Fields[i].Raw = append(json.RawMessage(nil), raw...)
			return
		}
	}
	r.Fields = append(r.Fields, biField{Key: key, Raw: append(json.RawMessage(nil), raw...)})
}

// keys 现键集（诊断用：打印「原记录 N 键全部保留」）。
func (r *biOrdered) keys() []string {
	out := make([]string, 0, len(r.Fields))
	for _, f := range r.Fields {
		out = append(out, f.Key)
	}
	return out
}

// parseBIOrdered 把记录正文读成有序键值对（只认**顶层对象**）。
// 拒：顶层不是对象 / 键重复 / JSON 坏 / 尾随多余内容 —— 这四种都说明「这份记录不是本件以为的那份」，
// 拿它当底稿就地改写的风险大于收益（fail-closed：拒写并明写原因）。
func parseBIOrdered(b []byte) (*biOrdered, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("不是合法 JSON（%v）", err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("顶层不是对象（读到 %v）", tok)
	}
	out := &biOrdered{}
	seen := map[string]bool{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("读键失败（%v）", err)
		}
		k, ok := kt.(string)
		if !ok {
			return nil, fmt.Errorf("键不是字符串（读到 %v）", kt)
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, fmt.Errorf("读键 %q 的值失败（%v）", k, err)
		}
		if seen[k] {
			return nil, fmt.Errorf("键 %q 出现两次 ⇒ 记录自相矛盾", k)
		}
		seen[k] = true
		out.Fields = append(out.Fields, biField{Key: k, Raw: raw})
	}
	if _, err := dec.Token(); err != nil { // 收尾的 '}'
		return nil, fmt.Errorf("读不了对象结尾（%v）", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("对象之后还有多余内容 ⇒ 不是一份记录")
	}
	return out, nil
}

// marshal 写成与 `writeBuildInfo` 同一形态的正文（2 空格缩进 · 键序保持 · LF 结尾）。
func (r *biOrdered) marshal() []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	for i, f := range r.Fields {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("  ")
		kb, _ := json.Marshal(f.Key)
		b.Write(kb)
		b.WriteString(": ")
		b.Write(f.Raw)
	}
	b.WriteString("\n}\n")
	return b.Bytes()
}

// jsonStr / jsonInt 造「值」的原始字节（✗ 手搓引号：路径/理由里可能出现需转义的字符）。
func jsonStr(s string) []byte {
	b, _ := json.Marshal(s)
	return b
}

// sha256Hex 正文的 sha256 十六进制小写（清单件的「指针值」口径 · 与 `writeSrcFPNames` 同）。
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func jsonInt(n int) []byte {
	b, _ := json.Marshal(n)
	return b
}

// syncOnlyForward —— 「只许往前」：返回该写的 `build_time` 与「是否真前进了」。
//
// 口径（两条都必要）：
//
//	· 记录无 `build_time` / 不是字符串 ⇒ 用本趟时刻（记录本来就缺这一格，谈不上「往后」）；
//	· 本趟时刻 **不晚于** 记录 ⇒ **不动**（`SOURCE_DATE_EPOCH` 冻在过去、或同一秒内重跑——
//	  把时间往回拨会让门74 面B 的「同代」判定与本趟制品对不上，等于自造一架红）。
//
// ★ 时间串是可比的：`buildTimeNow()` 恒产 `2006-01-02T15:04:05Z`（定长 · UTC · 字典序即时间序）。
func syncOnlyForward(prev, now string) (string, bool) {
	if prev == "" {
		return now, true
	}
	if now > prev {
		return now, true
	}
	return prev, false
}

// syncBuildInfoRecord —— `--only-cli --sync-build-info` 的写面（唯一入口）。
//
// 入参：root = 仓根（算 src_fp 用）· dir = 记录所在目录（`bin/`，`--dist` 档 `dist/<版本>/`）。
// 退码：0 = 已写并回读自证 · 1 = 拒写/写坏（fail-closed · **记录一个字节未动**或已明确告警）。
//
// ★ 顺序（三条都是硬约束）：
//
//	① **先算完、再落盘**：`computeSrcFPDetail` → `srcFPNamesBody` → 合并 → 序列化，全部在内存里成功
//	   之后才碰盘 ⇒ 「算不出」这一档不可能留下半套记录；
//	② **先写清单、再写记录**：反序会出现「指针在、件不在」的悬空记录（与全量档同一条规矩）；
//	③ **写后回读自证**：重新从盘上读回并逐项核（键集 ⊇ 原键集 · `build_time` == 该写的 ·
//	   `src_fp` == 刚算的 · 清单指针 == 清单件的 sha256）—— 拿「写成功」当唯一判据是不够的。
func syncBuildInfoRecord(root, dir, buildTime string, stdout, stderr io.Writer) int {
	recPath := filepath.Join(dir, syncBIRecordName)
	rel := zgb.RelTo(root, recPath)

	oldBytes, err := os.ReadFile(recPath)
	if err != nil {
		fmt.Fprintf(stderr, "❌ --sync-build-info：读不到记录 %s（%v）⇒ 拒写（sync 只**就地对齐**已有记录，✗ 不凭空造一份）\n", rel, err)
		return 1
	}
	rec, err := parseBIOrdered(oldBytes)
	if err != nil {
		fmt.Fprintf(stderr, "❌ --sync-build-info：%s 读不成对象（%v）⇒ 拒就地改写（一份读不懂的记录，改它 = 猜）\n", rel, err)
		return 1
	}
	oldKeys := rec.keys()

	// ── ① 先算 src_fp 全套（算不出 ⇒ 到此为止：不写 synced、不改 build_time）──
	detail, fpErr := computeSrcFPDetail(root)
	if fpErr != nil {
		fmt.Fprintf(stderr, "❌ --sync-build-info：src_fp 算不出（%v）⇒ **不写 synced、不改 build_time**（%s 一个字节未动）\n", fpErr, rel)
		fmt.Fprintln(stderr, "   ★ 为什么整趟不动：只前移 build_time 而内容指纹还是旧的那枚 ⇒ 门74 面B 会判「内容面不符」（把红从时点面搬到内容面）")
		return 1
	}
	namesBody, nErr := srcFPNamesBody(detail)
	if nErr != nil {
		fmt.Fprintf(stderr, "❌ --sync-build-info：输入面清单造不出（%v）⇒ **不写 synced、不改 build_time**（%s 一个字节未动）\n", nErr, rel)
		fmt.Fprintln(stderr, "   ★ 为什么整趟不动：清单是「该是哪几件」的唯一记录；缺它 ⇒ 门74 面B 只能回退整串摘要（判树缺件与内容变化分不开）")
		return 1
	}
	namesSHA := srcFPPrefix + sha256Hex(namesBody)
	// ── ② 合并（只覆盖本件管的键；其余键、含未知键，原样保留）──
	prevBuild := ""
	if raw, ok := rec.get("build_time"); ok {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			prevBuild = s
		}
	}
	newBuild, moved := syncOnlyForward(prevBuild, buildTime)
	if moved {
		rec.set("build_time", jsonStr(newBuild))
	}
	rec.set(srcFPKey, jsonStr(detail.FP))
	rec.set(srcFPFilesKey, jsonInt(detail.Files))
	rec.set(srcFPNamesSHAKey, jsonStr(namesSHA))
	rec.set(srcFPNamesFilesKey, jsonInt(len(detail.Names)))
	// 留痕：at = 本趟时刻（哪怕 build_time 没前进也记 —— 「跑过 sync」这件事本身要留账）·
	//       from = 被前移掉的那枚（空 ⇒ 原记录本来就没有 build_time）。
	// ★ 前缀给 `"  "`：本件按「`  "key": <raw>`」拼正文，后缀行不补前缀的话内层键会顶格（记录读起来像被削平）。
	synced, _ := json.MarshalIndent(map[string]string{
		"at":     buildTime,
		"reason": syncBIReason,
		"from":   prevBuild,
	}, "  ", "  ")
	rec.set(syncBIKey, synced)

	newBytes := rec.marshal()
	// 预检：合并后的正文必须自己读得回来，且键集**只增不减**（✗ 静默丢键）。
	if chk, err := parseBIOrdered(newBytes); err != nil {
		fmt.Fprintf(stderr, "❌ --sync-build-info：合并后的记录读不回来（%v）⇒ 拒写\n", err)
		return 1
	} else if missing := keysMissing(chk.keys(), oldKeys); len(missing) > 0 {
		fmt.Fprintf(stderr, "❌ --sync-build-info：合并会丢掉原键 %v ⇒ 拒写（未知键必须原样保留）\n", missing)
		return 1
	}

	// ── ③ 先写清单（旧清单留底，随后若记录写失败则原样回滚）──
	namesPath := filepath.Join(dir, srcFPNamesFileName)
	oldNames, oldNamesErr := os.ReadFile(namesPath)
	if err := os.WriteFile(namesPath, namesBody, 0o644); err != nil {
		fmt.Fprintf(stderr, "❌ --sync-build-info：写清单 %s 失败（%v）⇒ 不写记录（%s 一个字节未动）\n",
			zgb.RelTo(root, namesPath), err, rel)
		return 1
	}

	// ── ④ 写记录（临时件 + rename：读者要么看到旧整份、要么看到新整份）──
	if err := writeFileAtomic(recPath, newBytes); err != nil {
		if oldNamesErr == nil {
			_ = os.WriteFile(namesPath, oldNames, 0o644) // 回滚清单 ⇒ 记录与清单仍是原来那一对
		}
		fmt.Fprintf(stderr, "❌ --sync-build-info：写 %s 失败（%v）⇒ 已回滚清单，记录一个字节未动\n", rel, err)
		return 1
	}

	// ── ⑤ 写后回读自证（拿「写成功」当唯一判据不够）──
	back, err := os.ReadFile(recPath)
	if err != nil {
		fmt.Fprintf(stderr, "❌ --sync-build-info：写后回读 %s 失败（%v）⇒ 已写不可信，请人工核\n", rel, err)
		return 1
	}
	if err := verifySyncedRecord(back, oldKeys, newBuild, detail.FP, detail.Files, namesSHA, len(detail.Names)); err != nil {
		fmt.Fprintf(stderr, "❌ --sync-build-info：写后回读自证失败（%v）⇒ 已写不可信，请人工核（%s）\n", err, rel)
		return 1
	}

	// ── 报账 ──
	if moved {
		fmt.Fprintf(stdout, "   🕒 %s：build_time %s ⇒ %s（只前移 · 本趟时刻）\n", rel, prevBuildOrDash(prevBuild), newBuild)
	} else {
		fmt.Fprintf(stdout, "   🕒 %s：build_time 保持 %s（本趟时刻 %s 不晚于它 ⇒ 「只许往前」不动它）\n", rel, prevBuildOrDash(prevBuild), buildTime)
	}
	fmt.Fprintf(stdout, "   🧬 %s：src_fp=%s（输入面 %d 件 · 与全量档同一份实现现算）\n", rel, detail.FP, detail.Files)
	fmt.Fprintf(stdout, "   📋 %s：src_fp_names_sha256=%s（清单 %d 件 ⇒ %s）\n",
		rel, namesSHA, len(detail.Names), zgb.RelTo(root, namesPath))
	fmt.Fprintf(stdout, "   📌 %s：synced{at=%s, from=%s}—— 原记录 %d 键全部保留（未知键未删未改）\n",
		rel, buildTime, prevBuildOrDash(prevBuild), len(oldKeys))
	return 0
}

// verifySyncedRecord 写后回读自证：五项逐项核（任何一项不过 ⇒ 已写不可信）。
func verifySyncedRecord(back []byte, oldKeys []string, wantBuild, wantFP string, wantFiles int, wantNamesSHA string, wantNamesN int) error {
	rec, err := parseBIOrdered(back)
	if err != nil {
		return err
	}
	if missing := keysMissing(rec.keys(), oldKeys); len(missing) > 0 {
		return fmt.Errorf("回读的记录缺原键 %v", missing)
	}
	strAt := func(key string) (string, error) {
		raw, ok := rec.get(key)
		if !ok {
			return "", fmt.Errorf("回读的记录无 %q", key)
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", fmt.Errorf("%q 不是字符串（%v）", key, err)
		}
		return s, nil
	}
	intAt := func(key string) (int, error) {
		raw, ok := rec.get(key)
		if !ok {
			return 0, fmt.Errorf("回读的记录无 %q", key)
		}
		var n int
		if err := json.Unmarshal(raw, &n); err != nil {
			return 0, fmt.Errorf("%q 不是整数（%v）", key, err)
		}
		return n, nil
	}
	if got, err := strAt("build_time"); err != nil || got != wantBuild {
		return fmt.Errorf("build_time 回读 %q（该是 %q · %v）", got, wantBuild, err)
	}
	if got, err := strAt(srcFPKey); err != nil || got != wantFP {
		return fmt.Errorf("src_fp 回读 %q（该是 %q · %v）", got, wantFP, err)
	}
	if got, err := intAt(srcFPFilesKey); err != nil || got != wantFiles {
		return fmt.Errorf("src_fp_files 回读 %d（该是 %d · %v）", got, wantFiles, err)
	}
	if got, err := strAt(srcFPNamesSHAKey); err != nil || got != wantNamesSHA {
		return fmt.Errorf("src_fp_names_sha256 回读 %q（该是 %q · %v）", got, wantNamesSHA, err)
	}
	if got, err := intAt(srcFPNamesFilesKey); err != nil || got != wantNamesN {
		return fmt.Errorf("src_fp_names_files 回读 %d（该是 %d · %v）", got, wantNamesN, err)
	}
	raw, ok := rec.get(syncBIKey)
	if !ok {
		return fmt.Errorf("回读的记录无 synced 留痕")
	}
	var sv struct {
		At     string `json:"at"`
		Reason string `json:"reason"`
		From   string `json:"from"`
	}
	if err := json.Unmarshal(raw, &sv); err != nil {
		return fmt.Errorf("synced 不是对象（%v）", err)
	}
	if sv.At == "" || sv.Reason == "" {
		return fmt.Errorf("synced 缺 at/reason（at=%q reason=%q）", sv.At, sv.Reason)
	}
	return nil
}

// keysMissing —— b 里缺了 a 的那些键（kept 序）。
func keysMissing(have, want []string) []string {
	set := map[string]bool{}
	for _, k := range have {
		set[k] = true
	}
	var out []string
	for _, k := range want {
		if !set[k] {
			out = append(out, k)
		}
	}
	return out
}

// writeFileAtomic —— 同目录临时件 + rename（同盘 rename 是原子的）⇒ 读者不见半份记录。
func writeFileAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".build-info.*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // rename 成功则已经是空操作
	if _, err := f.Write(body); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// prevBuildOrDash —— 人面词：原记录没有 build_time ⇒ 打 `（无）` 而不是空串（空串会被读成「读坏了」）。
func prevBuildOrDash(s string) string {
	if s == "" {
		return "（无）"
	}
	return s
}
