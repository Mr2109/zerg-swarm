//! 对话视图（v2.5.7——借鉴 Hermes 桌面 UI——Mr2109定完全借鉴）
//! 结构: 左侧会话列表 + 右侧消息流 + 底部输入框——思考分离显示（C5 完善）

// ── 字号 / 间距常量（2026-11-21 · 缺口「chat_view.rs 硬编码字号/间距收口」）────────────
// 只收口**反复出现的同一批值**，值一字未改（纯可读性重构）：以后调版式改这里，不再全文件找魔法数。
const FONT_GROUP: f32 = 10.0; // 队列分组标题
const FONT_MONO: f32 = 12.0; // 工具轨迹/代码等宽面
const SPACE_XS: f32 = 2.0;
const SPACE_S: f32 = 3.0;
const SPACE_SM: f32 = 4.0;
const SPACE_M: f32 = 6.0;
const SPACE_L: f32 = 8.0;
const SPACE_XL: f32 = 20.0; // 空态/大段留白
const SPACE_XXL: f32 = 40.0;

use crate::modules::icons::icon_text; // P3 图标（iconflow——替换 emoji）
use eframe::egui;
use serde_json::Value;

use crate::api;
use egui_commonmark::CommonMarkViewer;
use rust_i18n::t; // i18n（B2 抽取：对话界面文案走键） // P4-23 消息 Markdown 渲染（借文档查看模式 egui_commonmark——Mr2109: 文档实现方式借用到对话）

// P4-25 md 预处理（补 egui_commonmark 不支持的格式）：
// ① ==高亮==（GFM highlight——pulldown-cmark 不支持）→ **加粗**（视觉近似）
/// M05(2026-09-10 审计)：md_preprocess 结果按内容哈希缓存。
/// 渲染路径每帧对相同文本重复调用（长会话 O(n) 每帧）——命中即返回，避免逐字符重建。
static MD_PRE_CACHE: std::sync::Mutex<Option<std::collections::HashMap<u64, String>>> =
    std::sync::Mutex::new(None);

fn md_preprocess_cached(s: &str) -> String {
    if s.len() > 200_000 {
        return md_preprocess(s); // 巨串不缓存（防内存膨胀）
    }
    let key = {
        use std::hash::{Hash, Hasher};
        let mut h = std::collections::hash_map::DefaultHasher::new();
        s.hash(&mut h);
        h.finish()
    };
    {
        let mut g = lock_recover(&MD_PRE_CACHE);
        if let Some(v) = g
            .get_or_insert_with(std::collections::HashMap::new)
            .get(&key)
        {
            return v.clone();
        }
    }
    let out = md_preprocess(s);
    {
        let mut g = lock_recover(&MD_PRE_CACHE);
        let m = g.get_or_insert_with(std::collections::HashMap::new);
        if m.len() > 256 {
            m.clear();
        }
        m.insert(key, out.clone());
    }
    out
}

// P4-51(2026-09-10): 硬换行转换——CommonMark 单个 \n 是软换行(渲染成空格),
// 导致"每个数字单独一行"的回复在 UI 挤成一段。恢复: 行尾补两空格 = 硬换行。
// 跳过: 代码围栏内(``` ... ```——代码块本身保留换行)、空行、已是硬换行的行(行尾 2 空格/反斜杠)
fn harden_breaks(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + s.len() / 8);
    let mut in_fence = false;
    let lines: Vec<&str> = s.split('\n').collect();
    let total = lines.len();
    for (idx, line) in lines.iter().enumerate() {
        let trimmed = line.trim_start();
        if trimmed.starts_with("```") {
            in_fence = !in_fence;
            out.push_str(line);
        } else if in_fence || line.trim().is_empty() {
            out.push_str(line);
        } else if line.ends_with("  ") || line.ends_with('\\') {
            out.push_str(line); // 已是硬换行
        } else {
            out.push_str(line);
            if idx + 1 < total {
                out.push_str("  "); // 两空格 = 硬换行
            }
        }
        if idx + 1 < total {
            out.push('\n');
        }
    }
    out
}

// ② <sup>/<sub> 上下标标签剥离（InlineHtml 不渲染——剥标签留内容）
/// ★ egui_commonmark 的能力边界（2026-11-21 事故后钉在这里，别再自研渲染器）：
///   · 支持：标题 `#`/`##`/`###`、表格（GFM 管道表）、代码块、列表、引用、inline code/bold/italic
///   · **不支持**：跨行合并单元格、对齐属性语法（`|:--:|` 只当分隔行）、脚注、HTML 块、定义列表
///   · 已知坑：超长单元格不会自动折行 ⇒ 必须在气泡里设 max_width（见下方 set_max_width）
///   · 历史：2026-11-20 自研 render_markdown 上线后排版失控（越界/内容看不见），
///     当日回滚到 CommonMarkViewer —— 需要新语法时**先扩预处理**（本函数），不要另写渲染器。
fn md_preprocess(s: &str) -> String {
    // ★ 先把**字面** `\n` / `\t` 还原成真换行/制表（模型输出与转义残留常带）
    //   —— 所有 CommonMarkViewer 路径都过这里（思考块/流式/工具轨迹），
    //   只在 render_markdown 里做等于没做全（Mr2109 实测：`\n1`、`\n2` 原样露出）。
    let s_unescaped = crate::markdown::unescape_newlines(s);
    let s = s_unescaped.as_str();
    let mut out = String::with_capacity(s.len());
    let chars: Vec<char> = s.chars().collect();
    let n = chars.len();
    let mut i = 0;
    while i < n {
        // ==高亮== → **加粗**（配对）
        if i + 1 < n && chars[i] == '=' && chars[i + 1] == '=' {
            // 找配对 ==
            let mut j = i + 2;
            while j + 1 < n && !(chars[j] == '=' && chars[j + 1] == '=') {
                j += 1;
            }
            if j + 1 < n {
                out.push_str("**");
                i += 2;
                while i < j {
                    out.push(chars[i]);
                    i += 1;
                }
                out.push_str("**");
                i += 2; // 跳过收尾 ==
                continue;
            }
        }
        // <sup>/<sub>/</sup>/</sub> 标签剥离
        if chars[i] == '<' {
            let rest: String = chars[i..].iter().collect();
            if rest.starts_with("<sup>") || rest.starts_with("<sub>") {
                i += 5;
                continue;
            }
            if rest.starts_with("</sup>") || rest.starts_with("</sub>") {
                i += 6;
                continue;
            }
        }
        out.push(chars[i]);
        i += 1;
    }
    // P4-51: 单换行 → 硬换行（数字列表/逐行输出在 UI 不挤成一段）
    harden_breaks(&out)
}

#[cfg(test)]
mod harden_breaks_tests {
    use super::harden_breaks;

    #[test]
    fn test_single_newlines_become_hard_breaks() {
        let out = harden_breaks("1\n2\n3");
        assert_eq!(out, "1  \n2  \n3", "单换行应补两空格成硬换行");
    }

    #[test]
    fn test_code_fence_untouched() {
        let src = "```\na\nb\n```\ntail";
        let out = harden_breaks(src);
        assert!(out.contains("```\na\nb\n```"), "代码块内不应改: {}", out);
        assert!(out.ends_with("tail"), "围栏外尾行不应补空格: {}", out);
    }

    #[test]
    fn test_empty_lines_and_existing_breaks_untouched() {
        let out = harden_breaks("a\n\nb  \nc");
        assert!(out.contains("\n\n"), "空行保留");
        assert!(out.contains("b  \nc"), "已有硬换行不重复加: {}", out);
    }
}

// P4-26 数学公式渲染（KaTeX CLI → SVG → egui Image——egui_commonmark render_math_fn）
// 缓存：公式 → SVG 字节（npx 启动慢——只首次渲染，缓存后即时）
static MATH_CACHE: std::sync::Mutex<Option<std::collections::HashMap<String, Vec<u8>>>> =
    std::sync::Mutex::new(None);

/// M02(2026-09-10 审计)：公式 → SVG 字节（失败返回**空 Vec** = 不可渲染哨兵）。
/// 从 render_math 抽出：调用方在**锁外**执行本函数，避免把子进程阻塞包在全局锁里。
fn compute_math_svg(math: &str, inline: bool) -> Vec<u8> {
    if math.trim().is_empty() {
        return Vec::new();
    }
    // P4-26b mathjax-full 脚本（KaTeX CLI 的 --format svg 实际输出 HTML 无 <svg>——换 tex2svg.js 输出标准 SVG）
    let mut cmd = std::process::Command::new("node");
    cmd.arg(std::env::var("HOME").unwrap_or_default() + "/.zerg-math/tex2svg.js");
    if !inline {
        cmd.arg("display");
    }
    cmd.stdin(std::process::Stdio::piped())
        .stdout(std::process::Stdio::piped())
        .stderr(std::process::Stdio::null());
    let mut child = match cmd.spawn() {
        Ok(c) => c,
        Err(_) => return Vec::new(), // 失败哨兵——缓存后不再每帧 fork
    };
    if let Some(mut stdin) = child.stdin.take() {
        use std::io::Write;
        let _ = stdin.write_all(math.as_bytes());
    }
    let out = child.wait_with_output();
    let svg = match out {
        Ok(o) if o.status.success() => String::from_utf8_lossy(&o.stdout).to_string(),
        _ => String::new(),
    };
    if svg.trim().is_empty() || !svg.contains("<svg") {
        return Vec::new(); // 失败哨兵
    }
    // P4-27 暗色主题适配：mathjax SVG 默认黑色——在 <svg> 标签注入浅色
    let svg = svg.trim();
    let svg = if let Some(pos) = svg.find('>') {
        let tag = &svg[..pos];
        let rest = &svg[pos..];
        if tag.contains("fill=") {
            svg.to_string()
        } else {
            format!("{} fill={:?}{}", tag, "#c9c9c9", rest)
        }
    } else {
        svg.to_string()
    };
    svg.as_bytes().to_vec()
}

/// M02/M03(2026-09-10 审计)公式渲染：
/// - 失败也落缓存（空 Vec = 不可渲染哨兵）→ 不再每帧 fork node + 阻塞等待
/// - 锁只保护 map 读写，子进程执行在锁外
/// - 图片 URI 用**内容哈希**（原用公式长度 → 等长公式互相串图）
pub fn render_math(ui: &mut egui::Ui, math: &str, inline: bool) {
    let cached: Option<Vec<u8>> = {
        let mut guard = lock_recover(&MATH_CACHE);
        guard
            .get_or_insert_with(std::collections::HashMap::new)
            .get(math)
            .cloned()
    };
    let svg_bytes = match cached {
        Some(b) if b.is_empty() => {
            ui.weak(format!("${}$", math)); // 已知不可渲染——直接降级为文本
            return;
        }
        Some(b) => b,
        None => {
            let computed = compute_math_svg(math, inline); // 锁外执行子进程
            let mut guard = lock_recover(&MATH_CACHE);
            let map = guard.get_or_insert_with(std::collections::HashMap::new);
            if map.len() > 512 {
                map.clear(); // 防无上限增长
            }
            map.insert(math.to_string(), computed.clone());
            if computed.is_empty() {
                ui.weak(format!("${}$", math));
                return;
            }
            computed
        }
    };
    // M03: URI = 公式内容哈希（等长公式不再串图）
    let uri: String = {
        use std::hash::{Hash, Hasher};
        let mut h = std::collections::hash_map::DefaultHasher::new();
        math.hash(&mut h);
        format!("math-{:016x}.svg", h.finish())
    };
    let img = egui::Image::from_bytes(
        std::borrow::Cow::Owned(uri),
        egui::load::Bytes::Shared(std::sync::Arc::from(svg_bytes.as_slice())),
    );
    if inline {
        ui.add(img.fit_to_original_size(1.0));
    } else {
        ui.with_layout(egui::Layout::top_down(egui::Align::Center), |ui| {
            ui.add(img.fit_to_original_size(1.0));
        });
    }
}

/// M22(2026-09-10 审计): 中毒互斥锁恢复读取。
/// 后台任务 panic 会中毒共享 Mutex；若 UI 线程每帧 `.lock().unwrap()`，一次后台 panic 就让整个界面崩溃。
/// 统一改用本函数（`into_inner()` 取回数据）——UI 线程永不因锁中毒 panic。
fn lock_recover<T>(m: &std::sync::Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|e| e.into_inner())
}

/// M19(2026-09-10 审计): 流式渲染专用缓存键（大负值——与"缺 id"消息的 -1 槽区分，避免互相覆盖）
const STREAM_CONTENT_KEY: i64 = -1_000_001;
const STREAM_REASONING_KEY: i64 = -1_000_002;
const STREAM_THINKING_KEY: i64 = -1_000_003;

/// M24(2026-09-10 审计): 朗读进程 pid（精确停止——替代 `pkill -f say` 误杀系统其它 say 进程）
static SPEAK_PID: std::sync::atomic::AtomicI32 = std::sync::atomic::AtomicI32::new(0);

/// 对话视图状态
pub struct ChatView {
    // 会话列表
    pub sessions: Vec<Value>,
    sessions_loading: bool,
    /// 会话列表错误（**成功必须清**：否则一次瞬时失败会永久挂在界面上）
    sessions_err: Option<String>,
    // 当前会话
    pub active_session: Option<String>,
    pub messages: Vec<Value>,
    messages_loading: bool,
    session_load_failed: bool, // M13: 会话详情加载失败（消息区给重试入口）
    // 输入
    pub input: String,
    // 未接线（计划：多模态发送在途态——发送按钮在图片上传/请求在飞时置灰，避免连点重复发送）；
    // 如需即接线，见同族已连线点 `pending_images`（发送路径 chat_view.rs 的 paste/send 处理）。
    // 保留理由：多模态待接线的状态位，删了等于把计划中的发送闸门一起砍掉。
    #[allow(dead_code)]
    pub sending: bool,
    pub send_error: Option<String>,
    // 异步句柄
    sessions_pending: Option<api::SharedResult<Vec<Value>>>,
    /// ★ 2026-11-23（用户实测：后开的对话在列表里看不见）：上次自动刷新列表的时刻。
    /// 列表原来只在打开/动作后拉一次 ⇒ 每 3 秒自刷一次（空闲也靠 request_repaint_after 驱动）。
    last_sessions_refresh: std::time::Instant,
    /// 下一页是**追加**还是**替换**（GAP-20261029-07：UI 分页）
    sessions_append: bool,
    session_pending: Option<api::SharedResult<Value>>,
    abort_pending: Option<api::SharedResult<Value>>, // 批次B: 服务端中断请求（结果忽略——轮询消费）
    regen_pending: Option<api::SharedResult<Value>>, // C3: 重生成请求（返回 uid+content → 重跑）
    create_pending: Option<api::SharedResult<Value>>,
    delete_pending: Option<api::SharedResult<bool>>, // M10: 删会话请求（Ok(false) 也算失败）
    // C3 流式发送（生成中状态）
    stream: Option<api::SharedChatStream>,
    // M04(2026-09-10 审计): 本轮流所属会话 id——poll 只在仍是当前会话时回写，防跨会话串台
    stream_sid: Option<String>,
    streaming: bool,
    stream_content: String,
    stream_reasoning: String,
    // P4-35 工具执行中状态（tool_start 事件）——等待反馈
    stream_tool: Option<String>,
    stream_compacting: bool,
    stream_tool_elapsed: usize,
    /// S4 状态条用：最近一次「心跳秒数」推进到哪个值
    hb_elapsed_seen: usize,
    /// S4 状态条用：上面那个值出现的时刻（秒，取自 ui.input time）
    hb_seen_at: f64,
    /// S5 右栏抽屉：默认关（设计 v0.4 §〇：细节是辅助，不常驻）
    drawer_open: bool,
    /// S7 暂停提示：暂停后提醒「已完成部分保留，写下要改什么」，发出下一条即清
    paused_hint: bool,
    /// F1（2026-12-01）：等人工介入的任务数（app 层按任务队列算好传进来）。
    /// 口径：status ∈ {paused, blocked, waiting_review, waiting_retry} ∩ created_at 24h 内。
    needs_you: usize,
    /// 24 小时窗口外的历史暂停条数 —— 不进状态条主数字，只走悬停提示（信息不丢、不吵人）。
    needs_you_stale: usize,
    /// F2（2026-12-01）：本会话当前任务的步进度（分母来自后端 steps，提交时冻结）。
    /// step_total == 0 ⇒ 没有可信分母 ⇒ UI 不画这一格（调研铁律③：没分母不许渲染 X/Y）。
    step_done: usize,
    step_total: usize,
    /// 合流人签：本会话工作树摘要（只读；点开抽屉时拉一次）
    wt_pending: Option<api::SharedResult<Value>>,
    wt_summary: Option<Value>,
    /// 工作树摘要取数失败（老后端无此端点 / 网络错）——**必须落终态**，不许永远「读取中…」
    wt_failed: bool,
    stream_started: f64,
    // C5 模型胶囊（当前模型 + 可用列表 + 切换）
    pub current_model: String,
    models: Vec<String>,
    models_pending: Option<api::SharedResult<Vec<String>>>,
    model_update_pending: Option<(String, api::SharedResult<Value>)>, // M12: (旧模型, 请求)——失败回滚用
    // ★ 对话默认模型（2026-11-23）：唯一真源 = <状态目录>/chat-default-model.json，与 CLI 同源
    default_model: Option<String>,
    default_fetch_pending: Option<api::SharedResult<Value>>,
    default_set_pending: Option<api::SharedResult<Value>>,
    // C5 思考折叠（消息 id → 展开）
    thinking_open: std::collections::HashSet<i64>,
    tools_open: std::collections::HashSet<i64>, // 2026-09-10: 工具调用独立折叠（与思考分开）
    // C6 会话搜索
    search_query: String,
    search_results: Vec<Value>,
    search_pending: Option<api::SharedResult<Value>>,
    search_due: Option<(String, f64)>, // M11: 搜索防抖（关键词 + 最后输入时刻）
    // C7 派单
    delegate_pending: Option<api::SharedResult<Value>>,
    // D3 多模态：待发送图片（data URL + 文件名）
    // 未接线（计划：单图暂存槽——旧版选图流程的落点，现走 `pending_images` 多图列表）；
    // 如需即接线，见同族已连线点 `pending_images`（chat_view.rs 的 `paste_clipboard_async` 与发送组装）。
    // 保留理由：多模态功能面（与「代码里可见、功能面保留」口径一致）。
    #[allow(dead_code)]
    pending_image: Option<String>,
    // 未接线（计划：同 `pending_image` 的显示名——选图后在气泡旁显示文件名）；
    // 如需即接线，见同族已连线点 `pending_images`（`Vec<(数据URL, 文件名)>` 的第 2 元已在用）。
    // 保留理由：同上（多模态功能面）。
    #[allow(dead_code)]
    pending_image_name: String,
    image_rx: Option<std::sync::mpsc::Receiver<(String, String)>>, // M21: 后台图片编码结果（data URL, 名称）
    // D4 固定
    // M28(2026-09-10 审计): 原来单槽 Option——连点置顶/归档会覆盖上一个句柄（结果无人消费）。
    // 改为 Vec 队列，poll 逐帧消费已完成的、保留未完成的。
    pin_pending: Vec<api::SharedResult<Value>>,
    archive_pending: Vec<api::SharedResult<Value>>,
    // P4-23 消息 markdown 渲染缓存（msg_id → cache——文档查看模式同款 CommonMarkViewer）
    pub msg_md_cache: std::collections::HashMap<i64, egui_commonmark::CommonMarkCache>,
    // P4-29 消息区虚拟列表（长对话性能——egui_virtual_list——变高行+懒算高度缓存）
    pub vlist: egui_virtual_list::VirtualList,
    // P4-10 重命名（行内编辑——Hermes rename 借鉴）
    renaming_id: Option<String>,
    rename_text: String,
    rename_pending: Option<api::SharedResult<Value>>,
    // P0 点击编辑（Hermes user-edit 借鉴）
    editing_id: Option<i64>,
    editing_content: String,
    edit_pending: Option<api::SharedResult<Value>>,
    // P1 输入历史（Hermes 借鉴——↑↓ 浏览历史输入）
    input_history: Vec<String>,
    composer_focus: bool, // 2026-09-09 Hermes 式输入容器聚焦描边(上帧 focus——ring 提亮)
    history_idx: Option<usize>,
    // P1 草稿持久化（Hermes 借鉴——会话级草稿——切换不丢）
    drafts: std::collections::HashMap<String, String>,
    drafts_saved_at: f64,  // C4(2026-09-10): 草稿落盘节流
    queue: Vec<String>,    // C1(2026-09-10): 生成中排队消息（流结束自动发）
    drain_at: Option<f64>, // M14: 停止后队列续发的到点时刻（延时避开 abort 竞态）
    steer_pending: Option<(String, api::SharedResult<Value>)>, // C2: 插话回执（文本+请求）
    inflight_saved_at: f64, // D3: in-flight journal 节流
    resume_hint: Option<(String, String, String)>, // D3: (sid, user, partial) 上次未完成轮次
    // P1 斜杠命令菜单
    slash_open: bool,
    // P2 多图（Vec<(dataURL, name)>——Hermes 多附件借鉴）
    pending_images: Vec<(String, String)>,
    // P2 表情反应（消息 id → emoji——Hermes message-reactions 借鉴——本地状态）
    reactions: std::collections::HashMap<i64, String>,
    reacting_id: Option<i64>,
    // P2 语音朗读中
    speaking_id: Option<i64>,
    // 丙批补（2026-09-10）：召回指针回跳——请求句柄 + 取回的窗口文本
    compact_reset_pending: Option<api::SharedResult<Value>>, // 丙批补: 重置压缩熔断请求
    pointer_pending: Option<api::SharedResult<Value>>,
    pointer_text: Option<String>,
    // 压缩·16：压缩边界只读快照（compact-log 的 items）+ 逐条折叠态
    // 语义：compact_log 里 summary_row_id == 某条消息 id ⇒ 该条就是压缩后的摘要行，
    //       在它上面画一条可展开的分隔条（默认折叠，点开看摘要正文）。
    compact_log: Vec<Value>,
    compact_log_pending: Option<api::SharedResult<Value>>,
    compact_open: std::collections::HashSet<i64>,
    // P2-3 侧栏宽度（可拖拽——egui 拖拽分栏）
    sidebar_w: f32,
}

/// `render_message` 的**拆借上下文**（2026-09-18 clippy `too_many_arguments`：11 个参数收口成结构体）。
///
/// 为什么是一堆 `&mut`：虚拟列表闭包（`FnMut`）里不能再借 `&mut self`（P4-29 的约束），
/// 调用点先把要用到的字段逐个借出来、装进本结构再传进去——**语义与逐个传参一字不差**。
struct MsgRenderCtx<'a> {
    msg_md_cache: &'a mut std::collections::HashMap<i64, egui_commonmark::CommonMarkCache>,
    streaming: bool,
    editing_id: &'a mut Option<i64>,
    editing_content: &'a mut String,
    thinking_open: &'a mut std::collections::HashSet<i64>,
    tools_open: &'a mut std::collections::HashSet<i64>,
    speaking_id: &'a mut Option<i64>,
    reactions: &'a mut std::collections::HashMap<i64, String>,
    reacting_id: &'a mut Option<i64>,
}

impl Default for ChatView {
    fn default() -> Self {
        Self::new()
    }
}

/// 消息操作（C7——复制/重试/派单）
#[derive(Clone)]
enum MsgAction {
    Copy(String),
    Retry(String),
    Delegate(String),
    // 丙批补（2026-09-10）：召回指针——跳回被压缩的原文
    JumpPointer { session_id: String, around_id: i64 },
}

impl ChatView {
    pub fn new() -> Self {
        let mut v = Self {
            sessions: Vec::new(),
            sessions_loading: false,
            sessions_err: None,
            active_session: None,
            messages: Vec::new(),
            messages_loading: false,
            session_load_failed: false,
            input: String::new(),
            sending: false,
            send_error: None,
            sessions_pending: None,
            last_sessions_refresh: std::time::Instant::now(),
            sessions_append: false,
            session_pending: None,
            abort_pending: None,
            regen_pending: None,
            create_pending: None,
            delete_pending: None,
            stream: None,
            stream_sid: None,
            streaming: false,
            stream_content: String::new(),
            stream_reasoning: String::new(),
            stream_tool: None,
            stream_tool_elapsed: 0,
            hb_elapsed_seen: 0,
            hb_seen_at: 0.0,
            drawer_open: false,
            paused_hint: false,
            needs_you: 0,
            needs_you_stale: 0,
            step_done: 0,
            step_total: 0,
            wt_pending: None,
            wt_summary: None,
            wt_failed: false,
            stream_compacting: false,
            stream_started: 0.0,
            current_model: "ornith-1.5-35b".to_string(), // 默认对话模型（Mr2109定）
            models: Vec::new(),
            models_pending: None,
            model_update_pending: None,
            default_model: None,
            default_fetch_pending: None,
            default_set_pending: None,
            thinking_open: std::collections::HashSet::new(),
            tools_open: std::collections::HashSet::new(),
            search_query: String::new(),
            search_results: Vec::new(),
            search_pending: None,
            search_due: None,
            delegate_pending: None,
            pending_image: None,
            pending_image_name: String::new(),
            image_rx: None,
            pin_pending: Vec::new(),
            archive_pending: Vec::new(),
            msg_md_cache: std::collections::HashMap::new(),
            vlist: {
                let mut v = egui_virtual_list::VirtualList::new();
                v.over_scan(200.0);
                v
            },
            renaming_id: None,
            rename_text: String::new(),
            rename_pending: None,
            editing_id: None,
            editing_content: String::new(),
            edit_pending: None,
            input_history: Vec::new(),
            composer_focus: false,
            history_idx: None,
            drafts: Self::load_drafts(),
            drafts_saved_at: 0.0,
            queue: Vec::new(),
            drain_at: None,
            steer_pending: None,
            inflight_saved_at: 0.0,
            resume_hint: Self::load_inflight(),
            slash_open: false,
            pending_images: Vec::new(),
            reactions: std::collections::HashMap::new(),
            reacting_id: None,
            speaking_id: None,
            compact_reset_pending: None,
            pointer_pending: None,
            pointer_text: None,
            compact_log: Vec::new(),
            compact_log_pending: None,
            compact_open: std::collections::HashSet::new(),
            sidebar_w: 200.0,
        };
        v.refresh_sessions();
        v.models_pending = Some(api::fetch_available_models_async());
        v.default_fetch_pending = Some(api::fetch_chat_default_model_async());
        v
    }

    /// 一页会话条数（与后端 default 同口径）
    const SESSIONS_PAGE: u32 = 100;

    /// 刷新会话列表（异步）——从第 0 条重取（替换，不追加）
    pub fn refresh_sessions(&mut self) {
        self.sessions_loading = true;
        self.sessions_append = false;
        self.sessions_pending = Some(api::fetch_chat_sessions_async(Self::SESSIONS_PAGE, 0));
    }

    /// 加载更多（GAP-20261029-07 另一半：UI 侧分页）
    ///
    /// `offset` 由调用方传入 —— ✗ 不要在这里读 `self.sessions.len()`：
    /// 侧栏渲染时列表已被 `mem::take` 出去（归还点在 render_sidebar 末尾），
    /// 此刻 `self.sessions` 是空的，就地取长度会**重复拉第一页**。
    pub fn load_more_sessions(&mut self, offset: usize) {
        if self.sessions_loading {
            return;
        }
        self.sessions_loading = true;
        self.sessions_append = true;
        self.sessions_pending = Some(api::fetch_chat_sessions_async(
            Self::SESSIONS_PAGE,
            offset as u32,
        ));
    }

    /// 新建会话
    pub fn new_session(&mut self) {
        // ★ 2026-11-24 Mr2109 定：「新会话」只能是**主对话**（我与虫族交流的地方）。
        //   子对话由脑自动派出（I2），人不能手建子对话。
        //   模型留空 ⇒ 后端按「主对话默认模型」填（120B），不与子对话的全局默认混用。
        self.create_pending = Some(api::create_chat_session_async(
            String::new(),
            "main".to_string(),
        ));
    }

    /// 打开会话（加载消息）
    pub fn open_session(&mut self, id: String) {
        // P1 草稿持久化（切换前保存旧会话草稿）
        if let Some(prev) = self.active_session.clone() {
            let cur = std::mem::take(&mut self.input);
            self.drafts.insert(prev, cur);
        }
        self.active_session = Some(id.clone());
        // P4-10 切换会话立即清空旧消息（防显示旧会话内容直到新消息返回）
        self.messages.clear();
        self.stream_content.clear();
        self.stream_reasoning.clear();
        // M19(2026-09-10 审计): 切会话清渲染缓存（原按 msg_id 单调累积 + 跨会话键冲突）
        self.msg_md_cache.clear();
        self.thinking_open.clear();
        self.tools_open.clear();
        self.session_load_failed = false; // M13: 重置详情加载失败态
                                          // P1 恢复新会话草稿
        self.input = self.drafts.get(&id).cloned().unwrap_or_default();
        self.messages_loading = true;
        self.session_pending = Some(api::fetch_chat_session_async(id));
        self.slash_open = false;
        self.editing_id = None;
        // 压缩·16：切会话清边界快照与折叠态（防串台），并立刻并行拉一次
        self.compact_log.clear();
        self.compact_open.clear();
        self.compact_log_pending = Some(api::fetch_chat_compact_log_async(
            self.active_session.clone().unwrap_or_default(),
        ));
    }

    /// 设为对话默认模型（★ 2026-11-23：与 CLI `zerg chat default` 写同一份 json）
    pub fn set_default_model(&mut self) {
        let m = self.current_model.clone();
        self.default_set_pending = Some(api::set_chat_default_model_async(Some(m)));
    }

    /// 切换模型（C5 胶囊——更新会话模型）
    pub fn switch_model(&mut self, model: String) {
        if self.current_model == model {
            return;
        }
        // M12(2026-09-10 审计): 记录旧模型——请求失败时回滚（原来只提示不回滚，胶囊与后端不一致）
        let prev = self.current_model.clone();
        self.current_model = model.clone();
        if let Some(sid) = self.active_session.clone() {
            self.model_update_pending = Some((prev, api::chat_update_model_async(sid, model)));
        } else {
            // M12: 无活动会话 → 请求无目标（模型仅在内存）——明确提示，避免"以为已切换"
            self.send_error =
                Some(t!("chat.model_selected", model = short_model(&model)).to_string());
        }
    }

    /// 发送消息（C3 流式——乐观显示 user + 流式接收 assistant）
    pub fn send(&mut self) {
        let content = self.input.trim().to_string();
        if content.is_empty() {
            return;
        }
        // C2(2026-09-10): 生成中 + 纯文本 → steer（挂下一次工具边界，不打断）；带图不支持
        if self.streaming {
            if !self.pending_images.is_empty() {
                self.send_error = Some(t!("chat.err_busy_image").to_string());
                return;
            }
            if let Some(sid) = self.active_session.clone() {
                self.steer_pending =
                    Some((content.clone(), api::chat_steer_async(sid, content.clone())));
                self.send_error = Some(t!("chat.steered").to_string());
            } else {
                self.queue.push(content.clone());
            }
            if self.input_history.last() != Some(&content) {
                self.input_history.push(content);
                if self.input_history.len() > 50 {
                    self.input_history.remove(0);
                }
            }
            self.input.clear();
            return;
        }
        let Some(sid) = self.active_session.clone() else {
            self.send_error = Some(t!("chat.need_session").to_string());
            return;
        };
        // 立即显示用户消息（乐观更新）
        self.messages.push(Value::Object(
            [
                ("role".to_string(), Value::String("user".to_string())),
                ("content".to_string(), Value::String(content.clone())),
            ]
            .into_iter()
            .collect(),
        ));
        // P1 输入历史（记录发送内容——去重最近一条）
        if !content.is_empty() && self.input_history.last() != Some(&content) {
            self.input_history.push(content.clone());
            if self.input_history.len() > 50 {
                self.input_history.remove(0);
            }
        }
        self.history_idx = None;
        self.slash_open = false;
        self.input.clear();
        self.streaming = true;
        self.stream_content.clear();
        self.stream_reasoning.clear();
        self.send_error = None;
        // P2 多图（Vec——兼容旧单图字段）
        let imgs: Vec<String> = self.pending_images.iter().map(|(d, _)| d.clone()).collect();
        let img_single = if imgs.len() == 1 {
            Some(imgs[0].clone())
        } else {
            None
        };
        self.pending_images.clear();
        // M04(2026-09-10 审计): 记录本轮流所属会话——poll 归属校验（否则切会话后旧流串台）
        self.stream_sid = Some(sid.clone());
        self.stream = Some(api::chat_send_stream_async(
            sid, content, img_single, imgs, None,
        ));
        self.stream_started = now_f64(); // P4-35 等待计时起点
    }

    /// 选择图片（D3/P2——rfd 文件对话框 → base64 data URL——多图追加）
    pub fn pick_image(&mut self) {
        let Some(path) = rfd::FileDialog::new()
            .add_filter(
                t!("chat.filter_images").as_ref(),
                &["png", "jpg", "jpeg", "gif", "webp"],
            )
            .pick_file()
        else {
            return;
        };
        // M21(2026-09-10 审计): 读文件 + base64 移出 UI 线程（原同步执行——选大图时界面冻结）
        let (tx, rx) = std::sync::mpsc::channel();
        std::thread::spawn(move || {
            let Ok(bytes) = std::fs::read(&path) else {
                return;
            };
            let ext = path
                .extension()
                .and_then(|e| e.to_str())
                .unwrap_or("png")
                .to_string();
            let name = path
                .file_name()
                .and_then(|n| n.to_str())
                .map(|n| n.to_string())
                .unwrap_or_else(|| t!("chat.image_default").to_string());
            let data_url = format!("data:image/{};base64,{}", ext, base64_std(&bytes));
            let _ = tx.send((data_url, name));
        });
        self.image_rx = Some(rx);
    }

    /// M21(2026-09-10 审计): 后台读剪贴板 PNG（osascript 首次启动可达数百 ms——不能阻塞 UI 线程）
    fn paste_clipboard_async(&mut self) {
        let (tx, rx) = std::sync::mpsc::channel();
        std::thread::spawn(move || {
            if let Some(b64) = paste_clipboard_png() {
                let _ = tx.send((
                    format!("data:image/png;base64,{}", b64),
                    t!("chat.clipboard_image").to_string(),
                ));
            }
        });
        self.image_rx = Some(rx);
    }

    /// 停止生成（C3——断开连接——后端 ctx cancel）
    pub fn stop(&mut self) {
        // 批次B(2026-09-10): 先请求服务端中断（部分结果落库——不再凭空消失），再丢弃本地流
        if let Some(sid) = self.active_session.clone() {
            self.abort_pending = Some(api::chat_abort_async(sid.clone()));
        }
        if let Some(s) = self.stream.clone() {
            lock_recover(&s).cancelled = true; // M22: 中毒锁恢复（原 unwrap 中毒即 panic）
                                               // A08 备选（2026-09-10）：不再只等下一个 chunk——abort 任务立即丢弃响应流，
                                               // 连接断开 → 服务端取消生成（与上面 /abort 请求构成双保险）
            api::chat_stream_abort(&s);
        }
        self.stream = None;
        self.streaming = false;
        self.stream_sid = None;
        // M14(2026-09-10 审计): 停止后显式处理排队——延后 0.4s 续发（先让 abort 请求落地，避免与新轮竞态）
        if !self.queue.is_empty() {
            self.drain_at = Some(now_f64() + 0.4);
            self.send_error = Some(t!("chat.stopped_queued", n = self.queue.len()).to_string());
        } else {
            self.send_error = Some(t!("chat.stopped").to_string());
        }
        // 停止后重新拉会话（拿已生成的部分——后端已落库）
        if let Some(sid) = self.active_session.clone() {
            self.session_pending = Some(api::fetch_chat_session_async(sid));
        }
    }

    /// S7 暂停并改道（最小版，先不做「自动续跑」）
    ///
    /// 语义（设计 v0.4 §四·五，取自 B 路调研）：
    ///   · 冻结本轮 —— 已生成的产出后端已落库，不会丢；
    ///   · **不自动续跑** —— 续跑要人再发一条指令（网络核证：自动续跑的 diff 对齐无现成范式）；
    ///   · 把「要改什么」交回输入框，人写完再发，这条消息自然带着改道指令。
    pub fn pause(&mut self) {
        self.stop();
        self.paused_hint = true;
    }

    /// M14/M23(2026-09-10 审计): 队列续发（两处共用：流正常结束 + 用户点停止后的延时）。
    /// M23: 不覆盖用户草稿——发完把草稿还原回输入框。
    /// 返回是否已发出下一条。
    fn drain_queue(&mut self) -> bool {
        if self.streaming || self.queue.is_empty() || self.active_session.is_none() {
            return false;
        }
        let next = self.queue.remove(0);
        let draft = std::mem::take(&mut self.input); // M23: 暂存当前草稿
        self.input = next;
        self.send(); // send 内会取走 input 并清空
        if !draft.trim().is_empty() {
            self.input = draft; // M23: 还原草稿（否则本轮结束静默吞掉用户半截输入）
        }
        self.send_error = Some(t!("chat.drained", n = self.queue.len()).to_string());
        true
    }

    /// 丙批补（2026-09-10）：从消息文本解析召回指针
    /// 形态：`(可搜回:session_search(session_id=SEC, around_id=NUM))`（兼容空格/引号）
    fn recall_pointer(content: &str) -> Option<(String, i64)> {
        let key = "session_search(session_id=";
        let i = content.find(key)?;
        let rest = &content[i + key.len()..];
        let end = rest.find(')')?;
        let inner = &rest[..end]; // "SEC, around_id=NUM"
        let mut parts = inner.split(',');
        let sid = parts
            .next()?
            .trim()
            .trim_matches(|c| c == '"' || c == '\'')
            .to_string();
        let tail = parts.next()?;
        let akey = "around_id=";
        let ai = tail.find(akey)?;
        let num: String = tail[ai + akey.len()..]
            .trim()
            .chars()
            .take_while(|c| c.is_ascii_digit())
            .collect();
        if sid.is_empty() || num.is_empty() {
            return None;
        }
        Some((sid, num.parse().ok()?))
    }

    /// D3(2026-09-10): in-flight turn journal（崩溃/断线恢复——~/.zerg-ui-inflight.json）
    fn inflight_path() -> std::path::PathBuf {
        let home = std::env::var("HOME").unwrap_or_else(|_| "/tmp".to_string());
        std::path::PathBuf::from(home).join(".zerg-ui-inflight.json")
    }
    fn save_inflight(sid: &str, user: &str, partial: &str) {
        let v = serde_json::json!({
            "session_id": sid,
            "user": user,
            "assistant": truncate(partial, 4000),
            "ts": now_f64(),
        });
        let _ = std::fs::write(Self::inflight_path(), v.to_string());
    }
    fn clear_inflight() {
        let _ = std::fs::remove_file(Self::inflight_path());
    }
    fn load_inflight() -> Option<(String, String, String)> {
        let s = std::fs::read_to_string(Self::inflight_path()).ok()?;
        let v: serde_json::Value = serde_json::from_str(&s).ok()?;
        let sid = v.get("session_id")?.as_str()?.to_string();
        let user = v.get("user")?.as_str()?.to_string();
        let asst = v
            .get("assistant")
            .and_then(|x| x.as_str())
            .unwrap_or("")
            .to_string();
        Some((sid, user, asst))
    }

    /// C3(2026-09-10): 重跑既有 user 消息（重生成——服务端已软删其后消息）
    fn send_reuse(&mut self, uid: i64, content: String) {
        let Some(sid) = self.active_session.clone() else {
            return;
        };
        if self.streaming {
            return;
        }
        // 本地乐观: 移除尾部 assistant（后端已软删）
        if let Some(last) = self.messages.last() {
            if last.get("role").and_then(|r| r.as_str()) == Some("assistant") {
                self.messages.pop();
            }
        }
        self.streaming = true;
        self.stream_content.clear();
        self.stream_reasoning.clear();
        self.send_error = None;
        self.stream_sid = Some(sid.clone()); // M04: 重生成也记录归属会话
        self.stream = Some(api::chat_send_stream_async(
            sid,
            content,
            None,
            Vec::new(),
            Some(uid),
        ));
        self.stream_started = now_f64();
    }

    /// C4(2026-09-10): 草稿落盘/读取（~/.zerg-ui-drafts.json——切会话/重启不丢）
    fn drafts_path() -> std::path::PathBuf {
        let home = std::env::var("HOME").unwrap_or_else(|_| "/tmp".to_string());
        std::path::PathBuf::from(home).join(".zerg-ui-drafts.json")
    }
    fn save_drafts(&self) {
        if let Ok(s) = serde_json::to_string(&self.drafts) {
            let _ = std::fs::write(Self::drafts_path(), s);
        }
    }
    fn load_drafts() -> std::collections::HashMap<String, String> {
        std::fs::read_to_string(Self::drafts_path())
            .ok()
            .and_then(|s| serde_json::from_str(&s).ok())
            .unwrap_or_default()
    }

    /// 每帧轮询异步结果
    pub fn poll(&mut self) {
        // M21(2026-09-10 审计): 后台图片编码结果回填（读文件/base64/剪贴板已移出 UI 线程）
        if let Some(rx) = self.image_rx.take() {
            match rx.try_recv() {
                Ok((data_url, name)) => {
                    if self.pending_images.len() < 8 {
                        self.pending_images.push((data_url, name));
                    } else {
                        self.send_error = Some(t!("chat.max_images").to_string());
                    }
                }
                Err(std::sync::mpsc::TryRecvError::Empty) => self.image_rx = Some(rx),
                Err(std::sync::mpsc::TryRecvError::Disconnected) => {}
            }
        }
        // M11(2026-09-10 审计): 搜索防抖——最后一次输入 250ms 后才发一次请求（原来每键一发）
        if let Some((q, at)) = self.search_due.clone() {
            if now_f64() - at >= 0.25 {
                self.search_due = None;
                self.search_pending = Some(api::chat_search_async(q));
            }
        }
        // M14(2026-09-10 审计): 停止后队列续发（到点执行——避开与 aborted 轮次的竞态）
        if let Some(at) = self.drain_at {
            if now_f64() >= at {
                self.drain_at = None;
                self.drain_queue();
            }
        }
        // C4(2026-09-10): 草稿持久化（3s 节流落盘 ~/.zerg-ui-drafts.json）
        if let Some(sid) = self.active_session.clone() {
            if self.drafts.get(&sid) != Some(&self.input) {
                self.drafts.insert(sid, self.input.clone());
            }
            let now = now_f64();
            if now - self.drafts_saved_at > 3.0 {
                self.drafts_saved_at = now;
                self.save_drafts();
            }
        }
        // 会话列表
        let pending = self.sessions_pending.take();
        if let Some(p) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                self.sessions_loading = false;
                match res {
                    Ok(list) => {
                        self.sessions_err = None; // ★ 成功即清（旧实现不清 ⇒ 一次瞬时失败永久显示）
                                                  // 追加页只拼到尾部；替换页才整体换掉（✗ 混用会把已载入的丢掉）
                        if self.sessions_append {
                            self.sessions.extend(list);
                        } else {
                            self.sessions = list;
                        }
                        self.sessions_append = false;
                        // P4-1 初次加载自动打开最近一次对话（列表倒序——第一个=最近）
                        if self.active_session.is_none() {
                            if let Some(first) = self.sessions.first() {
                                if let Some(sid) = first.get("id").and_then(|x| x.as_str()) {
                                    self.active_session = Some(sid.to_string());
                                    self.session_pending =
                                        Some(api::fetch_chat_session_async(sid.to_string()));
                                }
                            }
                        }
                    }
                    Err(e) => {
                        self.sessions_err = Some(t!("chat.err_sessions", err = e).to_string());
                    }
                }
            } else {
                self.sessions_pending = Some(p);
            }
        }
        // C2: 插话回执（turn_running=false → 转本地队列，字不丢）
        if let Some((text, p)) = self.steer_pending.take() {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(v) => {
                        let running = v
                            .get("turn_running")
                            .and_then(|x| x.as_bool())
                            .unwrap_or(false);
                        if !running {
                            self.queue.push(text);
                            self.send_error = Some(
                                t!("chat.queued_not_generating", n = self.queue.len()).to_string(),
                            );
                        }
                    }
                    Err(e) => {
                        self.queue.push(text);
                        self.send_error = Some(t!("chat.err_steer_to_queue", err = e).to_string());
                    }
                }
            } else {
                self.steer_pending = Some((text, p));
            }
        }
        // C3: 重生成结果消费（uid+content → 复用 user 消息重跑）
        if let Some(p) = self.regen_pending.take() {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(v) => {
                        let uid = v
                            .get("user_message_id")
                            .and_then(|x| x.as_i64())
                            .unwrap_or(0);
                        let content = v
                            .get("content")
                            .and_then(|x| x.as_str())
                            .unwrap_or("")
                            .to_string();
                        if uid > 0 && !content.is_empty() {
                            self.send_reuse(uid, content);
                        }
                    }
                    Err(e) => self.send_error = Some(t!("chat.err_regen", err = e).to_string()),
                }
            } else {
                self.regen_pending = Some(p);
            }
        }
        // 压缩·16：压缩边界快照消费（只读；失败静默——老后端 / 无压缩时整条不出现）
        if let Some(p) = self.compact_log_pending.take() {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                if let Ok(v) = res {
                    // 防跨会话回执串台：端点回带 session_id，必须等于当前会话
                    let sid_ok = v.get("session_id").and_then(|x| x.as_str())
                        == self.active_session.as_deref();
                    if sid_ok {
                        self.compact_log = v
                            .get("items")
                            .and_then(|i| i.as_array())
                            .cloned()
                            .unwrap_or_default();
                    }
                }
                // 只读面读不到 ⇒ 不打扰用户：分隔条不出现，消息渲染照旧
            } else {
                self.compact_log_pending = Some(p);
            }
        }
        // 合流人签：工作树摘要回来
        if let Some(p) = self.wt_pending.take() {
            match lock_recover(&p).clone() {
                Some(Ok(v)) => self.wt_summary = Some(v),
                // 失败也要落终态：否则界面永远停在「读取中…」（目验发现）
                Some(Err(_)) | None => self.wt_failed = true,
            }
        }
        // 会话详情
        let pending = self.session_pending.take();
        // 批次B: 中断请求结果消费（失败也无碍——服务端取消由断连兜底）
        if let Some(p) = self.abort_pending.take() {
            let g = lock_recover(&p);
            if let Some(Err(e)) = g.as_ref() {
                self.send_error = Some(t!("chat.err_abort", err = e).to_string());
            }
        }
        if let Some(p) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                self.messages_loading = false;
                match res {
                    Ok(v) => {
                        self.session_load_failed = false; // M13: 成功清除失败态
                        if let Some(msgs) = v.get("messages").and_then(|m| m.as_array()) {
                            self.messages = msgs.clone();
                        }
                        // 压缩·16：消息重拉后同步边界快照（压缩刚落盘也能立刻画出来）
                        if let Some(sid) = self.active_session.clone() {
                            self.compact_log_pending = Some(api::fetch_chat_compact_log_async(sid));
                        }
                        // C5 会话模型 → 胶囊
                        if let Some(m) = v.get("model").and_then(|x| x.as_str()) {
                            if !m.is_empty() {
                                self.current_model = m.to_string();
                            }
                        }
                    }
                    Err(e) => {
                        // M08/M13(2026-09-10 审计): 原来 Err(_) => {} —— 失败后消息区永久空白且无提示
                        self.send_error = Some(t!("chat.err_load_messages", err = e).to_string());
                        self.session_load_failed = true;
                    }
                }
            } else {
                self.session_pending = Some(p);
            }
        }
        // C5 模型列表
        let pending = self.models_pending.take();
        if let Some(p) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(list) => self.models = list,
                    Err(e) => self.send_error = Some(t!("chat.err_models", err = e).to_string()),
                }
            } else {
                self.models_pending = Some(p);
            }
        }
        // ★ 对话默认模型：读/写结果（2026-11-23）
        if let Some(p) = self.default_fetch_pending.take() {
            let done = lock_recover(&p).clone();
            match done {
                Some(Ok(v)) => {
                    self.default_model = v
                        .get("model")
                        .and_then(|x| x.as_str())
                        .map(|s| s.to_string());
                }
                // ★ 2026-12-07：这条读**不是关键路径**（拿不到就是「未设默认」）。
                // 启动竞态/主控繁忙时不许把它升级成全局红条「⚠ 请求失败」——
                // 重试已在 api 层做过 5 轮，仍失败就静默留空，下一轮交互会自愈。
                Some(Err(_e)) => {}
                None => self.default_fetch_pending = Some(p),
            }
        }
        if let Some(p) = self.default_set_pending.take() {
            let done = lock_recover(&p).clone();
            match done {
                Some(Ok(v)) => {
                    self.default_model = v
                        .get("model")
                        .and_then(|x| x.as_str())
                        .map(|s| s.to_string());
                }
                Some(Err(e)) => self.send_error = Some(e),
                None => self.default_set_pending = Some(p),
            }
        }
        // C5 模型切换结果
        let pending = self.model_update_pending.take();
        if let Some((prev, p)) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                if let Err(e) = res {
                    // M12(2026-09-10 审计): 失败回滚为旧模型（原来只提示，胶囊与后端不一致）
                    self.current_model = prev;
                    self.send_error = Some(t!("chat.err_model_switch", err = e).to_string());
                }
            } else {
                self.model_update_pending = Some((prev, p));
            }
        }
        // 丙批补（2026-09-10）：压缩熔断重置回执
        let cr = self.compact_reset_pending.take();
        if let Some(pr) = cr {
            let done = lock_recover(&pr).clone();
            match done {
                Some(Ok(_)) => self.send_error = Some(t!("chat.compact_reset_ok").to_string()),
                Some(Err(e)) => {
                    self.send_error = Some(t!("chat.err_compact_reset", err = e).to_string())
                }
                None => self.compact_reset_pending = Some(pr),
            }
        }
        // 丙批补（2026-09-10）：召回指针窗口回执
        let pp = self.pointer_pending.take();
        if let Some(p) = pp {
            let done = lock_recover(&p).clone();
            match done {
                Some(Ok(v)) => {
                    self.pointer_text = v
                        .get("text")
                        .and_then(|t| t.as_str())
                        .map(|t| t.to_string());
                }
                Some(Err(e)) => {
                    self.send_error = Some(t!("chat.err_fetch_archived", err = e).to_string())
                }
                None => self.pointer_pending = Some(p),
            }
        }
        // C6 会话搜索
        let pending = self.search_pending.take();
        if let Some(p) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(v) => {
                        // GAP-20261005-29: 后端 /api/chat/search 返回对象 {"results":[...]}
                        // （不是顶层数组）——原 v.as_array() 恒 None ⇒ search_results 恒空、
                        // 命中也不渲染。改取 results 键下的数组（空档 {"results":[]} 同形）。
                        self.search_results = search_results_from(&v);
                    }
                    Err(e) => self.send_error = Some(t!("chat.err_search", err = e).to_string()),
                }
            } else {
                self.search_pending = Some(p);
            }
        }
        // C7 派单结果
        let pending = self.delegate_pending.take();
        if let Some(p) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(v) => {
                        let id = v.get("id").and_then(|x| x.as_str()).unwrap_or("");
                        self.send_error = Some(
                            t!("chat.delegated", icon = icon_text("rocket-launch"), id = id)
                                .to_string(),
                        );
                    }
                    Err(e) => self.send_error = Some(t!("chat.err_delegate", err = e).to_string()),
                }
            } else {
                self.delegate_pending = Some(p);
            }
        }
        // P0 编辑结果（成功后刷新会话消息）
        let ep = self.edit_pending.take();
        if let Some(p) = ep {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(_) => {
                        // C3: 编辑成功 → 重生成重跑（复用末条 user 消息）
                        if let Some(sid) = self.active_session.clone() {
                            self.regen_pending = Some(api::chat_regenerate_async(sid));
                        }
                    }
                    Err(e) => self.send_error = Some(t!("chat.err_edit", err = e).to_string()),
                }
            } else {
                self.edit_pending = Some(p);
            }
        }
        // D3: 流式中节流写 journal（1s——崩溃可恢复）
        if self.streaming && now_f64() - self.inflight_saved_at > 1.0 {
            self.inflight_saved_at = now_f64();
            let sid = self.active_session.clone().unwrap_or_default();
            let user = self
                .messages
                .iter()
                .rev()
                .find(|m| m.get("role").and_then(|r| r.as_str()) == Some("user"))
                .and_then(|m| m.get("content").and_then(|c| c.as_str()))
                .unwrap_or("")
                .to_string();
            let partial = self.stream_content.clone();
            Self::save_inflight(&sid, &user, &partial);
        }
        // A09 备选（2026-09-10）：流式任务 panic 上报（任务已在后台 join——取走即清空，不重复报）
        if let Some(p) = api::take_stream_panic() {
            self.send_error = Some(t!("chat.err_stream_end", err = p).to_string());
        }
        // C3 流式发送轮询（生成中——每帧读 stream state）
        if self.streaming {
            let s = self.stream.clone();
            if let Some(s) = s {
                // M04(2026-09-10 审计): 会话归属校验——切走后旧流只收尾，不再回写当前会话视图
                let owned = self.stream_sid.as_deref() == self.active_session.as_deref();
                let st = lock_recover(&s);
                if owned {
                    self.stream_content = st.content.clone();
                    self.stream_reasoning = st.reasoning.clone();
                    self.stream_tool = st.tool_name.clone(); // P4-35 工具执行中状态
                    self.stream_tool_elapsed = st.tool_elapsed; // P4-36 心跳计时
                    self.stream_compacting = st.compacting; // P4-39 压缩进行中
                }
                if let Some(e) = st.error.clone() {
                    self.send_error = Some(e);
                }
                if st.done {
                    let undrained = st.steer_undrained.clone();
                    drop(st);
                    self.stream = None;
                    self.streaming = false;
                    self.stream_sid = None;
                    // M19(2026-09-10 审计): 流结束清理流式专用缓存/折叠态（原 -1 槽跨轮残留）
                    self.thinking_open.remove(&STREAM_THINKING_KEY);
                    self.msg_md_cache.remove(&STREAM_CONTENT_KEY);
                    self.msg_md_cache.remove(&STREAM_REASONING_KEY);
                    // 流结束——重拉会话（拿完整消息 + 标题）；仅当该流属于当前会话
                    if owned {
                        if let Some(sid) = self.active_session.clone() {
                            self.session_pending = Some(api::fetch_chat_session_async(sid));
                        }
                    }
                    // D3: 轮次完成 → 清除 journal
                    Self::clear_inflight();
                    // C2: 未命中工具边界的插话 → 交还并入队（字不丢）
                    if !undrained.is_empty() {
                        for t in undrained.clone() {
                            self.queue.push(t);
                        }
                        self.send_error =
                            Some(t!("chat.steer_queued", n = self.queue.len()).to_string());
                    }
                    // C1(2026-09-10): 队列自动续发（M14 抽成 drain_queue——stop() 复用）
                    // M04: 只有本会话的轮次结束才续发——否则排队消息会投到别的会话
                    if owned {
                        self.drain_queue();
                    }
                }
            }
        }
        // P4-10 重命名结果
        let pending = self.rename_pending.take();
        if let Some(p) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(_) => {
                        self.renaming_id = None;
                        self.refresh_sessions();
                    }
                    Err(e) => self.send_error = Some(t!("chat.err_rename", err = e).to_string()),
                }
            } else {
                self.rename_pending = Some(p);
            }
        }
        // 新建会话
        let pending = self.create_pending.take();
        if let Some(p) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(v) => {
                        if let Some(id) = v.get("id").and_then(|i| i.as_str()) {
                            self.open_session(id.to_string());
                            self.refresh_sessions();
                        }
                    }
                    Err(e) => {
                        self.send_error = Some(t!("chat.err_new_session", err = e).to_string())
                    }
                }
            } else {
                self.create_pending = Some(p);
            }
        }
        // M09(2026-09-10 审计): 置顶结果消费（成功后再刷新——原来发起即刷新有竞态）
        // M28(2026-09-10 审计): Vec 队列 drain——连点不再丢句柄
        let pendings = std::mem::take(&mut self.pin_pending);
        let mut still = Vec::new();
        for p in pendings {
            let done = lock_recover(&p).clone();
            match done {
                Some(Ok(_)) => self.refresh_sessions(),
                Some(Err(e)) => self.send_error = Some(t!("chat.err_pin", err = e).to_string()),
                None => still.push(p),
            }
        }
        self.pin_pending = still;
        // M09(2026-09-10 审计): 归档结果消费（成功后再刷新——原来发起即刷新有竞态）
        // M28: Vec 队列 drain
        let pendings = std::mem::take(&mut self.archive_pending);
        let mut still = Vec::new();
        for p in pendings {
            let done = lock_recover(&p).clone();
            match done {
                Some(Ok(_)) => self.refresh_sessions(),
                Some(Err(e)) => self.send_error = Some(t!("chat.err_archive", err = e).to_string()),
                None => still.push(p),
            }
        }
        self.archive_pending = still;
        // M10(2026-09-10 审计): 删会话结果消费（Ok(false) 也算失败；成功后再刷新）
        let pending = self.delete_pending.take();
        if let Some(p) = pending {
            let done = lock_recover(&p).clone();
            if let Some(res) = done {
                match res {
                    Ok(true) => self.refresh_sessions(),
                    Ok(false) => {
                        self.send_error = Some(t!("chat.err_delete_unconfirmed").to_string())
                    }
                    Err(e) => self.send_error = Some(t!("chat.err_delete", err = e).to_string()),
                }
            } else {
                self.delete_pending = Some(p);
            }
        }
    }

    /// 去掉标题里的轻量 Markdown 记号（`**` / `__` / 反引号）。
    /// 会话标题由 CLI 生成，常带 `**加粗**`；侧栏列表是纯文本，不去掉就会露出星号。
    fn strip_md_marks(s: &str) -> String {
        s.replace("**", "").replace("__", "").replace('`', "")
    }

    /// 渲染对话视图（主区）
    /// ★ F1（2026-12-01）：`needs_you` 由 app 层按任务队列算好传进来 ——
    ///   本模块只画，不猜（「宁可留白，不许编」的落地形态）。
    ///   口径：后端状态 ∈ {paused, blocked, waiting_review, waiting_retry} 的任务数。
    pub fn render(
        &mut self,
        ui: &mut egui::Ui,
        needs_you: usize,
        needs_you_stale: usize,
        step_done: usize,
        step_total: usize,
    ) {
        // ★ F1/F2（2026-12-01）：存进字段 —— 状态条那段的绘制在**另一个函数**里
        //   （不共用 render 的形参域），走字段比串形参稳。
        self.needs_you = needs_you;
        self.needs_you_stale = needs_you_stale;
        self.step_done = step_done;
        self.step_total = step_total;
        self.poll();
        // ★ 2026-11-23（用户实测反馈）：会话列表只在打开时拉一次 ⇒ 后开的对话（含 CLI 起的两路）
        //   在列表里看不见。改为每 3 秒自动刷新一次；request_repaint_after 保证空闲时也会走到这里。
        ui.ctx()
            .request_repaint_after(std::time::Duration::from_secs(3));
        if self.last_sessions_refresh.elapsed() >= std::time::Duration::from_secs(3)
            && self.sessions_pending.is_none()
        {
            self.last_sessions_refresh = std::time::Instant::now();
            self.refresh_sessions();
        }
        // 丙批补（2026-09-10）：被压缩原文窗口（召回指针回跳结果）
        if let Some(text) = self.pointer_text.clone() {
            let mut open = true;
            egui::Window::new(t!(
                "chat.archived_window",
                icon = icon_text("arrow-u-up-left")
            ))
            .open(&mut open)
            .default_width(680.0)
            .max_height(560.0)
            .collapsible(false)
            .show(ui.ctx(), |ui| {
                ui.weak(t!("chat.archived_hint"));
                ui.separator();
                egui::ScrollArea::vertical()
                    .id_salt("pointer_window")
                    .max_height(480.0)
                    .show(ui, |ui| {
                        ui.label(egui::RichText::new(&text).monospace().size(FONT_MONO));
                    });
            });
            if !open {
                self.pointer_text = None;
            }
        }
        // M21/M11: 后台图片编码 / 搜索防抖待发——持续重绘直到完成
        if self.image_rx.is_some() || self.search_due.is_some() || self.drain_at.is_some() {
            ui.ctx().request_repaint();
        }
        // 2026-09-13（设计《UI 大调动》§4.4）：删掉重复标题块（模块名 heading）——第一行即内容。
        // 丙批补（2026-09-10）：压缩熔断手动重置（会话级——清冷却/硬熔断，下一次超阈值即重试）
        {
            let mut do_reset = false;
            ui.horizontal(|ui| {
                if ui
                    .small_button(t!(
                        "chat.reset_compact",
                        icon = icon_text("arrow-counter-clockwise")
                    ))
                    .on_hover_text(t!("chat.reset_compact_tip"))
                    .clicked()
                {
                    do_reset = true;
                }
                if self.active_session.is_none() {
                    ui.weak(t!("chat.open_session_first"));
                }
            });
            if do_reset {
                if let Some(sid) = self.active_session.clone() {
                    self.compact_reset_pending = Some(api::chat_compact_reset_async(sid));
                }
            }
        }
        // ── 右栏抽屉（S5）：默认不渲染；点 ▤ 打开、Esc 关闭；只读元信息，不假装有产物预览 ──
        if self.drawer_open {
            let mut keep_open = true;
            let sid = self.active_session.clone().unwrap_or_default();
            let meta = self
                .sessions
                .iter()
                .find(|s| s.get("id").and_then(|x| x.as_str()) == Some(sid.as_str()))
                .cloned();
            egui::Panel::right("chat_detail_drawer")
                .resizable(false)
                .default_size(320.0)
                .show(ui, |ui| {
                    ui.horizontal(|ui| {
                        ui.strong("细节");
                        ui.with_layout(egui::Layout::right_to_left(egui::Align::Center), |ui| {
                            if ui.button("✕").on_hover_text("关闭（Esc）").clicked() {
                                keep_open = false;
                            }
                        });
                    });
                    ui.separator();
                    match meta {
                        Some(m) => {
                            let g = |k: &str| {
                                m.get(k)
                                    .map(|v| v.to_string().trim_matches('"').to_string())
                                    .unwrap_or_default()
                            };
                            let ttl = g("title");
                            ui.label(format!(
                                "标题：{}",
                                if ttl.is_empty() {
                                    "（无标题）"
                                } else {
                                    &ttl
                                }
                            ));
                            ui.label(format!("模型：{}", g("model")));
                            ui.label(format!("机器：{}", g("machine")));
                            ui.label(format!("消息数：{}", g("message_count")));
                            ui.label(format!("种类：{}", g("kind")));
                            ui.add_space(SPACE_SM);
                            // ── 合流人签（只读）：本会话工作树 vs 主干 ──
                            ui.separator();
                            ui.strong("本会话工作树");
                            if self.wt_summary.is_none()
                                && self.wt_pending.is_none()
                                && !self.wt_failed
                            {
                                self.wt_pending = Some(api::fetch_chat_worktree_async(sid.clone()));
                                ui.ctx()
                                    .request_repaint_after(std::time::Duration::from_millis(400));
                            }
                            match self.wt_summary.as_ref() {
                                Some(v) => {
                                    let has = v
                                        .get("has_tree")
                                        .and_then(|x| x.as_bool())
                                        .unwrap_or(false);
                                    if !has {
                                        ui.weak(
                                            "本次会话还没写过盘（没有工作树），改动直接落在主干。",
                                        );
                                    } else {
                                        let br =
                                            v.get("branch").and_then(|x| x.as_str()).unwrap_or("?");
                                        let base =
                                            v.get("base").and_then(|x| x.as_str()).unwrap_or("?");
                                        let ahead = v
                                            .get("ahead_commits")
                                            .and_then(|x| x.as_i64())
                                            .unwrap_or(0);
                                        let fa = v
                                            .get("total_added")
                                            .and_then(|x| x.as_i64())
                                            .unwrap_or(0);
                                        let fr = v
                                            .get("total_removed")
                                            .and_then(|x| x.as_i64())
                                            .unwrap_or(0);
                                        let nf = v
                                            .get("files")
                                            .and_then(|x| x.as_array())
                                            .map(|a| a.len())
                                            .unwrap_or(0);
                                        ui.label(format!(
                                            "分支 {} · 领先 {} {} 笔",
                                            br, base, ahead
                                        ));
                                        ui.label(format!("改了 {} 件 · +{}/−{}", nf, fa, fr));
                                        if let Some(arr) = v.get("files").and_then(|x| x.as_array())
                                        {
                                            for f in arr.iter().take(8) {
                                                let path = f
                                                    .get("path")
                                                    .and_then(|x| x.as_str())
                                                    .unwrap_or("?");
                                                let a = f
                                                    .get("added")
                                                    .and_then(|x| x.as_i64())
                                                    .unwrap_or(0);
                                                let r = f
                                                    .get("removed")
                                                    .and_then(|x| x.as_i64())
                                                    .unwrap_or(0);
                                                ui.weak(format!("  {} +{}/−{}", path, a, r));
                                            }
                                        }
                                        ui.add_space(SPACE_XS);
                                        ui.weak("合流由人执行 git merge（系统不合流：不可逆动作）");
                                    }
                                }
                                None => {
                                    if self.wt_failed {
                                        ui.weak("取不到（主控可能是旧版本，未重启带此端点）");
                                    } else {
                                        ui.weak("读取中…");
                                    }
                                }
                            }
                            ui.add_space(SPACE_SM);
                            ui.weak("产物预览 / diff 在 S6 落地后接进来");
                        }
                        None => {
                            ui.weak("（未选中会话）");
                        }
                    }
                });
            if ui.input(|i| i.key_pressed(egui::Key::Escape)) {
                keep_open = false;
            }
            self.drawer_open = keep_open;
        }

        ui.add_space(SPACE_SM);
        let avail = ui.available_size();
        // 设计-UI工作台 v0.4 §〇：侧栏是辅助 ⇒ 默认可收成 44px 图标轨，需要才展宽。
        const SIDEBAR_RAIL_W: f32 = 44.0;
        let sidebar_w = self.sidebar_w.clamp(SIDEBAR_RAIL_W, avail.x * 0.5);
        ui.horizontal(|ui| {
            // ── 左侧会话列表 ──
            let (srect, _) =
                ui.allocate_exact_size(egui::vec2(sidebar_w, avail.y), egui::Sense::hover());
            let mut s_ui = ui.new_child(
                egui::UiBuilder::new()
                    .max_rect(srect)
                    .layout(egui::Layout::top_down(egui::Align::Min)),
            );
            self.render_sidebar(&mut s_ui);
            // ── 可拖拽分隔线（P2-3——左右分栏拖动）──
            let sep_resp = ui.separator().interact(egui::Sense::drag());
            if sep_resp.dragged() {
                let delta = sep_resp.drag_delta().x;
                self.sidebar_w = (self.sidebar_w + delta).clamp(SIDEBAR_RAIL_W, avail.x * 0.5);
            }
            if sep_resp.hovered() || sep_resp.dragged() {
                ui.output_mut(|o| o.cursor_icon = egui::CursorIcon::ResizeHorizontal);
            }
            // ── 右侧消息区 ──
            // 用 clamped 的 sidebar_w（旧码用 self.sidebar_w，拖到 0.5 以上时主区会被多减）
            // ★ GAP-20261209-08 二修（Mr2109 截图实证：正文右缘被切字）：原来按
            //   `avail.x - sidebar_w - 16.0` 硬算，但**分割线本身也占宽**（且宽度随主题变），
            //   硬编码 16 小于实际占用 ⇒ 主区右端越过窗口边界，最后 16~20px 被裁掉。
            //   改成「**实际还剩多少**」（已扣掉侧栏与分割线），窗口再窄也右对齐贴合。
            let main_w = ui.available_width().max(120.0);
            let (mrect, _) =
                ui.allocate_exact_size(egui::vec2(main_w, avail.y), egui::Sense::hover());
            // 消息区间隙（Mr2109 2026-09-01 定）：左 10 / 右 20（分割线紧贴——右边多留白）
            let inner_w = (mrect.width() - 30.0).max(240.0);
            let inner_rect = egui::Rect::from_min_size(
                egui::pos2(mrect.left() + 10.0, mrect.top()),
                egui::vec2(inner_w, mrect.height()),
            );
            let mut m_ui = ui.new_child(
                egui::UiBuilder::new()
                    .max_rect(inner_rect)
                    .layout(egui::Layout::top_down(egui::Align::Min)),
            );
            self.render_messages(&mut m_ui);
        });
    }

    /// 渲染左侧会话列表
    /// 侧栏窄态：44px 图标轨。点 ▸ 展宽回完整列表。
    fn render_sidebar_rail(&mut self, ui: &mut egui::Ui) {
        ui.vertical_centered(|ui| {
            if ui.button("▸").on_hover_text("展开会话列表").clicked() {
                self.sidebar_w = 200.0;
            }
            ui.add_space(SPACE_SM);
            if ui
                .button(icon_text("plus"))
                .on_hover_text(t!("chat.new_session", icon = ""))
                .clicked()
            {
                self.new_session();
            }
            if ui
                .button(icon_text("arrows-clockwise"))
                .on_hover_text(t!("action.refresh"))
                .clicked()
            {
                self.refresh_sessions();
            }
        });
    }

    fn render_sidebar(&mut self, ui: &mut egui::Ui) {
        // 窄态（图标轨）：只留 展开 / 新建 / 刷新。
        if ui.available_width() < 120.0 {
            self.render_sidebar_rail(ui);
            return;
        }
        ui.horizontal(|ui| {
            if ui
                .button(t!("chat.new_session", icon = icon_text("plus")))
                .clicked()
            {
                self.new_session();
            }
            if ui
                .button(icon_text("arrows-clockwise"))
                .on_hover_text(t!("action.refresh"))
                .clicked()
            {
                self.refresh_sessions();
            }
            // 打开右栏细节抽屉
            if ui.button("▤").on_hover_text("细节（右栏抽屉）").clicked() {
                self.drawer_open = !self.drawer_open;
            }
            // 收起成图标轨（左向箭头）
            if ui
                .button("◂")
                .on_hover_text("收起侧栏（只留图标）")
                .clicked()
            {
                self.sidebar_w = 44.0; // = render() 里的 SIDEBAR_RAIL_W（窄到图标轨）
            }
        });
        ui.separator();
        // 会话搜索框（C6——FTS5——输入即搜）
        let mut do_search = false;
        // 列表错误：明示 + 给重试入口（不能只弹一次 toast 就完事）
        if let Some(err) = self.sessions_err.clone() {
            ui.horizontal_wrapped(|ui| {
                ui.colored_label(
                    egui::Color32::from_rgb(250, 180, 60),
                    egui::RichText::new(format!("⚠ {}", err)).size(9.0),
                );
                if ui.small_button("重试").clicked() {
                    self.sessions_err = None;
                    self.refresh_sessions();
                }
            });
        }
        ui.horizontal(|ui| {
            let resp = ui.add(
                egui::TextEdit::singleline(&mut self.search_query)
                    .hint_text(t!("chat.search_hint", icon = icon_text("magnifying-glass")))
                    .desired_width(140.0),
            );
            if resp.changed() {
                do_search = !self.search_query.trim().is_empty();
            }
            if !self.search_query.trim().is_empty() && ui.button("✕").clicked() {
                self.search_query.clear();
                self.search_results.clear();
                self.search_due = None; // M11: 取消在途防抖
            }
        });
        if do_search {
            let q = self.search_query.trim().to_string();
            if !q.is_empty() {
                // M11(2026-09-10 审计): 记录输入时刻，poll 到点才发（250ms 防抖——原每键一发 FTS5）
                self.search_due = Some((q, now_f64()));
                ui.ctx()
                    .request_repaint_after(std::time::Duration::from_millis(260));
            }
        }
        // 搜索结果（显示在会话列表上方）
        if !self.search_results.is_empty() {
            let mut jump: Option<String> = None;
            ui.separator();
            egui::ScrollArea::vertical()
                .id_salt("chat_search_results")
                .auto_shrink(false)
                .max_height(150.0)
                .show(ui, |ui| {
                    for r in &self.search_results {
                        let sid = r.get("session_id").and_then(|x| x.as_str()).unwrap_or("");
                        let snip = r.get("content").and_then(|x| x.as_str()).unwrap_or("");
                        let label =
                            format!("{} {}", icon_text("magnifying-glass"), truncate(snip, 40));
                        if ui.selectable_label(false, label).clicked() {
                            jump = Some(sid.to_string());
                        }
                    }
                });
            if let Some(sid) = jump {
                self.open_session(sid);
                self.search_results.clear();
            }
        }
        if self.sessions_loading && self.sessions.is_empty() {
            ui.spinner();
            ui.weak(t!("common.loading_dots"));
        }
        // 会话列表（分组：📌 已置顶 / 💬 会话——Hermes sidebar 借鉴——P0）
        // M20(2026-09-10 审计): 取走列表（渲染后归还）——避免每帧整数组深拷贝
        let sessions = std::mem::take(&mut self.sessions);
        let now_secs = now_f64() as i64; // M20: 每帧只取一次（原来每条会话各调一次 SystemTime::now）
        let mut selected: Option<String> = None;
        let mut deleted: Option<String> = None;
        let mut delegate_sid: Option<(String, String)> = None; // v2.5.7 对话→任务: 会话级派任务（id+标题）
        let mut pinned: Option<(String, bool)> = None;
        let mut archived: Option<String> = None;
        let mut renaming: Option<(String, String)> = None;
        let mut rename_commit: Option<(String, String)> = None;
        let streaming_now = self.streaming;
        let active_sid = self.active_session.clone();
        let mut render_group =
            |ui: &mut egui::Ui, group: &str, items: Vec<&Value>, is_main: bool| {
                if items.is_empty() {
                    return;
                }
                // ★ 2026-11-24 Mr2109：不写「方向：」「主对话」「子对话」这类字 ——
                //   靠**样式**分级（主对话更实、子对话缩进弱化），文字标注多余。
                //   group 非空时才画（只留给「未归属」这类必须解释的分组）。
                if !group.is_empty() {
                    ui.weak(egui::RichText::new(group).size(FONT_GROUP));
                    ui.add_space(SPACE_XS);
                }
                // ★ T8（2026-11-23）：主对话在上、子对话在下 —— 先按 kind 稳定排序（main=0）。
                let mut items = items;
                items.sort_by_key(|x| {
                    if x.get("kind").and_then(|k| k.as_str()) == Some("main") {
                        0
                    } else {
                        1
                    }
                });
                for s in items {
                    let id = s.get("id").and_then(|i| i.as_str()).unwrap_or("");
                    let title = s
                        .get("title")
                        .and_then(|t| t.as_str())
                        .map(|x| x.to_string())
                        .unwrap_or_else(|| t!("chat.untitled_session").to_string());
                    let is_active = active_sid.as_deref() == Some(id);
                    // ★ 2026-12-09（侧栏同名缺口）：子对话没有标题时**不再统一叫「新会话」**——
                    //   同一时刻派 4 路，侧栏就是 4 个「新会话」，人根本分不清是哪一路。
                    //   改用后端早就返回的 machine/model 兜底（数据已在 `s` 里，不新增接口）。
                    let kind_for_label = s.get("kind").and_then(|k| k.as_str()).unwrap_or("sub");
                    let alias = s.get("alias").and_then(|a| a.as_str()).unwrap_or("");
                    let label = if !alias.is_empty() {
                        alias.to_string()
                    } else if !title.is_empty() {
                        // 标题由 CLI 写入，常带 `**加粗**`；列表行是纯文本 ⇒ 星号会原样露出（目验发现）
                        Self::strip_md_marks(&title)
                    } else if kind_for_label != "main" {
                        let m_raw = s.get("machine").and_then(|v| v.as_str()).unwrap_or("");
                        let md_raw = s.get("model").and_then(|v| v.as_str()).unwrap_or("");
                        match (m_raw.is_empty(), md_raw.is_empty()) {
                            (false, false) => format!("{} · {}", m_raw, md_raw),
                            (false, true) => m_raw.to_string(),
                            (true, false) => md_raw.to_string(),
                            (true, true) => t!("chat.untitled_session").to_string(),
                        }
                    } else {
                        t!("chat.untitled_session").to_string()
                    };
                    // T8：按会话种类分栏 + 每行徽标（kind 缺省 sub）
                    let kind = s.get("kind").and_then(|k| k.as_str()).unwrap_or("sub");
                    // ★ 2026-11-24 Mr2109：`[主]`/`[子]` 前缀也去掉 —— 字号/颜色/缩进已经分得很清楚，
                    //   前缀是重复信息（"使用者用多了还需要你标注吗"）。kind 仍用于排序与折叠判断。
                    let ts = session_activity_ts(s);
                    let age = format_age(ts, now_secs);
                    let abs = format_abs_time(ts);
                    let running = streaming_now && is_active;
                    // P4-7 会话行（Mr2109 2026-08-31）：单行左对齐——不显示模型行——hover 显示标题+模型+建立时间
                    let row_h = 24.0;
                    let (row_rect, row_resp) = ui.allocate_exact_size(
                        egui::vec2(ui.available_width(), row_h),
                        egui::Sense::click(),
                    );
                    ui.add_space(SPACE_S); // 队列间间距（Mr2109 2026-08-31——每个队列有点间距）
                    let left = row_rect.left() + 4.0;
                    // 选中/悬停背景
                    if is_active {
                        ui.painter()
                            .rect_filled(row_rect, 4.0, ui.visuals().selection.bg_fill);
                    } else if row_resp.hovered() {
                        ui.painter().rect_filled(
                            row_rect,
                            4.0,
                            ui.visuals().widgets.hovered.weak_bg_fill,
                        );
                    }
                    // 运行状态点（生成中 ● 色点）
                    if running {
                        ui.painter().circle_filled(
                            egui::pos2(left - 7.0, row_rect.top() + 7.0),
                            3.5,
                            egui::Color32::from_rgb(250, 180, 60),
                        );
                    }
                    // 标题（P4-9 painter 绝对坐标左对齐 + 字体度量精确截断——保证贴左不居中）
                    let age_w = if !age.is_empty() { 42.0 } else { 4.0 };
                    let title_w = (row_rect.width() - 12.0 - age_w - 6.0).max(30.0);
                    // 层级靠样式：主对话 13px 正常色（更实），子对话 12px 弱化色（更淡）
                    let title_font = egui::FontId::proportional(if is_main { 13.0 } else { 12.0 });
                    let title_color = if is_main {
                        ui.visuals().text_color()
                    } else {
                        ui.visuals().weak_text_color()
                    };
                    // P4-10 行内重命名（TextEdit 替换标题）
                    let is_renaming = self.renaming_id.as_deref() == Some(id);

                    if is_renaming {
                        let te = egui::TextEdit::singleline(&mut self.rename_text)
                            .desired_width(title_w)
                            .font(egui::TextStyle::Body);
                        let r = ui.put(
                            egui::Rect::from_min_size(
                                egui::pos2(left, row_rect.top() + 2.0),
                                egui::vec2(title_w, 18.0),
                            ),
                            te,
                        );
                        if r.lost_focus() && ui.input(|i| i.key_pressed(egui::Key::Enter)) {
                            rename_commit =
                                Some((id.to_string(), self.rename_text.trim().to_string()));
                        }
                        if ui.input(|i| i.key_pressed(egui::Key::Escape)) {
                            self.renaming_id = None;
                        }
                    }
                    // ★ 2026-11-24（Mr2109 定）：**派出去没开工**要能被看见 ——
                    //   子对话刚建出来是 0 条消息，界面上原本和"跑完了"长得一样（静默状态）。
                    //   只在子对话且 0 条消息时打标记；跑起来（有消息）就自动消失。
                    // ★ 2026-11-26（Mr2109 拍板 C 档 · 空转治本）：
                    //   0 消息 + 距上次活动 > 10 分钟 ⇒ 「未开工 · 可清理」，否则仍是「待开工 · 」。
                    //   字段全部来自后端会话元数据（chat_session.go:33 last_activity_at · :34 message_count），
                    //   前端只做展示判定，不写状态（清理动作落后端）。
                    let pending_mark = if kind != "main"
                        && s.get("message_count").and_then(|v| v.as_i64()).unwrap_or(0) == 0
                    {
                        let last = s
                            .get("last_activity_at")
                            .and_then(|v| v.as_f64())
                            .unwrap_or(0.0);
                        let now = std::time::SystemTime::now()
                            .duration_since(std::time::UNIX_EPOCH)
                            .map(|d| d.as_secs_f64())
                            .unwrap_or(0.0);
                        if last > 0.0 && now - last > 600.0 {
                            "未开工 · 可清理 · "
                        } else {
                            "待开工 · "
                        }
                    } else {
                        ""
                    };
                    let mut title_text = if kind != "main" {
                        let machine = s
                            .get("machine")
                            .and_then(|m| m.as_str())
                            .unwrap_or("")
                            .to_string();
                        let step_n = s.get("step_n").and_then(|v| v.as_i64()).unwrap_or(0);
                        let m_disp = if machine.is_empty() {
                            "—".to_string()
                        } else {
                            machine
                        };
                        let step_disp = if step_n > 0 {
                            format!(" · 步{}", step_n)
                        } else {
                            String::new()
                        };
                        format!("{}{}{}{}", pending_mark, label, m_disp, step_disp)
                    } else {
                        format!("{}{}", pending_mark, label)
                    };
                    // 字体度量精确截断（egui galley 测量——中英文混排宽度准确）
                    let measured = ui.fonts_mut(|f| {
                        f.layout_no_wrap(title_text.clone(), title_font.clone(), title_color)
                            .size()
                            .x
                    });
                    if measured > title_w {
                        // ★ 截断必须从 **title_text**（含「待开工 · 」等前缀）重建 ——
                        //   旧码从 `label` 重建，前缀会在截断时被整段丢掉（2026-11-24 实测）。
                        let mut lo = 0usize;
                        let mut hi = title_text.chars().count();
                        while lo < hi {
                            let mid = (lo + hi).div_ceil(2);
                            let t: String = title_text.chars().take(mid).collect();
                            let w = ui.fonts_mut(|f| {
                                f.layout_no_wrap(t, title_font.clone(), title_color)
                                    .size()
                                    .x
                            });
                            if w <= title_w - 12.0 {
                                lo = mid;
                            } else {
                                hi = mid - 1;
                            }
                        }
                        let mut out: String = title_text.chars().take(lo).collect();
                        out.push('…');
                        title_text = out;
                    }
                    if !is_renaming {
                        // ★ GAP-20261209-08：painter 用绝对坐标画，本身不受布局裁剪 —— 窗口拖窄时
                        //   标题会压到右侧时间戳、甚至越过行右界盖住下一行。按行裁剪（右侧让出 age_w）
                        //   ⇒ 无论多窄都不重叠，超出部分直接截断（不缩字号、不换行）。
                        let title_clip = egui::Rect::from_min_max(
                            egui::pos2(row_rect.left(), row_rect.top()),
                            egui::pos2(
                                (row_rect.right() - age_w - 2.0).max(row_rect.left() + 8.0),
                                row_rect.bottom(),
                            ),
                        );
                        ui.painter().with_clip_rect(title_clip).text(
                            egui::pos2(left, row_rect.top() + 2.0),
                            egui::Align2::LEFT_TOP,
                            title_text,
                            title_font,
                            title_color,
                        );
                    }
                    // 相对时间（右侧对齐）
                    if !age.is_empty() {
                        ui.painter().text(
                            egui::pos2(row_rect.right() - 4.0, row_rect.top() + 7.0),
                            egui::Align2::RIGHT_TOP,
                            age,
                            egui::FontId::proportional(10.0),
                            ui.visuals().weak_text_color(),
                        );
                    }
                    if row_resp.clicked() {
                        selected = Some(id.to_string());
                    }
                    // P4-7 hover 显示详细内容：标题 + 调用模型 + 建立时间（Mr2109 2026-08-31）
                    // P4-32 加 source 显示（desktop/cron/agent——Hermes source 对齐）
                    let model = s.get("model").and_then(|t| t.as_str()).unwrap_or("");
                    let source = s
                        .get("source")
                        .and_then(|t| t.as_str())
                        .unwrap_or("desktop");
                    let source_label: String = match source {
                        "cron" => t!("chat.source_cron").to_string(),
                        "agent" => t!("chat.source_agent").to_string(),
                        "api" => t!("chat.source_api").to_string(),
                        _ => t!("chat.source_desktop").to_string(),
                    };
                    let hover_text = if !model.is_empty() {
                        t!(
                            "chat.session_tip_model",
                            label = label,
                            source = source_label,
                            model = short_model(model),
                            time = abs
                        )
                        .to_string()
                    } else {
                        t!(
                            "chat.session_tip",
                            label = label,
                            source = source_label,
                            time = abs
                        )
                        .to_string()
                    };
                    // ★ GAP-20261209-08：会话标题可能是一整段任务描述 ⇒ 不设上限的 tooltip 会铺成
                    //   一大块盖住下面好几行（实测截图）。限宽 320 + 截 160 字，只作定位用。
                    let hover_short: String = if hover_text.chars().count() > 160 {
                        hover_text.chars().take(160).collect::<String>() + "…"
                    } else {
                        hover_text
                    };
                    row_resp.clone().on_hover_ui(|ui| {
                        ui.set_max_width(320.0);
                        ui.label(hover_short);
                    });
                    row_resp.context_menu(|ui| {
                        // P4-33 右键菜单：复制ID / 重命名 / 置顶 / 归档 / 删除
                        if ui
                            .button(t!("chat.copy_id", icon = icon_text("copy")))
                            .clicked()
                        {
                            ui.ctx().copy_text(id.to_string());
                            ui.close();
                        }
                        // P4-10 重命名（行内编辑）
                        if ui
                            .button(t!("action.rename_icon", icon = icon_text("pencil-simple")))
                            .clicked()
                        {
                            renaming = Some((id.to_string(), label.to_string()));
                            ui.close();
                        }
                        if ui
                            .button(if is_pinned_for(s) {
                                t!("chat.unpin", icon = icon_text("push-pin")).to_string()
                            } else {
                                t!("action.pin_icon", icon = icon_text("push-pin")).to_string()
                            })
                            .clicked()
                        {
                            pinned = Some((id.to_string(), !is_pinned_for(s)));
                            ui.close();
                        }
                        if ui
                            .button(t!("action.archive", icon = icon_text("archive")))
                            .clicked()
                        {
                            archived = Some(id.to_string());
                            ui.close();
                        }
                        if ui
                            .button(format!("{} {}", icon_text("trash"), t!("action.delete")))
                            .clicked()
                        {
                            deleted = Some(id.to_string());
                            ui.close();
                        }
                        // v2.5.7 对话→任务集成: 派任务（整个对话为任务来源——后端附最后用户请求）
                        if ui
                            .button(t!("chat.delegate_task", icon = icon_text("rocket-launch")))
                            .clicked()
                        {
                            delegate_sid = Some((id.to_string(), label.to_string()));
                            ui.close();
                        }
                    });
                }
            };
        let mut main_items: Vec<&Value> = Vec::new();
        let mut sub_items: Vec<&Value> = Vec::new();
        for s in &sessions {
            let kind = s.get("kind").and_then(|k| k.as_str()).unwrap_or("sub");
            if kind == "main" {
                main_items.push(s);
            } else {
                sub_items.push(s);
            }
        }
        egui::ScrollArea::vertical()
            .id_salt("chat_sidebar")
            .auto_shrink(false)
            .show(ui, |ui| {
                // ── 树形侧栏（2026-11-24 Mr2109 定 · 设计-主对话树 v0.4 §〇）──
                // 「哪个主对话产生的子对话，就排在哪个主对话的下面」。
                // 归属靠 parent_session_id（硬关系），不靠列表排序猜。
                let mut placed: std::collections::HashSet<String> =
                    std::collections::HashSet::new();
                for m in &main_items {
                    let mid = m
                        .get("id")
                        .and_then(|x| x.as_str())
                        .unwrap_or("")
                        .to_string();

                    let kids: Vec<&Value> = sub_items
                        .iter()
                        .filter(|s| {
                            s.get("parent_session_id").and_then(|x| x.as_str())
                                == Some(mid.as_str())
                        })
                        .copied()
                        .collect();
                    // 主对话行（恒在最上，不可折叠掉自己）
                    // 抬头 = **方向名**（Mr2109 2026-11-24）：多个方向时靠它区分，不写"主对话"这种类型名
                    render_group(ui, "", vec![*m], true);
                    if !kids.is_empty() {
                        for k in &kids {
                            if let Some(kid) = k.get("id").and_then(|x| x.as_str()) {
                                placed.insert(kid.to_string());
                            }
                        }
                        egui::CollapsingHeader::new(format!("{}", kids.len()))
                            .id_salt(("kids_hdr", mid.clone()))
                            .default_open(true)
                            .show(ui, |ui| {
                                ui.indent(("kids_indent", mid.clone()), |ui| {
                                    render_group(ui, "", kids.clone(), false);
                                });
                            });
                    }
                    ui.add_space(SPACE_M);
                }
                // 历史孤儿：早期手建的 sub（parent 为空或 parent 不是现有主对话）⇒ 单列，不猜归属
                let orphans: Vec<&Value> = sub_items
                    .iter()
                    .filter(|s| {
                        let id = s.get("id").and_then(|x| x.as_str()).unwrap_or("");
                        !placed.contains(id)
                    })
                    .copied()
                    .collect();
                if !orphans.is_empty() {
                    render_group(ui, "未归属", orphans, false);
                }
            });
        if let Some((pid, pin)) = pinned {
            // M09(2026-09-10 审计): 不再发起即刷新（竞态）——poll 成功后刷新
            // M28: 入队（不覆盖前一个句柄）
            self.pin_pending.push(api::chat_set_pinned_async(pid, pin));
        }
        // P4-10 重命名（进入行内编辑）
        if let Some((rid, rtext)) = renaming {
            self.renaming_id = Some(rid);
            self.rename_text = rtext;
        }
        // P4-10 重命名提交（Enter 确认）
        if let Some((rid, new_title)) = rename_commit {
            if !new_title.is_empty() {
                let sid = rid.clone();
                self.rename_pending = Some(api::chat_rename_session_async(sid, new_title));
            }
            self.renaming_id = None;
        }
        if let Some(id) = selected {
            self.open_session(id);
        }
        if let Some(id) = archived {
            // M09(2026-09-10 审计): 不再发起即刷新（竞态）——poll 成功后刷新
            // M28: 入队（不覆盖前一个句柄）
            self.archive_pending
                .push(api::chat_set_archived_async(id, true));
        }
        if let Some(id) = deleted {
            if self.active_session.as_deref() == Some(&id) {
                self.active_session = None;
                self.messages.clear();
            }
            // M10(2026-09-10 审计): 保存句柄由 poll 消费（Ok(false) 也算失败；成功后再刷新）
            self.delete_pending = Some(api::delete_chat_session_async(id));
        }
        // v2.5.7 对话→任务: 会话级派任务（POST /api/tasks——带 parent_session_id——后端附最后用户请求）
        if let Some((sid, label)) = delegate_sid {
            let model = self.current_model.clone();
            let desc = t!("chat.delegate_desc", label = label).to_string();
            self.delegate_pending = Some(api::chat_delegate_task_async(desc, model, Some(sid)));
        }
        // ★ UI 会话分页（GAP-20261029-07 另一半）：本页取满 ⇒ 给「加载更多」
        if sessions.len() >= Self::SESSIONS_PAGE as usize && !self.sessions_loading {
            ui.add_space(SPACE_SM);
            if ui.button(t!("chat.load_more")).clicked() {
                self.load_more_sessions(sessions.len());
            }
        }
        // M20: 归还会话列表（本帧借用结束）
        self.sessions = sessions;
    }

    /// 渲染右侧消息区
    fn render_messages(&mut self, ui: &mut egui::Ui) {
        if self.active_session.is_none() {
            ui.add_space(SPACE_XXL);
            ui.centered_and_justified(|ui| {
                ui.weak(t!("chat.start_hint"));
            });
            return;
        }
        // ── 顶部状态条（S4）── 作用域 = **本会话**（不含其他子对话：界面不假装知道它们的死活）
        // 三态来源（每条都在盘上可查）：
        //   在跑 = 有工具正在执行（stream_tool 有值）
        //   卡住 = 心跳 8 秒没推进（tool_ping 每 2s 推进 stream_tool_elapsed）
        //   需你 = app 层按任务队列算好传进来（F1 · 2026-12-01 接线）
        // 「完成」仍恒 0：本会话的「算完成」缺一个权威口径 ⇒ 宁可留白，不许编。
        {
            let now = ui.input(|i| i.time);
            let running = self.stream_tool.is_some();
            if !running || self.hb_elapsed_seen != self.stream_tool_elapsed {
                self.hb_elapsed_seen = self.stream_tool_elapsed;
                self.hb_seen_at = now;
            }
            let stuck = super::status_bar::is_stuck(running, Some(self.hb_seen_at), now);
            let summary = super::status_bar::StatusSummary {
                needs_you: self.needs_you,
                step_done: self.step_done,
                step_total: self.step_total,
                running: u8::from(running && !stuck) as usize,
                stuck: u8::from(stuck) as usize,
                done: 0,
            };
            super::status_bar::draw(ui, &summary, self.needs_you_stale);
            ui.separator();
        }
        if self.messages_loading && self.messages.is_empty() {
            ui.add_space(SPACE_XL);
            ui.spinner();
            ui.weak(t!("common.loading_dots"));
            return;
        }
        // M13(2026-09-10 审计): 会话详情加载失败 → 明示 + 重试入口（原来失败后永久空白无提示）
        if self.session_load_failed && self.messages.is_empty() {
            ui.add_space(SPACE_XL);
            ui.weak(t!("chat.load_messages_failed"));
            if ui
                .button(t!("chat.reload_icon", icon = icon_text("arrows-clockwise")))
                .clicked()
            {
                if let Some(sid) = self.active_session.clone() {
                    self.session_load_failed = false;
                    self.messages_loading = true;
                    self.session_pending = Some(api::fetch_chat_session_async(sid));
                }
            }
            return;
        }
        // 错误提示
        if let Some(err) = self.send_error.clone() {
            ui.colored_label(egui::Color32::from_rgb(220, 80, 80), format!("⚠️ {}", err));
            ui.add_space(SPACE_SM);
        }
        // M19(2026-09-10 审计): 缓存上限（长会话/多轮——原无上限单调增长）
        if self.msg_md_cache.len() > 512 {
            self.msg_md_cache.clear();
        }
        // 消息流（ScrollArea + P4-29 虚拟列表——长对话只渲染视口±over_scan——恒定渲染成本）
        let msgs = self.messages.clone();
        let streaming = self.streaming;
        // 压缩·16：压缩边界对位表（摘要行 id → 被压条数）
        // 只用 compact-log 既有字段：dropped_ids 的长度就是「压缩了几条」。
        // 注意：不得拿 pre_message_count 顶替（那是压缩前总数，会把总数标成"被压条数"）。
        let mut boundaries: std::collections::HashMap<i64, usize> =
            std::collections::HashMap::new();
        for snap in &self.compact_log {
            let row = snap
                .get("summary_row_id")
                .and_then(|x| x.as_i64())
                .unwrap_or(0);
            if row <= 0 {
                continue;
            }
            let dropped = snap
                .get("dropped_ids")
                .and_then(|x| x.as_array())
                .map(|a| a.len())
                .unwrap_or(0);
            if dropped == 0 {
                continue;
            }
            boundaries.insert(row, dropped);
        }
        let avail_h = ui.available_height();
        // 2026-09-10 修复"无法滚到最底"(之二)：composer 高度按实际内容动态估算——
        // 固定 60 在 多行草稿/队列 chips/恢复横幅 时偏小 → 消息区预留过高 → 末行落到窗口外(看着像滚不到底)
        let input_rows = self.input.lines().count().clamp(1, 8) as f32;
        let mut composer_h = 46.0 + input_rows * 19.0;
        composer_h += 22.0 * self.queue.len() as f32; // C1 队列 chips
        if self.resume_hint.is_some() {
            composer_h += 26.0; // D3 恢复横幅
        }
        if self.send_error.is_some() {
            composer_h += 20.0; // 提示行（已引导/错误）
        }
        let scroll_h = (avail_h - composer_h - 16.0).max(120.0);
        // 时间线分组预计算（P1——间隔 >30 分钟插时间标签——每条消息前是否有标签）
        let mut timeline: Vec<bool> = Vec::with_capacity(msgs.len());
        let mut last_ts: Option<f64> = None;
        for m in &msgs {
            let ts = m.get("timestamp").and_then(|t| t.as_f64()).unwrap_or(0.0);
            let show = if let Some(lt) = last_ts {
                ts > 0.0 && lt > 0.0 && ts - lt > 1800.0
            } else {
                false
            };
            timeline.push(show);
            if ts > 0.0 {
                last_ts = Some(ts);
            }
        }
        let mut action: Option<MsgAction> = None;
        egui::ScrollArea::vertical()
            .id_salt("chat_messages")
            .auto_shrink(false)
            .max_height(scroll_h)
            .stick_to_bottom(true) // P4-31 新消息/流式块自动滚底（虚拟化后内容撑高——不自动到底流式不可见）
            .show(ui, |ui| {
                // 拆借字段（虚拟列表闭包 FnMut 内无 &mut self 冲突——P4-29）
                let msg_md_cache = &mut self.msg_md_cache;
                let editing_id = &mut self.editing_id;
                let editing_content = &mut self.editing_content;
                let thinking_open = &mut self.thinking_open;
                let tools_open = &mut self.tools_open;
                let speaking_id = &mut self.speaking_id;
                let compact_open = &mut self.compact_open;
                // 2026-09-10 修复"无法滚到最底"：虚拟列表高度缓存与真实内容不一致
                // （硬换行后消息变高、流式增长 → 估算高度偏小 → ScrollArea 内容高 < 实际 → 底部不可达）
                // 策略：常规渲染（≤300 条，永远正确）；超长对话才走虚拟列表
                let mut render_one =
                    |ui: &mut egui::Ui, i: usize, action: &mut Option<MsgAction>| -> usize {
                        if let Some(show) = timeline.get(i) {
                            if *show {
                                ui.add_space(SPACE_L);
                                let ts = msgs[i]
                                    .get("timestamp")
                                    .and_then(|t| t.as_f64())
                                    .unwrap_or(0.0);
                                ui.weak(
                                    egui::RichText::new(format!("── {} ──", format_time(ts)))
                                        .size(FONT_GROUP),
                                );
                                ui.add_space(SPACE_SM);
                            }
                        }
                        // 压缩·16：压缩边界分隔条——命中摘要行就整行渲染为分隔条 + 可展开摘要，
                        // 不再画普通气泡（时间标签仍照旧先画，其余行渲染逻辑一行未动）。
                        let mid = msgs[i].get("id").and_then(|x| x.as_i64()).unwrap_or(-1);
                        if let Some(dropped) = boundaries.get(&mid).copied() {
                            let body = msgs[i]
                                .get("content")
                                .and_then(|c| c.as_str())
                                .unwrap_or("")
                                .trim_start_matches("【历史摘要】");
                            Self::render_compact_boundary(ui, mid, dropped, body, compact_open);
                            return 1;
                        }
                        if let Some(a) = Self::render_message(
                            ui,
                            &msgs[i],
                            &mut MsgRenderCtx {
                                msg_md_cache,
                                streaming,
                                editing_id,
                                editing_content,
                                thinking_open,
                                tools_open,
                                speaking_id,
                                reactions: &mut self.reactions,
                                reacting_id: &mut self.reacting_id,
                            },
                        ) {
                            *action = Some(a);
                        }
                        1
                    };
                if msgs.len() > 300 {
                    self.vlist
                        .ui_custom_layout(ui, msgs.len(), |ui, i| render_one(ui, i, &mut action));
                } else {
                    for i in 0..msgs.len() {
                        render_one(ui, i, &mut action);
                    }
                }
                // 生成中的 assistant 消息（流式实时显示——C3）
                if streaming {
                    // P4-39 T5: 上下文压缩进行中（compacting 事件——Hermes TurnActivityIndicator 风格）
                    if self.stream_compacting {
                        ui.horizontal(|ui| {
                            ui.label(icon_text("compress"));
                            ui.spinner();
                            ui.weak(egui::RichText::new(t!("chat.compacting")).size(FONT_MONO));
                        });
                        ui.add_space(SPACE_SM);
                    }
                    // P4-35 工具执行中状态（tool_start 事件——"🔧 bash 执行中…"——等待有反馈）
                    if let Some(tool) = self.stream_tool.clone() {
                        ui.horizontal(|ui| {
                            ui.label(icon_text("robot"));
                            ui.spinner();
                            // P4-36 心跳计时（tool_ping 事件——"执行中…（N 秒）"——每 2s 更新）
                            ui.weak(
                                egui::RichText::new(t!(
                                    "chat.tool_executing",
                                    tool = tool,
                                    secs = self.stream_tool_elapsed
                                ))
                                .size(FONT_MONO),
                            );
                        });
                        ui.add_space(SPACE_SM);
                    }
                    ui.horizontal_wrapped(|ui| {
                        ui.label(icon_text("robot"));
                        egui::Frame::new()
                            .fill(ui.visuals().faint_bg_color)
                            .corner_radius(8.0)
                            .inner_margin(egui::Margin::same(8))
                            .show(ui, |ui| {
                                // P4-30 思考实时流式显示（Mr2109: 思考不是实时流式——根因: truncate 前 60 字
                                // 显示固定——实际后端逐 token 流式——改为尾部实时滚动 + 可展开全文）
                                if !self.stream_reasoning.is_empty() {
                                    let rn = self.stream_reasoning.chars().count();
                                    let sopen = self.thinking_open.contains(&STREAM_THINKING_KEY);
                                    if sopen {
                                        // 展开：全文实时流式（ScrollArea 自动滚底——Hermes/Claude 风格）
                                        egui::ScrollArea::vertical()
                                            .id_salt("stream_reasoning")
                                            .max_height(220.0)
                                            .auto_shrink(false)
                                            .stick_to_bottom(true)
                                            .show(ui, |ui| {
                                                // P4-31 思考内容 md 渲染（CommonMarkViewer——与消息同款）
                                                let cache = msg_md_cache
                                                    .entry(STREAM_REASONING_KEY)
                                                    .or_default();
                                                CommonMarkViewer::new()
                                                    .render_math_fn(Some(&render_math))
                                                    .show(
                                                        ui,
                                                        cache,
                                                        &md_preprocess_cached(
                                                            &self.stream_reasoning,
                                                        ),
                                                    );
                                            });
                                    } else {
                                        // 折叠：实时尾部 60 字（滚动更新——看得见思考在动）+ 字数
                                        let tail: String = self
                                            .stream_reasoning
                                            .chars()
                                            .rev()
                                            .take(60)
                                            .collect::<Vec<_>>()
                                            .into_iter()
                                            .rev()
                                            .collect();
                                        if ui
                                            .button(t!(
                                                "chat.thinking_chars",
                                                icon = icon_text("brain"),
                                                n = rn
                                            ))
                                            .clicked()
                                        {
                                            self.thinking_open.insert(STREAM_THINKING_KEY);
                                        }
                                        ui.weak(
                                            egui::RichText::new(tail.to_string()).size(11.0).weak(),
                                        );
                                    }
                                }
                                if self.stream_content.is_empty() && self.stream_tool.is_none() {
                                    // P4-35 思考等待计时器（Hermes TurnActivityIndicator 简化——卡没卡一眼知道）
                                    let wait = (now_f64() - self.stream_started).max(0.0);
                                    ui.spinner();
                                    ui.weak(
                                        egui::RichText::new(t!(
                                            "chat.thinking_secs",
                                            secs = format!("{:.0}", wait)
                                        ))
                                        .size(FONT_MONO),
                                    );
                                } else if self.stream_content.is_empty() {
                                    ui.spinner();
                                    ui.weak(t!("chat.tool_running"));
                                } else {
                                    // D1 流式内容也 Markdown 渲染（P4-29 用拆借的 cache——闭包内无 self 冲突）
                                    let cache = msg_md_cache.entry(STREAM_CONTENT_KEY).or_default();
                                    CommonMarkViewer::new()
                                        .render_math_fn(Some(&render_math))
                                        .show(
                                            ui,
                                            cache,
                                            &md_preprocess_cached(&self.stream_content),
                                        );
                                }
                            });
                    });
                    ui.add_space(SPACE_M);
                }
            });
        // C7 消息操作执行（复制/重试/派单）——ScrollArea 外（P4-29 拆借结束后——无 &mut self 冲突）
        if let Some(a) = action {
            match a {
                MsgAction::Copy(text) => {
                    ui.ctx().copy_text(text);
                }
                MsgAction::Retry(_text) => {
                    // C3: 重试 = 真重生成（软删末条回复重跑——不再追加重复 user 消息）
                    if let Some(sid) = self.active_session.clone() {
                        self.regen_pending = Some(api::chat_regenerate_async(sid));
                    }
                }
                MsgAction::Delegate(text) => {
                    let model = self.current_model.clone();
                    let psid = self.active_session.clone();
                    self.delegate_pending = Some(api::chat_delegate_task_async(text, model, psid));
                    self.send_error = Some(
                        t!("chat.delegated_queue", icon = icon_text("rocket-launch")).to_string(),
                    );
                }
                MsgAction::JumpPointer {
                    session_id,
                    around_id,
                } => {
                    self.pointer_pending =
                        Some(api::fetch_chat_window_async(session_id, around_id));
                }
            }
        }
        // 底部输入区（C5 模型胶囊 + D3 图片 + 输入 + 发送）——2026-09-09 Hermes 化(发送/停止声明内移输入区块)
        ui.separator();
        // D3/P2 已选图片 chips（多图——Hermes 多附件借鉴）
        if !self.pending_images.is_empty() {
            ui.horizontal_wrapped(|ui| {
                let mut remove: Option<usize> = None;
                for (i, (_, name)) in self.pending_images.iter().enumerate() {
                    let label = format!("{} {}", icon_text("image"), truncate(name, 18));
                    if ui.small_button(label).clicked() {
                        remove = Some(i);
                    }
                }
                if let Some(i) = remove {
                    self.pending_images.remove(i);
                }
            });
        }
        // D3: 上次未完成轮次恢复提示
        if let Some((sid, user, partial)) = self.resume_hint.clone() {
            ui.horizontal_wrapped(|ui| {
                ui.colored_label(
                    egui::Color32::from_rgb(250, 180, 60),
                    egui::RichText::new(t!("chat.unfinished_warn", text = truncate(&user, 24)))
                        .size(11.0),
                );
                if !partial.is_empty() {
                    ui.weak(
                        egui::RichText::new(t!(
                            "chat.generated_chars",
                            n = partial.chars().count()
                        ))
                        .size(FONT_GROUP),
                    );
                }
                if ui
                    .small_button(t!("chat.continue_ask"))
                    .on_hover_text(&user)
                    .clicked()
                {
                    self.active_session = Some(sid.clone());
                    self.session_pending = Some(api::fetch_chat_session_async(sid.clone()));
                    self.input = user.clone();
                    Self::clear_inflight();
                    self.resume_hint = None;
                }
                if ui.small_button(t!("chat.discard")).clicked() {
                    Self::clear_inflight();
                    self.resume_hint = None;
                }
            });
        }
        // C1(2026-09-10): 排队消息 chips（生成中入队——点击移除）
        if !self.queue.is_empty() {
            ui.horizontal_wrapped(|ui| {
                ui.weak(
                    egui::RichText::new(t!("chat.queue_count", n = self.queue.len())).size(11.0),
                );
                let mut remove: Option<usize> = None;
                for (i, q) in self.queue.iter().enumerate() {
                    if ui
                        .small_button(format!("{}. {}", i + 1, truncate(q, 14)))
                        .on_hover_text(q)
                        .clicked()
                    {
                        remove = Some(i);
                    }
                }
                if let Some(i) = remove {
                    self.queue.remove(i);
                }
            });
        }
        // P0 编辑模式（Hermes user-edit 借鉴——编辑框在输入区上方）
        if let Some(mid) = self.editing_id {
            let mut cancel_edit = false;
            let mut save_edit = false;
            // ② 富文本快捷工具栏（挂起清单②——markdown 片段插入编辑缓冲——光标跟踪 API 深——先尾部插最小版）
            let mut md_insert: Option<&str> = None;
            ui.horizontal(|ui| {
                ui.weak(
                    egui::RichText::new(t!(
                        "chat.edit_message",
                        icon = icon_text("pencil-simple"),
                        id = mid
                    ))
                    .size(11.0),
                );
                ui.weak(egui::RichText::new(t!("chat.format_label")).size(FONT_GROUP));
                if ui
                    .small_button("B")
                    .on_hover_text(t!("chat.md_bold"))
                    .clicked()
                {
                    md_insert = Some("****");
                }
                if ui
                    .small_button("I")
                    .on_hover_text(t!("chat.md_italic"))
                    .clicked()
                {
                    md_insert = Some("**");
                }
                if ui
                    .small_button("<>")
                    .on_hover_text(t!("chat.md_code"))
                    .clicked()
                {
                    md_insert = Some("``");
                }
                if ui
                    .small_button("{}")
                    .on_hover_text(t!("chat.md_codeblock"))
                    .clicked()
                {
                    md_insert = Some("\n```\n\n```\n");
                }
                if ui
                    .small_button("•")
                    .on_hover_text(t!("chat.md_list"))
                    .clicked()
                {
                    md_insert = Some("\n- ");
                }
                if ui
                    .small_button("🔗")
                    .on_hover_text(t!("chat.md_link"))
                    .clicked()
                {
                    md_insert = Some("[](url)");
                }
                if ui
                    .small_button(">")
                    .on_hover_text(t!("chat.md_quote"))
                    .clicked()
                {
                    md_insert = Some("\n> ");
                }
                ui.with_layout(egui::Layout::right_to_left(egui::Align::Center), |ui| {
                    if ui
                        .small_button("✕")
                        .on_hover_text(t!("action.cancel"))
                        .clicked()
                    {
                        cancel_edit = true;
                    }
                });
            });
            if let Some(frag) = md_insert {
                self.editing_content.push_str(frag);
            }
            let eresp = ui.add(
                egui::TextEdit::multiline(&mut self.editing_content)
                    .desired_rows(2)
                    .hint_text(t!("chat.edit_hint"))
                    .desired_width(ui.available_width() - 80.0),
            );
            let eenter = eresp.lost_focus()
                && ui.input(|i| i.key_pressed(egui::Key::Enter))
                && !ui.input(|i| i.modifiers.shift);
            if ui
                .small_button(t!("action.save_icon", icon = icon_text("floppy-disk")))
                .clicked()
            {
                save_edit = true;
            }
            if eenter {
                save_edit = true;
            }
            if cancel_edit {
                self.editing_id = None;
                self.editing_content.clear();
            }
            if save_edit {
                let c = self.editing_content.trim().to_string();
                if !c.is_empty() {
                    // C3: 编辑即截断（软删其后消息）——成功后由 poll 触发重生成重跑
                    self.edit_pending = Some(api::chat_edit_message_async(mid, c, true));
                    self.editing_id = None;
                    self.editing_content.clear();
                }
            }
        }
        {
            // Hermes 式输入区（2026-09-09 设计稿:限宽居中 + 圆角16 玻璃容器 + 输入行内右控件）
            // 对标 Hermes composer-root: rounded-2xl + 行内 [模型pill | 发送/停止] + Enter 发送
            let avail_w = ui.available_width();
            let cw = avail_w.min(860.0);
            let side = ((avail_w - cw) * 0.5).max(0.0);
            // 聚焦描边(上帧 focus——仿 Hermes composer-ring 动态强度)
            let ring = if self.composer_focus {
                ui.visuals().widgets.active.bg_stroke.color
            } else {
                ui.visuals()
                    .widgets
                    .noninteractive
                    .bg_stroke
                    .color
                    .gamma_multiply(0.7)
            };
            // 模型胶囊数据(行内右控件用——克隆避免嵌套闭包借用 self)
            let models = self.models.clone();
            let cur = self.current_model.clone();
            let mut new_model: Option<String> = None;
            let default_model = self.default_model.clone();
            let mut set_default_clicked = false;
            let mut resp_out: Option<egui::Response> = None;
            let mut stop_clicked = false;
            let mut send_clicked = false;
            let mut pick_image_clicked = false; // ③-3：选图片按钮（此前 pick_image() 无调用点）
                                                // 居中限宽:精确 allocate cw 宽度(水平 side 偏移 + 行内定宽块——修正不居中)
            let input_frame = egui::Frame::new()
                .fill(ui.visuals().extreme_bg_color.gamma_multiply(0.35))
                .stroke(egui::Stroke::new(1.0, ring))
                .corner_radius(16.0)
                .inner_margin(egui::Margin {
                    left: 12,
                    right: 8,
                    top: 8,
                    bottom: 8,
                });
            // 预估容器高(行数驱动——cursor 推进准确,不留大空白)
            let est_rows = (self.input.lines().count().max(1)).clamp(1, 8) as f32;
            let est_h = 36.0 + est_rows * 19.0;
            ui.horizontal(|ui| {
                ui.add_space(side);
                ui.allocate_ui_with_layout(
                    egui::vec2(cw, est_h),
                    egui::Layout::top_down(egui::Align::Min),
                    |ui| {
                        input_frame.show(ui, |ui| {
                            ui.horizontal(|ui| {
                                // 输入:自动增高 1..8 行（Hermes contentEditable 同感）
                                let rows = (self.input.lines().count()).clamp(1, 8);
                                let in_w = (cw - 250.0 - 16.0).max(160.0);
                                resp_out = Some(
                                    ui.add(
                                        egui::TextEdit::multiline(&mut self.input)
                                            .desired_rows(rows)
                                            .frame(egui::Frame::NONE)
                                            .hint_text(t!("chat.input_hint"))
                                            .desired_width(in_w)
                                            .return_key(egui::KeyboardShortcut::new(
                                                egui::Modifiers::SHIFT,
                                                egui::Key::Enter,
                                            )),
                                    ),
                                );
                                let can_send = !self.input.trim().is_empty();
                                // 行内右控件（Hermes ml-auto 同感:发送/停止最右,模型胶囊其左）
                                ui.with_layout(
                                    egui::Layout::right_to_left(egui::Align::Center),
                                    |ui| {
                                        if streaming {
                                            if ui
                                                .button(t!(
                                                    "chat.stop_icon",
                                                    icon = icon_text("stop")
                                                ))
                                                .on_hover_text(t!("chat.stop_tip"))
                                                .clicked()
                                            {
                                                stop_clicked = true;
                                            }
                                        } else {
                                            let sbtn = ui.add_enabled(
                                                can_send,
                                                egui::Button::new(t!(
                                                    "chat.send_icon",
                                                    icon = icon_text("send")
                                                )),
                                            );
                                            if sbtn.on_hover_text(t!("chat.send_tip")).clicked() {
                                                send_clicked = true;
                                            }
                                        }
                                        // ③-3：选图片入口（此前 pick_image() 无调用点——功能不可达）
                                        let ibtn = ui.add(egui::Button::new(t!(
                                            "chat.pick_image_icon",
                                            icon = icon_text("image")
                                        )));
                                        if ibtn.on_hover_text(t!("chat.pick_image_tip")).clicked() {
                                            pick_image_clicked = true;
                                        }
                                        egui::ComboBox::from_id_salt("chat_model_pill")
                                            .selected_text(format!(
                                                "{} {}",
                                                icon_text("brain"),
                                                short_model(&cur)
                                            ))
                                            .width(140.0)
                                            .show_ui(ui, |ui| {
                                                for m in &models {
                                                    if ui.selectable_label(*m == cur, m).clicked() {
                                                        new_model = Some(m.clone());
                                                    }
                                                }
                                                if !models.contains(&cur)
                                                    && ui.selectable_label(true, &cur).clicked()
                                                {
                                                    new_model = Some(cur.clone());
                                                }
                                            })
                                            .response
                                            .on_hover_text(t!("chat.current_model", model = cur));
                                        // ★ 设为对话默认（2026-11-23 · 与 CLI `zerg chat default` 同源）：
                                        //   当前模型已是默认 ⇒ 只显示「默认」小标；否则给一个按钮。
                                        if default_model.as_deref() == Some(cur.as_str()) {
                                            ui.label(
                                                egui::RichText::new("默认").small().weak(),
                                            )
                                            .on_hover_text(format!(
                                                "对话默认模型 = {}（改动立即生效，不需重启）",
                                                cur
                                            ));
                                        } else if ui
                                            .add(egui::Button::new(
                                                egui::RichText::new("设为默认").small(),
                                            ))
                                            .on_hover_text(format!(
                                                "把 {} 设为对话默认模型（写 chat-default-model.json）",
                                                cur
                                            ))
                                            .clicked()
                                        {
                                            set_default_clicked = true;
                                        }
                                    },
                                );
                            });
                        });
                    },
                );
            });
            self.composer_focus = resp_out.as_ref().is_some_and(|r| r.has_focus());
            // Enter=发送 / Shift+Enter=换行（行内 resp 已捕获——以下方法体直序避免嵌套借用）
            let enter = resp_out.as_ref().is_some_and(|r| r.has_focus())
                && ui.input(|i| i.key_pressed(egui::Key::Enter))
                && !ui.input(|i| i.modifiers.shift);
            // 模型切换（闭包外执行——避免嵌套 &mut self）
            if let Some(nm) = new_model {
                self.switch_model(nm);
            }
            if set_default_clicked {
                self.set_default_model();
            }
            if let Some(resp) = &resp_out {
                if resp.has_focus() {
                    // P2 粘贴图片（Cmd+V 读剪贴板 PNG——JXA——Hermes paste-to-focus 借鉴）
                    if ui.input(|i| i.modifiers.command && i.key_pressed(egui::Key::V)) {
                        // M21(2026-09-10 审计): osascript 读剪贴板移出 UI 线程（原同步阻塞——⌘V 卡顿）
                        self.paste_clipboard_async();
                    }
                    // P1 输入历史（↑↓ 浏览）
                    if ui.input(|i| i.key_pressed(egui::Key::ArrowUp))
                        && !self.input_history.is_empty()
                    {
                        let n = self.input_history.len();
                        let idx = match self.history_idx {
                            Some(i) if i > 0 => i - 1,
                            _ => n - 1,
                        };
                        self.history_idx = Some(idx);
                        self.input = self.input_history[idx].clone();
                    }
                    if ui.input(|i| i.key_pressed(egui::Key::ArrowDown)) {
                        if let Some(i) = self.history_idx {
                            if i + 1 < self.input_history.len() {
                                let ni = i + 1;
                                self.history_idx = Some(ni);
                                self.input = self.input_history[ni].clone();
                            } else {
                                self.history_idx = None;
                                self.input.clear();
                            }
                        }
                    }
                }
            }
            // P1 斜杠命令（/new /clear /delegate）
            self.slash_open = self.input.starts_with('/') && !self.streaming;
            if self.slash_open {
                let cmd = self.input.trim().to_string();
                let mut picked: Option<String> = None;
                egui::Frame::new()
                    .fill(ui.visuals().extreme_bg_color)
                    .corner_radius(6.0)
                    .inner_margin(egui::Margin::same(6))
                    .show(ui, |ui| {
                        ui.weak(egui::RichText::new(t!("chat.commands_label")).size(11.0));
                        let cmds = [
                            ("/new", t!("chat.cmd_new").to_string()),
                            ("/clear", t!("chat.cmd_clear").to_string()),
                            ("/delegate", t!("chat.cmd_delegate").to_string()),
                        ];
                        for (k, desc) in cmds {
                            if ui.button(format!("{}  {}", k, desc)).clicked() {
                                picked = Some(k.to_string());
                            }
                        }
                    });
                if let Some(pl) = picked {
                    match pl.as_str() {
                        "/new" => {
                            self.new_session();
                            self.input.clear();
                        }
                        "/clear" => self.input.clear(),
                        "/delegate" => {
                            let rest = cmd.trim_start_matches("/delegate").trim().to_string();
                            if !rest.is_empty() {
                                let model = self.current_model.clone();
                                let psid = self.active_session.clone();
                                self.delegate_pending =
                                    Some(api::chat_delegate_task_async(rest, model, psid));
                                self.send_error = Some(
                                    t!("chat.delegated_queue", icon = icon_text("rocket-launch"))
                                        .to_string(),
                                );
                            }
                            self.input.clear();
                        }
                        _ => {}
                    }
                    self.slash_open = false;
                }
            }
            // 回车发送（行内发送钮同效）
            if enter && !streaming {
                self.paused_hint = false;
                send_clicked = true;
            }
            // 行内停止/发送处理
            if stop_clicked {
                self.stop();
            }
            if pick_image_clicked {
                self.pick_image();
            }
            if send_clicked {
                self.send();
            }
        }
        // P2 底部状态栏（Hermes footer 借鉴——版本/会话数/消息数/模型）
        ui.separator();
        ui.horizontal(|ui| {
            ui.weak(
                egui::RichText::new(t!("app.version_line", version = env!("CARGO_PKG_VERSION")))
                    .size(FONT_GROUP),
            );
            ui.weak(
                egui::RichText::new(t!("chat.footer_sessions", n = self.sessions.len()))
                    .size(FONT_GROUP),
            );
            ui.weak(
                egui::RichText::new(t!("chat.footer_messages", n = self.messages.len()))
                    .size(FONT_GROUP),
            );
            if self.streaming {
                ui.colored_label(
                    egui::Color32::from_rgb(250, 180, 60),
                    egui::RichText::new(t!("chat.generating")).size(9.0),
                );
                // S7 暂停：只是「停下来交回人」，比 Stop 让人敢按（不丢已完成产出）
                if ui
                    .small_button("⏸ 暂停")
                    .on_hover_text("暂停本轮：已完成的部分保留，不自动续跑；写下要改什么再发")
                    .clicked()
                {
                    self.pause();
                }
            } else {
                ui.weak(
                    egui::RichText::new(t!("chat.ready", icon = icon_text("circle-check")))
                        .size(9.0),
                );
            }
            ui.with_layout(egui::Layout::right_to_left(egui::Align::Center), |ui| {
                ui.weak(
                    egui::RichText::new(format!(
                        "{} {}",
                        icon_text("brain"),
                        short_model(&self.current_model)
                    ))
                    .size(9.0),
                );
            });
        });
        if self.paused_hint {
            ui.weak(
                egui::RichText::new(
                    "已暂停 · 已完成的部分都保留着 · 在输入框写下要改什么再发送（不会自动续跑）",
                )
                .size(9.0)
                .color(egui::Color32::from_rgb(250, 180, 60)),
            );
        }
    }

    /// 渲染单条消息（气泡——C5 思考可折叠——C7 hover 操作——D4 时间显示）
    // P4-29 关联函数（参数拆借——虚拟列表闭包内无 &mut self 冲突）
    fn render_message(
        ui: &mut egui::Ui,
        m: &Value,
        cx: &mut MsgRenderCtx<'_>,
    ) -> Option<MsgAction> {
        // 逐个字段重借成函数体原本用的名字 ⇒ 下面几百行一字未改。
        let streaming = cx.streaming;
        let msg_md_cache = &mut *cx.msg_md_cache;
        let editing_id = &mut *cx.editing_id;
        let editing_content = &mut *cx.editing_content;
        let thinking_open = &mut *cx.thinking_open;
        let tools_open = &mut *cx.tools_open;
        let speaking_id = &mut *cx.speaking_id;
        let reactions = &mut *cx.reactions;
        let reacting_id = &mut *cx.reacting_id;
        let role = m.get("role").and_then(|r| r.as_str()).unwrap_or("");
        let content = m.get("content").and_then(|c| c.as_str()).unwrap_or("");
        let reasoning = m
            .get("reasoning")
            .and_then(|r| r.as_str())
            .unwrap_or("")
            .to_string();
        let msg_id = m.get("id").and_then(|i| i.as_i64()).unwrap_or(-1);
        let ts = m.get("timestamp").and_then(|t| t.as_f64()).unwrap_or(0.0);
        let time_label = format_time(ts);
        let mut action: Option<MsgAction> = None;
        match role {
            "user" => {
                // P0 点击编辑（Hermes user-edit 借鉴——点击气泡进入编辑）
                // P4-17 非气泡模式（Mr2109定——Hermes 非气泡——文本直接显示无边无底）
                let edit_click = egui::Frame::new()
                    .fill(egui::Color32::TRANSPARENT)
                    .stroke(egui::Stroke::NONE)
                    .inner_margin(egui::Margin {
                        left: 2,
                        right: 2,
                        top: 4,
                        bottom: 4,
                    })
                    .show(ui, |ui| {
                        // 对话正文 Markdown 排版渲染（标题/列表/代码块/段间距——Mr2109）
                        // 回滚（2026-11-20 夜）：自研渲染排版失控（越界/看不见）⇒ 交回 egui_commonmark，
                        // 它本来支持标题/表格/代码块；`\n` 的还原已在 md_preprocess 里做了。
                        // ★ 越界治理（A 路调研建议·把事故教训固化成约束）：内容区显式宽度上限。
                        //   实测过一次「自研渲染越界/看不见」；这里是同一类症状的兜底。
                        let avail_w = ui.available_width();
                        if avail_w.is_finite() && avail_w > 0.0 {
                            ui.set_max_width(avail_w);
                        }
                        let cache = msg_md_cache.entry(msg_id * 10 + 3).or_default();
                        CommonMarkViewer::new()
                            .render_math_fn(Some(&render_math))
                            .show(ui, cache, &md_preprocess(content));
                    })
                    .response
                    .interact(egui::Sense::click());
                if edit_click.clicked() && !streaming {
                    *editing_id = Some(msg_id);
                    *editing_content = content.to_string();
                }
                ui.horizontal(|ui| {
                    ui.weak(egui::RichText::new(time_label).size(FONT_MONO).weak());
                    // P0 hover 操作栏（渐显——Hermes 借鉴——hover 才显示）
                    if edit_click.hovered() {
                        if ui
                            .small_button(icon_text("pencil-simple"))
                            .on_hover_text(t!("action.edit"))
                            .clicked()
                        {
                            *editing_id = Some(msg_id);
                            *editing_content = content.to_string();
                        }
                        if ui
                            .small_button(icon_text("copy"))
                            .on_hover_text(t!("chat.copy"))
                            .clicked()
                        {
                            action = Some(MsgAction::Copy(content.to_string()));
                        }
                        if ui
                            .small_button(icon_text("arrows-clockwise"))
                            .on_hover_text(t!("chat.retry"))
                            .clicked()
                        {
                            action = Some(MsgAction::Retry(content.to_string()));
                        }
                        if ui
                            .small_button(icon_text("rocket-launch"))
                            .on_hover_text(t!("chat.delegate"))
                            .clicked()
                        {
                            action = Some(MsgAction::Delegate(content.to_string()));
                        }
                    }
                });
            }
            "assistant" => {
                // 思考块（C5 可折叠——Hermes ThinkingDisclosure 借鉴——默认折叠显示预览）
                if !reasoning.is_empty() {
                    let open = thinking_open.contains(&msg_id);
                    let label = if open {
                        t!("chat.reasoning_collapse", icon = icon_text("brain")).to_string()
                    } else {
                        t!(
                            "chat.reasoning_short",
                            icon = icon_text("brain"),
                            text = truncate(&reasoning, 80)
                        )
                        .to_string()
                    };
                    let resp = egui::Frame::new()
                        .fill(ui.visuals().extreme_bg_color)
                        .corner_radius(6.0)
                        .inner_margin(egui::Margin::same(6))
                        .show(ui, |ui| {
                            ui.weak(egui::RichText::new(&label).size(FONT_MONO));
                        })
                        .response
                        .interact(egui::Sense::click());
                    if resp.clicked() {
                        if open {
                            thinking_open.remove(&msg_id);
                        } else {
                            thinking_open.insert(msg_id);
                        }
                    }
                    if open {
                        egui::Frame::new()
                            .fill(ui.visuals().extreme_bg_color)
                            .corner_radius(6.0)
                            .inner_margin(egui::Margin::same(6))
                            .show(ui, |ui| {
                                // P4-31 思考内容 md 渲染（CommonMarkViewer——与消息同款）
                                let cache = msg_md_cache.entry(msg_id * 10 + 1).or_default();
                                CommonMarkViewer::new()
                                    .render_math_fn(Some(&render_math))
                                    .show(ui, cache, &md_preprocess(&reasoning));
                            });
                    }
                }
                // 工具调用轨迹（C4b——2026-09-10: 独立折叠状态 tools_open，点思考只开思考、点工具只开工具）
                if let Some(tc) = m.get("tool_calls").and_then(|t| t.as_str()) {
                    if !tc.is_empty() && tc != "null" {
                        // P4-31 无工具调用不显示（后端 NULL 序列化成字符串 "null"）
                        let topen = tools_open.contains(&msg_id);
                        let tlabel = if topen {
                            t!("chat.tools_collapse", icon = icon_text("wrench")).to_string()
                        } else {
                            t!("chat.tools_expand", icon = icon_text("wrench")).to_string()
                        };
                        let tresp = egui::Frame::new()
                            .fill(ui.visuals().extreme_bg_color)
                            .corner_radius(6.0)
                            .inner_margin(egui::Margin::same(6))
                            .show(ui, |ui| {
                                ui.weak(egui::RichText::new(&tlabel).size(FONT_MONO));
                            })
                            .response
                            .interact(egui::Sense::click());
                        if tresp.clicked() {
                            if topen {
                                tools_open.remove(&msg_id);
                            } else {
                                tools_open.insert(msg_id);
                            }
                        }
                        if topen {
                            // S6 产物 diff-first：结果是 unified diff ⇒ 顶部一行摘要，正文默认折叠。
                            // 非 diff 保持原样（不硬套），判据见 diff_card 模块注释（实测误判率 1/8 → 0）。
                            let md = tool_calls_to_md(tc);
                            let summary = super::diff_card::summarize(&md);
                            match summary {
                                Some(d) => {
                                    ui.horizontal_wrapped(|ui| {
                                        ui.strong(d.headline());
                                        for f in d.files.iter().take(3) {
                                            ui.weak(format!(
                                                "{} ",
                                                f.path.rsplit('/').next().unwrap_or(&f.path)
                                            ));
                                        }
                                    });
                                    egui::CollapsingHeader::new("完整 diff")
                                        .id_salt(("diff_body", msg_id))
                                        .default_open(false)
                                        .show(ui, |ui| {
                                            egui::Frame::new()
                                                .fill(ui.visuals().extreme_bg_color)
                                                .corner_radius(6.0)
                                                .inner_margin(egui::Margin::same(6))
                                                .show(ui, |ui| {
                                                    let cache = msg_md_cache
                                                        .entry(msg_id * 10 + 2)
                                                        .or_default();
                                                    CommonMarkViewer::new()
                                                        .render_math_fn(Some(&render_math))
                                                        .show(ui, cache, &md);
                                                });
                                        });
                                }
                                None => {
                                    // P4-50 工具调用轨迹 MD 渲染（Mr2109: 密密麻麻JSON不适合人类看——转MD表格+代码块）
                                    egui::Frame::new()
                                        .fill(ui.visuals().extreme_bg_color)
                                        .corner_radius(6.0)
                                        .inner_margin(egui::Margin::same(6))
                                        .show(ui, |ui| {
                                            let cache =
                                                msg_md_cache.entry(msg_id * 10 + 2).or_default();
                                            CommonMarkViewer::new()
                                                .render_math_fn(Some(&render_math))
                                                .show(ui, cache, &md);
                                        });
                                }
                            }
                        }
                    }
                }
                ui.horizontal_wrapped(|ui| {
                    ui.label(icon_text("robot"));
                    // P2 表情反应徽章（Hermes message-reactions 借鉴——消息角）
                    if let Some(emoji) = reactions.get(&msg_id) {
                        ui.weak(egui::RichText::new(format!("{} ", emoji)).size(FONT_MONO));
                    }
                    let bubble = egui::Frame::new()
                        .fill(egui::Color32::TRANSPARENT)
                        .stroke(egui::Stroke::NONE)
                        .inner_margin(egui::Margin {
                            left: 2,
                            right: 2,
                            top: 4,
                            bottom: 4,
                        })
                        .show(ui, |ui| {
                            // 对话正文 Markdown 排版渲染（标题/列表/代码块/段间距——Mr2109）
                            // 同上：回滚到 egui_commonmark（自研渲染排版失控）
                            // ★ 越界治理（A 路调研建议·把事故教训固化成约束）：内容区显式宽度上限。
                            //   实测过一次「自研渲染越界/看不见」；这里是同一类症状的兜底。
                            let avail_w = ui.available_width();
                            if avail_w.is_finite() && avail_w > 0.0 {
                                ui.set_max_width(avail_w);
                            }
                            let cache = msg_md_cache.entry(msg_id * 10 + 4).or_default();
                            CommonMarkViewer::new()
                                .render_math_fn(Some(&render_math))
                                .show(ui, cache, &md_preprocess(content));
                        })
                        .response
                        .interact(egui::Sense::click());
                    // 丙批补（2026-09-10）：召回指针——摘要尾部带 (可搜回:session_search(session_id=…, around_id=…))
                    // 点击后走核心 /window 端点（复用 session_search 的 read 模式）取回被压缩的原文窗口
                    if let Some((psid, paid)) = Self::recall_pointer(content) {
                        if ui
                            .small_button(t!(
                                "chat.back_to_archived",
                                icon = icon_text("arrow-u-up-left"),
                                n = paid
                            ))
                            .on_hover_text(t!("chat.back_to_archived_tip"))
                            .clicked()
                        {
                            action = Some(MsgAction::JumpPointer {
                                session_id: psid,
                                around_id: paid,
                            });
                        }
                    }
                    // P2 双击消息 → 表情选择（iMessage 式）
                    if bubble.double_clicked() {
                        *reacting_id = if *reacting_id == Some(msg_id) {
                            None
                        } else {
                            Some(msg_id)
                        };
                    }
                    ui.weak(egui::RichText::new(time_label).size(FONT_MONO).weak());
                    // P2 表情选择（reacting 状态）
                    if *reacting_id == Some(msg_id) {
                        for e in ["👍", "❤️", "🔥", "🎉", "😂"] {
                            if ui.small_button(e).clicked() {
                                if reactions.get(&msg_id) == Some(&e.to_string()) {
                                    reactions.remove(&msg_id);
                                } else {
                                    reactions.insert(msg_id, e.to_string());
                                }
                                *reacting_id = None;
                            }
                        }
                    }
                    // C7/P2 hover 操作（复制/重试/派单/朗读）
                    ui.horizontal(|ui| {
                        if ui
                            .small_button(icon_text("copy"))
                            .on_hover_text(t!("chat.copy"))
                            .clicked()
                        {
                            action = Some(MsgAction::Copy(content.to_string()));
                        }
                        if ui
                            .small_button(icon_text("arrows-clockwise"))
                            .on_hover_text(t!("chat.retry"))
                            .clicked()
                        {
                            action = Some(MsgAction::Retry(content.to_string()));
                        }
                        if ui
                            .small_button(icon_text("rocket-launch"))
                            .on_hover_text(t!("chat.delegate_to_task"))
                            .clicked()
                        {
                            action = Some(MsgAction::Delegate(content.to_string()));
                        }
                        // P2 语音朗读（macOS say）
                        let speaking = *speaking_id == Some(msg_id);
                        if ui
                            .small_button(if speaking {
                                icon_text("stop")
                            } else {
                                icon_text("speaker-high")
                            })
                            .on_hover_text(t!("chat.speak"))
                            .clicked()
                        {
                            if speaking {
                                *speaking_id = None;
                                // M24(2026-09-10 审计): 精确 kill 本进程 pid（原 `pkill -f say` 误杀系统其它 say）
                                let pid = SPEAK_PID.swap(0, std::sync::atomic::Ordering::SeqCst);
                                if pid > 0 {
                                    let _ = std::process::Command::new("kill")
                                        .arg(pid.to_string())
                                        .spawn();
                                }
                            } else {
                                let text = content.to_string();
                                *speaking_id = Some(msg_id);
                                std::thread::spawn(move || {
                                    // M24: 保存子进程 pid 供精确停止（不再 pkill -f）
                                    if let Ok(mut c) = std::process::Command::new("say")
                                        .arg("-r")
                                        .arg("170")
                                        .arg(&text)
                                        .spawn()
                                    {
                                        let pid = c.id() as i32;
                                        SPEAK_PID.store(pid, std::sync::atomic::Ordering::SeqCst);
                                        let _ = c.wait();
                                        // 自然结束——清 pid（若仍指向本进程）
                                        let _ = SPEAK_PID.compare_exchange(
                                            pid,
                                            0,
                                            std::sync::atomic::Ordering::SeqCst,
                                            std::sync::atomic::Ordering::SeqCst,
                                        );
                                    }
                                });
                            }
                        }
                    });
                });
            }
            "tool" => {
                ui.weak(format!("{} {}", icon_text("wrench"), truncate(content, 80)));
            }
            "system" => {
                ui.weak(format!(
                    "{} {}",
                    icon_text("paperclip"),
                    truncate(content, 80)
                ));
            }
            _ => {}
        }
        ui.add_space(SPACE_M);
        action
    }

    /// 压缩·16：压缩边界分隔条（细线 + 「已压缩 N 条 · 摘要」+ 点开摘要正文）
    ///
    /// 只做渲染：条数来自 compact-log 的 `dropped_ids.len()`，正文是摘要行自己的
    /// `content`（去掉后端写成 `…【历史摘要】` 的前缀），不读新字段。
    /// 折叠态默认关闭；展开态在分隔条下挂一个限高滚动框，避免长摘要撑爆虚拟列表。
    fn render_compact_boundary(
        ui: &mut egui::Ui,
        row_id: i64,
        dropped: usize,
        body: &str,
        open: &mut std::collections::HashSet<i64>,
    ) {
        let expanded = open.contains(&row_id);
        let arrow = if expanded { "▾" } else { "▸" };
        let label = if expanded {
            t!("chat.compact_boundary_open", n = dropped)
        } else {
            t!("chat.compact_boundary", n = dropped)
        };
        let weak = ui.visuals().weak_text_color();
        ui.add_space(10.0);
        let resp = ui
            .add(
                egui::Label::new(
                    egui::RichText::new(format!("{arrow} —— {label} ——"))
                        .size(11.0)
                        .color(weak),
                )
                .sense(egui::Sense::click()),
            )
            .on_hover_text(t!("chat.compact_boundary_tip", n = dropped));
        if resp.clicked() {
            if expanded {
                open.remove(&row_id);
            } else {
                open.insert(row_id);
            }
        }
        if open.contains(&row_id) {
            ui.add_space(SPACE_SM);
            egui::Frame::new()
                .fill(ui.visuals().faint_bg_color)
                .stroke(egui::Stroke::new(
                    1.0,
                    ui.visuals().widgets.noninteractive.bg_stroke.color,
                ))
                .corner_radius(6.0)
                .inner_margin(egui::Margin::same(8))
                .show(ui, |ui| {
                    ui.set_min_width(ui.available_width());
                    egui::ScrollArea::vertical()
                        .id_salt(("chat_compact_body", row_id))
                        .max_height(260.0)
                        .show(ui, |ui| {
                            ui.add(
                                egui::Label::new(egui::RichText::new(body).size(FONT_MONO))
                                    .wrap_mode(egui::TextWrapMode::Wrap),
                            );
                        });
                });
            ui.add_space(SPACE_M);
        } else {
            ui.add_space(10.0);
        }
    }
}

/// 截断显示
// now_f64 — 当前时间（秒——等待计时器用）
fn now_f64() -> f64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs_f64())
        .unwrap_or(0.0)
}

fn truncate(s: &str, max: usize) -> String {
    let chars: Vec<char> = s.chars().collect();
    if chars.len() > max {
        let mut out: String = chars[..max].iter().collect();
        out.push('…');
        out
    } else {
        s.to_string()
    }
}

/// 时间格式化（D4——timestamp 秒 → HH:MM）
/// M18(2026-09-10 审计): 原直接取 UTC 小时（`secs/3600%24`）→ 改本地时区
fn format_time(ts: f64) -> String {
    if ts <= 0.0 {
        return String::new();
    }
    match chrono::DateTime::<chrono::Utc>::from_timestamp(ts as i64, 0) {
        Some(dt) => {
            use chrono::Timelike;
            let local = dt.with_timezone(&chrono::Local);
            format!("{:02}:{:02}", local.hour(), local.minute())
        }
        None => String::new(),
    }
}

/// 相对时间（P0——Hermes 借鉴——刚刚/N时/N天——秒级时间戳）
/// M20(2026-09-10 审计): now 由调用方每帧传一次（原来每条会话各调一次 SystemTime::now）
fn format_age(ts: f64, now_secs: i64) -> String {
    if ts <= 0.0 {
        return String::new();
    }
    let age = (now_secs - ts as i64).max(0);
    if age < 60 {
        t!("age.just_now").to_string()
    } else if age < 3600 {
        t!("age.minutes", n = age / 60).to_string()
    } else if age < 86400 {
        t!("age.hours", n = age / 3600).to_string()
    } else if age < 86400 * 30 {
        t!("age.days", n = age / 86400).to_string()
    } else {
        t!("age.months", n = age / (86400 * 30)).to_string()
    }
}

/// 绝对时间（P0——hover 显示——MM-DD HH:MM）
/// M18(2026-09-10 审计): 原用 `(d%12)+1`/`(d%28)+1` 造"月日"（与真实日历无关的假日期）；
/// 改为 chrono 真实本地日历（epoch 第 31 天 = 1970-02-01 之类不再出错）。
fn format_abs_time(ts: f64) -> String {
    if ts <= 0.0 {
        return String::new();
    }
    match chrono::DateTime::<chrono::Utc>::from_timestamp(ts as i64, 0) {
        Some(dt) => {
            use chrono::{Datelike, Timelike};
            let local = dt.with_timezone(&chrono::Local);
            format!(
                "{:02}-{:02} {:02}:{:02}",
                local.month(),
                local.day(),
                local.hour(),
                local.minute()
            )
        }
        None => String::new(),
    }
}

/// 会话是否固定（pinned 字段兼容 bool/int）
fn is_pinned_for(s: &Value) -> bool {
    match s.get("pinned") {
        Some(p) => {
            if let Some(b) = p.as_bool() {
                b
            } else {
                p.as_i64().map(|i| i != 0).unwrap_or(false)
            }
        }
        None => false,
    }
}

/// 读剪贴板 PNG（P2——osascript JXA——NSPasteboard——返回 base64）
fn paste_clipboard_png() -> Option<String> {
    let script = "ObjC.import('AppKit'); var pb=$.NSPasteboard.generalPasteboard; var d=pb.dataForType($.NSPasteboardTypePNG); if(!d){''}else{var b64=$.NSData.dataWithData(d).base64EncodedStringWithOptions(0); b64.js}";
    let out = std::process::Command::new("osascript")
        .arg("-l")
        .arg("JavaScript")
        .arg("-e")
        .arg(script)
        .output()
        .ok()?;
    if !out.status.success() {
        return None;
    }
    let s = String::from_utf8_lossy(&out.stdout).trim().to_string();
    if s.is_empty() {
        None
    } else {
        Some(s)
    }
}

/// 短模型名（胶囊显示——去版本尾巴）
fn short_model(s: &str) -> String {
    if s.len() > 18 {
        truncate(s, 18)
    } else {
        s.to_string()
    }
}

/// base64 编码（D3 图片——标准库简易实现）
fn base64_std(bytes: &[u8]) -> String {
    const TABLE: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::with_capacity(bytes.len().div_ceil(3) * 4);
    let mut i = 0;
    while i + 3 <= bytes.len() {
        let n = ((bytes[i] as u32) << 16) | ((bytes[i + 1] as u32) << 8) | (bytes[i + 2] as u32);
        out.push(TABLE[(n >> 18) as usize & 63] as char);
        out.push(TABLE[(n >> 12) as usize & 63] as char);
        out.push(TABLE[(n >> 6) as usize & 63] as char);
        out.push(TABLE[n as usize & 63] as char);
        i += 3;
    }
    let rem = bytes.len() - i;
    if rem == 1 {
        let n = (bytes[i] as u32) << 16;
        out.push(TABLE[(n >> 18) as usize & 63] as char);
        out.push(TABLE[(n >> 12) as usize & 63] as char);
        out.push('=');
        out.push('=');
    } else if rem == 2 {
        let n = ((bytes[i] as u32) << 16) | ((bytes[i + 1] as u32) << 8);
        out.push(TABLE[(n >> 18) as usize & 63] as char);
        out.push(TABLE[(n >> 12) as usize & 63] as char);
        out.push(TABLE[(n >> 6) as usize & 63] as char);
        out.push('=');
    }
    out
}

// 2026-09-18 clippy（A 档真死代码）：原 `pub type ChatState = Arc<Mutex<ChatView>>;` 全仓零引用 ⇒ 已删
// （app.rs 直接持有 `modules::chat::chat_view::ChatView` 实体，从未需要这层别名）。

// P4-50 工具调用 JSON → Markdown（Mr2109: 工具调用记录密密麻麻一大团——完全不适合人类看——转MD: 每轮工具=标题+参数代码块+结果/错误）
fn tool_calls_to_md(tc: &str) -> String {
    let v: Vec<Value> = match serde_json::from_str(tc) {
        Ok(v) => v,
        Err(_) => return tc.to_string(), // 解析失败——原样显示
    };
    let mut md = String::new();
    for (i, call) in v.iter().enumerate() {
        // 库里 tool_calls 有两种形态并存（2026-11-08 实测最近 400 条：398 条 OpenAI 形态
        // {"function":{"name","arguments"},"id","type"}，2 条自定义形态
        // {"round","call_id","name","args","result"}）⇒ 两种都要吃：
        // 顶层 name/args 缺失时回落到 function.name / function.arguments。
        // ✗ 只用 unwrap_or("?")：那会让绝大多数行显示成「R1 ?」（GAP-20261108-04）。
        let fnobj = call.get("function");
        let name = call
            .get("name")
            .and_then(|x| x.as_str())
            .or_else(|| fnobj.and_then(|f| f.get("name")).and_then(|x| x.as_str()))
            .unwrap_or("?");
        let round = call
            .get("round")
            .and_then(|x| x.as_i64())
            .unwrap_or((i + 1) as i64);
        md.push_str(&format!("**R{}**  `{}`\n\n", round, name));
        let args = call.get("args").and_then(|x| x.as_str()).or_else(|| {
            fnobj
                .and_then(|f| f.get("arguments"))
                .and_then(|x| x.as_str())
        });
        if let Some(args) = args {
            if !args.is_empty() && args != "{}" {
                md.push_str(&format!("```json\n{}\n```\n\n", args));
            }
        }
        if let Some(result) = call.get("result").and_then(|x| x.as_str()) {
            if !result.is_empty() {
                // P4-50 结果进代码块（web_fetch 等结果是 Markdown 文本——直接进正文会被渲染器解析——黑屏爆炸）
                // 截断 4000（web_fetch 结果可 67KB——渲染器扛不住）
                // P4-50 fix: &result[..4000] 字节硬切——切到 UTF-8 多字节字符中间 panic（崩溃 chat_view.rs:1768）
                // 字符安全截断（char boundary 回退——中文/emoji 不崩）
                let body = if result.len() > 4000 {
                    let mut end = 4000;
                    while end > 0 && !result.is_char_boundary(end) {
                        end -= 1;
                    }
                    t!(
                        "chat.truncated_result",
                        head = &result[..end],
                        total = result.len()
                    )
                    .to_string()
                } else {
                    result.to_string()
                };
                // 4 反引号围栏（结果含 3 反引号不会提前闭合——无需转义）
                md.push_str(&t!("chat.tool_result", body = body));
            }
        }
        if let Some(err) = call.get("error").and_then(|x| x.as_str()) {
            if !err.is_empty() {
                md.push_str(&t!("chat.tool_error", err = err));
            }
        }
        if i + 1 < v.len() {
            md.push_str("---\n\n");
        }
    }
    md
}

/// GAP-20261005-29: 解析 /api/chat/search 的响应。
///
/// 后端（core/internal/api/chat_handlers.go: Search）发的是对象 `{"results":[...]}`
/// （空查询档同样发对象）。顶层数组形态仅为向后兼容保留（同 api.rs:1385 的模型列表读法）。
/// 原实现直接 `v.as_array()` 只认顶层数组 ⇒ 对对象响应恒 None ⇒ 搜索结果恒空。
fn search_results_from(v: &Value) -> Vec<Value> {
    if let Some(a) = v.as_array() {
        a.clone()
    } else if let Some(rs) = v.get("results").and_then(|x| x.as_array()) {
        rs.clone()
    } else {
        Vec::new()
    }
}

/// GAP-20261005-28: 读会话行的「最后活动时间」（秒级时间戳）。
///
/// 后端 /api/chat/sessions 的 session 只发 last_activity_at
/// （真源 core/internal/chat/chat_session.go 的 json tag last_activity_at），
/// 既无 updated_at 也无 last_active（在跑主控 94/94 条实测）。
/// 原实现在此读 updated_at、回退 last_active ⇒ 对现网响应恒 None ⇒ ts 恒 0
/// ⇒ format_age / format_abs_time 对 0 直接返回空串 ⇒ 会话行时间列恒空。
/// 现改为读真键 last_activity_at，旧两键保留为兼容支（上游若改回旧名仍可读）。
fn session_activity_ts(s: &Value) -> f64 {
    s.get("last_activity_at")
        .and_then(|t| t.as_f64())
        .or_else(|| s.get("updated_at").and_then(|t| t.as_f64()))
        .or_else(|| s.get("last_active").and_then(|t| t.as_f64()))
        .unwrap_or(0.0)
}

#[cfg(test)]
mod recall_pointer_tests {
    use super::ChatView;

    /// 丙批补：召回指针解析（摘要尾部 → 可点击回跳）
    #[test]
    fn parses_pointer_forms() {
        let a = "……摘要正文

(可搜回:session_search(session_id=chat_20260910_203429_2564da, around_id=41))";
        assert_eq!(
            ChatView::recall_pointer(a),
            Some(("chat_20260910_203429_2564da".to_string(), 41))
        );
        // 带空格的形态
        let b = "(可搜回:session_search(session_id=abc_123, around_id=7))";
        assert_eq!(
            ChatView::recall_pointer(b),
            Some(("abc_123".to_string(), 7))
        );
        // 无指针 / 缺字段 / 坏数字
        assert_eq!(ChatView::recall_pointer("普通消息，没有指针"), None);
        assert_eq!(
            ChatView::recall_pointer("session_search(session_id=x)"),
            None
        );
        assert_eq!(
            ChatView::recall_pointer("session_search(session_id=, around_id=9)"),
            None
        );
    }
}

/// GAP-20261005-29: /api/chat/search 响应形状（两态对拍）。
/// 后端真实形态是对象 `{"results":[...]}`；改前 UI 只认顶层数组 ⇒ 恒空。
#[cfg(test)]
mod search_response_shape_tests {
    use super::search_results_from;
    use serde_json::json;

    /// 正控（改后态）：后端形态 `{"results":[...]}` ⇒ 取出结果行。
    #[test]
    fn results_key_yields_rows() {
        let v = json!({"results": [
            {"session_id": "s1", "content": "核对"},
            {"session_id": "s2", "content": "核对账单"}
        ]});
        let rows = search_results_from(&v);
        assert_eq!(rows.len(), 2, "results 键下的数组应被取出");
        assert_eq!(
            rows[0].get("session_id").and_then(|x| x.as_str()),
            Some("s1")
        );
    }

    /// 空档守卫：q 为空时后端发 `{"results":[]}` ⇒ 解析为空、不 panic。
    #[test]
    fn empty_results_is_empty() {
        let v = json!({"results": []});
        assert!(search_results_from(&v).is_empty());
    }

    /// 负控（哑化）：把读法改回顶层数组 `v.as_array()` ⇒ 对同一对象响应恒 None ⇒ 恒空。
    #[test]
    fn negative_control_top_level_only_is_empty() {
        let v = json!({"results": [{"session_id": "s1", "content": "核对"}]});
        assert!(v.as_array().is_none(), "响应是对象 ⇒ 顶层数组读法恒 None");
    }

    /// 兼容：若上游哪天改回顶层数组，旧读法仍成立。
    #[test]
    fn top_level_array_still_works() {
        let v = json!([{"session_id": "s1", "content": "核对"}]);
        assert_eq!(search_results_from(&v).len(), 1);
    }
}

/// GAP-20261005-28: 会话行「最后活动时间」读键（两态对拍）。
///
/// 正控 = 后端真键 last_activity_at（在跑主控 94/94 条形态）⇒ 读出非空时间；
/// 负控 = 哑化回旧两键（updated_at / last_active）⇒ 同一批样本逐条 0、时间列回空。
#[cfg(test)]
mod session_activity_ts_tests {
    use super::{format_age, session_activity_ts};
    use serde_json::json;

    /// 后端逐条只带 last_activity_at 的样本（等价现网 94 条形态）。
    fn backend_rows() -> Vec<serde_json::Value> {
        vec![
            json!({"id": "s1", "last_activity_at": 1_760_000_000.0}),
            json!({"id": "s2", "last_activity_at": 1_760_000_060.0}),
            json!({"id": "s3", "last_activity_at": 1_760_000_600.0}),
        ]
    }

    /// 哑化对照：改前的旧读法（只认 updated_at / last_active）。
    fn legacy_ts(s: &serde_json::Value) -> f64 {
        s.get("updated_at")
            .and_then(|t| t.as_f64())
            .or_else(|| s.get("last_active").and_then(|t| t.as_f64()))
            .unwrap_or(0.0)
    }

    /// 正控（改后态）：后端真键 ⇒ 逐条读出 > 0 的非空时间。
    #[test]
    fn backend_key_yields_time() {
        for s in backend_rows() {
            assert!(
                session_activity_ts(&s) > 0.0,
                "后端 last_activity_at 应被读出（改前恒 0）"
            );
        }
    }

    /// 负控（哑化）：换回旧读法 ⇒ 同一批后端样本全 0、format_age 回空串。
    #[test]
    fn negative_control_legacy_keys_all_empty() {
        let now = 1_760_000_000_i64;
        for s in backend_rows() {
            let ts = legacy_ts(&s);
            assert_eq!(ts, 0.0, "旧两键在现网样本上恒缺 ⇒ 恒 0");
            assert_eq!(format_age(ts, now), "", "0 ⇒ 相对时间空串");
        }
    }

    /// 端到端：真时间戳经 format_age 渲染出非空串（账要点「渲染出非空时间串」）。
    #[test]
    fn renders_nonempty_age() {
        let now = 1_760_000_000_i64;
        for s in backend_rows() {
            assert!(
                !format_age(session_activity_ts(&s), now).is_empty(),
                "真时间戳应渲染出非空相对时间"
            );
        }
    }

    /// 兼容：旧两键若哪天出现，仍可读（保留兼容支）。
    #[test]
    fn legacy_keys_still_work() {
        assert_eq!(
            session_activity_ts(&json!({"id": "s1", "updated_at": 1_760_000_000.0})),
            1_760_000_000.0
        );
        assert_eq!(
            session_activity_ts(&json!({"id": "s2", "last_active": 1_760_000_000.0})),
            1_760_000_000.0
        );
    }

    /// 边界：0 / 负 / 未来时间戳经 format_age 不 panic、语义正确；缺字段 / 坏类型 ⇒ 0。
    #[test]
    fn format_age_boundaries() {
        let now = 1_760_000_000_i64;
        assert_eq!(format_age(0.0, now), "", "0 ⇒ 空");
        assert_eq!(format_age(-5.0, now), "", "负 ⇒ 空");
        let future = (now + 86_400) as f64;
        assert!(
            !format_age(future, now).is_empty(),
            "未来 ⇒ 钳到刚刚、非空且不崩"
        );
        assert_eq!(session_activity_ts(&json!({"id": "s9"})), 0.0);
        assert_eq!(
            session_activity_ts(&json!({"id": "s9", "last_activity_at": "x"})),
            0.0
        );
    }
}

#[cfg(test)]
mod tool_calls_md_tests {
    use super::tool_calls_to_md;

    // GAP-20261108-04：库里两种形态并存，两种都必须渲染出工具名与参数。
    #[test]
    fn openai_shape_renders_name_and_args() {
        let tc = r#"[{"function":{"arguments":"{\"command\":\"zerg version\"}","name":"zerg"},"id":"call_1_1","type":"function"}]"#;
        let md = tool_calls_to_md(tc);
        assert!(md.contains("`zerg`"), "OpenAI 形态没渲染出工具名：{md}");
        assert!(md.contains("zerg version"), "OpenAI 形态没渲染出参数：{md}");
        assert!(!md.contains("`?`"), "不该落成问号：{md}");
    }

    #[test]
    fn custom_shape_still_renders() {
        let tc = r#"[{"round":2,"call_id":"c1","name":"patch_file","args":"{\"path\":\"a\"}","result":"ok"}]"#;
        let md = tool_calls_to_md(tc);
        assert!(md.contains("**R2**"), "自定义形态丢了轮次：{md}");
        assert!(md.contains("`patch_file`"), "自定义形态丢了工具名：{md}");
    }

    #[test]
    fn strip_md_marks_removes_bold_and_code() {
        assert_eq!(
            super::ChatView::strip_md_marks("任务：**代码落地** · 把六条设计落到 ui"),
            "任务：代码落地 · 把六条设计落到 ui"
        );
        assert_eq!(super::ChatView::strip_md_marks("`code` 修复"), "code 修复");
        assert_eq!(super::ChatView::strip_md_marks("普通标题"), "普通标题");
        assert_eq!(
            super::ChatView::strip_md_marks("__粗__ 与 **粗**"),
            "粗 与 粗"
        );
    }
}
