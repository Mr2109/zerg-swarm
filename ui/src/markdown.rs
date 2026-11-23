//! 对话正文的文本前置处理（**只剩 `unescape_newlines`**）。
//!
//! 历史（别重犯）：本文件原有一整套自研 Markdown 渲染器（`render_markdown` /
//! `split_blocks` / `parse_inline` / `Span` / 表格与列表渲染，约 500 行）。
//! 2026-11-20 上线后**排版失控**（越界、正文看不见），Mr2109 实测后退回
//! `egui::Label` 纯文本路径 ⇒ 渲染器整体退役，其符号不再被任何调用点引用。
//!
//! 2026-11-23 清死码（`cargo clippy -D warnings` 的 dead_code 一批）：只保留仍被
//! `chat_view` 使用的 `unescape_newlines`。渲染器若要重来，**不要**照旧实现复原：
//! 先有排版判据（越界 / 可见性 / 表格），再动手；旧实现在 git 历史里可查。

/// 把模型输出里残留的**字面** `\n` / `\t` 转成真换行 / 制表符。
///
/// 为什么要有：模型输出/转义残留常带字面 `\n`，而渲染只认真换行 ⇒ 整段挤成一行
/// （Mr2109 实测：「大量的 \n 换行没实现」）。
pub fn unescape_newlines(s: &str) -> String {
    if !s.contains("\\n") && !s.contains("\\t") {
        return s.to_string();
    }
    // 显示优先：字面 `\n` ⇒ 真换行、`\t` ⇒ 制表。
    // ✗ 不再做双反斜杠保护 —— 聊天正文里没有「真想显示反斜杠+n」的场景，
    //   而多层转义保护会把函数绕成一团（实测第一版就这样，用例反被自己绕红）。
    s.replace("\\n", "\n").replace("\\t", "\t")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn unescape_literal_backslash_n() {
        let got = unescape_newlines("a\\nb");
        assert_eq!(got, "a\nb", "字面 \\n 应还原成换行");
        let got2 = unescape_newlines("x\\ty");
        assert_eq!(got2, "x\ty");
    }

    #[test]
    fn unescape_leaves_plain_text_alone() {
        assert_eq!(unescape_newlines("没有转义"), "没有转义");
    }
}
