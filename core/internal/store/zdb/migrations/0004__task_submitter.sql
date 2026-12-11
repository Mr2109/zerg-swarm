-- 0004__task_submitter.sql — 任务账「谁提交的」两列（缺口 GAP-20261029-17）
-- 真源：缺口总账 GAP-20261029-17（任务账无 submitter ⇒ 391 笔分不出人/对话/子代理，出问题追不到责任人）。
--
-- 两列：
--   submitter     提交来源，闭集 human / chat / agent / unknown；
--                 **NULL = 0004 之前的旧行（未迁移）** —— 与 "unknown"（写入时确实判不出来）是两件事。
--   submitter_ref 来源引用（chat 会话 id / agent id；human 可空）。
--
-- 纪律：
--   · **不回填**：本件不写任何 UPDATE。旧行两列留 NULL ⇒ 读面出 null，界面注明「未迁移」。
--     拿 caller / session_id 反推来源正是本缺口要治的病（那是猜），✗ 不做。
--   · **幂等**：迁移器 migrate() 按 PRAGMA user_version 门控 —— 已到 4 时**一步不跑**
--     （见 migrate.go：cur == max ⇒ return nil），DDL 与 `PRAGMA user_version = 4` 在**同一事务**里
--     （applyMigration）⇒ 第二次 migrate 零变更、零报错。
--     ★ 本件**不写** `ADD COLUMN IF NOT EXISTS`：SQLite 不支持该语法，写了会被当普通语法错拒掉；
--       幂等靠版本号门控，不靠语句里的伪条件。
--   · **纯新增类**（只有 ADD COLUMN，没有删表 / 改列名 / 重建表）⇒ 走 migrate() 的原路
--     （写池单事务），不产前置快照。★ 迁移器的破坏性判据是**原文扫描（含注释）**，点名
--     「删表 / 改名」那几个 SQL 关键字即会被判成破坏性 ⇒ 本注释刻意不写它们的原文。
--
-- 闭集的三道门（✗ 不互相替代）：
--   ① DDL 的 CHECK（本件）—— 裸 SQL 也写不进闭集外的值；
--   ② zdb.InsertTask / zdb.SubmitTask 写前判 IsTaskSubmitter（早退并点名；
--      空来源 ⇒ unknown，✗ 写 NULL —— NULL 只留给 0004 之前的旧行）；
--   ③ API SubmitTaskHandler 的判定口 + 非法值 400（见 handlers.go resolveTaskSubmitter）。

ALTER TABLE tasks ADD COLUMN submitter TEXT CHECK (submitter IN ('human','chat','agent','unknown'));
ALTER TABLE tasks ADD COLUMN submitter_ref TEXT;
