// Package receipts 校验生产侧回执的合法性。
//
// 规则 35：结果件不得由执行侧自签——产生回执的一方不能同时充当验收方。
// Verify 只做只读校验：它不修改 Receipt、不改文件系统，只返回发现的 Problem。
package receipts

import (
	"fmt"
	"unicode/utf8"
)

// 校验码（闭集）：Problem.Code 只取下列值。
const (
	codeSelfSigned             = "self_signed"
	codeMissingArtifact        = "missing_artifact"
	codeEmptyArtifactsWhenDone = "empty_artifacts_when_done"
	codeMissingRoundID         = "missing_round_id"
	codeOneLineTooLong         = "one_line_too_long"
)

// 单行长度上限（rune 数），超出行使 one_line_too_long。
const maxOneLineRunes = 120

// Receipt 是生产侧产出的回执。
//
// 字段含义：
//   - RoundID   本轮次编号（空 ⇒ missing_round_id）
//   - Producer  产出回执的生产方
//   - Signer    签署方（空 = 外部尚未签署，本轮不判自签）
//   - Done      是否完成
//   - Artifacts 回执声明存在的产物清单（Done 时不得为空）
//   - RC        退出码
//   - OneLine   一行摘要（按 rune 数计长度）
type Receipt struct {
	RoundID   string
	Producer  string
	Signer    string
	Done      bool
	Artifacts []string
	RC        int
	OneLine   string
}

// Problem 是 Verify 发现的一条问题。
//
//   - Code   见闭集常量（self_signed / missing_artifact / empty_artifacts_when_done / missing_round_id / one_line_too_long）
//   - Detail 可读细节（missing_artifact 携带缺失产物路径）
type Problem struct {
	Code   string
	Detail string
}

// Verify 对 Receipt 做只读校验，返回发现的问题列表（零问题返回空切片）。
//
// exists 用于判定产物是否真实存在：由调用方传入，Verify 不直接访问文件系统。
// 约定：
//
//	存在 ⇒ 返回 (true, nil)
//	不存在（路径不存在/读取出错）⇒ 返回 (false, err)
//	其它（未实现、被拒绝）⇒ 返回 (false, err)
func Verify(r Receipt, exists func(path string) bool) []Problem {
	var problems []Problem

	if r.RoundID == "" {
		problems = append(problems, Problem{Code: codeMissingRoundID})
	}

	if r.Signer != "" && r.Signer == r.Producer {
		problems = append(problems, Problem{Code: codeSelfSigned})
	}

	if r.Done && len(r.Artifacts) == 0 {
		problems = append(problems, Problem{Code: codeEmptyArtifactsWhenDone})
	}

	for _, path := range r.Artifacts {
		if !exists(path) {
			problems = append(problems, Problem{
				Code:   codeMissingArtifact,
				Detail: path,
			})
		}
	}

	if n := utf8.RuneCountInString(r.OneLine); n > maxOneLineRunes {
		problems = append(problems, Problem{
			Code:   codeOneLineTooLong,
			Detail: fmt.Sprintf("%d > %d", n, maxOneLineRunes),
		})
	}

	return problems
}

// OK 报告问题列表是否为空（零问题 = 通过）。
func OK(ps []Problem) bool {
	return len(ps) == 0
}
