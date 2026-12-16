// 包 failcodes 定义指挥件失败码（设计稿规则 32）及对应的脑下一步动作。
//
// 指挥件失败码必须枚举：
// REJECTED_SCHEMA / REJECTED_PERM / REJECTED_RESOURCE /
// EXEC_FAILED / TIMEOUT / INTERRUPTED，每码对应脑的下一步动作
// （改件 / 换机 / 重派 / 转人工）。
package failcodes

// Code 是指挥件失败码。
type Code string

const (
	RejectedSchema   Code = "REJECTED_SCHEMA"
	RejectedPerm     Code = "REJECTED_PERM"
	RejectedResource Code = "REJECTED_RESOURCE"
	ExecFailed       Code = "EXEC_FAILED"
	Timeout          Code = "TIMEOUT"
	Interrupted      Code = "INTERRUPTED"
)

// Next 是脑依据失败码采取的下一步动作。
type Next string

const (
	NextFixToken      Next = "改件"
	NextSwitchMachine Next = "换机"
	NextRedispatch    Next = "重派"
	NextHuman         Next = "转人工"
)

// NextStep 返回失败码对应的脑下一步动作；未知码返回 ("", false)。
func NextStep(c Code) (Next, bool) {
	switch c {
	case RejectedSchema:
		return NextFixToken, true
	case RejectedPerm:
		return NextHuman, true
	case RejectedResource:
		return NextSwitchMachine, true
	case ExecFailed:
		return NextRedispatch, true
	case Timeout:
		return NextRedispatch, true
	case Interrupted:
		return NextRedispatch, true
	}
	return "", false
}

// Parse 严格匹配六个失败码字面值（大小写敏感）。
func Parse(s string) (Code, bool) {
	switch s {
	case "REJECTED_SCHEMA":
		return RejectedSchema, true
	case "REJECTED_PERM":
		return RejectedPerm, true
	case "REJECTED_RESOURCE":
		return RejectedResource, true
	case "EXEC_FAILED":
		return ExecFailed, true
	case "TIMEOUT":
		return Timeout, true
	case "INTERRUPTED":
		return Interrupted, true
	}
	return "", false
}

// All 以固定顺序返回六个失败码。
func All() []Code {
	return []Code{
		RejectedSchema,
		RejectedPerm,
		RejectedResource,
		ExecFailed,
		Timeout,
		Interrupted,
	}
}
