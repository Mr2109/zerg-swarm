package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// auto_behavior.go — 主控自动行为注册表（2026-12-15 · 片5）
// 依据：设计-主控自动行为-v1.7-定稿.md §8（行 71–94）
// 11 项硬编码注册表：ID/周期/脚本/sha256 逐条填入
// 校验：Every∧DailyAt 互斥、Timeout=0⇒60s、ScriptSHA256 加载校验不符拒跑、禁 restart 类动作

// Behavior 描述一个自动行为项
type Behavior struct {
	ID           string                                    // 唯一标识（如 "idea.collect"）
	Every        time.Duration                             // 周期间隔（0 表示不用 Every）
	DailyAt      string                                    // 每日定时（如 "21:00"，空表示不用 DailyAt）
	Script       string                                    // 脚本路径（绝对路径）
	ScriptSHA256 string                                    // 脚本 sha256（加载时校验，不符拒跑）
	Args         []string                                  // 脚本参数
	Timeout      time.Duration                             // 超时（0 ⇒ 默认 60s）
	Run          func(ctx context.Context) error           // 自定义运行函数（nil ⇒ exec.CommandContext）
	Probe        func(ctx context.Context) (string, error) // 探针函数（可选）
}

// autoBehaviors 是编译期硬编码的 11 项注册表
var autoBehaviors = []Behavior{
	{
		ID:           "idea.collect",
		Every:        10 * time.Minute,
		Script:       "scripts/auto/idea-collect-cron.sh",
		ScriptSHA256: "99a503d9dedf201e66ba6ae6a584f9bef4eb10fed7e7151a1708196e698e053c",
	},
	{
		ID:           "gap.autotask",
		Every:        10 * time.Minute,
		Script:       "scripts/auto/gap-autotask.py",
		ScriptSHA256: "89f15d69c4c63ad284002c9aad7d9eca224b1b2f9f818cfd8496e7cf185c02e1",
	},
	{
		ID:           "merge.refresh",
		Every:        5 * time.Minute,
		Script:       "scripts/auto/merge-state-cron.sh",
		ScriptSHA256: "9fa0f574dff856fa507f292ad83c02ab7b967c1a2f8e6ed0779a24dd0d85597d",
	},
	{
		ID:           "outbox.flush",
		Every:        2 * time.Minute,
		Script:       "scripts/auto/outbox-print.sh",
		ScriptSHA256: "f2f800392ae98c5dc2edf97097217378e808e031d863ccb47106eacfb80f7be5",
	},
	{
		ID:           "iface.check",
		Every:        30 * time.Minute,
		Script:       "scripts/auto/interface-cron.sh",
		ScriptSHA256: "6676e650f8b469cc7408c1398942f7c09c340d1dd2f465e4b0fc5eb846652aaf",
	},
	{
		ID:           "receive.scan",
		Every:        30 * time.Minute,
		Script:       "scripts/auto/receive-scan-cron.sh",
		ScriptSHA256: "f804d480f7af7e935872c94c84be97f1ae03cd535bdad4f06ae22095369580d9",
	},
	{
		ID:           "inspection.fill",
		Every:        10 * time.Minute,
		Script:       "scripts/auto/inspection-fill-cron.sh",
		ScriptSHA256: "b7986935fd7fcc3d5b98c4483f2c20c030e252ae7249e948b8f4ed3ca8ce0c81",
	},
	{
		ID:           "inspection.collect",
		Every:        10 * time.Minute,
		Script:       "scripts/auto/inspection-collect-cron.sh",
		ScriptSHA256: "6c3f0e3c5686bb0077570590cf1c36ae7d0b6a17d0f15b3e2a3a0a037d72c373",
	},
	{
		ID:           "inspection.daily",
		DailyAt:      "21:00",
		Script:       "scripts/auto/inspect-daily-cron.sh",
		ScriptSHA256: "9e29586127decf8736ef10a8f9681006cd7af28fbb8ec6af1b6c420e63ead77c",
	},
	{
		ID:           "idle.fill",
		Every:        10 * time.Minute,
		Script:       "scripts/auto/idle-fill-cron.sh",
		ScriptSHA256: "721c9f660dbb14f05afba3931a42f06c586ede666df2e1f92884932c280526a5",
	},
	{
		ID:           "nudge.stats",
		DailyAt:      "21:05",
		Script:       "scripts/auto/nudge-stats.py",
		ScriptSHA256: "18b75145cc6b5298ce0ef58eb94b69f752e028f2904486e6553acaeb1a2bee68",
	},
}

// validateBehavior 校验单个 Behavior 项
// 规则：
//  1. Every>0 && DailyAt!="" ⇒ 互斥，返回错误
//  2. Timeout==0 ⇒ 置 60s
//  3. ID/Script 含 "restart" ⇒ 拒绝（禁 restart 类动作）
func validateBehavior(b *Behavior) error {
	if b.Every > 0 && b.DailyAt != "" {
		return fmt.Errorf("behavior %s: Every 与 DailyAt 互斥，不可同时设置", b.ID)
	}
	if b.Timeout == 0 {
		b.Timeout = 60 * time.Second
	}
	lowerID := strings.ToLower(b.ID)
	lowerScript := strings.ToLower(b.Script)
	if strings.Contains(lowerID, "restart") || strings.Contains(lowerScript, "restart") {
		return fmt.Errorf("behavior %s: 禁止 restart 类动作", b.ID)
	}
	return nil
}

// ValidateAllBehaviors 校验整个注册表，返回第一个错误
func ValidateAllBehaviors() error {
	for i := range autoBehaviors {
		if err := validateBehavior(&autoBehaviors[i]); err != nil {
			return err
		}
	}
	return nil
}

// verifyScriptSHA256 校验脚本文件的 sha256
// want 是期望的 sha256（hex 字符串），path 是脚本路径
// 不符 ⇒ 返回错误，拒跑
func verifyScriptSHA256(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open script %s: %w", path, err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hash script %s: %w", path, err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != want {
		return fmt.Errorf("script %s sha256 mismatch: got %s, want %s", path, got, want)
	}
	return nil
}

// runBehavior 运行一个 Behavior 项
// 流程：
//  1. 先过 sha256 校验
//  2. Run==nil ⇒ exec.CommandContext(ctx, b.Script, b.Args...)
//  3. Run!=nil ⇒ 调用自定义函数
func runBehavior(ctx context.Context, b Behavior) error {
	// sha256 校验
	if err := verifyScriptSHA256(b.Script, b.ScriptSHA256); err != nil {
		return err
	}

	// 自定义运行函数
	if b.Run != nil {
		return b.Run(ctx)
	}

	// 默认：exec.CommandContext
	cmd := exec.CommandContext(ctx, b.Script, b.Args...)
	return cmd.Run()
}

// AutoBehaviors 返回注册表副本（只读）
func AutoBehaviors() []Behavior {
	result := make([]Behavior, len(autoBehaviors))
	copy(result, autoBehaviors)
	return result
}

// FindBehavior 按 ID 查找 Behavior
func FindBehavior(id string) (*Behavior, error) {
	for i := range autoBehaviors {
		if autoBehaviors[i].ID == id {
			return &autoBehaviors[i], nil
		}
	}
	return nil, fmt.Errorf("behavior not found: %s", id)
}

// init 时校验整个注册表（启动报错）
func init() {
	if err := ValidateAllBehaviors(); err != nil {
		panic(errors.New("auto_behavior registry invalid: " + err.Error()))
	}
}
