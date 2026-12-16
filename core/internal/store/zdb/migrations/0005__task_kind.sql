-- 0005__task_kind.sql — 任务账「任务性质」列（缺口 GAP-20261107-02）
-- 真源：缺口总账 GAP-20261107-02（队列件缺任务性质 ⇒ 负控/实现/文档/核查混在一起，对话只能从描述里猜）。
--
-- 一列：
--   kind  任务性质，闭集 实现 / 核查 / 负控 / 文档 / 废弃（TaskKinds）；
--         NULL = 0005 之前的旧行（未迁移）；写入面缺省落 '实现'。
--
-- 纪律（同 0004）：
--   · **不回填**：本件不写任何 UPDATE。旧行该列留 NULL ⇒ 读面出「未标」，界面注明。
--     拿 descr 反推性质正是本缺口要治的病（那是猜），✗ 不做。
--   · **幂等**：迁移器 migrate() 按 PRAGMA user_version 门控 —— 已到 5 时**一步不跑**
--     （见 migrate.go：cur == max ⇒ return nil），DDL 与 `PRAGMA user_version = 5` 在**同一事务**里
--     （applyMigration）⇒ 第二次 migrate 零变更、零报错。
--     ★ 本件**不写** `ADD COLUMN IF NOT EXISTS`：SQLite 不支持该语法，写了会被当普通语法错拒掉；
--       幂等靠版本号门控，不靠语句里的伪条件。
--   · **纯新增类**（只有 ADD COLUMN，没有删表 / 改列名 / 重建表）⇒ 走 migrate() 的原路
--     （写池单事务），不产前置快照。★ 迁移器的破坏性判据是**原文扫描（含注释）**，点名
--     「删表 / 改名」那几个 SQL 关键字即会被判成破坏性 ⇒ 本注释刻意不写它们的原文。
--
-- 闭集的三道门（✗ 不互相替代）：
--   ① DDL 的 CHECK（本件）—— 裸 SQL 也写不进闭集外的值；
--   ② zdb.InsertTask / zdb.SubmitTask 写前判 IsTaskKind（早退并点名；
--      空串 ⇒ '实现'，✗ 写 NULL —— NULL 只留给 0005 之前的旧行）；
--   ③ API SubmitTaskHandler 的判定口 + 非法值 400。

ALTER TABLE tasks ADD COLUMN kind TEXT CHECK (kind IN ('实现','核查','负控','文档','废弃'));

