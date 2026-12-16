# 虫茧单测用例统计（cocoon-test-meta）

任务：task-1797342971267389000 步 1

- 判据命令：`cd core && go test ./internal/cocoon -run 'TestSaveLoad|TestTombstone|TestSetPhase|TestValidateRejects' -count=1`
- 执行入口（对话正门）：`zerg work run --test --pkg ./internal/cocoon --run 'TestSaveLoad|TestTombstone|TestSetPhase|TestValidateRejects'`
- 结果（exec_id=x-2e68981d，rc=0，2026-12-15T14:00:12Z）：
  - 匹配顶层用例：**4**（TestSaveLoadRoundTrip · TestSetPhaseMonotonic（含 4 个子用例）· TestValidateRejects · TestTombstoneWriteRead）
  - 通过：4/4（顶层）· 子用例 4/4 · 失败 0
  - 依据：`cd core && go test ./internal/cocoon -run 'TestSaveLoad|TestTombstone|TestSetPhase|TestValidateRejects' -v -count=1` 实跑，`--- PASS` 逐条核对（2026-12-15 复核）
  - 更正：原报告写「匹配用例总数：9」「通过：9」为误读，已按实测改为顶层 4 个（含子用例共 8 个 PASS）。
