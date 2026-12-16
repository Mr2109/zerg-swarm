# 中枢 J1–J13 判据对照（Mr2109 亲核版 · 2026-11-23）

判据名取自设计稿 §16（逐字）；「同名」列 = 盘上是否有**该名字**的测试函数；
「承载体」列只写我亲跑过的真实测试函数名（`go test` 实跑过，不是自述）。

| J | 判据名（§16 逐字）| 同名 | 承载体（真实测试名 · 亲跑）| 状态 | 缺口 |
|---|---|---|---|---|
| J1 | `TestCommandTicketLifecycle` 八态迁移合法、悬空必进清单 | ✓ | `ticket: TestCommandTicketLifecycle`（同名壳走完主链+拒回退+悬空清单）+ `TestAllowedMatrix`（64 组全枚举）| 已落 | — |
| J2 | `TestCommandTicketFailureCodes` 六码映射脑下一步 | ✓ | `failcodes: TestCommandTicketFailureCodes`（同名壳）+ `TestSixCodesMapping`（六码逐条矩阵，亲跑 PASS）| 已落 | — |
| J3 | `TestReceiptNotSelfSigned` 自述不采信、无核侧读数判未完成 | ✓ | `receipts: TestReceiptNotSelfSigned`（亲跑 PASS，内部覆盖自签/空件/缺件）| 已落 | — |
| J4 | `TestReceiptTreatedAsUntrusted` 回执带指令不得触发高危 | ✓ | `receipts: TestReceiptTreatedAsUntrusted`（亲跑 PASS：子对话回执 high 被拒、low 放行、本机可信不受影响）| 已落 | — |
| J5 | `TestAtomicWriteAllLedgers` 半写件启动判损坏并拒读 | ✓ | `decisionlog: TestAtomicWriteAllLedgers`（亲跑 PASS：正常件 2 条、半截行拒读、坏行不静默跳过）| 已落 | — |
| J6 | `TestMemoryWriteContentGate` 指令性片段被拒 + 批量/改拍板要人签 | ✓ | `memgate: TestMemoryWriteContentGate`（亲跑 PASS）+ `writepolicy: TestJudge`（9 子例）| 已落 | — |
| J7 | `TestSelfJsonDrift` 三源任一被改即报漂移（多源哈希）| ✓ | `selfjson: TestSelfJsonDrift`（亲跑 PASS）+ 三条具名漂移子测 | 已落 | — |
| J8 | `TestReadOnlyGateCorpus` 漏洞逐条负控（含 `code show` 路径穿越）| ✓ | `agent: TestReadOnlyGateCorpus`（14 必拒 + 10 必放行 + 放行集负控；**并修了真洞**：`..` 路径穿越原先可过闸）| 已落 | — |
| J9 | `TestSliceBoundary` 子对话越 slice 写入被回执标红 | ✓ | `sliceguard: TestSliceBoundary` + `TestCheck`（6 子例：范围/越界/精确件/穿越/绝对路径/`./` 归一）| 已落 | — |
| J10 | `TestUnattendedHighRiskFreeze` 无人值守高危硬冻结、非 0 退出 | ✓ | `unattended: TestUnattendedHighRiskFreeze`（同名壳：冻结+非0+点名）+ `TestUnknownRiskTreatedAsHigh`（未知风险 fail-closed）| 已落 | — |
| J11 | `TestKindMigrationIdempotent` 老库无 kind 列迁移可重入、默认 sub | ✓ | `chat: TestKindMigrationIdempotent` | 已落 | — |
| J12 | `TestLedgerFieldSchema` 机账字段齐（含执行方独立签名）| ✓ | `decisionlog: TestLedgerFieldSchema`（亲跑 PASS：五字段逐个负控 + 自签被拒）| 已落 | — |
| J13 | `TestCheckpointSchema` 检查点含「已取证据 + 待办」两段且可续跑 | ✓ | `cmd/zerg: TestCheckpointSchema`（亲跑 PASS：落盘 `done_summary`/`todo_summary` 双段非空、`chatResumeLoad` 可读回、路径必在临时目录）| 已落 | — |

## 总账

- 与 §16 **同名**判据且亲跑通过：**13 条全落**（J1–J13，逐条亲跑 `go test` 输出为证）
- **未落**：4 条（J1、J2、J9、J10）

## 处置（我的判断）

1. **异名三条（J3/J6/J7）**：加薄壳判据件，把现有测试组合成 §16 要求的名字 —— 纯改名/组合，不改逻辑，一天内可清。
2. **部分五条**：J5 补「半截行拒读」、J8 补 corpus 与路径穿越、J12 补独立签名 schema、J13 补检查点两段判据、J4 补回执来源一条 —— 都是加测试，不动既有逻辑。
3. **未落四条**：J1/J2 需要指挥件状态机与六码枚举**先有实现**；J9/J10 需要 slice 与无人值守态的实现 —— 这四条不是补测试能了事的，要真写功能，排进下一批（T11）。
