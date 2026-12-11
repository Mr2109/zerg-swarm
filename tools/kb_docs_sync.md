# kb_docs_sync —— 项目文档 → 知识库同步

**版本**：v1.0.0（2026-09-03——v2.5.8 文档体系 t6）
★ **2026-09-19「项目文档」二次分家批2：行为已改、版本值待拍**（按铁律 4「改工具要升版本」本该升；
但 `core/cmd/zerg/check_tool_version_sync.go`（Go 半 · 原 `scripts/gates/check-tool-version-sync.sh`）的抬头明写「**改抬头前先由 Mr2109 定版本值，勿自动顺延**」
⇒ 本条**不动版本**、登记在此，等父代/用户定值后由同一条命令三处（`tools/versions.json` · 本抬头 · 履历首行）一起改）。
**入口**：`zerg doc kb-sync`（Go 半 `core/cmd/zerg/kb_docs_sync.go` · 原 `tools/kb_docs_sync.py`）

## 作用
版本定稿时把当前版关键文档同步进知识库（kb）——元数据注册表 + content_hash 变更检测——只处理新增/变更——候选条目+核验门控（不直连 knowledge.db——入库走 MCP kb_*）。

## 用法
```bash
zerg doc kb-sync                            # dry-run: 检测 → 打印候选清单
# 核验者按候选清单逐条 kb_add（domain=虫族 file_path=来源路径——含版本号）
zerg doc kb-sync --mark 全部                # 全部入库后标记注册表（下次只检测真变更）
```

## 注册表
`/Volumes/AHZ/00 项目/知识库/kb_docs_registry.json`——{文件名: {hash, ts}}——记录已入库状态
候选输出：`/Volumes/AHZ/00 项目/知识库/kb_sync_candidates.json`

## 行为
- 关键文档清单（G3）：00-架构/使用-虫族指南/变更-vX.Y.Z/01-主控/04-任务/06-子端/07-UI/本版设计
- **取源根双认（2026-09-19 二次分家批2）**：`DOCS` = 仓内 `docs/项目文档` **优先**，缺则同级仓外目录
  `Zerg-docs/项目文档/`（工作树之外；与 `docs/site/export-and-build.sh` 的 `ZERG_DOCS_ALT` **同根同默认**）。
  **两处都不在盘上 ⇒ `exit 2` 不给结论**（原行为：打印「未找到当前版本目录」后 `exit 0` = 假绿；`--mark`
  分支同样先过这道闸，不许「零命中静默标记完」）。批3 前仓内那棵在（现跑 dry-run 读 `Zerg-docs/项目文档/v2.5.10` ·
  关键文档 7 份），批3 后自动读仓外那棵。
  ★ 批3 后候选条目的 `file_path`（= 到 `REPO` 的 relpath）会带 `../Zerg-docs/` 前缀 —— KB 侧按
  **文件名**做覆盖键（registry 键 = basename）不受影响；`file_path` 的写法**待拍**。
- 三操作对齐 particula 增量模式：增（新文档候选）/改（hash 变——覆盖入库）/删（版本归档——文件消失即不再扫）
- **同 file_path 覆盖制**：条目 file_path 含版本号（如 docs/项目文档/v2.5.8/00-架构…）——版本升级同步时新条目覆盖旧条目（v2.5.9 的 00-架构 覆盖 v2.5.8 的）——库内永无过期

## 铁律
- 不直连 knowledge.db（入库走 MCP kb_*——核验门控——防低质量条目污染）
- 版本定稿必跑（发布固定环节——code-quality skill 第 7 项联动：文档规整+知识库同步+INDEX 三件套）
