// errcodes.go —— 数据面/控制面统一错误码（设计稿 §38.2 · G4）。
//
// 四层前缀：`egg.*`（蛋）/ `host.*`（宿主）/ `engine.*`（引擎权重）/ `caller.*`（调用方）。
// 每个码带「可重试」与「修法建议」；对外**逐字透传**，命令面不翻译（这是 §23 硬纪律之一）。
package backend

import "strings"

// 蛋层：装不了 / 装了也跑不了
const (
	CodeEggContractMissing   = "egg.contract.missing"
	CodeEggIntegrityMismatch = "egg.integrity.mismatch"
	CodeEggFormatTooNew      = "egg.format.too_new"
	CodeEggSegmentOutside    = "egg.segment.outside"
	CodeEggPolicyLicense     = "egg.policy.license_missing"
)

// 宿主层：本机配置/环境问题（人工可修）
const (
	CodeHostKernelTooOld = "host.kernel.too_old"
	CodeHostGTTUnset     = "host.gtt.unset"
	CodeHostKFDMissing   = "host.kfd.missing"
	CodeHostTopology     = "host.topology.unreadable"
	CodeHostRenderEACCES = "host.render.eacces"
)

// 引擎层：进程/权重/依赖
const (
	CodeEngineCrashOOM     = "engine.crash.oom"
	CodeEngineSplitMissing = "engine.split.missing"
	CodeEngineNotListening = "engine.not_listening"
	CodeEngineNoToken      = "engine.no_token"
)

// 调用方层
const (
	CodeCallerSchemaInvalid = "caller.schema.invalid"
	CodeCallerModelNotFound = "caller.model.not_found"
	CodeCallerQuota         = "caller.quota"
)

// errCodeMeta —— 每个码的「能不能重试 + 怎么修」。
type errCodeMeta struct {
	Retryable bool
	Remedy    string
}

var errCodeTable = map[string]errCodeMeta{
	CodeEggContractMissing:   {false, "重打蛋：源目录补 SKILL.md"},
	CodeEggIntegrityMismatch: {false, "重打或换源；核对 payload_sha256"},
	CodeEggFormatTooNew:      {false, "升级孵化器/CLI"},
	CodeEggSegmentOutside:    {false, "蛋已损坏：重打"},
	CodeEggPolicyLicense:     {false, "在蛋内补 LICENSE 与 extra.provenance"},

	CodeHostKernelTooOld: {false, "升级内核到 ≥6.16 或改用段表蛋"},
	CodeHostGTTUnset:     {false, "设置 ttm.pages_limit（amdgpu.gttsize 已弃用）"},
	CodeHostKFDMissing:   {false, "加载 amdgpu 驱动"},
	CodeHostTopology:     {false, "沙箱内只读绑定 /sys"},
	CodeHostRenderEACCES: {false, "把 /dev/kfd 置 0666 或用 ACL 授予真实 uid"},

	CodeEngineCrashOOM:     {true, "降一档量化或释放 GTT（重试可能成功）"},
	CodeEngineSplitMissing: {false, "重打蛋：补齐全部分片"},
	CodeEngineNotListening: {true, "retry_after_warmup：等就绪再试"},
	CodeEngineNoToken:      {true, "retry_after_warmup"},

	CodeCallerSchemaInvalid: {false, "按技能书的 call schema 传参"},
	CodeCallerModelNotFound: {false, "用 zerg egg ls 看现有模型"},
	CodeCallerQuota:         {true, "降并发或等配额释放"},
}

// ErrCodeMeta 取码的元信息；未登记的码按「不可重试」处理（fail-closed，不鼓励随手造码）。
func ErrCodeMeta(code string) errCodeMeta {
	if m, ok := errCodeTable[code]; ok {
		return m
	}
	return errCodeMeta{Retryable: false, Remedy: "未登记的错误码（先登记再使用）"}
}

// ErrLayer 返回码所属层（前缀），用于分类统计与告警路由。
func ErrLayer(code string) string {
	if i := strings.IndexByte(code, '.'); i > 0 {
		return code[:i]
	}
	return "unknown"
}
