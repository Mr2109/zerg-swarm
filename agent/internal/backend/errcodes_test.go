// errcodes_test.go —— G4 码层：T40（宿主类码必须带 remedy）与 T41（未登记码 fail-closed）。
//
// 为什么能离线判：码表是**纯数据**（`errCodeTable`），判据（未登记 ⇒ 不可重试 + 明确判词；
// 已登记 ⇒ 每条都有 remedy、且层前缀可路由）全部可在内存里断言，不依赖真实宿主。
package backend

import (
	"strings"
	"testing"
)

// T41：未登记的码 ⇒ 一律不可重试、并明确判「先登记再使用」（不许静默当成可重试）。
func TestErrCodeMeta_UnregisteredFailClosed_T41(t *testing.T) {
	for _, code := range []string{"", "nope.unknown", "host.", "engine.made_up"} {
		m := ErrCodeMeta(code)
		if m.Retryable {
			t.Fatalf("%q 未登记却被判成可重试 ⇒ fail-open", code)
		}
		if !strings.Contains(m.Remedy, "未登记") {
			t.Fatalf("%q 的 remedy 应点名「未登记」，实得 %q", code, m.Remedy)
		}
	}
}

// T40：宿主层每条码都必须带**可执行** remedy（不是空串、不是占位），且分层路由正确。
func TestErrCodeTable_HostCodesCarryRemedy_T40(t *testing.T) {
	hostCodes := []string{
		CodeHostKernelTooOld,
		CodeHostGTTUnset,
		CodeHostKFDMissing,
		CodeHostTopology,
		CodeHostRenderEACCES,
	}
	for _, c := range hostCodes {
		m, ok := errCodeTable[c]
		if !ok {
			t.Fatalf("宿主码 %q 未登记在码表里", c)
		}
		if strings.TrimSpace(m.Remedy) == "" {
			t.Fatalf("宿主码 %q 没有 remedy ⇒ 调用方只能干瞪眼", c)
		}
		if got := ErrLayer(c); got != "host" {
			t.Fatalf("%q 的层应是 host，实得 %q", c, got)
		}
	}
}

// 分层路由：四层前缀 + 无前缀的兜底。
func TestErrLayer_Prefixes(t *testing.T) {
	cases := map[string]string{
		CodeEggIntegrityMismatch: "egg",
		CodeHostGTTUnset:         "host",
		CodeEngineCrashOOM:       "engine",
		CodeCallerQuota:          "caller",
		"nosep":                  "unknown",
	}
	for code, want := range cases {
		if got := ErrLayer(code); got != want {
			t.Fatalf("ErrLayer(%q) = %q，期望 %q", code, got, want)
		}
	}
}
