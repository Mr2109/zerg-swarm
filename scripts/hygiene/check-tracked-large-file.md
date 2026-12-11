# check-tracked-large-file —— 大件不许进仓（判据门）

## 一句话
`git ls-files` 里任何件 **超过阈值（默认 5MB）** 就红；要放行必须写进允许清单并给出**真理由**。

## 为什么有这道门
2026-12-11 实测事故：仓根 `entries` **194,366,820 B**（666 万行 JSON），由
`check_history_secrets --json entries` 写在 CWD，被提交 `b11f4422c` 带进历史。后果：
- `zerg code find` 永远跳过它（>2MB）⇒ 任何"零命中=通过"的判据都可能被它骗过
- 之后 842 个提交、`.git` 涨到 8.4GB

老门禁只看"内容对不对、登记没登记"，**没有一道门问过"这件该不该进仓、多大"** —— 本门补这一维。

## 判据（客观 · 可复现）
1. 真源 = `git ls-files -z`（只管已跟踪件；未跟踪件不归本门管）
2. 体积 > 阈值 ⇒ 红（1），逐件点名「体积 + 路径」与不生效原因
3. 放行只走 `scripts/gates/tracked-large-allow.tsv`，每行 `路径<TAB>理由`；
   **理由为空或占位（`TODO`/`TBD`/`x`/`-`/`无`/`待补`/`占位`）⇒ 该行不生效**（照红）
4. 允许清单里列了但盘上没有的件 ⇒ 只报告（0），提示可删行
5. 不在 git 仓 / git 跑不动 ⇒ 不给结论（8）

## 退码
| 码 | 含义 |
|---|---|
| 0 | 绿（没有超阈值件，或只有"清单留垃圾"提示） |
| 1 | 命中：有超阈值件且无有效理由 |
| 2 | 用法错（`--max-mb` 缺值/非数字/≤0） |
| 8 | 不给结论（不是 git 仓 / git 失败） |

## 自证
```bash
python3 scripts/gates/check-tracked-large-file.py --self-test
```
三例：6MB 未允许 ⇒ rc=1；允许清单带真理由 ⇒ rc=0；占位理由 ⇒ rc=1。

## 阈值为什么是 5MB
2MB 是"搜索跳过"口径（`code find`），不是"入库拦截"口径；入库要给必要资源留余地。
本仓当前除 `entries` 外没有 >20MB 的跟踪件 ⇒ 5MB 不误伤。

## 用法
```bash
python3 scripts/gates/check-tracked-large-file.py             # 默认 5MB
python3 scripts/gates/check-tracked-large-file.py --max-mb 10
zerg gate check check-tracked-large-file                      # 走命令面同一件
```
