//! 产物 diff-first 摘要（S6）
//!
//! 设计依据：`设计-UI工作台-v0.4-20261124.md` —— 产物顶部给「改了 N 件 · +X/−Y 行」，
//! 正文压到下面且超三行折叠；非编码结果不硬套。
//!
//! ★ 判据实测（2026-11-24，库 `~/.zerg/state/backup/chat.db`）：
//!   · `++++ b/` 单独判 → **8 条命中里有 1 条是假**：那条是源码里写着 diff 模板的字符串
//!     （`core/internal/compress/eval/samples.go:501` 的 `\\\"+++ b/…\\\"`），不是真 diff。
//!   · 加 `@@ -` 条件 → **7 条，全部为真**，误判清零。
//!   ⇒ 判据 = 同时含 `diff --git a/` 与 hunk 头 `@@ -`。宁可漏报，不可把源码当 diff 报出去。

/// 一份 diff 的摘要：改了哪些文件、增删多少行。
#[derive(Default, Debug, Clone, PartialEq, Eq)]
pub struct DiffSummary {
    pub files: Vec<DiffFile>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DiffFile {
    pub path: String,
    pub added: usize,
    pub removed: usize,
}

impl DiffSummary {
    pub fn file_count(&self) -> usize {
        self.files.len()
    }

    pub fn total_added(&self) -> usize {
        self.files.iter().map(|f| f.added).sum()
    }

    pub fn total_removed(&self) -> usize {
        self.files.iter().map(|f| f.removed).sum()
    }

    /// 一行摘要：`改了 3 件 · +12/−5`
    pub fn headline(&self) -> String {
        format!(
            "改了 {} 件 · +{}/−{}",
            self.file_count(),
            self.total_added(),
            self.total_removed()
        )
    }
}

/// 判断一段工具结果是不是 unified diff。
///
/// 两个条件都必须满足（依据见模块注释的实测）：
/// ① 有 `diff --git a/` 头；② 有 hunk 头 `@@ -`。
/// 只有 `+++ b/` 不算 —— 源码里也会出现这个字面量。
pub fn looks_like_diff(s: &str) -> bool {
    s.contains("diff --git a/") && s.contains("@@ -")
}

/// 解析 unified diff 的增删行数。
///
/// 只数 **hunk 体内**的 `+` / `-` 行：
/// - `+++` / `---` 是文件头，不是内容行，必须排除；
/// - hunk 之外的任何行（commit 说明、普通文本）一律不计。
pub fn summarize(s: &str) -> Option<DiffSummary> {
    if !looks_like_diff(s) {
        return None;
    }
    let mut out = DiffSummary::default();
    let mut in_hunk = false;
    for line in s.lines() {
        if line.starts_with("diff --git ") {
            in_hunk = false;
            // 新路径取 `b/xxx`（--no-renames 口径下 b 侧就是目标路径）
            let path = line
                .split(" b/")
                .nth(1)
                .map(|p| p.trim().to_string())
                .unwrap_or_else(|| "?".to_string());
            out.files.push(DiffFile {
                path,
                added: 0,
                removed: 0,
            });
            continue;
        }
        if line.starts_with("@@ ") {
            in_hunk = true;
            continue;
        }
        if !in_hunk {
            continue;
        }
        // 新文件头的 `+++ b/x` / `--- a/x` 在 hunk 之前，正常走不到这里；双保险再挡一次
        if line.starts_with("+++ ") || line.starts_with("--- ") {
            continue;
        }
        if let Some(cur) = out.files.last_mut() {
            if line.starts_with('+') {
                cur.added += 1;
            } else if line.starts_with('-') {
                cur.removed += 1;
            }
        }
    }
    if out.files.is_empty() {
        None
    } else {
        Some(out)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const SAMPLE: &str = "仓 /x\n口径：unified diff\n\
diff --git a/a.rs b/a.rs\n\
index 111..222 100644\n\
--- a/a.rs\n\
+++ b/a.rs\n\
@@ -1,3 +1,4 @@\n\
 ctx\n\
-old\n\
+new1\n\
+new2\n\
 ctx2\n\
diff --git a/b.rs b/b.rs\n\
index 333..444 100644\n\
--- a/b.rs\n\
+++ b/b.rs\n\
@@ -1,2 +1,1 @@\n\
- gone\n\
 keep\n";

    #[test]
    fn counts_only_hunk_body() {
        let d = summarize(SAMPLE).expect("应识别为 diff");
        assert_eq!(d.file_count(), 2, "两个文件");
        // a.rs: +2 / -1；b.rs: +0 / -1（文件头 +++/--- 不计）
        assert_eq!(d.total_added(), 2);
        assert_eq!(d.total_removed(), 2);
        assert_eq!(d.files[0].path, "a.rs");
    }

    #[test]
    fn headline_reads_naturally() {
        let d = summarize(SAMPLE).unwrap();
        assert_eq!(d.headline(), "改了 2 件 · +2/−2");
    }

    #[test]
    fn source_code_with_diff_template_is_not_a_diff() {
        // 实测反例：源码里写着 diff 模板字符串（samples.go:501），只有 +++ b/ 没有 @@ -
        let src = "core/internal/compress/eval/samples.go\t501\t\\thead.WriteString(\\\"diff --git a/x b/x\\\\n--- a/x\\\\n+++ b/x\\\\n\\\")";
        assert!(!looks_like_diff(src), "源码模板不算 diff");
        assert!(summarize(src).is_none());
    }

    #[test]
    fn plain_text_is_not_a_diff() {
        assert!(summarize("一切正常").is_none());
        assert!(summarize("").is_none());
    }
}
