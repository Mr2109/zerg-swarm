package api

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
)

func TestCanIssueClass(t *testing.T) {
	// 1. 人面（requester 为空）⇒ 恒 true
	if !canIssueClass("", "cocoon") {
		t.Fatalf("人面（空 requester）签发 cocoon 应允许")
	}

	// 2. 同档总允许
	if !canIssueClass("batch", "batch") {
		t.Fatalf("同档 batch→batch 应允许")
	}

	// 3. 越档必拒 + 反向必允（用权重现场定高低）
	hi, lo := "interactive", "cocoon"
	if prioqueue.ClassOrDefault(hi).Weight() < prioqueue.ClassOrDefault(lo).Weight() {
		hi, lo = lo, hi
	}
	if canIssueClass(lo, hi) {
		t.Fatalf("低档 %s 签发高档 %s 必须被拒", lo, hi)
	}
	if !canIssueClass(hi, lo) {
		t.Fatalf("高档 %s 签发低档 %s 应允许", hi, lo)
	}
}
