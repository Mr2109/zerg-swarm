# cocoon Event 单测报告

- 任务：task-1797342971210918000 · 步 1/2
- 执行时间：2026-12-15
- 判据：`cd core && go test ./internal/cocoon -run 'Event' -count=1`
- 实跑：`zerg work run --test --pkg ./internal/cocoon --run Event --repeat 1`（固定 core/ 模块根，与判据等价；exec_id x-f68be50f · rc=0）

## 结果

- 跑用例数：4
- 通过：4
- 失败：0
- 判决：通过（rc=0）

## 用例明细（core/internal/cocoon/events_test.go）

| 用例 | 行 | 覆盖 |
|---|---|---|
| TestRebuildCacheFromEvents | 127 | RebuildCache 能从事件链重建 current |
| TestAppendEventNilEvent | 162 | AppendEvent(nil) 应报错 |
| TestAppendEventEmptyPath | 171 | AppendEvent 空路径应报错 |
| TestVerifyEventsEmptyFile | 179 | 空文件 VerifyEvents 返回 0 条无错 |

## 备注

- 该文件共 6 个测试函数；另 2 个（TestAppendTwoThenVerify:37、TestVerifyDetectsTamperedLine:83）函数名不含 "Event" 子串，不被 `-run 'Event'` 过滤匹配，故不计入本报告。若需覆盖全文件用例，须放宽过滤（如 `--run .`）或改函数名——不在本步判据范围。
- 4 个匹配用例与 `zerg code find "func Test.*Event"` 的 4 条命中一致，无漏跑；0 个用例未出现（非假绿）。

## 补跑（2026-12-15 · 调宽判据覆盖 events_test.go 全 6 用例）

- 命令：`cd core && go test ./internal/cocoon -run '^(TestAppendTwoThenVerify|TestVerifyDetectsTamperedLine|TestRebuildCacheFromEvents|TestAppendEventNilEvent|TestAppendEventEmptyPath|TestVerifyEventsEmptyFile)$' -v -count=1`
- 读数：**6/6 PASS**（`ok github.com/Mr2109/zerg-swarm/core/internal/cocoon 0.397s`）
- 补齐原 `-run 'Event'` 未命中的 2 个用例：`TestAppendTwoThenVerify`（追加→校验主链）· `TestVerifyDetectsTamperedLine`（篡改检测）。

