# Cocoon Test Plan Report

## 测试命令

1. `zerg work run --pkg ./internal/cocoon --run TestBuildUpgradePlan --test` (cwd: core)
2. `zerg work run --pkg ./internal/cocoon --run TestValidatePlan --test` (cwd: core)

## 读数

| 函数 | 用例数 | 结果 | rc |
|------|--------|------|----|
| BuildUpgradePlan | 3 | PASS | 0 |
| ValidatePlan | 1 | PASS | 0 |

## 结论

BuildUpgradePlan（拓扑排序生成升级计划）与 ValidatePlan（校验计划合法性）均通过全部用例，无失败。代码行为正确。
