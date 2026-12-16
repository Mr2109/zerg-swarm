// statepath.go — 甲批 T2（2026-09-10 Mr2109拍板）：持久状态目录
// 背景：工具计数/事件流水/错误桶原先落 /tmp —— macOS 重启即清 + tmp_cleaner 3 天未访问即删（实测本机两者都在）。
// 规则：默认 ~/.zerg/state/（ZERG_STATE_DIR 可覆盖）；首次访问自动从旧 /tmp 路径搬一次（目标已存在则不覆盖）。
package statepath

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Dir — 状态目录（ZERG_STATE_DIR 覆盖 → 默认 ~/.zerg/state）
//
// ★ 2026-12-09（任务 1795230134491705000 的降级处置）：**不强制同卷** —— 66 处调用点是热路径，
// 跨卷是既定架构（卷选择收敛那版已确认硬判会误伤），所以改为**首次访问时告警一次**：
// 状态目录与当前工作目录不同卷 ⇒ log 一行，指出跨卷 rename 非原子、半截件风险。
// 只告警、不改变任何返回值（fail-open 于此，真正的原子性由各写入点自己负责）。
func Dir() string {
	d := dirRaw()
	warnCrossVolumeOnce.Do(func() { warnIfCrossVolume(d) })
	return d
}

var warnCrossVolumeOnce sync.Once

// warnIfCrossVolume —— 首次访问时判一次卷；判不出（fail-closed 语义在 SameVolume 内）⇒ 不告警。
func warnIfCrossVolume(dir string) {
	wd, err := os.Getwd()
	if err != nil || wd == "" {
		return
	}
	if !SameVolume(dir, wd) {
		log.Printf("⚠ 状态目录 %s 与当前工作目录 %s **不同卷**：跨卷 rename 非原子，落件可能出现半截件（本告警每进程一次）", dir, wd)
	}
}

// dirRaw —— 纯路径计算（无副作用，Dir 的骨架；测试与告警都走它，避免递归）。
func dirRaw() string {
	if d := os.Getenv("ZERG_STATE_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/zerg-state"
	}
	return filepath.Join(home, ".zerg", "state")
}

// File — 状态目录下的文件绝对路径
func File(name string) string {
	p := filepath.Join(Dir(), name)
	if dir := filepath.Dir(p); dir != Dir() {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return p
		}
	}
	return p
}

// MigrateIfNeeded — 旧 /tmp 文件 → 状态目录（一次性；目标已存在则跳过；失败仅告警不阻断）
func MigrateIfNeeded(legacyPath, name string) string {
	dst := File(name)
	if _, err := os.Stat(dst); err == nil {
		return dst // 已有新文件——幂等
	}
	src, err := os.Stat(legacyPath)
	if err != nil {
		return dst // 无旧文件——用新路径（首次创建）
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		log.Printf("⚠️ failed to create state directory (continuing with legacy path %s): %v", legacyPath, err)
		return legacyPath
	}
	if src.IsDir() {
		if err := copyDir(legacyPath, dst); err != nil {
			log.Printf("⚠️ state directory migration failed (continuing with legacy path %s): %v", legacyPath, err)
			return legacyPath
		}
	} else if err := copyFile(legacyPath, dst); err != nil {
		log.Printf("⚠️ state file migration failed (continuing with legacy path %s): %v", legacyPath, err)
		return legacyPath
	}
	log.Printf("✅ state migrated out of /tmp: %s → %s (legacy files kept, not deleted)", legacyPath, dst)
	return dst
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			if err := copyDir(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// ─────────────── 2026-09-11 B 批（环境无关化）：路径与端口统一解析 ───────────────
// 目标：任何硬编码的机器路径/端口都集中在此，且都有合理默认值 + 环境变量覆盖，
// 使项目在别人的机器上也能跑（不再依赖私有卷路径、家目录路径这类私有路径）。

// WorkspaceRoot — 工作区（仓库）根目录。
// 覆盖顺序：ZERG_WORKSPACE → 可执行文件所在目录的上一级（bin/ 的父目录）→ 当前工作目录。
func WorkspaceRoot() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_WORKSPACE")); d != "" {
		return d
	}
	// 从当前目录向上找仓库根（有 .git 或 core/go.mod 的那一级）——
	// 测试进程的 cwd 是包目录，靠这一条仍能定位仓库根（searxng vendor 路径依赖它）
	if wd, err := os.Getwd(); err == nil {
		dir := wd
		for i := 0; i < 8; i++ {
			if isRepoRoot(dir) {
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	// 可执行文件在 bin/ 下 → 其父目录即仓库根
	if exe, err := os.Executable(); err == nil {
		binDir := filepath.Dir(exe)
		if filepath.Base(binDir) == "bin" {
			return filepath.Dir(binDir)
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// isRepoRoot — 判定目录是否为仓库根（.git 或 core/go.mod 存在）。
func isRepoRoot(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "core", "go.mod")); err == nil {
		return true
	}
	return false
}

// SkillsDir — CA（子端）技能目录：每个子目录一份 SKILL.md（v2.5.1 技能库）。
// 解析顺序：ZERG_SKILLS_DIR（显式覆盖，测试/演练用）→ ~/.zerg/config.yaml 的 skills_dir
//
//	→ <仓库根>/core/internal/agent/skills（存在才用）→ 空串（不猜、不假装有）。
//
// 为什么不写死绝对路径：写死只在作者那台机器上成立，换机器/换安装位置就瞎（B1 环境无关化定案）。
// 为什么要有配置文件这一层（2026-11-07 · Mr2109「给虫族一份技能」时拍定）：
//
//	只靠环境变量时，终端 / 主控(launchd) / UI / cron 各拿一套 ⇒ 同一个「技能根」在不同调用者眼里不一样
//	（实测：终端看仓内 3 件、对话看用户库 20 件）。配置文件是**文件真源**，谁调都一致；
//	环境变量保留为显式覆盖。
func SkillsDir() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_SKILLS_DIR")); d != "" {
		return d
	}
	if d := skillsDirFromConfig(); d != "" {
		return d
	}
	root := WorkspaceRoot()
	if root == "" {
		return ""
	}
	d := filepath.Join(root, "core", "internal", "agent", "skills")
	if st, err := os.Stat(d); err == nil && st.IsDir() {
		return d
	}
	return ""
}

// userConfig — ~/.zerg/config.yaml 的**已登记键**（只认这些；其余键忽略，不报错）。
type userConfig struct {
	// SkillsDir — 技能根（绝对路径或 ~/ 前缀）。缺省/不存在 ⇒ 回落仓内默认。
	SkillsDir string `yaml:"skills_dir"`
}

// ConfigFile — 用户配置文件路径（~/.zerg/config.yaml）。
func ConfigFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".zerg", "config.yaml")
}

// skillsDirFromConfig — 从配置文件读 skills_dir；读不到/解析失败/目录不存在 ⇒ 空串（交给下一层）。
func skillsDirFromConfig() string {
	p := ConfigFile()
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	var c userConfig
	if err := yaml.Unmarshal(b, &c); err != nil {
		return "" // 坏配置不阻断；由调用方回落（告警留给 CLI 的 doctor 面）
	}
	d := strings.TrimSpace(c.SkillsDir)
	if d == "" {
		return ""
	}
	if strings.HasPrefix(d, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			d = filepath.Join(home, d[2:])
		}
	}
	if !filepath.IsAbs(d) {
		return "" // 相对路径不认（避免随 cwd 漂移）
	}
	if st, err := os.Stat(d); err != nil || !st.IsDir() {
		return "" // 配了但目录不在 ⇒ 回落（不猜）
	}
	return d
}

// IssuesDir — 内部任务单（issue）目录：引擎写单与调度扫单的**唯一出口**。
// 解析顺序：ZERG_ISSUES_DIR → <ZERG_STATE_DIR>/issues（默认 ~/.zerg/state/issues/）。
// 显式覆盖 = 唯一来源，**不退旧**：即便该路径不存在也原样返回（不 stat、不回退仓内 Zerg-docs/issues）——
// 口径照 idle_persist.go 的 idleReadPath：覆盖即「我已指定唯一来源」；不猜、不假装有。
// 为什么不默认放仓内：Zerg-docs/issues/ 随 git 走、要评审要归档，而任务单是**运行态活数据**；
// 放统一状态目录才随 ZERG_STATE_DIR 一起可迁、第二实例天然隔离（B1 环境无关化定案）。
func IssuesDir() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_ISSUES_DIR")); d != "" {
		return d
	}
	return File("issues")
}

// IssuesDirExplicit — ZERG_ISSUES_DIR 是否被显式设置（唯一出口的覆盖开关）。
// 调用方（调度器扫单）靠它决定是否并入只读旧目录 <workDir>/docs/issues：
// 覆盖态 = 只扫 IssuesDir()，旧目录完全不看（行为变化，见设计稿 §4/§10.4）。
func IssuesDirExplicit() bool {
	return strings.TrimSpace(os.Getenv("ZERG_ISSUES_DIR")) != ""
}

// ─────────────── 2026-09-19「开发文档分家」：<项目文档> 取源根双认 ───────────────
// 背景：`docs/项目文档/` 整目录已移出工作树（真身 = 与仓库同级的 `Zerg-docs/项目文档/`）。
// 凡「读项目文档」的取源根一律走这里 ⇒ **仓内优先、缺则仓外**（与门禁/工具同口径，
// 见 `docs/site/export-and-build.sh:48` 的 `ZERG_DOCS_ALT` 与 `tools/kb_docs_sync.py:32-34`）。
// ★ 关键：**缺件不许静默**。原先各处把「仓内 docs/项目文档」写死成包级常量 ⇒ 分家后
// 目录不在盘上，`glob` 返回空、函数静默返回空串（= 假装「没有文档」而不是「没找到根」）。

// DocsAltRoot — 仓外「开发文档」根（Zerg-docs，与仓库同级、在工作树之外）。
// 覆盖顺序：ZERG_DOCS_ALT → <仓库根>/../Zerg-docs（与 export-and-build.sh 同根同默认）。
func DocsAltRoot() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_DOCS_ALT")); d != "" {
		return d
	}
	return filepath.Join(WorkspaceRoot(), "..", "Zerg-docs")
}

// DocsBaseCandidates — 「项目文档」取源根候选（**顺序即优先级**）：
//   - ① 仓内 <仓库根>/docs/项目文档（未分家的机器 / 公开树 / CI 快照）
//   - ② 仓外 <ZERG_DOCS_ALT|../Zerg-docs>/项目文档（2026-09-19 二次分家后的真身）
func DocsBaseCandidates() []string {
	return []string{
		filepath.Join(WorkspaceRoot(), "docs", "项目文档"),
		filepath.Join(DocsAltRoot(), "项目文档"),
	}
}

// DocsBase — 「项目文档」取源根：**仓内优先、缺则仓外**。
// 判定用 os.Stat（真在盘上才算），返回值已 Clean。
// **两处都缺 ⇒ 返回空串**——不猜、不假装有、不回退别的目录；调用方必须把这个空当「缺件」报出来
// （配 DocsBaseMissingNote），不许静默当成「目录里没有内容」。
func DocsBase() string {
	for _, p := range DocsBaseCandidates() {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return filepath.Clean(p)
		}
	}
	return ""
}

// DocsBaseMissingNote — 两处取源根都不在盘上时的**可读缺件说明**（逐个候选点名 + 绝对路径）。
// 「缺件不静默」的落地：任何因缺件而空的返回值/日志都要带上它 ⇒ 现场能一眼看出
// 「是仓内根没有、还是连仓外根也没找到」，而不是看到一片空白去猜。
func DocsBaseMissingNote() string {
	c := DocsBaseCandidates()
	return fmt.Sprintf("项目文档取源根未找到（仓内根 %s ✗ · 仓外根 %s ✗）", c[0], c[1])
}

// tmpBase — 临时根（覆盖顺序：ZERG_TMP_DIR → /tmp）。
// 注意：默认**必须**是字面 "/tmp"，不能换成 os.TempDir()——macOS 的 os.TempDir() 是
// /var/folders/…，而 CA 任务的执行闸门、文档与既有任务目录约定都按 /tmp 设计（换默认=回归）。
func tmpBase() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_TMP_DIR")); d != "" {
		return d
	}
	return "/tmp"
}

// TaskRoot — CA 任务根目录（每个任务一个子目录）。
// 覆盖顺序：ZERG_TASK_ROOT → <ZERG_TMP_DIR|/tmp>/zerg-tasks
func TaskRoot() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_TASK_ROOT")); d != "" {
		return d
	}
	return filepath.Join(tmpBase(), "zerg-tasks")
}

// CAEventLogRoot — CA 事件日志根目录（每次运行一个时间戳子目录）。
// 覆盖顺序：ZERG_CA_LOG_DIR → <ZERG_TMP_DIR|/tmp>/zerg-ca-logs
func CAEventLogRoot() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_CA_LOG_DIR")); d != "" {
		return d
	}
	return filepath.Join(tmpBase(), "zerg-ca-logs")
}

// RuntimeLogDir — 运行期日志目录（主控 stdout、心跳、localback 等）。
// 覆盖顺序：ZERG_LOG_DIR → <ZERG_TMP_DIR|/tmp>（默认与既有行为一致，便于 UI 日志面板读取）
func RuntimeLogDir() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_LOG_DIR")); d != "" {
		return d
	}
	return tmpBase()
}

// portFromEnv — 端口类环境变量解析（非法或越界则回落默认值）。
func portFromEnv(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 65536 {
			return n
		}
		log.Printf("⚠️ environment variable %s=%q invalid, using default port %d", key, v, def)
	}
	return def
}

// CorePort — 主控 API 端口（ZERG_PORT → 8580）
func CorePort() int { return portFromEnv("ZERG_PORT", 8580) }

// GatewayPort — 网关端口（ZERG_GATEWAY_PORT → 8082）
func GatewayPort() int { return portFromEnv("ZERG_GATEWAY_PORT", 8082) }

// AgentPort — 子端 HTTP 端口（ZERG_AGENT_PORT → 8100）
func AgentPort() int { return portFromEnv("ZERG_AGENT_PORT", 8100) }

// CoreBaseURL — 主控 API 基址（内部调用用——端口随 ZERG_PORT）
func CoreBaseURL() string { return "http://127.0.0.1:" + strconv.Itoa(CorePort()) }

// GatewayBaseURL — 网关基址（内部调用用——端口随 ZERG_GATEWAY_PORT）
func GatewayBaseURL() string { return "http://127.0.0.1:" + strconv.Itoa(GatewayPort()) }

// CompressModelsDir — 压缩模型目录（LLMLingua-2 等本地 ONNX 模型）。
// 覆盖顺序：ZERG_COMPRESS_MODELS → <工作区>/compress_models
func CompressModelsDir() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_COMPRESS_MODELS")); d != "" {
		return d
	}
	return filepath.Join(WorkspaceRoot(), "compress_models")
}
