// stub.go —— 茧内 `zerg` 替身（stub）的生成 · 只读挂载 · 完整性复核（缺漏 #19 · P0 信任链根）。
//
// 三件事，各自一条判据：
//
//	① 生成：把宿主上那份白名单 stub 复制进茧目录（0444），旁边落 `stub.json`；
//	   meta 四格（源件相对路径 / sha256 / 生成时间 / stub 版本）缺一格 ⇒ 生成失败，
//	   **一个字节都不写**（fail-closed，不许「先落了再说」）。
//	② 只读：挂载规范恒 RO=true（nsjail ⇒ `--bindmount_ro` ⇒ 茧内写得到 EROFS）；
//	   任何把 stub 挂成可写的规范一律拒（✗ 不静默改成 ro）；包内唯一写入口
//	   `WriteStub` 恒返回 `ErrStubReadOnly`（✗ 静默成功）。
//	③ 复核：`VerifyStub` 逐个核「茧内件」的 sha/size 与 meta，并把**源件现算 sha**
//	   与 meta 比 —— 覆盖「茧内被换掉」与「源件改了而 stub 没重生」两种漂移。
//
// ★ 为什么源 sha 与茧内 sha 是同一格：生成是**逐字节复制**，不是派生编译。
//
//	日后若改成派生（例如注入版本号），必须把 `sha256` 拆成 source_sha256 / stub_sha256
//	两格，并同步改 VerifyStub —— 否则「源件漂移」这条判据会静默失效。
package cocoon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// StubSchema — stub meta 的结构版本（读端按它判「这份 meta 我认不认」）。
	StubSchema = "zerg/cocoon-stub/v1"
	// StubVersion — stub 命令面/协议的推荐版本。★ 调用方必须显式传版本（缺 ⇒ 生成失败）；
	// 这里只是「当前宿主发布面」的那个值，供 open 这类唯一调用点引用，免得两处写字面量。
	StubVersion = "v1"
	// StubBinaryName — 茧内替身件的文件名（落 `<茧目录>/zerg`）。
	StubBinaryName = "zerg"
	// StubMetaFileName — stub 元数据文件名（落 `<茧目录>/stub.json`）。
	StubMetaFileName = "stub.json"
	// StubInnerPath — stub 在茧内的挂载点（白名单命令面的入口）。
	StubInnerPath = "/usr/local/bin/zerg"
	// StubInnerDir — 挂载点所在目录（茧镜像里没有它时，宿主侧要有同名的宿主件可绑）。
	StubInnerDir = "/usr/local/bin"
	// stubFileMode — 落盘的替身件权限：0444（属主也写不动，内核层先挡一道）。
	stubFileMode fs.FileMode = 0o444
)

var (
	// ErrStubReadOnly — 对 stub 的写尝试（唯一写入口恒返这个；调用方 errors.Is 判）。
	ErrStubReadOnly = errors.New("cocoon: stub 只读")
	// ErrStubMetaIncomplete — stub meta 四格不全（生成端与复核端共用同一条判词）。
	ErrStubMetaIncomplete = errors.New("cocoon: stub meta 四格不全")
	// ErrStubIntegrity — stub 完整性不符（茧内件被换 / 源件漂移）。
	ErrStubIntegrity = errors.New("cocoon: stub 完整性不符")
)

// StubMeta — 替身的完整性登记（落 `<茧目录>/stub.json`，同一份也镜像进 `meta.json` 的 `stub` 格）。
//
// ★ 四格是判据，不是描述：source_path / sha256 / generated_at / version 任一为空
// ⇒ `Validate` 拒，生成端据此在动盘之前失败。
type StubMeta struct {
	// Schema — StubSchema（读端认不认这份记录的版本面）。
	Schema string `json:"schema"`
	// Version — stub 版本（**必填**；与宿主白名单同源发布，旧 stub 连新宿主靠它判版本错）。
	Version string `json:"version"`
	// SourceRoot — 相对路径的基线（绝对路径，已 realpath）。
	// `SourcePath` 只有配它才能解析回源件；空 ⇒ 复核判不了（fail-closed）。
	SourceRoot string `json:"source_root"`
	// SourcePath — 源件**相对路径**（相对 SourceRoot；必填，✗ 收绝对路径）。
	SourcePath string `json:"source_path"`
	// SHA256 — 源件与茧内件的 sha256（小写 hex · 64 位）；生成是逐字节复制 ⇒ 两件同值。
	SHA256 string `json:"sha256"`
	// Size — 字节数（sha 之外的第二道佐证：被截断成同前缀的替换也会在此露馅）。
	Size int64 `json:"size"`
	// GeneratedAt — 生成时刻（UTC；必填）。
	GeneratedAt time.Time `json:"generated_at"`
	// InnerPath — 茧内挂载点（恒 StubInnerPath；记下来是让复核端能判「口径被改写」）。
	InnerPath string `json:"inner_path"`
	// ReadOnly — 挂载口径（恒 true；false 的 meta 一律判不符 —— 那是被改过的记录）。
	ReadOnly bool `json:"readonly"`
}

// Validate — 四格齐备 + 可解析 + 口径为只读。缺一格 ⇒ ErrStubMetaIncomplete 并点名缺哪格。
func (m *StubMeta) Validate() error {
	if m == nil {
		return fmt.Errorf("%w：meta 为 nil", ErrStubMetaIncomplete)
	}
	var miss []string
	if strings.TrimSpace(m.SourcePath) == "" {
		miss = append(miss, "source_path（源件相对路径）")
	}
	if !validStubSHA(m.SHA256) {
		miss = append(miss, "sha256（64 位小写 hex）")
	}
	if m.GeneratedAt.IsZero() {
		miss = append(miss, "generated_at（生成时间）")
	}
	if strings.TrimSpace(m.Version) == "" {
		miss = append(miss, "version（stub 版本）")
	}
	if len(miss) > 0 {
		return fmt.Errorf("%w：缺 %s ⇒ 拒（四格缺一格就不生成，✗ 先落了再说）",
			ErrStubMetaIncomplete, strings.Join(miss, "、"))
	}
	if strings.TrimSpace(m.SourceRoot) == "" {
		return fmt.Errorf("%w：source_root 为空 ⇒ 相对路径 %q 无从解析",
			ErrStubMetaIncomplete, m.SourcePath)
	}
	if !filepath.IsAbs(m.SourceRoot) {
		return fmt.Errorf("%w：source_root %q 不是绝对路径", ErrStubMetaIncomplete, m.SourceRoot)
	}
	if m.Size < 0 {
		return fmt.Errorf("%w：size %d 为负", ErrStubMetaIncomplete, m.Size)
	}
	if strings.TrimSpace(m.InnerPath) == "" {
		return fmt.Errorf("%w：inner_path 为空（挂载点没登记）", ErrStubMetaIncomplete)
	}
	// ★ readonly=false 不在这里拒：四格齐但口径被改写，是「不符」（复核 rc=1），
	//   不是「判不了」（rc=2）。挂载端另有 ValidateStubMounts 兜底。
	return nil
}

// validStubSHA — 64 位小写 hex（sha256 的唯一合法形状；大写/短串一律不算「有 sha」）。
func validStubSHA(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// StubGenOptions — 生成一次替身所需的全部输入。
type StubGenOptions struct {
	// Dir — 茧目录（落 `<Dir>/zerg` 与 `<Dir>/stub.json`）；不存在会被建（0700）。
	Dir string
	// Source — 宿主侧 stub 源件（绝对路径；也可给相对路径，按 RelBase 解析）。
	Source string
	// RelBase — 源件相对路径的基线（绝对路径）。空 ⇒ 取源件所在目录（于是 source_path = 文件名）。
	RelBase string
	// Version — stub 版本（**必填**；空 ⇒ 生成失败，不替你猜）。
	Version string
	// Now — 生成时刻（零值 ⇒ time.Now().UTC()；测试注入固定值）。
	Now time.Time
}

// GenerateStub — 生成替身：复制源件到 `<Dir>/zerg`（0444）+ 落 `<Dir>/stub.json`。
//
// ★ 顺序是判据：**先把所有校验跑完**（源件在不在 / 是不是普通件 / 四格全不全），
// 再动盘。校验不过 ⇒ 茧目录都不建（"一个字节都没写"这句才不是话术）。
func GenerateStub(o StubGenOptions) (*StubMeta, error) {
	dir := strings.TrimSpace(o.Dir)
	if dir == "" {
		return nil, fmt.Errorf("%w：茧目录为空", ErrStubMetaIncomplete)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("cocoon: stub 茧目录 %q 解析失败: %w", dir, err)
	}
	src := strings.TrimSpace(o.Source)
	if src == "" {
		return nil, fmt.Errorf("%w：没有源件（source 为空）", ErrStubMetaIncomplete)
	}
	relBase := strings.TrimSpace(o.RelBase)
	if relBase != "" {
		if relBase, err = filepath.Abs(relBase); err != nil {
			return nil, fmt.Errorf("cocoon: stub 相对路径基线 %q 解析失败: %w", o.RelBase, err)
		}
	}
	if !filepath.IsAbs(src) {
		if relBase == "" {
			return nil, fmt.Errorf("%w：源件 %q 是相对路径，但没给 RelBase", ErrStubMetaIncomplete, src)
		}
		src = filepath.Join(relBase, src)
	}
	// 源件必须落到**普通件**上：符号链接先解，解完仍不是普通件 ⇒ 拒（目录/设备/管道不算 stub）。
	real, err := filepath.EvalSymlinks(src)
	if err != nil {
		return nil, fmt.Errorf("cocoon: stub 源件 %s 不可用: %w", src, err)
	}
	st, err := os.Stat(real)
	if err != nil {
		return nil, fmt.Errorf("cocoon: stub 源件 %s 取不到状态: %w", real, err)
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("cocoon: stub 源件 %s 不是普通件（mode=%v）", real, st.Mode())
	}
	if relBase == "" {
		relBase = filepath.Dir(real)
	}
	// ★ 基线也要过 EvalSymlinks：macOS 的 /var → /private/var，只用源件规范化会让
	//   两边口径不一（Rel 算出 ../.. ⇒ 误判越界）。两边同规范化才能比。
	if rb, rerr := filepath.EvalSymlinks(relBase); rerr == nil {
		relBase = rb
	}
	rel, err := filepath.Rel(relBase, real)
	if err != nil {
		return nil, fmt.Errorf("cocoon: stub 源件 %s 算不出相对 %s 的路径: %w", real, relBase, err)
	}
	if rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return nil, fmt.Errorf("%w：源件 %s 不在基线 %s 之内（相对路径会越界）",
			ErrStubMetaIncomplete, real, relBase)
	}
	version := strings.TrimSpace(o.Version)
	if version == "" {
		return nil, fmt.Errorf("%w：缺 stub 版本（version 为空 ⇒ 四格不全）", ErrStubMetaIncomplete)
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	data, err := os.ReadFile(real)
	if err != nil {
		return nil, fmt.Errorf("cocoon: 读 stub 源件 %s 失败: %w", real, err)
	}
	sum := sha256.Sum256(data)
	meta := &StubMeta{
		Schema:      StubSchema,
		Version:     version,
		SourceRoot:  relBase,
		SourcePath:  filepath.ToSlash(rel),
		SHA256:      hex.EncodeToString(sum[:]),
		Size:        int64(len(data)),
		GeneratedAt: now,
		InnerPath:   StubInnerPath,
		ReadOnly:    true,
	}
	// ★ 四格判在动盘之前：这里不过，下面一行写盘都不会发生。
	if verr := meta.Validate(); verr != nil {
		return nil, verr
	}

	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, fmt.Errorf("cocoon: 建茧目录 %s 失败: %w", absDir, err)
	}
	stubPath := filepath.Join(absDir, StubBinaryName)
	tmp, err := writeTmp(absDir, data)
	if err != nil {
		return nil, fmt.Errorf("cocoon: 落 stub 临时件失败: %w", err)
	}
	if err := os.Chmod(tmp, stubFileMode); err != nil {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("cocoon: 把 stub 临时件改成 %v 失败: %w", stubFileMode, err)
	}
	if err := os.Rename(tmp, stubPath); err != nil {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("cocoon: rename %s → %s 失败: %w", tmp, stubPath, err)
	}
	if err := syncDir(absDir); err != nil {
		return nil, err
	}
	body, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		_ = os.Remove(stubPath)
		return nil, fmt.Errorf("cocoon: stub meta 序列化失败: %w", err)
	}
	body = append(body, '\n')
	mtmp, err := writeTmp(absDir, body)
	if err != nil {
		_ = os.Remove(stubPath)
		return nil, fmt.Errorf("cocoon: 落 stub meta 临时件失败: %w", err)
	}
	if err := os.Rename(mtmp, StubMetaPath(absDir)); err != nil {
		_ = os.Remove(mtmp)
		_ = os.Remove(stubPath) // 全有或全无：没有 meta 的 stub 只会让复核判不了
		return nil, fmt.Errorf("cocoon: rename stub meta 失败: %w", err)
	}
	if err := syncDir(absDir); err != nil {
		return nil, err
	}
	return meta, nil
}

// StubMetaPath — `<dir>/stub.json`。
func StubMetaPath(dir string) string { return filepath.Join(dir, StubMetaFileName) }

// StubFilePath — `<dir>/zerg`（茧内替身在宿主侧的那一份）。
func StubFilePath(dir string) string { return filepath.Join(dir, StubBinaryName) }

// LoadStubMeta — 读 stub meta 并做四格校验（✗ 不做「缺格就当默认值」的兼容）。
func LoadStubMeta(dir string) (*StubMeta, error) {
	data, err := os.ReadFile(StubMetaPath(dir))
	if err != nil {
		return nil, fmt.Errorf("%w：读不到 %s: %w", ErrStubMetaIncomplete, StubMetaPath(dir), err)
	}
	var m StubMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%w：%s 解析失败: %w", ErrStubMetaIncomplete, StubMetaPath(dir), err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// WriteStub — 茧内对 stub 的**唯一**写入入口：恒拒（零副作用）。
//
// ★ 存在理由：只读 bind 挂载在真后端上是内核拒绝（EROFS），但在假后端/测试/未来后端上，
// 「没人挡」就会变成静默成功。写路径收在这一个函数里，判词与挂载层一致（"stub 只读"），
// 免得两处各说各话。
func WriteStub(dir string, data []byte) error {
	return fmt.Errorf("%w：%s 不可写（%d 字节被拒）—— 要换替身只能由宿主重生（GenerateStub）",
		ErrStubReadOnly, StubFilePath(dir), len(data))
}

// StubMount — stub 的挂载规范：**恒只读**（RO 是常量 true，调用方没有把它改写的参数）。
func StubMount(hostStub string) OrchestrateMount {
	return OrchestrateMount{Host: hostStub, Inner: StubInnerPath, RO: true}
}

// ValidateStubMounts — 校验整组挂载里所有指向 stub 挂载点的条目都是只读。
//
// ★ fail-closed：RO=false 的 stub 挂载**拒**（✗ 不改成 ro 继续跑 —— 那是把判据换了不告诉人）。
func ValidateStubMounts(ms []OrchestrateMount) error {
	for _, m := range ms {
		if m.Inner != StubInnerPath {
			continue
		}
		if strings.TrimSpace(m.Host) == "" {
			return fmt.Errorf("%w：茧内 %s 的挂载没有宿主件", ErrStubReadOnly, m.Inner)
		}
		if !m.RO {
			return fmt.Errorf("%w：茧内 %s 必须只读挂载（宿主 %s 被要求可写）",
				ErrStubReadOnly, m.Inner, m.Host)
		}
	}
	return nil
}

// StubCheckState — 一条复核结论的三态（+「判不了」）。
const (
	StubCheckOK          = "ok"
	StubCheckMismatch    = "mismatch"    // 茧内件与 meta 不符（被替换/截断）
	StubCheckDrift       = "drift"       // 源件与 meta 不符（源件改了而 stub 没重生）
	StubCheckUnjudgeable = "unjudgeable" // 没有 meta / 四格不全 ⇒ 判不了（✗ 不当成一致）
)

// StubCheck — 一条复核项（Name 里带被点的件，Detail 里带 want/got）。
type StubCheck struct {
	Name   string
	State  string
	Detail string
}

// StubVerifyReport — 一次复核的全量结论。
type StubVerifyReport struct {
	Dir    string
	Meta   *StubMeta
	Checks []StubCheck
}

// OK — 全部 ok。
func (r *StubVerifyReport) OK() bool {
	if r == nil || len(r.Checks) == 0 {
		return false
	}
	for _, c := range r.Checks {
		if c.State != StubCheckOK {
			return false
		}
	}
	return true
}

// ExitCode — 0 一致 / 1 不符或漂移（点名在 Checks）/ 2 判不了（meta 缺或四格不全）。
func (r *StubVerifyReport) ExitCode() int {
	if r == nil || len(r.Checks) == 0 {
		return 2
	}
	unjudgeable := false
	for _, c := range r.Checks {
		switch c.State {
		case StubCheckMismatch, StubCheckDrift:
			return 1
		case StubCheckUnjudgeable:
			unjudgeable = true
		}
	}
	if unjudgeable {
		return 2
	}
	return 0
}

// Failed — 退出码非 0 的那些项（调用方要"点名"就遍历这个）。
func (r *StubVerifyReport) Failed() []StubCheck {
	if r == nil {
		return nil
	}
	var out []StubCheck
	for _, c := range r.Checks {
		if c.State != StubCheckOK {
			out = append(out, c)
		}
	}
	return out
}

// VerifyStub — 逐个核：meta 四格 · meta 口径 · 茧内件 sha/size · 源件 sha。
//
// ★ 从不返回 nil：判不了也要给出一份带原因的 report（调用方据 ExitCode 定退码）。
func VerifyStub(dir string) *StubVerifyReport {
	r := &StubVerifyReport{Dir: dir}
	m, err := LoadStubMeta(dir)
	if err != nil {
		r.Checks = append(r.Checks, StubCheck{
			Name: "meta " + StubMetaPath(dir), State: StubCheckUnjudgeable, Detail: err.Error(),
		})
		return r
	}
	r.Meta = m
	r.Checks = append(r.Checks, StubCheck{
		Name: "meta " + StubMetaPath(dir), State: StubCheckOK,
		Detail: fmt.Sprintf("四格齐备 · version=%s · generated_at=%s", m.Version, m.GeneratedAt.Format(time.RFC3339)),
	})
	if m.Schema != StubSchema {
		r.Checks = append(r.Checks, StubCheck{
			Name: "meta.schema", State: StubCheckMismatch,
			Detail: fmt.Sprintf("want=%s got=%s", StubSchema, m.Schema),
		})
	}
	if m.InnerPath != StubInnerPath || !m.ReadOnly {
		r.Checks = append(r.Checks, StubCheck{
			Name: "meta 挂载口径", State: StubCheckMismatch,
			Detail: fmt.Sprintf("want=%s(ro=true) got=%s(ro=%v)", StubInnerPath, m.InnerPath, m.ReadOnly),
		})
	}

	// 茧内件：Lstat（✗ 跟链接）—— 被换成符号链接本身就是一种替换。
	stubPath := StubFilePath(dir)
	lst, lerr := os.Lstat(stubPath)
	switch {
	case lerr != nil:
		r.Checks = append(r.Checks, StubCheck{
			Name: "茧内件 " + stubPath, State: StubCheckMismatch,
			Detail: fmt.Sprintf("读不到: %v（want sha=%s）", lerr, m.SHA256),
		})
	case !lst.Mode().IsRegular():
		r.Checks = append(r.Checks, StubCheck{
			Name: "茧内件 " + stubPath, State: StubCheckMismatch,
			Detail: fmt.Sprintf("不是普通件（mode=%v）⇒ 被替换", lst.Mode()),
		})
	default:
		gotSHA, gotSize, herr := stubFileSHA(stubPath)
		switch {
		case herr != nil:
			r.Checks = append(r.Checks, StubCheck{
				Name: "茧内件 " + stubPath, State: StubCheckMismatch,
				Detail: fmt.Sprintf("算不出 sha: %v（want sha=%s）", herr, m.SHA256),
			})
		case gotSHA != m.SHA256:
			r.Checks = append(r.Checks, StubCheck{
				Name: "茧内件 " + stubPath, State: StubCheckMismatch,
				Detail: fmt.Sprintf("sha 不符 want=%s got=%s ⇒ 茧内被替换", m.SHA256, gotSHA),
			})
		case gotSize != m.Size:
			r.Checks = append(r.Checks, StubCheck{
				Name: "茧内件 " + stubPath, State: StubCheckMismatch,
				Detail: fmt.Sprintf("size 不符 want=%d got=%d", m.Size, gotSize),
			})
		default:
			r.Checks = append(r.Checks, StubCheck{
				Name: "茧内件 " + stubPath, State: StubCheckOK,
				Detail: fmt.Sprintf("sha=%s size=%d", gotSHA, gotSize),
			})
		}
	}

	// 源件：现算一遍 —— 源件改了而 stub 没重生 ⇒ drift（这一条是「事后能核来源没变」的本体）。
	srcPath := filepath.Join(m.SourceRoot, filepath.FromSlash(m.SourcePath))
	srcSHA, srcSize, serr := stubFileSHA(srcPath)
	switch {
	case serr != nil:
		r.Checks = append(r.Checks, StubCheck{
			Name: "源件 " + srcPath, State: StubCheckDrift,
			Detail: fmt.Sprintf("读不到: %v（meta 记 sha=%s）⇒ 源没了/挪了，stub 已无从溯源", serr, m.SHA256),
		})
	case srcSHA != m.SHA256:
		r.Checks = append(r.Checks, StubCheck{
			Name: "源件 " + srcPath, State: StubCheckDrift,
			Detail: fmt.Sprintf("sha 不符 want=%s got=%s ⇒ 源件改了而 stub 未重生（size want=%d got=%d）",
				m.SHA256, srcSHA, m.Size, srcSize),
		})
	default:
		r.Checks = append(r.Checks, StubCheck{
			Name: "源件 " + srcPath, State: StubCheckOK,
			Detail: fmt.Sprintf("sha=%s size=%d（与 meta 一致）", srcSHA, srcSize),
		})
	}
	return r
}

// stubFileSHA — 流式算 sha256 + 字节数（不住内存里放大件）。
func stubFileSHA(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
