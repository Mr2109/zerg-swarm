// farm.go —— 数据面挂载：硬链农场 + 一次挂载（N 次 bind ⇒ 1 次）。
//
// 病：一个茧要看见 N 个依赖 ⇒ N 条 OrchestrateMount ⇒ 后端 N 次 bind（nsjail 侧是
// N 个 `--bindmount_ro`，每条一次 mount(2)）⇒ N 个挂载点。个数一多既慢又易错
// （重名/嵌套/挂到一半失败留半套）。
//
// 解：先把这 N 条依赖**照茧内路径**在宿主侧拼成一棵硬链树（农场），再对农场根
// **只挂一次**（⇒ 茧内 /data）。茧内路径一字不变：农场里的相对路径就是 /data 下的
// 相对路径（/data/<ns>/<件>）。
//
// 四条硬口径（✗ 不为省一次 mount 破任何一条）：
//
//	① 只读：只有 RO 的挂载才进农场；农场根**恒以 RO 挂**。农场里是硬链 ⇒ 与源共享
//	   inode ⇒ 任何可写路径都等于直写源（blob 侧 CAS 对象本身是 0444）。
//	② 不可反向写回源：**只对「源自身没有任何写位」的普通文件建硬链**；源带写位
//	   ⇒ 退化成复制（落 0444），并逐条记进报告 + 打日志（✗ 静默）。
//	③ 跨设备：硬链 EXDEV ⇒ 复制兜底，逐条记 FarmFallback{Kind:"cross_device"} 并打日志。
//	④ 全有或全无：农场建不起来 / 挂不上 ⇒ **整体退回逐条挂载**（同样打日志），
//	   ✗ 静默少挂几条。
//
// ★ 农场目录不建 0555 而建 0755：0555 的目录会让 os.RemoveAll 在 Destroy 时
//
//	`unlinkat … permission denied`（实测），农场反而清不掉。只读由**那一次 RO 挂载**
//	负责（件级另加 0444 兜底）。
package cocoon

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// FarmDirName —— 农场根在茧根（Instance.Root）下的固定目录名。
	FarmDirName = "data-farm"
	// FarmInnerRoot —— 农场整根在茧内的落点；与 DataMountInnerPrefix 同源。
	FarmInnerRoot = "/data"
)

// 农场降级原因（✗ 用自由文本当判据：日志与报告都要能按类统计）。
const (
	// FarmFallbackCrossDevice —— 硬链返回 EXDEV（源与农场不同卷）。
	FarmFallbackCrossDevice = "cross_device"
	// FarmFallbackWritableSrc —— 源带写位；硬链会把「写农场」变成「写源」，改复制。
	FarmFallbackWritableSrc = "writable_source"
	// FarmFallbackLinkFailed —— 其它硬链失败（EPERM/EMLINK/ENOTSUP…）。
	FarmFallbackLinkFailed = "link_failed"
)

// FarmFallback —— 一条「本该硬链、实际复制」的记录（降级的可查凭据）。
type FarmFallback struct {
	// Rel —— 农场内相对路径（= 茧内 /data 下的路径）。
	Rel string `json:"rel"`
	// Kind —— cross_device / writable_source / link_failed。
	Kind string `json:"kind"`
	// Err —— 原始错误（可空：writable_source 是判定，不是错误）。
	Err string `json:"err,omitempty"`
}

// FarmReport —— 一次建农场的读数（日志、测试、验收都读它，✗ 各自再算一遍）。
type FarmReport struct {
	// Root —— 农场根（宿主绝对路径）。
	Root string `json:"root"`
	// Sources —— 进农场的依赖条数。
	Sources int `json:"sources"`
	// Entries —— 农场里的文件条数（= Linked + Copied）。
	Entries int `json:"entries"`
	// Linked —— 硬链成功条数。
	Linked int `json:"linked"`
	// Copied —— 复制条数（降级）。
	Copied int `json:"copied"`
	// Bytes —— 复制字节数。
	Bytes int64 `json:"bytes"`
	// Dirs —— 农场里建的目录数。
	Dirs int `json:"dirs"`
	// Mounts —— 农场化后的挂载次数（恒 1；N=0 时不建农场）。
	Mounts int `json:"mounts"`
	// BuildMS —— 建农场耗时（毫秒）。
	BuildMS float64 `json:"build_ms"`
	// Fallbacks —— 逐条降级记录（✗ 只留计数：要能定位到件）。
	Fallbacks []FarmFallback `json:"fallbacks,omitempty"`
}

// Degraded —— 是否发生过降级（有件走了复制兜底）。
func (r FarmReport) Degraded() bool { return r.Copied > 0 }

// Summary —— 一行可观测摘要（日志用；字段与报告同源）。
func (r FarmReport) Summary() string {
	return fmt.Sprintf("硬链农场就绪 %s：%d 条依赖 ⇒ %d 次挂载；硬链 %d／复制 %d（%d 字节，%d 目录）；%.1fms",
		r.Root, r.Sources, r.Mounts, r.Linked, r.Copied, r.Bytes, r.Dirs, r.BuildMS)
}

// FarmGroup —— PlanFarm 的切分结果。
type FarmGroup struct {
	// Mounts —— 进农场的挂载（≥2 条且全 RO）。
	Mounts []OrchestrateMount
	// Rest —— 不进农场的挂载（照旧逐条挂）。
	Rest []OrchestrateMount
	// Skip —— 非空 = 这一次不建农场，值是原因（调用方必须把它打出来）。
	Skip string
}

// PlanFarm —— 把挂载表切成「进农场」与「逐条挂」两半。
//
// 进农场要**全部**满足（✗ 逐条凑）：
//   - 落点在 /data 之下：其它落点（/usr、/run…）一次挂整根会遮住别的面；
//   - RO：农场是硬链，可写就等于直写源；
//   - ≥2 条：1 条时农场只多一层硬链，没有收益；
//   - 相对路径两两不重名、不嵌套：后挂的会盖住先挂的。
//
// 任一不满足 ⇒ 整组退回逐条挂载（Skip 说明原因）。✗ 只把「能进的那几条」塞进农场：
// 半农场会让同一棵 /data 树一半来自农场、一半来自另一条 bind，排查时无从下手。
func PlanFarm(mounts []OrchestrateMount) FarmGroup {
	var data, rest []OrchestrateMount
	for _, m := range mounts {
		if m.Inner == FarmInnerRoot || strings.HasPrefix(m.Inner, FarmInnerRoot+"/") {
			data = append(data, m)
			continue
		}
		rest = append(rest, m)
	}
	if len(data) == 0 {
		return FarmGroup{Rest: mounts, Skip: "没有 " + FarmInnerRoot + " 下的依赖"}
	}
	if len(data) < 2 {
		return FarmGroup{Rest: mounts,
			Skip: fmt.Sprintf("%s 下只有 %d 条依赖（<2，农场无收益）", FarmInnerRoot, len(data))}
	}
	rels := make([]string, 0, len(data))
	for _, m := range data {
		if !m.RO {
			return FarmGroup{Rest: mounts,
				Skip: fmt.Sprintf("数据面里有可写挂载（%s ⇒ %s）：农场是硬链，写会串改源", m.Host, m.Inner)}
		}
		rel, err := farmRel(m.Inner)
		if err != nil {
			return FarmGroup{Rest: mounts, Skip: err.Error()}
		}
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for i := 1; i < len(rels); i++ {
		if rels[i] == rels[i-1] {
			return FarmGroup{Rest: mounts,
				Skip: fmt.Sprintf("茧内落点重复 %q（后挂会盖先挂）", FarmInnerRoot+"/"+rels[i])}
		}
		if strings.HasPrefix(rels[i], rels[i-1]+"/") {
			return FarmGroup{Rest: mounts,
				Skip: fmt.Sprintf("茧内落点嵌套 %q ⊂ %q（后挂会盖先挂）", rels[i], rels[i-1])}
		}
	}
	return FarmGroup{Mounts: data, Rest: rest}
}

// farmRel —— 茧内 /data/<rel> ⇒ 农场内相对路径；不在 /data 下或含空段/上跳 ⇒ 拒。
func farmRel(inner string) (string, error) {
	p := path.Clean(inner)
	if p == FarmInnerRoot {
		return "", fmt.Errorf("茧内落点 %q 就是 %s 本身（整根进农场 = 遮住一切）", inner, FarmInnerRoot)
	}
	prefix := FarmInnerRoot + "/"
	if !strings.HasPrefix(p, prefix) {
		return "", fmt.Errorf("茧内落点 %q 不在 %s 之下（农场只收数据面）", inner, prefix)
	}
	rel := strings.TrimPrefix(p, prefix)
	if rel == "" || rel == "." {
		return "", fmt.Errorf("茧内落点 %q 就是 %s 本身（整根进农场 = 遮住一切）", inner, FarmInnerRoot)
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("茧内落点 %q 含空段/上跳（拒进农场）", inner)
		}
	}
	return rel, nil
}

// BuildFarm —— 把 mounts（必须全 RO、落点都在 /data 下）按茧内路径建成 dst 下的
// 硬链树。返回的 FarmReport 是这次建的读数；失败时报告可能只填了一半（调用方
// 应当整次退回逐条挂载，✗ 拿半套农场去挂）。
func BuildFarm(dst string, mounts []OrchestrateMount, logf func(string)) (FarmReport, error) {
	rep := FarmReport{Root: dst, Sources: len(mounts), Mounts: 1}
	t0 := time.Now()
	if strings.TrimSpace(dst) == "" {
		return rep, fmt.Errorf("cocoon: 农场根为空")
	}
	if len(mounts) == 0 {
		return rep, fmt.Errorf("cocoon: 农场没有依赖可建")
	}
	if err := resetFarmDir(dst, logf); err != nil {
		return rep, err
	}
	for _, m := range mounts {
		if !m.RO {
			return rep, fmt.Errorf("cocoon: 农场只收只读挂载（%s ⇒ %s 被要求可写）", m.Host, m.Inner)
		}
		if strings.TrimSpace(m.Host) == "" {
			return rep, fmt.Errorf("cocoon: 农场依赖 %s 的宿主路径为空", m.Inner)
		}
		rel, err := farmRel(m.Inner)
		if err != nil {
			return rep, err
		}
		if err := mirrorInto(dst, rel, m.Host, &rep, logf); err != nil {
			return rep, err
		}
	}
	rep.Entries = rep.Linked + rep.Copied
	rep.BuildMS = float64(time.Since(t0).Microseconds()) / 1000.0
	return rep, nil
}

// resetFarmDir —— 清掉上一代农场再建。残留件会被读成「依赖里真有这件」= 假可见。
//
// ★ 先改名再删：删到一半崩了，dst 也不会是半套（校验方只看 dst）。
func resetFarmDir(dst string, logf func(string)) error {
	if st, err := os.Lstat(dst); err == nil {
		if !st.IsDir() {
			return fmt.Errorf("cocoon: 农场根 %s 已存在且不是目录", dst)
		}
		stale := dst + ".stale-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(dst, stale); err != nil {
			return fmt.Errorf("cocoon: 退旧农场失败：%w", err)
		}
		if err := os.RemoveAll(stale); err != nil {
			farmLog(logf, "退旧农场 %s 没删干净（不影响本次；Destroy 会连茧根一起收）：%v", stale, err)
		}
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return fmt.Errorf("cocoon: 建农场根 %s：%w", dst, err)
	}
	return nil
}

// mirrorInto —— 把宿主的一件/一棵树照 rel 落进农场。
func mirrorInto(dst, rel, src string, rep *FarmReport, logf func(string)) error {
	st, err := os.Lstat(src)
	if err != nil {
		return fmt.Errorf("cocoon: 农场依赖 %s 取不到：%w", src, err)
	}
	if st.IsDir() {
		return mirrorDir(dst, rel, src, rep, logf)
	}
	if !st.Mode().IsRegular() {
		// 符号链接/设备件：照抄进农场要么指错宿主路径、要么语义不同 ⇒ 整次退回逐条挂。
		return fmt.Errorf("cocoon: 农场不收非常规件（%s 是 %s）⇒ 整次退回逐条挂载",
			src, st.Mode().Type())
	}
	return placeFile(dst, rel, src, st, rep, logf)
}

// mirrorDir —— 递归照抄一棵依赖树（ReadDir 已按名排序 ⇒ 农场布局可复现）。
func mirrorDir(dst, rel, src string, rep *FarmReport, logf func(string)) error {
	if rel != "" {
		if err := os.MkdirAll(filepath.Join(dst, filepath.FromSlash(rel)), 0o755); err != nil {
			return fmt.Errorf("cocoon: 农场建目录 %s：%w", rel, err)
		}
		rep.Dirs++
	}
	ents, err := os.ReadDir(src)
	if err != nil {
		return fmt.Errorf("cocoon: 读依赖目录 %s：%w", src, err)
	}
	for _, e := range ents {
		childRel := e.Name()
		if rel != "" {
			childRel = rel + "/" + e.Name()
		}
		if err := mirrorInto(dst, childRel, filepath.Join(src, e.Name()), rep, logf); err != nil {
			return err
		}
	}
	return nil
}

// placeFile —— 落一件：能硬链就硬链（零拷贝、与源共享 inode）；否则复制并记账。
func placeFile(dst, rel, src string, st os.FileInfo, rep *FarmReport, logf func(string)) error {
	target := filepath.Join(dst, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("cocoon: 农场建目录 %s：%w", path.Dir(rel), err)
	}

	var linkErr error
	if st.Mode().Perm()&0o222 != 0 {
		// ★ 源带写位 ⇒ 硬链之后「写农场」等于「写源」，只读承诺就只剩挂载这一层。
		//   这一档坚决复制（0444），并把判定记下来 —— 它不是错误，但必须可观测。
		fb := FarmFallback{Rel: rel, Kind: FarmFallbackWritableSrc,
			Err: fmt.Sprintf("源 %s 模式 %04o 带写位", src, st.Mode().Perm())}
		rep.Fallbacks = append(rep.Fallbacks, fb)
		farmLog(logf, "农场降级 copy（%s）：%s ⇒ %s（%s）",
			fb.Kind, src, rel, fb.Err)
		return copyIntoFarm(src, target, rel, fb.Kind, rep)
	}

	linkErr = farmLink(src, target)
	if linkErr == nil {
		rep.Linked++
		return nil
	}
	kind := FarmFallbackLinkFailed
	if isCrossDevice(linkErr) {
		kind = FarmFallbackCrossDevice
	}
	msg := linkErr.Error()
	rep.Fallbacks = append(rep.Fallbacks, FarmFallback{Rel: rel, Kind: kind, Err: msg})
	farmLog(logf, "农场降级 copy（%s）：%s ⇒ %s（%v）", kind, src, rel, linkErr)
	return copyIntoFarm(src, target, rel, kind, rep)
}

// copyIntoFarm —— 复制兜底（落 0444、逐条记账）。
func copyIntoFarm(src, target, rel, kind string, rep *FarmReport) error {
	n, err := copyFileRO(src, target)
	if err != nil {
		return fmt.Errorf("cocoon: 农场复制 %s（%s）：%w", rel, kind, err)
	}
	rep.Copied++
	rep.Bytes += n
	return nil
}

// copyFileRO —— 以 0444 复制一件（目标必须不存在；半途失败清掉残件）。
func copyFileRO(src, dst string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o444)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if err != nil {
		out.Close()
		os.Remove(dst)
		return 0, err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(dst)
		return 0, err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return 0, err
	}
	return n, nil
}

// farmLink —— 硬链注入点（测试用来制造 EXDEV：生产恒为 os.Link）。
var farmLink = os.Link

// farmLog —— 日志出口：logf 为空也要落到 stderr。降级**不得静默**（硬约束）。
func farmLog(logf func(string), format string, args ...any) {
	line := "cocoon: " + fmt.Sprintf(format, args...)
	if logf != nil {
		logf(line)
		return
	}
	fmt.Fprintln(os.Stderr, line)
}

// mountFarm —— 试一次「硬链农场 + 一次挂载」。
//
// 返回**还需要逐条挂**的挂载表：农场成功 ⇒ 只有 Rest；不可用/失败 ⇒ 全部原挂载
// （调用方照旧逐条挂）。任何退回都在这里打过日志（✗ 静默降级）。
func mountFarm(ctx context.Context, be Backend, inst Instance, mounts []OrchestrateMount,
	logf func(string)) []OrchestrateMount {
	g := PlanFarm(mounts)
	if len(g.Mounts) == 0 {
		if len(mounts) > 0 && g.Skip != "" {
			farmLog(logf, "硬链农场跳过（%s）⇒ 逐条挂载 %d 条", g.Skip, len(mounts))
		}
		return mounts
	}
	if strings.TrimSpace(inst.Root) == "" {
		farmLog(logf, "硬链农场跳过（茧根为空：该后端不落盘）⇒ 逐条挂载 %d 条", len(mounts))
		return mounts
	}

	root := filepath.Join(inst.Root, FarmDirName)
	rep, err := BuildFarm(root, g.Mounts, logf)
	if err != nil {
		os.RemoveAll(root) // 半套农场不留：下次会当残留件读
		farmLog(logf, "硬链农场建不起来（%v）⇒ 退回逐条挂载 %d 条", err, len(mounts))
		return mounts
	}
	// ★ 农场根恒以 RO 挂载：农场是硬链，可写就等于直写源。
	if err := be.Mount(ctx, inst, root, FarmInnerRoot, true); err != nil {
		os.RemoveAll(root)
		farmLog(logf, "农场一次挂载失败（%s ⇒ %s）：%v ⇒ 退回逐条挂载 %d 条",
			root, FarmInnerRoot, err, len(mounts))
		return mounts
	}
	farmLog(logf, "%s", rep.Summary())
	return g.Rest
}
