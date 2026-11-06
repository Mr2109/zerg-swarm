package chat

// chat_skill_usage_wire.go — L22 / T8 接线：对话里跑完 `zerg skill …` 之后把使用记进台账。
//
// 病灶（本件要补的那一格）：台账 core/internal/agent/skill_usage.go 早已建好（RecordSkillUse /
// RecordSkillView / RecordSkillPatch / View / Patch），但**没有任何调用方** ⇒ `zerg skill ls --usage`
// 永远打 0/0/0（假数据：「没人用」与「没人记账」长得一样）。本件只做**接线**，不碰台账本体。
//
// ── 勘测结论（口径的来源，改前必读）─────────────────────────────────────────────
// 虫族对话**自己不读技能正文**：`skill_load` 早在 2026-10-17 二次收窄时从工具面撤下
// （chat_tool_zergcmd.go:136-154 · chatForbiddenTools，执行面 fail-closed），技能只走两条虫族命令：
//
//	`zerg skill ls`        清单（chat_tools.go:259-260「这两条是唯一正门」）
//	`zerg skill show <名>` 正文（cmd/zerg/family_skill.go:333 cmdSkillShow → agent.SkillManager.Load，
//	                       与 CA 侧 skill_load 同一函数）
//
// ⇒ 记账点只能落在「对话把一条 zerg 命令跑完」的那一格：chat_tool_zergcmd.go:941 c.Run() 之后
// rc 定下来处（ChatZergCommand），那里既有真 argv 又有真 rc（拿的是**子进程退出码**，不是猜的）。
//
// ── 记账口径（一条一条钉死）─────────────────────────────────────────────────
//  ① **失败不记**：rc != 0 ⇒ 一律不记。理由：rc≠0 意味着正文没读到 / 名给错 / 根不在盘上，
//     把它算成「看过」等于给错误命令发奖（名打错的那些假名也会进台账）。
//  ② `zerg skill show <名>` 成功 ⇒ 该名 RecordSkillView（view_count +1）。
//     为什么是 view 不是 use：对话只**读**了正文；真「用上」（skill_load 进提示）这条链在
//     Claude Code 侧，本仓对话面没有对应动作 ⇒ 硬记 use 是编。
//  ③ `zerg skill ls` 成功 ⇒ **只记一次全局 use**（skillUsageGlobalName），**绝不逐名摊**。
//     为什么：看一次清单会让清单里 100 个技能各 +1 ⇒ 计数虚高到毫无意义（今日 ls 全零就变全满）。
//     全局那一格表达的是一件事：对话**通过 ls 的路子**用过技能面一次。
//  ④ 记账失败只 log，**绝不影响命令结果**：本函数无返回值，调用点在回包拼装之前
//     （ChatZergCommand 里 rc 之后、execID 之前），返回值/rc/stdout 一个字节不由它决定。
//     台账坏 JSON 时 agent 侧本就「报错不写盘」（skill_usage.go:15）⇒ 这里拿到 error 也只是记一行日志。
//
// ── 已知局限（照实写，别当成「已覆盖」）──────────────────────────────────────────
//  · 只接**对话**这一条路：人在终端直接敲 `zerg skill show x` 不记账（要接得改 cmd/zerg，
//    本单明令不碰）。因此台账读数是「对话侧使用量」的下界，不是全机使用量。
//  · 全局那一格是**伪行**：`ListSkillUsage` 会把它当一条技能行返回（use_count=N），而
//    `zerg skill ls --usage` 的表是按磁盘技能目录逐行渲染的 ⇒ 它不会出现在那张表里。
//    下划线不在技能名闭集 `^[a-z0-9][a-z0-9-]{0,63}$`（cmd/zerg/family_skill.go:75）里
//    ⇒ 结构上不可能与真技能撞名。
//  · 只认 `show` / `ls` 两个动作（其余 `new/edit/rm/pin/archive/restore` 是**写面**：
//    写面自有 skill_audit.jsonl 与 RecordSkillPatch 的语义，本件不替它们记账）。
//  · 命令被**截断**（stdout 超窗）不影响记账：判据只看 argv + rc，不看正文。
//  · 同一轮里模型先 ls 再 show 同名技能 ⇒ 记 1 次全局 use + 1 次 view，这是两次真实动作。

import (
	"log"
	"path/filepath"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

const (
	// skillUsageGlobalName — 「用过技能面清单」那一格。
	// 下划线不在技能名闭集里（`^[a-z0-9][a-z0-9-]{0,63}$`：只许小写/数字/连字符）
	// ⇒ 永不与真技能撞名；也一眼看得出它不是技能。
	skillUsageGlobalName = "__skill_ls__"

	// skillUsageMaxNameLen — 技能名上限（与 skill_lint.go:142 的 `{1,63}` 对齐，多留一格不卡边界）
	skillUsageMaxNameLen = 64
)

// skillUsageValueFlags — `zerg skill` 族里**吃一个值**的旗标。
//
// 为什么要这张表：`zerg skill show --json name foo` 这种写法里 `name` 是 `--json` 的值，
// 不是技能名；只按「不以 - 开头」取首个位置参数会把 `name` 记成一条假技能。
var skillUsageValueFlags = map[string]bool{
	"--json":  true,
	"--out":   true,
	"--by":    true,
	"--desc":  true,
	"--from":  true,
	"--limit": true,
	"--grep":  true,
	"--state": true,
}

// RecordSkillCommandUsage — 对话执行完一条 zerg 命令后记账（口径见文件头）。
//
// 参数：argv = **真送进 execve 的那份 argv**（首格逐字 "zerg"）；rc = 子进程退出码。
// 返回：无。任何记账问题只 log，调用方（ChatZergCommand）的命令结果不受影响。
func RecordSkillCommandUsage(argv []string, rc int) {
	// ① 失败不记 —— rc≠0 一律不算「看过」
	if rc != 0 {
		return
	}
	if len(argv) == 0 {
		return
	}
	// 首格口径与执行面同源（chat_tool_zergcmd.go:54/839：逐字 "zerg"）；
	// 这里额外认「带目录的 /path/to/zerg」：执行器是拿 zergBinaryPath() 的**绝对路径**去跑的，
	// 若将来把 bin 路径放进 argv[0]，记账不该因此静默失效。
	word := strings.TrimSpace(argv[0])
	if word != ZergCmdWord && filepath.Base(word) != ZergCmdWord {
		return
	}
	if len(argv) < 3 || argv[1] != "skill" {
		return
	}
	switch argv[2] {
	case "show":
		name, ok := skillUsageShowName(argv[3:])
		if !ok {
			return
		}
		if err := agent.RecordSkillView(name); err != nil {
			log.Printf("[skill-usage] show %q 记账失败（view 未记 · 命令结果不受影响）：%v", name, err)
		}
	case "ls":
		// ③ 一次 ls = 一次**全局** use；不逐名摊（摊了就是虚高）
		if err := agent.RecordSkillUse(skillUsageGlobalName); err != nil {
			log.Printf("[skill-usage] ls 全局记账失败（use 未记 · 命令结果不受影响）：%v", err)
		}
	}
}

// skillUsageShowName — 从 `skill show` 之后的参数格里取技能名。
//
// 规则：跳过旗标（`--json=x` 这种自带值的一格直接跳；吃值的旗标连它的值一起跳），
// 第一个剩下的位置参数即技能名。`show` 只收一个位置参数（cmdtable_skill.go:36-45）⇒ 取首个即可。
func skillUsageShowName(rest []string) (string, bool) {
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if strings.HasPrefix(a, "-") {
			if strings.Contains(a, "=") {
				continue // --json=name：值在同一格
			}
			if skillUsageValueFlags[a] {
				i++ // 吃掉它的值
			}
			continue
		}
		return a, skillUsageNameOK(a)
	}
	return "", false
}

// skillUsageNameOK — 只做**形态**过滤（记账面不冒充校验面）：
// 空 / 含空白 / 含 NUL / 超长 一律不记 —— 那种格是解析错，不该落进台账污染技能名面。
func skillUsageNameOK(name string) bool {
	if name == "" || len(name) > skillUsageMaxNameLen {
		return false
	}
	if strings.ContainsAny(name, " \t\r\n\x00") {
		return false
	}
	return true
}
