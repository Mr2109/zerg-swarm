package api

import (
	"log"
	"strings"
)

// judge_domain_conflict.go —— 判据与任务领域冲突检测（先告警，不阻断）。
//
// 命题：模型在评估回合拆步时，可能给某一步配一条「看着对、实则验错东西」的判据——
// 比如任务本步要跑运行时行为（清理/轮转/泄漏/重试），判据却只写 `go build`。
// 按这条判据跑 = 空跑整轮（build 过 ≠ 行为对）。本文件在步被落地前先告警：
// ① 检测到冲突 ⇒ 打一行 ⚠️ 日志，把「判据验的东西」和「任务要做的东西」摆在一起；
// ② 不阻断、不置空判据（置空是 step_check 那套的活，别越界）。

// domainBucket 把一句话归进几个互斥桶：这步「验/做」的领域。
type domainBucket uint8

const (
	bucketBehavior domainBucket = iota // 运行时行为：清理/轮转/泄漏/重试
	bucketJudgment                     // 判据/验收/判断
	bucketTest                         // 测试
	bucketBuild                        // 构建/编译
	bucketOther                        // 其它（不命中的兜底）
)

// 关键词桶。中/英混在一条里都可能命中；取首个桶。
var behaviorKeywords = []string{"清理", "轮转", "泄漏", "重试", "retention", "rotation", "leak", "retry", "cleanup"}
var judgmentKeywords = []string{"判据", "验收", "判断", "judge", "verdict", "assertion", "裁决"}
var testKeywords = []string{"测试", "用例", "test", "grep", "assert"}
var buildKeywords = []string{"构建", "编译", "build", "compile", "install"}

// bucketFor 从一句话里取首个命中的桶；都不命中 → bucketOther。
func bucketFor(s string) domainBucket {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case matchesAny(s, behaviorKeywords):
		return bucketBehavior
	case matchesAny(s, judgmentKeywords):
		return bucketJudgment
	case matchesAny(s, testKeywords):
		return bucketTest
	case matchesAny(s, buildKeywords):
		return bucketBuild
	default:
		return bucketOther
	}
}

// matchesAny 任一关键词出现在 s 中即 true。
func matchesAny(s string, ks []string) bool {
	for _, k := range ks {
		if strings.Contains(s, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// ConflictKind 判据与领域冲突的类型（供日志/单测引用）。
type ConflictKind uint8

const (
	ConflictNone              ConflictKind = iota // 无冲突
	ConflictBuildOverBehavior                     // 判据只验构建，而 do 声明运行时行为
	ConflictTestOverJudgment                      // 判据指向测试，而任务主域是判据/验收
)

// conflictLabel 把冲突类型转成人读标签。
func conflictLabel(kind ConflictKind) string {
	switch kind {
	case ConflictBuildOverBehavior:
		return "build-over-behavior"
	case ConflictTestOverJudgment:
		return "test-over-judgment"
	default:
		return "none"
	}
}

// DomainConflict 检测单步：判据(check)的领域 与 本步 do 的领域 是否冲突。
//
// 只查两类可机械化的硬冲突（其余一律 ConflictNone，宁可放过）：
//   - do 声明运行时行为（清理/轮转/泄漏/重试），判据却只验构建（go build）；
//   - do 声明判据/验收/判断，判据却只跑测试（go test）—— 验的不是任务要的。
//
// desc 是任务描述（可选）：当 do 本身没明确桶时，用它点明的任务主域补强 do 的桶。
// 返回 (冲突类型, 人类可读描述)。
func DomainConflict(do, check, desc string) (ConflictKind, string) {
	doB := bucketFor(do)
	checkB := bucketFor(check)

	// 任务主域（来自任务描述）可对 do 的桶做「补强」：
	// 若 do 本身没明确桶（bucketOther），但任务描述点明了行为/判据主域，则采信描述。
	if doB == bucketOther {
		switch bucketFor(desc) {
		case bucketBehavior:
			doB = bucketBehavior
		case bucketJudgment:
			doB = bucketJudgment
		}
	}

	if doB == bucketBehavior && checkB == bucketBuild {
		return ConflictBuildOverBehavior,
			"本步 do 声明运行时行为（清理/轮转/泄漏/重试），判据却只验构建（go build）—— 按此判据会空跑整轮"
	}
	if doB == bucketJudgment && checkB == bucketTest {
		return ConflictTestOverJudgment,
			"本步 do 声明判据/验收/判断，判据却只跑测试（go test）—— 验的不是任务要的东西"
	}

	return ConflictNone, ""
}

// WarnDomainConflict 在整轮前按步告警：判据与任务领域冲突。
//
// 只打日志，不阻断、不置空判据——「先说清楚」，决策留给用户（Mr2109）或后续 step_check 那套。
func WarnDomainConflict(task *Task, n int, do, check string) {
	if kind, detail := DomainConflict(do, check, task.Description); kind != ConflictNone {
		log.Printf("⚠️ scheduler: task %s 第 %d 步判据与领域冲突（%s）：%s",
			task.ID, n, conflictLabel(kind), detail)
	}
}
