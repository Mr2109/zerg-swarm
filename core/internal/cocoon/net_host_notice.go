// net_host_notice.go — #99：`[茧].net = "host"` 的**必打警告**（后端侧，真落点）。
//
// 这一档是「用隔离换端口直通」：茧共享宿主 netns ⇒ 茧内端口就是宿主端口，
// 代价是茧**能出网**（事故面从茧内扩到宿主）。所以它必须：
//
//	① **总是**喊一声（每次真正拼 host 旗标时喊一次）：宁可吵，不可漏；
//	② 说清**为何默认不用 host** —— 人要知道自己换走了什么，而不是等哪天茧里 curl 出去才发现；
//	③ 只走人面（stderr）：stdout 是机器面（JSON / 状态行），警告混进去会破坏它。
//
// ★ 为什么警告要落在**后端**而不是只在 CLI 的 `cocoon open`：
//
//	档位真正的落点是 `--disable_clone_newnet` 这一枚旗标（见 nsjailApplyNet）。契约可以由
//	CLI 解析出来，也可以被上层程序直接构造（Spec 结构体、测试桩、将来的其它命令面）——
//	只在 CLI 打警告，等于「从别的入口来的 host 一份警告都不会有」。这条缺口正是 #99：
//	「host 必打警告」此前**未证**，而它是误开 host 的唯一拦点（没有第二道闸）。
//
// ★ 与 CLI 那条（cmd/zerg 的 cocoonNetNotice）的分工：两条面各自喊，文案共用
//
//	NetHostReason 这一句「为何」—— 措辞只此一份，别在两个地方各写一版。
package cocoon

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// NetHostReason — 「为何默认不用 host」的唯一措辞（两个告警面共用）。
//
// ★ 它回答的是「那为什么不干脆默认 host」：因为缺省值必须是**隔离**那一侧，
//
//	便利要人显式开口要。默认 host 等于把「茧能出网」变成没人下过的决定。
const NetHostReason = "为何默认不用 host：缺省值必须落在隔离那一侧（隔离是承诺、便利要人开口要）" +
	"—— none 下茧只有自己的 netns（回环可用、出不了网，宿主也够不着茧内端口）"

// NetHostWarnLine — host 网络档的**一整行**警告（单行、无内嵌换行：一行就是一条）。
//
// inst 只用于定位是哪座茧（空 ⇒ 不写这一段）。★ inst 是客户端可控串 ⇒ 过 auditField 收窄
// （去控制字符防「一行变多行」、限长防撑爆日志），与审计同一口径。
func NetHostWarnLine(inst string) string {
	who := ""
	if v := strings.TrimSpace(inst); v != "" {
		who = fmt.Sprintf("（inst=%q）", auditField(v))
	}
	return "cocoon: 警告：net=host" + who +
		" ⇒ 共享宿主 netns：茧内端口即宿主端口，代价是茧**能出网**（事故面从茧内扩到宿主）。" +
		NetHostReason + "。要断网就别写这个键；这一档只认契约里**显式**写的 `[茧].net = \"host\"`。"
}

// nsjailNetNotice — 这份契约该不该打 host 警告、打哪一行。
//
// 四格的判据就在这里（唯一的判定点 ⇒ 四格判据不会与「实际拼不拼旗标」走偏）：
//
//	host   ⇒ 打（true）
//	none   ⇒ 不打
//	未给    ⇒ 不打（等价 none：缺省断网）
//	未知值  ⇒ 不打（手搓 Spec 的路径；解析期本来就会拒未知值，这里的兜底只往更隔离那一侧走）
//
// ★ 判据只有一个来源：`Spec.HostNet()`（= NetMode() == host）。✗ 不许在这里再判一次字符串：
//
//	两处判定就是两条口径，迟早一条说 host、一条说 none。
func nsjailNetNotice(inst string, spec *Spec) (string, bool) {
	if !spec.HostNet() {
		return "", false
	}
	return NetHostWarnLine(inst), true
}

// nsjailApplyNetNoticing — 先喊（host 必打一行）再拼网络旗标（见 nsjailApplyNet）。
//
// ★ w 为 nil ⇒ 落 os.Stderr：**没有「不喊」这一档**。库调用方想自己收这行就传一个 writer
//
//	（测试用 buffer，服务用日志 writer），但不给 writer ≠ 免除警告 —— 静默的 host 正是 #99 要堵的。
func nsjailApplyNetNoticing(w io.Writer, inst string, args []string, spec *Spec) []string {
	if line, need := nsjailNetNotice(inst, spec); need {
		if w == nil {
			w = os.Stderr
		}
		fmt.Fprintln(w, line)
	}
	return nsjailApplyNet(args, spec)
}
