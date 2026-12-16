package cocoon

// class.go —— 茧的优先权档位（P1 · queue-open-class）。
//
// 口径（Q-E 定案：「优先级跟谁在等走」）：
//
//	① 档位在 **`cocoon open` 时定**，落在 meta 的 `ai_class` 一格，之后**冻结**；
//	② 运行期**不可自升**——应用只能在"不高过冻结值"的方向请求（自降允许，自升一律拒）；
//	③ 无 `[茧.ai].class` ⇒ **cocoon**（Q-F：默认 batch 会让老茧被当成"昨天还好好的"的 bug）。
//
// ★ 为什么必须冻结在 open 而不接受运行期传参：class 是**配额与顺序**的授权，
//   一个应用若能自升，就等于自己给自己发优先权——那优先权就不再是宿主的判断，
//   而变成"谁先喊谁赢"。冻结点选在 open，是因为那是**人**（或人的脚本）唯一一次
//   表达"这茧里有人在等"的机会，而且它在 `spec_sha` 锁里可复核。

import (
	"fmt"

	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
)

// ErrClassImmutable —— 尝试把茧的档位改到比冻结值更高（或改成另一个值）。
//
// ★ 同一个值取自 prioqueue（规则实现在那一处）：api 的 /api/tasks 入口与这里的 open 定档
// 必须用**同一份**判定，否则两扇门会出现"一扇放、一扇拒"。
var ErrClassImmutable = prioqueue.ErrClassImmutable

// ClassOrDefault —— 契约里 `[茧.ai].class` 的取值（空 ⇒ cocoon，Q-F）。
//
// 契约解析期已做严格校验（未知值在解契约那一刻就拒），这里兜的是
// 「手搓 Spec 结构体」「老 meta 没有这一格」两条路 —— 都往中间档落，不 panic。
func (a AISpec) ClassOrDefault() prioqueue.Class {
	return prioqueue.ClassOrDefault(a.Class)
}

// AuthorizeClassRequest —— 运行期一次档位请求的判定（**唯一实现点**）。
//
// frozen  = open 时冻结的档（meta.ai_class；空 ⇒ cocoon）
// request = 本次请求想要的档（空 ⇒ 沿用冻结值）
//
// 允许：request ≤ frozen（持平或自降）。拒绝：request > frozen（自升）。
// ★ 拒绝用 ErrClassImmutable 包一层，且**回显两个档位名**——报错要能直接读懂
//
//	"你想从哪升到哪"，而不是只丢一句"不允许"。
func AuthorizeClassRequest(frozen, request string) (prioqueue.Class, error) {
	return prioqueue.AuthorizeRequest(frozen, request)
}

// FreezeAIClass —— open 时把档位写进 meta（write-once：同值幂等，异值拒绝）。
//
// 为什么要"同值幂等"：`cocoon open --dry-run` 之后真跑、或失败重试，都会再写一次同一个值；
// 那不是"改档"，不该报错。真正要拒的是"换一个档"。
func (m *Meta) FreezeAIClass(class string) error {
	cls, err := prioqueue.ParseClass(class)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.AIClass == "":
		m.AIClass = cls.String() // 首写
		return nil
	case m.AIClass == cls.String():
		return nil // 同值幂等
	default:
		return fmt.Errorf("%w：已冻结 %s，试图改成 %s", ErrClassImmutable, m.AIClass, cls)
	}
}

// AIClassOrDefault —— meta 里冻结的档（读侧；老 meta 没有这一格 ⇒ cocoon）。
func (m *Meta) AIClassOrDefault() prioqueue.Class {
	if m == nil {
		return prioqueue.ClassCocoon
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return prioqueue.ClassOrDefault(m.AIClass)
}
