// Package writepolicy 实现中枢 T7 第三段：写入权限策略。
//
// 核心判定（2026-11-24 Mr2109 推翻旧口径「脑写恒零」）：**脑应具备一切权限** ——
// 纯思考最容易产生幻觉和瞎编，能力才是抗幻觉的药。
// 安全不靠"不给能力"，而靠**影响面**：worktree 隔离 + fs receipt 留痕 + dev rollback + 合流人签。
// ⇒ 主对话与子对话写入权限**同级**；只有批量写或改「已拍板」的内容才要人签。
package writepolicy

// Actor 标识发起写入请求的主体。
type Actor string

const (
	// ActorMain 主对话 / 脑——与子对话同级可写（2026-11-24 推翻"写恒零"）。
	ActorMain Actor = "main"
	// ActorSub 子对话——执行脑的指挥件。
	ActorSub Actor = "sub"
	// ActorHuman 人——最高权限。
	ActorHuman Actor = "human"
)

// Kind 标识写入对象的种类。
type Kind string

const (
	// WMemory 记忆。
	WMemory Kind = "memory"
	// WSkill 技能。
	WSkill Kind = "skill"
	// WCode 代码。
	WCode Kind = "code"
	// WTicket 发指挥件（非实质写入，允许）。
	WTicket Kind = "ticket"
)

// Request 一条写入请求。
type Request struct {
	Actor          Actor
	Kind           Kind
	Batch          bool
	ChangesDecided bool
}

// Verdict 判定结果。
type Verdict struct {
	Allow     bool
	NeedHuman bool
	Why       string
}

// Judge 按 T7 第三段规则判定一次写入请求。
func Judge(r Request) Verdict {
	switch r.Actor {
	case ActorMain:
		// ★ 2026-11-24：脑可写（推翻"写恒零"）。风险分级与子对话一致：
		//   批量写入、或改「已拍板」的内容 ⇒ 要人签；其余自决（Mr2109 定：能自己决断的不打扰人）。
		if r.Batch || r.ChangesDecided {
			return Verdict{Allow: true, NeedHuman: true, Why: "人签：批量写入或改已拍板内容需人签确认"}
		}
		return Verdict{Allow: true, Why: "脑可写：非批量、非已拍板内容自决"}

	case ActorSub:
		switch r.Kind {
		case WCode:
			return Verdict{Allow: true, Why: "子对话可改码"}
		case WMemory, WSkill:
			// 批量写或改"已拍板"记忆需人签。
			if r.Batch || r.ChangesDecided {
				return Verdict{Allow: true, NeedHuman: true, Why: "人签：批量或已拍板的记忆/技能改写需人签确认"}
			}
			return Verdict{Allow: true, Why: "子对话执行非批量、非已拍板的写入"}
		default:
			return Verdict{Allow: true, Why: "子对话执行写入"}
		}

	case ActorHuman:
		// 人：一律允许、无需人签。
		return Verdict{Allow: true, Why: "人：最高权限"}

	default:
		return Verdict{Allow: false, Why: "未知主体，拒绝"}
	}
}
