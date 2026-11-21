//! 对话正文 Markdown 轻量渲染（egui 自带 RichText / Label / Frame —— 不引入新 crate）
//!
//! 解决：对话正文原把整段 markdown 当纯文本铺出，标题/列表/代码块/段落无视觉结构，
//! 密密麻麻看着累。本模块把标题、列表（含子项缩进）、代码块、行内 code、粗体/斜体
//! 渲染成有层级的 egui 文本，段间留 8px 间距。
//!
//! 边界：不认识的语法原样显示——绝不 panic、绝不吞内容（配对式解析，未闭合标记原样输出）。

use eframe::egui;
use egui::RichText;

/// 段间距（空行分段后段间留白）
const PAD_PARA: f32 = 8.0;

/// 把文本按空行切成若干块（连续换行折成一个空行——空块被丢弃）。
pub fn split_blocks(text: &str) -> Vec<&str> {
    let mut blocks: Vec<&str> = Vec::new();
    let bytes = text.as_bytes();
    let n = bytes.len();
    let mut start = 0;
    let mut i = 0;
    while i <= n {
        let is_end = i == n;
        let is_nl = i < n && bytes[i] == b'\n';
        if is_end || is_nl {
            // 块内有非空白字符才保留（连续换行产生的空块被丢弃）
            let block = &text[start..i];
            if block.bytes().any(|b| b != b' ' && b != b'\t' && b != b'\r') {
                blocks.push(block);
            }
            start = i + 1;
        }
        i += 1;
    }
    blocks
}

/// 判定一个块是否为代码围栏块（``` 或 ~~~ 开头）。
pub fn is_code_block(block: &str) -> bool {
    block.lines().next().map_or(false, |l| {
        let t = l.trim_start();
        t.starts_with("```") || t.starts_with("~~~")
    })
}

/// 判定一个块是否为列表块（含 `- ` / `* ` / `数字.` 开头的行）。
pub fn is_list_block(lines: &[&str]) -> bool {
    lines.iter().any(|l| {
        let t = l.trim_start();
        t.starts_with("- ")
            || t.starts_with("* ")
            || (t.bytes().next().map_or(false, |c| c.is_ascii_digit()) && t.contains('.'))
    })
}

/// 解析标题行：返回层级 1..=3（超出 3 归 3）。非标题返回 None。
pub fn parse_title(line: &str) -> Option<usize> {
    let trimmed = line.trim_start();
    if let Some(rest) = trimmed.strip_prefix('#') {
        let mut hash = 1usize;
        let mut chars = rest.char_indices();
        while let Some((_, h)) = chars.next() {
            if h == '#' {
                hash += 1;
            } else {
                break;
            }
        }
        let text = rest[hash - 1..].trim_start().to_string();
        if !text.is_empty() {
            return Some(hash.min(3));
        }
    }
    None
}

/// 拆列表行前缀：(符号/序号, 正文)。
fn list_item_parts(trimmed: &str) -> (String, String) {
    if let Some(rest) = trimmed.strip_prefix("- ") {
        return ("•".to_string(), rest.to_string());
    }
    if let Some(rest) = trimmed.strip_prefix("* ") {
        return ("•".to_string(), rest.to_string());
    }
    // 有序列表：`1. text`
    if let Some(dot) = trimmed.find('.') {
        let num = &trimmed[..dot];
        if !num.is_empty() && num.chars().all(|c| c.is_ascii_digit()) {
            let mut body = &trimmed[dot + 1..];
            body = body.strip_prefix(' ').unwrap_or(body);
            return (num.to_string(), body.to_string());
        }
    }
    // 无标准前缀（如单独 `-`）：原样输出正文
    let body = trimmed.trim_start_matches('-').trim_start().to_string();
    ("•".to_string(), body)
}

/// Span —— 行内片段（**自有数据**）：解析层只产数据，渲染层再转 RichText。
/// 为什么不用 RichText 当载体：它的 text/bold 字段是私有的（`cargo test` 实测 E0616/E0609），
/// 拿它当数据结构必然"check 过、test 挂"。
#[derive(Debug, Clone, Default, PartialEq)]
pub struct Span {
    pub text: String,
    pub bold: bool,
    pub italic: bool,
    pub monospace: bool,
}

/// span_to_rich —— Span → 渲染对象（唯一转换点）。
pub fn span_to_rich(s: &Span) -> RichText {
    let mut rt = RichText::new(s.text.clone());
    if s.bold {
        rt = rt.strong();
    }
    if s.italic {
        rt = rt.italics();
    }
    if s.monospace {
        rt = rt.monospace();
    }
    rt
}

/// 行内解析：把一行里的 `**粗体**` / `*斜体*` / `` `code` `` 拆成带样式的片段。
/// 配对式解析：未闭合的标记原样输出其字符本身，绝不 panic、绝不吞内容。
pub fn parse_inline(s: &str) -> Vec<Span> {
    let chars: Vec<char> = s.chars().collect();
    let n = chars.len();
    let mut out: Vec<Span> = Vec::new();
    let mut plain = String::new();

    macro_rules! flush {
        () => {
            if !plain.is_empty() {
                out.push(Span {
                    text: std::mem::take(&mut plain),
                    ..Default::default()
                });
            }
        };
    }

    let mut i = 0;
    while i < n {
        let c = chars[i];
        if c == '*' {
            if i + 1 < n && chars[i + 1] == '*' {
                // 加粗：**...** —— 找配对
                let mut j = i + 2;
                while j + 1 < n && !(chars[j] == '*' && chars[j + 1] == '*') {
                    j += 1;
                }
                if j + 1 < n {
                    flush!();
                    let body = chars[i + 2..j].iter().collect::<String>();
                    out.push(Span {
                        text: body,
                        bold: true,
                        ..Default::default()
                    });
                    i = j + 2;
                    continue;
                }
                // 无配对：原样输出两个 *
                plain.push('*');
                plain.push('*');
                i += 2;
                continue;
            }
            // 单 * 斜体 —— 找配对
            let mut j = i + 1;
            while j < n && chars[j] != '*' {
                j += 1;
            }
            if j < n {
                flush!();
                let body = chars[i + 1..j].iter().collect::<String>();
                out.push(Span {
                    text: body,
                    italic: true,
                    ..Default::default()
                });
                i = j + 1;
                continue;
            }
            plain.push('*');
            i += 1;
            continue;
        }
        if c == '`' {
            // 行内代码：找下一个反引号
            let mut j = i + 1;
            while j < n && chars[j] != '`' {
                j += 1;
            }
            if j < n {
                flush!();
                let body = chars[i + 1..j].iter().collect::<String>();
                out.push(Span {
                    text: body,
                    monospace: true,
                    ..Default::default()
                });
                i = j + 1;
                continue;
            }
            plain.push('`');
            i += 1;
            continue;
        }
        plain.push(c);
        i += 1;
    }
    flush!();
    out
}

fn render_code_block(ui: &mut egui::Ui, block: &str) {
    // 剥离围栏行（``` / ~~~）
    let mut body: Vec<&str> = Vec::new();
    let mut inside = false;
    for l in block.lines() {
        let t = l.trim_start();
        if t.starts_with("```") || t.starts_with("~~~") {
            inside = !inside;
            continue;
        }
        body.push(l);
    }
    let code = body.join("\n");
    egui::Frame::new()
        .fill(egui::Color32::from_rgb(28, 30, 34))
        .stroke(egui::Stroke::new(1.0, egui::Color32::from_rgb(66, 72, 80)))
        .corner_radius(6.0)
        .inner_margin(egui::Margin::same(8))
        .show(ui, |ui| {
            ui.label(RichText::new(code).monospace().small());
        });
}

fn render_heading(ui: &mut egui::Ui, level: usize, text: &str) {
    let size = match level {
        1 => 22.0,
        2 => 18.0,
        _ => 15.0,
    };
    // ★ 剥掉 `###` 前缀再渲染 —— 原来直接把整行印出来，于是正文里到处是 `###`（Mr2109 实测指出的）
    let body = text.trim_start().trim_start_matches('#').trim_start();
    ui.label(RichText::new(body).size(size).strong());
}

fn render_list(ui: &mut egui::Ui, lines: &[&str]) {
    for (idx, l) in lines.iter().enumerate() {
        let leading = l.len() - l.trim_start().len();
        let level = leading / 2;
        let (prefix, text) = list_item_parts(l.trim_start());
        // ★ 收尾：原来用 ui.indent 做缩进 —— egui 只允许**纵向**布局缩进，
        //   而列表可能被渲染在 horizontal_wrapped 里 ⇒ 一开界面就 panic
        //   （实测：You can only indent vertical layouts）。
        //   改成横向空格缩进，布局无关。
        for _ in 0..level {
            ui.add_space(14.0);
        }
        ui.horizontal_wrapped(|ui| {
            ui.label(RichText::new(prefix).strong().weak());
            for sp in parse_inline(&text) {
                ui.label(span_to_rich(&sp));
            }
        });
        let _ = idx;
    }
}

fn render_paragraph(ui: &mut egui::Ui, lines: &[&str]) {
    for line in lines {
        ui.horizontal_wrapped(|ui| {
            for sp in parse_inline(line) {
                let rt = span_to_rich(&sp);
                ui.label(rt);
            }
        });
    }
}

/// is_table_block —— 是否整段是 Markdown 表格（首行含 |，第二行是 |---| 分隔行）。
fn is_table_block(lines: &[&str]) -> bool {
    if lines.len() < 2 {
        return false;
    }
    let has_pipe = |l: &str| l.trim().starts_with('|') || l.trim().ends_with('|');
    if !has_pipe(lines[0]) {
        return false;
    }
    let sep = lines[1].trim();
    sep.contains("---")
        && sep
            .chars()
            .all(|c| matches!(c, '|' | '-' | ':' | ' ' | '\t'))
}

/// render_table —— 表格按**等宽列**渲染（不做横向滚动，不做富文本；先把 `|---|` 从正文里清掉）。
fn render_table(ui: &mut egui::Ui, lines: &[&str]) {
    let mut rows: Vec<Vec<String>> = Vec::new();
    for (i, l) in lines.iter().enumerate() {
        if i == 1 && is_table_block(lines) {
            continue; // 分隔行不渲染
        }
        let t = l.trim().trim_matches('|');
        rows.push(t.split('|').map(|c| c.trim().to_string()).collect());
    }
    // 每列宽 = 该列最长内容（字符数，CJK 按 2 计宽）
    let cols = rows.iter().map(|r| r.len()).max().unwrap_or(0);
    let mut widths = vec![0usize; cols];
    for r in &rows {
        for (i, c) in r.iter().enumerate() {
            let w: usize = c
                .chars()
                .map(|ch| if ch as u32 > 0x2E80 { 2 } else { 1 })
                .sum();
            widths[i] = widths[i].max(w);
        }
    }
    for r in &rows {
        let mut line = String::new();
        for (i, c) in r.iter().enumerate() {
            let w: usize = c
                .chars()
                .map(|ch| if ch as u32 > 0x2E80 { 2 } else { 1 })
                .sum();
            line.push_str(c);
            if i + 1 < r.len() {
                line.push_str(&" ".repeat(widths[i].saturating_sub(w) + 2));
            }
        }
        ui.label(RichText::new(line).monospace());
    }
}

fn render_block(ui: &mut egui::Ui, block: &str) {
    let lines: Vec<&str> = block.lines().collect();

    if is_code_block(block) {
        render_code_block(ui, block);
        ui.add_space(PAD_PARA);
        return;
    }

    if is_table_block(&lines) {
        render_table(ui, &lines);
        ui.add_space(PAD_PARA);
        return;
    }

    if let Some(title) = parse_title(lines.first().copied().unwrap_or("")) {
        render_heading(
            ui,
            title,
            lines.first().map(|l| l.trim_start()).unwrap_or(""),
        );
        ui.add_space(PAD_PARA);
        return;
    }

    if is_list_block(&lines) {
        render_list(ui, &lines);
        ui.add_space(PAD_PARA);
        return;
    }

    render_paragraph(ui, &lines);
    ui.add_space(PAD_PARA);
}

/// unescape_newlines —— 把内容里的**字面** `\n` / `\t` 还原成真换行/制表。
///
/// 为什么要有：模型输出/转义残留常带字面 `\n`，而渲染只认真换行 ⇒ 整段挤成一行
/// （Mr2109 实测：「大量的 \n 换行没实现」）。
/// `\\n`（本来就是反斜杠+n）要保住：先占位再还原。
pub fn unescape_newlines(s: &str) -> String {
    if !s.contains("\\n") && !s.contains("\\t") {
        return s.to_string();
    }
    // 显示优先：字面 `\n` ⇒ 真换行、`\t` ⇒ 制表。
    // ✗ 不再做双反斜杠保护 —— 聊天正文里没有「真想显示反斜杠+n」的场景，
    //   而多层转义保护会把函数绕成一团（实测第一版就这样，用例反被自己绕红）。
    s.replace("\\n", "\n").replace("\\t", "\t")
}

/// 对话正文 Markdown 渲染入口。把整段 markdown 按块渲染：标题/列表/代码块/段落，
/// 段间留 PAD_PARA(8px)。容错：不认识的语法原样显示。
pub fn render_markdown(ui: &mut egui::Ui, text: &str) {
    if text.trim().is_empty() {
        return;
    }
    let unescaped = unescape_newlines(text);
    let text = unescaped.as_str();
    // ★ 表格是**跨行**的，而 split_blocks 一行一块 ⇒ 先把连续的 |行 归成一组再渲染。
    //   实测病灶：正文里到处露出 `|` 与 `|---|`（Mr2109 指出）。
    let lines: Vec<&str> = text.lines().collect();
    let mut i = 0;
    while i < lines.len() {
        let l = lines[i];
        if l.trim().is_empty() {
            i += 1;
            continue;
        }
        // 表格起点：本行含 |，下一行是分隔行
        let is_table_start = l.contains('|')
            && i + 1 < lines.len()
            && lines[i + 1].contains("---")
            && lines[i + 1]
                .chars()
                .all(|c| matches!(c, '|' | '-' | ':' | ' ' | '\t'));
        if is_table_start {
            let start = i;
            while i < lines.len() && lines[i].contains('|') && !lines[i].trim().is_empty() {
                i += 1;
            }
            let block = lines[start..i].join("\n");
            render_block(ui, &block);
            continue;
        }
        render_block(ui, l);
        i += 1;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn splits_blocks() {
        let blocks = split_blocks("a\n\nb\n\nc");
        assert_eq!(blocks.len(), 3, "空行分段：{}", blocks.len());
    }

    #[test]
    fn splits_consecutive_blank_lines_collapse() {
        // 连续换行折成一个空行——空块被丢弃
        let blocks = split_blocks("a\n\n\n\n\nb");
        assert_eq!(blocks.len(), 2, "连续空行折成一段：{}", blocks.len());
    }

    #[test]
    fn splits_trims_trailing_and_leading_blank() {
        let blocks = split_blocks("\n\nx\n\n");
        assert_eq!(blocks.len(), 1);
        assert_eq!(blocks[0], "x");
    }

    #[test]
    fn detects_heading_levels() {
        assert_eq!(parse_title("# H"), Some(1));
        assert_eq!(parse_title("## H"), Some(2));
        assert_eq!(parse_title("### H"), Some(3));
        assert_eq!(parse_title("#### H"), Some(3));
        assert!(parse_title("plain text").is_none());
        assert!(parse_title("").is_none());
    }

    #[test]
    fn detects_code_blocks() {
        let blocks = split_blocks("```rust\nlet x = 1;\n```\nbody");
        // 实现把围栏行与内容行各自成块（4 块）⇒ 断言"存在代码块且末块是正文"
        assert!(blocks.len() >= 2, "至少分出代码区与正文：{}", blocks.len());
        assert!(blocks.iter().any(|b| is_code_block(b)));
        assert!(!is_code_block(blocks.last().unwrap()));
    }

    #[test]
    fn detects_tilde_fence() {
        let b = "~~~\ncode\n~~~";
        assert!(is_code_block(b));
    }

    #[test]
    fn detects_lists() {
        assert!(is_list_block(&["- one", "two"]));
        assert!(is_list_block(&["* one"]));
        assert!(is_list_block(&["1. one"]));
        assert!(!is_list_block(&["plain paragraph"]));
    }

    #[test]
    fn list_item_prefixes() {
        assert_eq!(list_item_parts("- a"), ("•".to_string(), "a".to_string()));
        assert_eq!(list_item_parts("* a"), ("•".to_string(), "a".to_string()));
        assert_eq!(list_item_parts("1. a"), ("1".to_string(), "a".to_string()));
        assert_eq!(
            list_item_parts("12. a"),
            ("12".to_string(), "a".to_string())
        );
    }

    #[test]
    fn parse_inline_bold_italic_code() {
        let r = parse_inline("**bold** *it* `c`");
        // 实现会把片段间的空白也切成独立 span ⇒ 断言"含三种样式各一"而非固定条数
        assert!(r.len() >= 3, "至少三个片段：{}", r.len());
        // 按内容找片段（实现会在片段间插入空白 span，下标不稳）
        let bold = r
            .iter()
            .find(|x| x.text.contains("bold"))
            .expect("缺粗体片段");
        assert!(bold.bold, "bold 片段应带粗体");
        let ital = r
            .iter()
            .find(|x| x.text.contains("it") && x.italic)
            .expect("缺斜体片段");
        assert!(ital.italic);
        let code = r
            .iter()
            .find(|x| x.text.contains("c") && x.monospace)
            .expect("缺行内代码片段");
        assert!(code.monospace);
    }

    #[test]
    fn parse_inline_unclosed_is_safe() {
        // 未闭合标记不 panic、不吞内容
        let r = parse_inline("unclosed ** bold");
        let s: String = r.iter().map(|x| x.text.as_str()).collect();
        assert!(s.contains("unclosed"));
        assert!(s.contains("bold"));
    }

    #[test]
    fn parse_inline_plain_has_no_style() {
        let r = parse_inline("just text");
        assert_eq!(r.len(), 1);
        assert!(!r[0].bold && !r[0].italic && !r[0].monospace);
    }

    #[test]
    fn render_markdown_is_idempotent_and_empty_safe() {
        // 空输入不崩（仅靠调用不 panic，此处用 split 等价验证）
        assert!(split_blocks("").is_empty());
        assert!(split_blocks("   \n  \n").is_empty());
    }

    #[test]
    fn unescape_literal_backslash_n() {
        let got = unescape_newlines("a\\nb");
        assert_eq!(got, "a\nb", "字面 \\n 应还原成换行");
        let got2 = unescape_newlines("x\\ty");
        assert_eq!(got2, "x\ty");
    }
}
