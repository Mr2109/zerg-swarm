---
title: tool-upgrade-pitfalls
type: how-to
status: authoritative
reviewed_at: 2026-09-18
source_of_truth:
  - core/internal/agent/exec.go
  - core/internal/agent/tools.go
  - core/internal/agent/bash_v101.go
  - core/internal/ffp/
  - core/internal/loopcore/run.go
  - scripts/build/cmd/zerg-build-all/main.go
  - core/cmd/zerg/family_swap_core.go
  - tools/versions.json
owner: Mr2109
updated_at: 2026-09-18
ai_assisted: ai
summary: 工具升级坑清单（§8 · 15 条实录）与 v1.0.1 循环的实操教训（§附）——升级必查；主篇见 tool-upgrade.md。
---

# 8. 坑清单(2026-09-08 实录,升级必查) {: #8-坑清单2026-09-08-实录升级必查 }

- **分篇索引**: 本页是 `docs/skills/tool-upgrade.md` 拆出的分篇之一（2026-09-18 拆分 · 1 篇 → 5 篇；锚与 slug 零改动，正文逐字搬移）。
- **主篇**: `docs/skills/tool-upgrade.md`（契约 · §0–§6 · §9）。
- **本篇含**: 原 §8 坑清单（15 条实录）+ 文末「v1.0.1 循环的实操教训」（§附）。
- **姊妹分篇**: `docs/skills/tool-upgrade-acceptance.md` · `docs/skills/tool-upgrade-rules.md` · `docs/skills/tool-upgrade-self-evolution.md`。
- **机器可读来源**: 本页编号列表（每条附现象 / 根因 / 规避）；流程与契约在主篇。

1. **只换 zerg-core 不换 zerg-agent** → 改动全不生效(两二进制同源码分编)
2. 覆盖 zerg-agent 不 codesign → ASP SIGKILL 137 零输出"秒杀"
3. 原生 tools 字段(非 Hermes 化)→ llama-server 空 arguments(模型"格式不稳"真因)
4. legacy Loop 工具结果角色≠tool → 续轮 400 死循环
5. 拒绝/错误消息干文本 → 模型原地重试 N 次(改可行动指引+给正确落点/示例)
6. 任务描述给越界报告路径 → 白名单拒(写任务目录,别自创 REPORT 兄弟目录)
7. pkill 计数 1 是 shell 自匹配;lsof `-p`+`-i` 要 `-a`;strings 中文=0 假象(用 ASCII 符号)
8. `env -u A exec ./x` 是错的(exec 被当程序名,127)——用 `exec env -u A ./x`
9. 熔断窗口内重交任务必败——等心跳清零(日志"✅ 心跳健康——清零")
10. 路由会抢本地候选(llama 21G 内存吃紧)→ 杀本地 llama 让路由回 X3(测试期)
11. 路由/代理:系统代理→Clash 7895;UI(reqwest)连 127.0.0.1 也走代理→离线(剥 env+NO_PROXY 或 Clash 加 127.0.0.0/8 DIRECT);NO_PROXY 已入 ~/.zshrc
12. 后台任务(poll/spawn)用 Hermes `background=true+notify`,勿 nohup
13. **版本号别自动顺延——Mr2109拍板**(2026-09-08 ls 案例:设计稿写 v1.0.1,Mr2109定 v1.0.2):设计稿版本标注"待定/由Mr2109定",拍板时一并给号;文件名/正文/schema/履历/versions 全链同步改
14. **验收任务路径必须在工具白名单内**(WorkDir∪ZERG_EXTRA_ALLOW_DIR——/tmp 不在 write/read 的 validatePath 范围):任务描述给 /tmp 夹具 → 模型 12 次原地重试全被拒(2026-09-09 write 验收实证)。样本放 extra-allow 目录或任务 workdir,别放 /tmp
15. **"故意失败"探针会触发模型原地重试循环**(write 验收:坏 JSON/docx 覆盖拦截消息可行动,模型仍重复同调用 10-24 次):验收任务加"每步只许调用一次,重复=失败"硬约束;验证循环用 loopguard 次数兜底,别指望模型自觉前进

## 附：v1.0.1 循环的实操教训（2026-09-18 追加，待并入 §8/§11） {: #附v101-循环的实操教训2026-09-18-追加待并入-811 }

> 口径：本节的每一条都来自 v1.0.1（grep）这一次真实循环，**带证据**；收尾时把它们并入 §8（陷阱）与 §11（日志行），
> 并入后本节可删（保留原则：不堆两份真相）。

1. **「任务形态」才是卡点，不是模型能力** —— 同一枚执行模型：
   - 给大目标（「把 grep 从 1.0.0 升到 1.0.1，先读设计稿再改、加测试、更新 versions.json 与履历」）⇒ **十几轮零改动**，
     它把「读懂现状 + 汇报」当成交差；
   - 给一步一验（「**只做 G1**：读设计稿里 G1 那条 → 只改这一处 → 跑 `go test ./internal/agent/` → 贴出改动前后原文与测试输出」）
     ⇒ **每轮都真落改**，且 G1/G2/G3 连续三轮都以「git diff 有新内容 + 门禁绿」为证。
   ⇒ 规程建议：**把每个缺陷单独开一个单子（one-step）**，通过一个再开下一个；不要把一个版本的多个缺陷打包成一条任务。

2. **把「定义」放在设计稿里、让模型自己读，而不是写进任务书** —— 任务书只说「G3 的定义在 docs/01-设计/… 里，先 read 它找 G3」，
   模型会自己去读原文；这既省任务书长度，也让设计稿成为唯一真源（避免任务书与设计稿两份描述漂移）。

3. **硬约束写在任务书里就会被遵守** —— 实测：扮演者要求执行模型「直接 git commit」，执行模型以任务书里的
   「**不要动 git（不要提交）**」为由**拒绝执行**。⇒ 凡是「不希望模型做的事」，写进任务书的硬约束段，并保持措辞直白。

4. **验收一律看仓库实况，不看自述** —— 固定判据三条：① `git status --porcelain <目标包>` 与新文件；
   ② `git diff --stat`（改了哪些、加删多少行）；③ **父代理自己复跑门禁**（gofmt / build / vet / test）。
   子代理或卵自报「已通过」只能当线索。

5. **「一步」允许跨文件，但必须同一件事** —— G3 同时改了 `tools.go`（schema）、`exec.go`（执行）与新增测试文件，
   这仍算一步（同一缺陷的完整闭环）；但不得顺手修别的缺陷（本轮实测执行模型会**主动不做**超范围的事，这是好现象）。

6. **换件闸：生产路径不干净就不换** —— 定义「生产路径」为会进二进制的包（chat/api/loopcore/gateway/agent/modelreg/…）；
   仅改未接线的叶包（如 obs/redact、obs/sampling）不算，可放行。换件后**必须**用「只有新件才有的特征」验收
   （本仓已有 `scripts/gates/accept-no-probe.sh` + BuildInfo 的 `-tags` 判据）。

7. **观测面是「为什么不动手」的唯一可判定手段** —— 本版新增的 `behavior_*` 与 `tool_decision` 事件让归因不再靠猜：
   `tool_calls_this_turn / turns_before_first_tool_call / first_tool_call_seen / early_exit_suspected` 能直接回答
   「它没动手」还是「它被拒了」还是「它根本没想调工具」；`tool_decision` 的 19 个原因码给出「被谁拒、为什么」。
   ⚠ 读法注意：`behavior_session` 是**每次请求一行**（一次 Run 一行），一个会话里会有多行，判定要**按 session 过滤**后再看。

8. **工具面的老坑（本轮又各撞一次，别重犯）**：`gofmt` 不接 `...` 通配（写目录）；内联 `python3 - <<PY` 里混 ASCII 双引号会
   SyntaxError 而**后续命令照跑**（用换行而不是 `&&` 时尤其危险 ⇒ 改动一律落成脚本文件再跑，或全程 `&&`）；
   锚点必须**从磁盘现读**（本轮两次锚点因正文里出现同名条目/子线已改写而失效，断言在写盘前拦下 = 零损失）。
