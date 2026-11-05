// obs_bridge.go —— 审计与脱敏的**消费面**（§九 M9 / §十五.5 · §二十一 第 10 条）。
//
// 为什么要有这个文件（不是「为了凑两个 import」）：
//
//	已红第 10 条逐字：`internal/audit` 与 `obs/redact` 的 import 消费者 = **0** ——
//	**规则写了、没人接电**（fail-open 的同族病）。两条规矩在仓里都有实现、也都有文档，
//	但没有任何调用方 ⇒ 「脱敏」与「留痕」在真链路上**从来没发生过**。
//
// 本桥接把两件事接进**主控的对外面上**（都只加字段/只做变换，不改既有语义）：
//
//	① **脱敏**（§九 M2 `R` 面 · 调研-M2 §4.3）：「先脱敏后编码 + 失败即拒」——
//	   `writeError` / `writeErrorCode` 的 message 在**编码之前**过 `redact.RedactValue`。
//	② **效果指纹**（§九 M7 `E4`「不吞根因」· §十.9 `RC10`「写动作留痕」）：
//	   用 `audit.ArgsFingerprint` 给「同一次控制面请求」算一个**稳定摘要**，随响应回给调用方
//	   ⇒ 日志里那一行与响应里那一枚能对上（不靠人眼比对时间戳）。
//
// 边界（如实说）：本文件**不**引入 audit.Store（那是写盘面，属 §九 M19 `RC10` 的落点），
// 只用它的**指纹算法**（纯函数）—— 因此这里零副作用、可随时复用。
package api

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/audit"
	"github.com/Mr2109/zerg-swarm/core/internal/obs/redact"
)

// redactedMessage —— 先脱敏、再编码（§九 M2：脱敏在**编码之前**）。
// 失败即拒的口径：`RedactValue` 是纯函数，不会失败；若将来换成「会拒」的实现，
// 拒的时候**不许**退回原串（那等于脱敏失效）—— 这条写在接缝上，防以后改坏。
func redactedMessage(msg string) string {
	return redact.RedactValue(msg)
}

// redactedMessageKeep —— 同 `redactedMessage`，但 `keep` 里的串**不被脱敏改写**。
//
// 为什么需要这一口（GAP-20261101-02 实测）：本机主机名与 OS 用户名同名（都是 Mr2109）时，
// 用户折叠（`core/internal/obs/redact` 的 Tier-0「裸用户名 → ${USER}」）会把报错里的主机名
// 一起折掉 ⇒ `模型不在该机驻留清单内: X@${USER}`，操作者看不出是哪台机。
// **这不是「模板没展开」**：报错构造侧压根没有 `${USER}` 字面量（全仓 0 处模板），
// 占位符是编码前脱敏这一步现写出来的 —— 所以只改文案永远修不好，必须在脱敏这一关
// 把「已知标识符」保护起来。
//
// 契约（硬约束，越界即泄漏）：
//   - `keep` **只许放调用方自己请求里带来的标识符**（主机名 / 模型名这种回显），或控制面
//     **公开名册**里的机器名（`zerg fleet ls` / `/api/fleet` 本来就印，不是秘密）—— 回显
//     调用方已知的串不新增任何泄漏面（GAP-20261105-03 的 MODEL_NOT_DEPLOYED「该去哪台」列表）；
//   - ✗ **不许**放服务端秘密/凭据/路径：被 keep 的串会逐字进响应体（本函数对它零改写）。
//
// 实现：先把 keep 各串换成 NUL 包裹的哨兵（NUL 是 ASCII ⇒ 不触发 foldWidth；不带任何
// 令牌前缀/长 run ⇒ 不命中任何脱敏规则）→ 整串走同一套 `redact.RedactValue`（含迭代到不动点、
// 值长截断）→ 再把哨兵还原成原串。`keep` 为空 ⇒ 与 `redactedMessage` 逐字节同结果。
func redactedMessageKeep(msg string, keep ...string) string {
	keep = append([]string(nil), keep...)
	// 长的先占位：keep 之间有包含关系时（`Mr2109` ⊂ `Mr2109-2`），先占短的会把长的切碎。
	sort.Slice(keep, func(i, j int) bool { return len(keep[i]) > len(keep[j]) })
	var held []string // 哨兵 → 原串 成对存
	work := msg
	for i, k := range keep {
		if k == "" || !strings.Contains(work, k) {
			continue
		}
		sent := fmt.Sprintf("\x00zergkeep%d\x00", i)
		// 哨兵不撞原串（理论不会：报错文案里没有 NUL），撞了就让一让，别把内容换错。
		for strings.Contains(work, sent) {
			sent = "\x00" + sent
		}
		work = strings.ReplaceAll(work, k, sent)
		held = append(held, sent, k)
	}
	out := redactedMessage(work)
	for i := 0; i < len(held); i += 2 {
		out = strings.ReplaceAll(out, held[i], held[i+1])
	}
	return out
}

// controlFingerprint —— 控制面请求的效果指纹（同参 ⇒ 同值；用于「日志 ↔ 响应」对账）。
// 用 `audit` 的算法而不是再写一份哈希：**一处算法**（§九 M5：一个对象一处算法）。
func controlFingerprint(op string, args map[string]any) string {
	fp, err := audit.ArgsFingerprint(args)
	if err != nil || fp == "" {
		return ""
	}
	return op + "#" + fp
}
