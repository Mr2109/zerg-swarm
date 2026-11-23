// Package writepolicy 实现中枢 T7 第三段：写入权限策略。
//
// 核心判定：脑（主对话）"写恒零"——所有对记忆/技能/代码的实质改写都必须由
// 子对话执行；主对话只能发指挥件（WTicket）。批量写或改"已拍板"的记忆需人签。
package writepolicy

// Actor 标识发起写入请求的主体。
type Actor string

const (
	// ActorMain 主对话 / 脑——只允许发指挥件，禁止直接写。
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
		// 主对话"写恒零"：除指挥件外一律拒。
		switch r.Kind {
		case WTicket:
			return Verdict{Allow: true, Why: "指挥件：主对话只发指挥件，不直接写"}
		case WMemory, WSkill, WCode:
			return Verdict{Allow: false, Why: "写恒零：主对话不得直接写入，请交给子对话执行"}
		default:
			return Verdict{Allow: false, Why: "写恒零：主对话不得直接写入，请交给子对话执行"}
		}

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
