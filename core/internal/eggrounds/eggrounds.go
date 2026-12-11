// Package eggrounds —— 卵库/挂载根的**唯一真源**（2026-11-22 治本改）。
//
// # 为什么要它（真机铁证）
//
// 同一天里同一个蛋出现三种结论：agent 能挂 `/data/models/zerg-eggs/...`、CLI
// `zerg egg mount` 直接要 root（走 `mount(8)`）、setuid 助手却回「蛋件不在允许的卵库根下
// （/home/<user>/.zerg/eggs）⇒ 拒」。根因不是 bug 而是**根集合有三个来源**：
// 环境变量（setuid 后按安全要求不读）、硬编码家目录、以及调用者各写各的。
//
// # 本包的口径
//
//   - 配置文件 `/etc/zerg/eggs.conf`（root:root 0644）= 管理员签名的事实源；
//   - 键只有两个：`egg_roots`（逗号/空白分隔的多个根）、`mnt_root`；
//   - 配置缺失/不可读 ⇒ 回落 `<caller home>/.zerg/{eggs,mnt}`（旧行为，不猜别的路径）；
//   - **不读环境变量**：提权程序按 env 定白名单等于把边界交给调用者。
//
// 校验（调用方都该用 VerifyRoots）：目录存在、非世界可写、路径无符号链接。
package eggrounds

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// ConfigPath 管理员配置的固定位置（root:root 0644）。
const ConfigPath = "/etc/zerg/eggs.conf"

// Config 生效的根集合。
type Config struct {
	EggRoots []string // 蛋件允许的根（按顺序；命中任一即可）
	MntRoot  string   // 挂载点允许的根
	Source   string   // "file:<路径>" 或 "default"（留痕用，便于报告与排障）
}

// Load 读配置；读不到 ⇒ 回落 <home>/.zerg/{eggs,mnt}。
//
// home 由调用方给（助手用调用者家目录，CLI 用自己家目录）——本函数不查用户库，
// 这样两边行为一致且可测。
func Load(home string) Config {
	cfg := Config{Source: "default"}
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	cfg.EggRoots = []string{filepath.Join(home, ".zerg", "eggs")}
	cfg.MntRoot = filepath.Join(home, ".zerg", "mnt")

	f, err := os.Open(ConfigPath)
	if err != nil {
		return applyEggRootEnv(cfg)
	}
	defer f.Close()
	var eggRoots []string
	mntRoot := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "egg_roots":
			for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
				if p = strings.TrimSpace(p); p != "" {
					eggRoots = append(eggRoots, p)
				}
			}
		case "mnt_root":
			mntRoot = v
		}
	}
	// 半份配置不生效：任一键缺失 ⇒ 整份回落（避免"只认一半"的静默半开）。
	if len(eggRoots) == 0 || mntRoot == "" {
		return applyEggRootEnv(cfg)
	}
	cfg.EggRoots = eggRoots
	cfg.MntRoot = mntRoot
	cfg.Source = "file:" + ConfigPath
	return applyEggRootEnv(cfg)
}

// applyEggRootEnv —— `ZERG_EGG_ROOT` 覆盖（最高优先 · 单根）。
//
// ★ GAP-20261208-04（2026-12-09）：家族侧 core/cmd/zerg/family_egg.go:81-84 的优先级是
// `--root > ZERG_EGG_ROOT > ~/.zerg/eggs`，而本包此前完全不看 env ⇒ 设了 env 之后
// 「egg 家族认一处、多根配置认另一处」，实测 egg info 报多枚「盘上缺件」、装蛋 502。
// ★ 2026-12-09 二修：原先这段只写在「配置文件解析成功」那条出口上，**配置缺省时提前 return
// 根本走不到**（判据件 TestLoadZergEggRootEnv 抓到的真 bug）⇒ 抽出函数，两条出口都过它。
func applyEggRootEnv(cfg Config) Config {
	if p := strings.TrimSpace(os.Getenv("ZERG_EGG_ROOT")); p != "" {
		cfg.EggRoots = []string{p}
		cfg.Source = "env:ZERG_EGG_ROOT"
	}
	return cfg
}
