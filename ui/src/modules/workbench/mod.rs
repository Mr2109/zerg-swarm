//! 任务工作台（P2 · 2026-12-12 · 设计稿 `设计-任务工作台-20261212.md` v2）
//!
//! 三区一屏：**文件面（左） · 代码面（中） · 动作面（右）**，顶条是运行态。
//! 主轴是「优化动作」，文件只是空间视图 —— 所以：
//!   - 左：全仓 tracked 文件（`/api/tree?mode=tracked`，3.8k 件 0.04s；✗ 走整树 Walk）
//!   - 中：只读代码查看器（`/api/docs?root=repo&path=`），带行号；不抢键盘、不落盘
//!   - 右：正在跑的任务与最近几笔动作（`/api/tasks?activity=1`，1s）
//!
//! **界面只读**（设计 §九·4）：这里不提交、不改码 —— 写操作留 CLI。
//! 状态放在本模块的 `static`（单实例；不往 `app.rs` 的 App 结构里塞字段，减少外壳改动面）。

use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use eframe::egui;
use serde_json::Value;

use crate::api;

fn lock<T>(m: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|e| e.into_inner())
}

/// 轮询周期：activity 1s（只在有 running 时真拉）；tree 60s（几乎不变）。
const ACT_POLL: Duration = Duration::from_secs(1);
const TREE_POLL: Duration = Duration::from_secs(60);
/// 缺口账几乎不变，30s 足够。
const GAP_POLL: Duration = Duration::from_secs(30);
/// S4 · 迭代地图轮询（30s ⇒ 10s：地图关心“卡没卡”，10s 够用又不吵）
const MAP_POLL: Duration = Duration::from_secs(10);

/// 左树一次最多画多少行（3.8k 全画会掉帧；用过滤框缩窄）。
const TREE_RENDER_CAP: usize = 800;

/// 树节点：目录（BTreeMap 保字典序）+ 本层文件。由平铺的 git 列表**现搭**，只在列表变化时重建。
#[derive(Default)]
struct TreeNode {
    dirs: std::collections::BTreeMap<String, TreeNode>,
    files: Vec<(String, bool, String)>, // 完整路径 · tracked · status
}

impl TreeNode {
    fn insert(&mut self, path: &str, tracked: bool, status: &str) {
        let mut cur = self;
        let parts: Vec<&str> = path.split('/').collect();
        for (i, seg) in parts.iter().enumerate() {
            if i + 1 == parts.len() {
                cur.files
                    .push((path.to_string(), tracked, status.to_string()));
                return;
            }
            cur = cur.dirs.entry((*seg).to_string()).or_default();
        }
    }
}

#[derive(Default)]
struct WbState {
    /// 文件树条目：(相对路径, 是否 git 跟踪, 状态码 M/A/??)
    tree: Arc<Mutex<Option<Vec<(String, bool, String)>>>>,
    tree_claimed: Arc<Mutex<Option<String>>>,
    last_tree: Option<Instant>,

    /// 活动面：原样保留 `/api/tasks?activity=1` 的 activity 对象
    activity: Arc<Mutex<Option<Value>>>,
    last_act: Option<Instant>,

    /// 选中文件 + 内容
    sel: String,
    content: Arc<Mutex<Option<String>>>,
    content_path: Arc<Mutex<String>>,
    content_err: Arc<Mutex<Option<String>>>,

    /// 过滤框
    filter: String,
    /// 展开的目录集合（路径前缀 ⇒ 展开）
    expanded: std::collections::HashSet<String>,
    /// 选中项变化后要不要把列表滚到它（✗ 每次重绘都滚：会抢用户的手动滚动）
    scroll_pending: bool,
    /// 缺口账（`/api/gaps?state=仍缺`，30s）
    gaps: Arc<Mutex<Option<Value>>>,
    gaps_err: Arc<Mutex<Option<String>>>,
    last_gaps: Option<Instant>,
    /// 目录树缓存：(指纹, 根节点)。指纹 = 条数+首尾路径 ⇒ 列表变了才重建（✗ 每帧重建 3793 条）。
    tree_cache: Option<((usize, String, String), std::sync::Arc<TreeNode>)>,

    /// S4 · 迭代地图：开关 + 数据（缺口 → 任务 → 提交，一眼看哪条线卡住）
    map_on: bool,
    map: Arc<Mutex<Option<Value>>>,
    map_err: Arc<Mutex<Option<String>>>,
    last_map: Option<Instant>,

    /// M-5 · 合并三档（已合并/待合并/不需合并）：UI 按档上色
    merge: Arc<Mutex<Option<Value>>>,
    last_merge: Option<Instant>,
}

/// 按字符截断（✗ 按字节：中文会被切坏）。
fn trunc(s: &str, n: usize) -> String {
    let mut out = String::new();
    for (i, ch) in s.chars().enumerate() {
        if i >= n {
            out.push('…');
            break;
        }
        out.push(ch);
    }
    out
}

static WB: Mutex<Option<WbState>> = Mutex::new(None);

/// 模块入口（`app.rs` 的 `main_view` 里一支）。
pub fn ui(ui: &mut egui::Ui) {
    let mut guard = lock(&WB);
    if guard.is_none() {
        *guard = Some(WbState::default());
    }
    let st = guard.as_mut().unwrap();
    st.poll();
    st.draw(ui);
}

impl WbState {
    /// 按周期起异步请求（tokio spawn；结果进 Arc 槽）。
    fn poll(&mut self) {
        // 活动面
        let due = self
            .last_act
            .map(|t| t.elapsed() >= ACT_POLL)
            .unwrap_or(true);
        if due {
            self.last_act = Some(Instant::now());
            let slot = self.activity.clone();
            api::runtime().spawn(async move {
                if let Ok(v) = api::sync_get_public("/api/tasks?activity=1").await {
                    *lock(&slot) = Some(v);
                }
            });
        }
        // 合并三档（M-5 · 30s）：档位只读面，件不存在 ⇒ enabled=false 仍 200
        let due = self
            .last_merge
            .map(|t| t.elapsed() >= Duration::from_secs(30))
            .unwrap_or(true);
        if due {
            self.last_merge = Some(Instant::now());
            let slot = self.merge.clone();
            api::runtime().spawn(async move {
                if let Ok(v) = api::sync_get_public("/api/tasks/merge-status").await {
                    *lock(&slot) = Some(v);
                }
            });
        }
        // 缺口账（P3 · 30s）
        let due = self
            .last_gaps
            .map(|t| t.elapsed() >= GAP_POLL)
            .unwrap_or(true);
        if due {
            self.last_gaps = Some(Instant::now());
            let slot = self.gaps.clone();
            let errs = self.gaps_err.clone();
            api::runtime().spawn(async move {
                match api::sync_get_public("/api/gaps?limit=200").await {
                    Ok(v) => {
                        *lock(&errs) = None;
                        *lock(&slot) = Some(v);
                    }
                    Err(e) => *lock(&errs) = Some(e),
                }
            });
        }
        // S4 · 迭代地图（只在开着时拉；10s 一次）
        if self.map_on {
            let due = self
                .last_map
                .map(|t| t.elapsed() >= MAP_POLL)
                .unwrap_or(true);
            if due {
                self.last_map = Some(Instant::now());
                let slot = self.map.clone();
                let errs = self.map_err.clone();
                api::runtime().spawn(async move {
                    match api::sync_get_public("/api/workbench/map?commits=20").await {
                        Ok(v) => {
                            *lock(&errs) = None;
                            *lock(&slot) = Some(v);
                        }
                        Err(e) => *lock(&errs) = Some(e),
                    }
                });
            }
        }
        // 文件树
        let due = self
            .last_tree
            .map(|t| t.elapsed() >= TREE_POLL)
            .unwrap_or(true);
        if due {
            self.last_tree = Some(Instant::now());
            let slot = self.tree.clone();
            api::runtime().spawn(async move {
                if let Ok(v) = api::sync_get_public("/api/tree?mode=tracked").await {
                    let mut out: Vec<(String, bool, String)> = Vec::new();
                    if let Some(arr) = v.get("entries").and_then(|e| e.as_array()) {
                        for e in arr {
                            let p = e
                                .get("path")
                                .and_then(|x| x.as_str())
                                .unwrap_or("")
                                .to_string();
                            if p.is_empty() {
                                continue;
                            }
                            let tracked =
                                e.get("tracked").and_then(|x| x.as_bool()).unwrap_or(true);
                            let status = e
                                .get("status")
                                .and_then(|x| x.as_str())
                                .unwrap_or("")
                                .to_string();
                            out.push((p, tracked, status));
                        }
                    }
                    *lock(&slot) = Some(out);
                }
            });
        }
        // 选中文件内容
        if !self.sel.is_empty() {
            let cur = lock(&self.content_path).clone();
            if cur != self.sel {
                *lock(&self.content_path) = self.sel.clone();
                *lock(&self.content) = None;
                *lock(&self.content_err) = None;
                let path = format!("/api/docs?root=repo&path={}", url_escape(&self.sel));
                let cs = self.content.clone();
                let ce = self.content_err.clone();
                api::runtime().spawn(async move {
                    match api::sync_get_public(&path).await {
                        Ok(v) => {
                            let text = v
                                .get("content")
                                .and_then(|x| x.as_str())
                                .map(|s| s.to_string())
                                .or_else(|| {
                                    v.get("text")
                                        .and_then(|x| x.as_str())
                                        .map(|s| s.to_string())
                                })
                                .unwrap_or_default();
                            if text.is_empty() {
                                *lock(&ce) = Some(
                                    "后端没回正文（可能是二进制或类型不在白名单）".to_string(),
                                );
                            } else {
                                *lock(&cs) = Some(text);
                            }
                        }
                        Err(e) => *lock(&ce) = Some(e),
                    }
                });
            }
        }
    }

    fn draw(&mut self, ui: &mut egui::Ui) {
        let acts = self.running_activities();
        self.runbar(ui, &acts);
        ui.separator();
        if self.map_on {
            self.map_ui(ui);
            return;
        }

        // 底栏：缺口（P3）—— 先切底部，否则会被左右栏挤掉
        egui::Panel::bottom("wb_gaps")
            .resizable(true)
            .default_size(150.0)
            .show(ui, |ui| self.gaps_ui(ui, &acts));
        // egui 0.36：统一 `Panel::left/right`（`.show(ui, ..)`；旧 `SidePanel` 已不存在）
        egui::Panel::left("wb_tree")
            .resizable(true)
            .default_size(280.0)
            .show(ui, |ui| self.tree_ui(ui, &acts));
        egui::Panel::right("wb_actions")
            .resizable(true)
            .default_size(300.0)
            .show(ui, |ui| self.actions_ui(ui, &acts));
        egui::CentralPanel::default().show(ui, |ui| self.code_ui(ui));
    }

    /// S4 · 全局迭代地图：缺口 → 任务 → 提交，三列一张图，卡住的标红。
    fn map_ui(&mut self, ui: &mut egui::Ui) {
        let err = lock(&self.map_err).clone();
        let snap = lock(&self.map).clone();
        if let Some(e) = err {
            ui.colored_label(
                egui::Color32::from_rgb(220, 120, 120),
                format!("地图加载失败：{e}"),
            );
        }
        let Some(v) = snap else {
            ui.weak("正在读地图…");
            return;
        };
        let counts = v.get("counts");
        let num = |k: &str| {
            counts
                .and_then(|c| c.get(k))
                .and_then(|x| x.as_i64())
                .unwrap_or(-1)
        };
        ui.horizontal(|ui| {
            ui.strong(format!(
                "缺口 {} · 任务 {}（在飞 {}）· 提交 {}",
                num("gaps_open"),
                num("tasks_total"),
                num("tasks_live"),
                num("commits")
            ));
            let stuck = num("stuck");
            if stuck > 0 {
                ui.colored_label(
                    egui::Color32::from_rgb(230, 140, 90),
                    format!("· 卡住 {stuck} 条"),
                );
            } else if stuck == 0 {
                ui.weak("· 没有卡住的线");
            }
        });
        // 卡住清单（一眼看结论，不必逐列找红字）
        if let Some(arr) = v.get("stuck").and_then(|x| x.as_array()) {
            for s in arr.iter().filter_map(|x| x.as_str()).take(6) {
                ui.colored_label(egui::Color32::from_rgb(230, 140, 90), format!("⚠ {s}"));
            }
        }
        ui.separator();
        let red = egui::Color32::from_rgb(220, 120, 120);
        let _dim = egui::Color32::from_rgb(150, 150, 150);
        ui.columns(3, |cols| {
            // ① 缺口
            cols[0].set_max_width(cols[0].available_width());
            cols[0].strong("缺口");
            if let Some(arr) = v.get("gaps").and_then(|x| x.as_array()) {
                egui::ScrollArea::vertical()
                    .id_salt("map_gaps_scroll")
                    .show(&mut cols[0], |ui| {
                        for g in arr {
                            let id = g.get("id").and_then(|x| x.as_str()).unwrap_or("?");
                            let _state = g.get("state").and_then(|x| x.as_str()).unwrap_or("");
                            let prio = g.get("prio").and_then(|x| x.as_str()).unwrap_or("");
                            let ntasks = g
                                .get("tasks")
                                .and_then(|x| x.as_array())
                                .map(|a| a.len())
                                .unwrap_or(0);
                            let row = ui.horizontal(|ui| {
                                if prio.starts_with('P') && prio != "P3" {
                                    ui.colored_label(red, prio);
                                } else {
                                    ui.weak(prio);
                                }
                                ui.monospace(id);
                                ui.weak(format!("→ {ntasks} 任务"));
                            });
                            // ★ 症状太容易压到隔壁列（实测两轮都没修干净）⇒ 干脆不进版面，只做悬停提示：
                            //   这一列的一行必须**定宽可读**：`P1 GAP-xxx → N 任务`。
                            let sym = g.get("symptom").and_then(|x| x.as_str()).unwrap_or("");
                            if !sym.is_empty() {
                                row.response.on_hover_text(trunc(sym, 140));
                            }
                            if let Some(w) = g.get("stuck").and_then(|x| x.as_str()) {
                                ui.colored_label(red, format!("⚠ {w}"));
                            }
                            ui.separator();
                        }
                    });
            }
            // ② 任务
            cols[1].set_max_width(cols[1].available_width());
            cols[1].strong("任务");
            // M-5 · 合并三档：把 merge-status 的 items 按任务短号索引（`…xxxxxx`），用于按档上色
            let merge_map: std::collections::HashMap<String, (String, String)> = {
                let g = lock(&self.merge);
                let mut m = std::collections::HashMap::new();
                if let Some(mv) = g.as_ref() {
                    if mv.get("enabled").and_then(|x| x.as_bool()).unwrap_or(false) {
                        if let Some(items) = mv.get("items").and_then(|x| x.as_array()) {
                            for it in items {
                                let tid = it.get("task").and_then(|x| x.as_str()).unwrap_or("");
                                let st = it.get("state").and_then(|x| x.as_str()).unwrap_or("");
                                let fl = it.get("flag").and_then(|x| x.as_str()).unwrap_or("none");
                                if !tid.is_empty() && !st.is_empty() {
                                    let tail: String = tid
                                        .chars()
                                        .rev()
                                        .take(6)
                                        .collect::<Vec<_>>()
                                        .into_iter()
                                        .rev()
                                        .collect();
                                    m.insert(tail, (st.to_string(), fl.to_string()));
                                }
                            }
                        }
                    }
                }
                m
            };
            if let Some(arr) = v.get("tasks").and_then(|x| x.as_array()) {
                egui::ScrollArea::vertical()
                    .id_salt("map_tasks_scroll")
                    .show(&mut cols[1], |ui| {
                        for t in arr {
                            let id = t.get("id").and_then(|x| x.as_str()).unwrap_or("?");
                            let short = id
                                .rsplit('-')
                                .next()
                                .map(|s| {
                                    let n = s.chars().count();
                                    s.chars().skip(n.saturating_sub(6)).collect::<String>()
                                })
                                .unwrap_or_default();
                            let status = t.get("status").and_then(|x| x.as_str()).unwrap_or("");
                            let done = t.get("done").and_then(|x| x.as_i64()).unwrap_or(0);
                            let steps = t.get("steps").and_then(|x| x.as_i64()).unwrap_or(0);
                            let nc = t
                                .get("commits")
                                .and_then(|x| x.as_array())
                                .map(|a| a.len())
                                .unwrap_or(0);
                            ui.horizontal(|ui| {
                                ui.monospace(format!("…{short}"));
                                let live = !matches!(
                                    status,
                                    "done" | "failed" | "cancelled" | "terminated"
                                );
                                if live {
                                    ui.colored_label(
                                        egui::Color32::from_rgb(120, 220, 140),
                                        status,
                                    );
                                } else {
                                    ui.weak(status);
                                }
                                // M-5 三档颜色：已合并=绿 · 待合并=琥珀 · 不需合并=灰蓝；conflict 红、superseded 灰
                                if let Some((mst, mfl)) = merge_map.get(&short) {
                                    let (txt, col) = match mst.as_str() {
                                        "merged" => {
                                            ("已合并", egui::Color32::from_rgb(80, 200, 120))
                                        }
                                        "pending" => {
                                            ("待合并", egui::Color32::from_rgb(230, 180, 80))
                                        }
                                        "not_required" => {
                                            ("不需合并", egui::Color32::from_rgb(140, 160, 190))
                                        }
                                        _ => ("", egui::Color32::GRAY),
                                    };
                                    if !txt.is_empty() {
                                        ui.colored_label(col, txt);
                                    }
                                    match mfl.as_str() {
                                        "conflict" => {
                                            ui.colored_label(
                                                egui::Color32::from_rgb(230, 100, 100),
                                                "冲突",
                                            );
                                        }
                                        "superseded" => {
                                            ui.weak("已作废");
                                        }
                                        _ => {}
                                    }
                                }
                                ui.weak(format!("{done}/{steps} 步 · {nc} 提交"));
                            });
                            if let Some(w) = t.get("stuck").and_then(|x| x.as_str()) {
                                ui.colored_label(red, format!("⚠ {w}"));
                            }
                        }
                    });
            }
            // ③ 提交
            cols[2].set_max_width(cols[2].available_width());
            cols[2].strong("提交");
            if let Some(arr) = v.get("commits").and_then(|x| x.as_array()) {
                egui::ScrollArea::vertical()
                    .id_salt("map_commits_scroll")
                    .show(&mut cols[2], |ui| {
                        for c in arr {
                            let sha = c.get("sha").and_then(|x| x.as_str()).unwrap_or("?");
                            let subject = c.get("subject").and_then(|x| x.as_str()).unwrap_or("");
                            let files = c.get("files").and_then(|x| x.as_i64()).unwrap_or(0);
                            let ntask = c
                                .get("tasks")
                                .and_then(|x| x.as_array())
                                .map(|a| a.len())
                                .unwrap_or(0);
                            let c1 = ui.horizontal(|ui| {
                                ui.monospace(&sha[..sha.len().min(7)]);
                                ui.weak(format!("{files} 件"));
                                if ntask > 0 {
                                    ui.colored_label(
                                        egui::Color32::from_rgb(120, 200, 220),
                                        "↔任务",
                                    );
                                }
                            });
                            // 标题太长会压列 ⇒ 只做悬停（与缺口列同一条口径）
                            if !subject.is_empty() {
                                c1.response.on_hover_text(trunc(subject, 160));
                            }
                            ui.separator();
                        }
                    });
            }
        });
    }

    /// 取 activity 里「正在跑」的那几条（`tasks[].status == running`）。
    fn running_activities(&self) -> Vec<(String, Value)> {
        let mut out = Vec::new();
        let g = lock(&self.activity);
        if let Some(v) = g.as_ref() {
            let act = v.get("activity").and_then(|x| x.as_object());
            if let Some(map) = act {
                for (k, a) in map {
                    out.push((k.clone(), a.clone()));
                }
            }
        }
        out.sort_by(|a, b| a.0.cmp(&b.0));
        out
    }

    /// 顶条：在跑什么、最后动了哪个文件。**每条任务一行**（挤成一行会被截断 —— 实测踩过）。
    fn runbar(&mut self, ui: &mut egui::Ui, acts: &[(String, Value)]) {
        ui.horizontal(|ui| {
            ui.strong("工作台");
            ui.weak("· 只读视图（写操作走 CLI）");
            // S4：工作台 ⇄ 迭代地图（同一页签内切换，✗ 不新增一级页签）
            let label = if self.map_on {
                "← 回工作台"
            } else {
                "迭代地图 →"
            };
            if ui.button(label).clicked() {
                self.map_on = !self.map_on;
                if self.map_on {
                    self.last_map = None; // 立刻拉一次，别等 10s
                }
            }
            if acts.is_empty() {
                ui.weak("· 当前没有在跑的任务");
            } else {
                ui.weak(format!("· {} 条在跑", acts.len()));
            }
        });
        if acts.is_empty() {
            return;
        }
        {
            for (id, a) in acts {
                let last = a.get("last");
                let tool = last
                    .and_then(|l| l.get("tool"))
                    .and_then(|x| x.as_str())
                    .unwrap_or("—");
                let path = last
                    .and_then(|l| l.get("path"))
                    .and_then(|x| x.as_str())
                    .unwrap_or("");
                let stale = a.get("stale_s").and_then(|x| x.as_i64()).unwrap_or(-1);
                let short = id
                    .rsplit('-')
                    .next()
                    .map(|s| {
                        let n = s.chars().count();
                        s.chars().skip(n.saturating_sub(6)).collect::<String>()
                    })
                    .unwrap_or_default();
                // 三态灯（✗ 两态）：● 60s 内动过 · ◐ 5 分钟内 · ○ 更久/读不到
                let (dot, dot_color) = if (0..60).contains(&stale) {
                    ("●", egui::Color32::from_rgb(120, 220, 140))
                } else if (0..300).contains(&stale) {
                    ("◐", egui::Color32::from_rgb(230, 200, 110))
                } else {
                    ("○", egui::Color32::from_rgb(170, 110, 110))
                };
                ui.horizontal(|ui| {
                    ui.label(egui::RichText::new(dot).color(dot_color));
                    ui.monospace(format!("…{short}"));
                    ui.weak(tool);
                    if !path.is_empty() {
                        let name = path.rsplit('/').next().unwrap_or(path);
                        if ui.link(name).clicked() {
                            // 点一下就跳到该文件（工作台自己不写任何东西）
                            self.sel = path
                                .strip_prefix(&format!(
                                    "{}/00Zerg/",
                                    std::env::var("HOME").unwrap_or_default()
                                ))
                                .unwrap_or(path)
                                .to_string();
                            self.scroll_pending = true;
                        }
                    }
                    if stale >= 0 {
                        ui.weak(format!("静默 {stale}s"));
                    }
                });
            }
        }
    }

    /// 左：文件面（按目录折叠）。
    fn tree_ui(&mut self, ui: &mut egui::Ui, acts: &[(String, Value)]) {
        ui.horizontal(|ui| {
            ui.label("文件");
            ui.text_edit_singleline(&mut self.filter);
        });
        // 正在动的那几个件（高亮）
        let mut hot: Vec<String> = Vec::new();
        for (_, a) in acts {
            if let Some(p) = a
                .get("last")
                .and_then(|l| l.get("path"))
                .and_then(|x| x.as_str())
            {
                hot.push(strip_repo(p));
            }
            if let Some(rec) = a.get("recent").and_then(|x| x.as_array()) {
                for r in rec {
                    if let Some(p) = r.get("path").and_then(|x| x.as_str()) {
                        hot.push(strip_repo(p));
                    }
                }
            }
        }

        let g = lock(&self.tree);
        let Some(entries) = g.as_ref() else {
            ui.spinner();
            ui.weak("正在拉文件树…");
            return;
        };
        let entries = entries.clone();
        drop(g);

        // 选中项变化 ⇒ 把它的祖先目录自动展开（否则跳过来也看不见它）
        if self.scroll_pending && !self.sel.is_empty() {
            let mut acc = String::new();
            let parts: Vec<&str> = self.sel.split('/').collect();
            for seg in &parts[..parts.len().saturating_sub(1)] {
                acc = if acc.is_empty() {
                    (*seg).to_string()
                } else {
                    format!("{acc}/{seg}")
                };
                self.expanded.insert(acc.clone());
            }
        }

        let needle = self.filter.to_lowercase();
        let mut total = 0usize;

        if !needle.is_empty() {
            // 过滤时走平铺（要高亮"包含该串"的整条路径，折叠反而碍事）
            let mut shown = 0usize;
            egui::ScrollArea::both()
                .auto_shrink([false, false])
                .show(ui, |ui| {
                    for (p, tracked, status) in entries.iter() {
                        if !p.to_lowercase().contains(&needle) {
                            continue;
                        }
                        total += 1;
                        if shown >= TREE_RENDER_CAP {
                            continue;
                        }
                        shown += 1;
                        self.draw_file_row(ui, p, *tracked, status, &hot, 0, true);
                    }
                });
            ui.separator();
            ui.weak(format!("匹配 {total} 件 · 显示 {shown}"));
            return;
        }

        // 指纹：条数 + 首尾路径（列表变了才重建树）
        let key = (
            entries.len(),
            entries.first().map(|e| e.0.clone()).unwrap_or_default(),
            entries.last().map(|e| e.0.clone()).unwrap_or_default(),
        );
        let need = match &self.tree_cache {
            Some((k, _)) => *k != key,
            None => true,
        };
        if need {
            let mut root = TreeNode::default();
            for (p, tracked, status) in entries.iter() {
                root.insert(p, *tracked, status);
            }
            self.tree_cache = Some((key, std::sync::Arc::new(root)));
        }
        let root = self.tree_cache.as_ref().unwrap().1.clone();

        egui::ScrollArea::both()
            .auto_shrink([false, false])
            .show(ui, |ui| {
                self.render_node(ui, &root, "", 0, &hot, &mut total);
            });
        ui.separator();
        ui.weak(format!(
            "共 {} 件 · 显示 {total} 行（点目录折叠/展开）",
            entries.len()
        ));
    }

    /// 递归画一层目录 + 本层文件。
    fn render_node(
        &mut self,
        ui: &mut egui::Ui,
        node: &TreeNode,
        prefix: &str,
        depth: usize,
        hot: &[String],
        drawn: &mut usize,
    ) {
        for (name, child) in node.dirs.iter() {
            let path = if prefix.is_empty() {
                name.clone()
            } else {
                format!("{prefix}/{name}")
            };
            let open = self.expanded.contains(&path);
            let arrow = if open { "▾" } else { "▸" };
            let mut rt = egui::RichText::new(format!("{}{arrow} {name}/", "  ".repeat(depth)))
                .monospace()
                .size(12.0);
            // 子树里有正在被动的件 ⇒ 目录也标绿
            if hot.iter().any(|h| h.starts_with(&format!("{path}/"))) {
                rt = rt.color(egui::Color32::from_rgb(120, 220, 160));
            }
            let resp = ui.add(
                egui::Label::new(rt)
                    .wrap_mode(egui::TextWrapMode::Extend)
                    .sense(egui::Sense::click()),
            );
            if resp.clicked() {
                if open {
                    self.expanded.remove(&path);
                } else {
                    self.expanded.insert(path.clone());
                }
            }
            if self.scroll_pending && self.sel.starts_with(&format!("{path}/")) {
                resp.scroll_to_me(Some(egui::Align::Center));
                self.scroll_pending = false;
            }
            *drawn += 1;
            if open && *drawn < TREE_RENDER_CAP {
                self.render_node(ui, child, &path, depth + 1, hot, drawn);
            }
        }
        for (p, tracked, status) in node.files.iter() {
            if *drawn >= TREE_RENDER_CAP {
                return;
            }
            self.draw_file_row(ui, p, *tracked, status, hot, depth, false);
            *drawn += 1;
        }
    }

    /// 画一行文件（树内与过滤面共用）。
    fn draw_file_row(
        &mut self,
        ui: &mut egui::Ui,
        p: &str,
        tracked: bool,
        status: &str,
        hot: &[String],
        depth: usize,
        flat: bool,
    ) {
        let is_hot = hot.iter().any(|h| h == p);
        let name = if flat {
            p
        } else {
            p.rsplit('/').next().unwrap_or(p)
        };
        let mut label = if is_hot {
            format!("● {name}")
        } else {
            format!("{}{name}", "  ".repeat(depth))
        };
        if !status.is_empty() {
            label.push_str(&format!("  [{status}]"));
        }
        let mut rt = egui::RichText::new(label).monospace().size(12.0);
        if is_hot {
            rt = rt.color(egui::Color32::from_rgb(120, 220, 160));
        } else if !tracked {
            rt = rt.color(egui::Color32::from_rgb(200, 180, 90));
        } else if !status.is_empty() {
            rt = rt.color(egui::Color32::from_rgb(230, 170, 90));
        }
        let resp = ui.add(
            egui::Label::new(rt)
                .wrap_mode(egui::TextWrapMode::Extend)
                .sense(egui::Sense::click()),
        );
        if self.sel == p {
            ui.painter().rect_filled(
                resp.rect.expand2(egui::vec2(2.0, 1.0)),
                2.0,
                egui::Color32::from_rgb(45, 55, 70),
            );
        }
        if resp.clicked() {
            self.sel = p.to_string();
            self.scroll_pending = false;
        }
        if self.scroll_pending && self.sel == p {
            resp.scroll_to_me(Some(egui::Align::Center));
            self.scroll_pending = false;
        }
    }

    /// 中：只读代码查看器（行号 + 定宽滚动）。
    fn code_ui(&mut self, ui: &mut egui::Ui) {
        if self.sel.is_empty() {
            ui.centered_and_justified(|ui| {
                ui.weak("从左边选一个文件（● = 任务正在动它）");
            });
            return;
        }
        ui.horizontal(|ui| {
            ui.monospace(&self.sel);
            if ui.small_button("复制路径").clicked() {
                ui.ctx().copy_text(self.sel.clone());
            }
        });
        ui.separator();
        if let Some(e) = lock(&self.content_err).clone() {
            ui.colored_label(egui::Color32::from_rgb(220, 90, 90), e);
            return;
        }
        let Some(text) = lock(&self.content).clone() else {
            ui.spinner();
            ui.weak("正在读…");
            return;
        };
        egui::ScrollArea::both()
            .auto_shrink([false, false])
            .show(ui, |ui| {
                for (i, line) in text.lines().enumerate() {
                    ui.horizontal(|ui| {
                        ui.add_sized(
                            [44.0, 14.0],
                            egui::Label::new(
                                egui::RichText::new(format!("{:>4}", i + 1))
                                    .monospace()
                                    .size(12.0)
                                    .color(egui::Color32::from_rgb(120, 120, 130)),
                            ),
                        );
                        ui.add(
                            egui::Label::new(egui::RichText::new(line).monospace().size(12.5))
                                .wrap_mode(egui::TextWrapMode::Extend),
                        );
                    });
                }
            });
    }

    /// 底：缺口面（P3）—— 未闭缺口按 prio 排，能连到任务的直接点名。
    fn gaps_ui(&mut self, ui: &mut egui::Ui, _acts: &[(String, Value)]) {
        // gap_id → (task 短 id, status)：用活动面里带的整表任务连（`/api/tasks?activity=1` 含 tasks[]）
        let mut linked: std::collections::HashMap<String, (String, String)> =
            std::collections::HashMap::new();
        {
            let g = lock(&self.activity);
            if let Some(v) = g.as_ref() {
                if let Some(arr) = v.get("tasks").and_then(|x| x.as_array()) {
                    for t in arr {
                        let gid = t.get("gap_id").and_then(|x| x.as_str()).unwrap_or("");
                        if gid.is_empty() {
                            continue;
                        }
                        let tid = t.get("id").and_then(|x| x.as_str()).unwrap_or("");
                        let short: String = {
                            let n = tid.chars().count();
                            tid.chars().skip(n.saturating_sub(6)).collect()
                        };
                        let st = t.get("status").and_then(|x| x.as_str()).unwrap_or("?");
                        linked.insert(gid.to_string(), (short, st.to_string()));
                    }
                }
            }
        }

        if let Some(e) = lock(&self.gaps_err).clone() {
            ui.colored_label(
                egui::Color32::from_rgb(220, 90, 90),
                format!("缺口账读不了：{e}"),
            );
            return;
        }
        let g = lock(&self.gaps);
        let Some(v) = g.as_ref() else {
            ui.weak("正在读缺口账…");
            return;
        };
        let total = v.get("total").and_then(|x| x.as_u64()).unwrap_or(0);
        ui.horizontal(|ui| {
            ui.strong("缺口");
            ui.weak(format!("· 未闭 {total} 条（按 prio · 点条目复制 id）"));
        });
        ui.separator();
        let items = v
            .get("items")
            .and_then(|x| x.as_array())
            .cloned()
            .unwrap_or_default();
        egui::ScrollArea::vertical()
            .auto_shrink([false, false])
            .show(ui, |ui| {
                for it in items {
                    let id = it.get("id").and_then(|x| x.as_str()).unwrap_or("");
                    let prio = it.get("prio").and_then(|x| x.as_str()).unwrap_or("—");
                    let sym = it.get("symptom").and_then(|x| x.as_str()).unwrap_or("");
                    let brief: String = if sym.chars().count() > 62 {
                        sym.chars().take(62).collect::<String>() + "…"
                    } else {
                        sym.to_string()
                    };
                    let prio_color = match prio {
                        "P0" => egui::Color32::from_rgb(230, 120, 120),
                        "P1" => egui::Color32::from_rgb(230, 180, 110),
                        _ => egui::Color32::from_rgb(170, 170, 180),
                    };
                    ui.horizontal(|ui| {
                        ui.label(
                            egui::RichText::new(prio)
                                .monospace()
                                .size(11.5)
                                .color(prio_color),
                        );
                        let resp = ui.add(
                            egui::Label::new(
                                egui::RichText::new(format!("{id}  {brief}"))
                                    .monospace()
                                    .size(11.5),
                            )
                            .wrap_mode(egui::TextWrapMode::Truncate)
                            .sense(egui::Sense::click()),
                        );
                        if resp.clicked() {
                            ui.ctx().copy_text(id.to_string());
                        }
                        match linked.get(id) {
                            Some((short, st)) => {
                                ui.weak(format!("→ 任务 …{short} · {st}"));
                            }
                            None => {
                                ui.weak("→ 无关联任务");
                            }
                        }
                    });
                }
            });
    }

    /// 右：动作面（最近几笔）。
    fn actions_ui(&mut self, ui: &mut egui::Ui, acts: &[(String, Value)]) {
        ui.strong("动作");
        ui.weak("（任务正在做的最新 5 笔）");
        ui.separator();
        if acts.is_empty() {
            ui.weak("无在跑任务 ⇒ 无动作流");
            return;
        }
        egui::ScrollArea::vertical()
            .auto_shrink([false, false])
            .show(ui, |ui| {
                for (id, a) in acts {
                    let short = id
                        .rsplit('-')
                        .next()
                        .map(|s| s.to_string())
                        .unwrap_or_default();
                    ui.label(egui::RichText::new(format!("任务 …{short}")).strong());
                    if let Some(rec) = a.get("recent").and_then(|x| x.as_array()) {
                        for r in rec.iter().rev() {
                            let at = local_hms(r.get("at").and_then(|x| x.as_str()).unwrap_or(""));
                            let ev = r.get("event").and_then(|x| x.as_str()).unwrap_or("");
                            let tool = r.get("tool").and_then(|x| x.as_str()).unwrap_or("");
                            let path = r.get("path").and_then(|x| x.as_str()).unwrap_or("");
                            let rc = r.get("rc").and_then(|x| x.as_i64());
                            let mut line = format!("{at} {ev} {tool}");
                            if !path.is_empty() {
                                line.push_str(&format!(
                                    " {}",
                                    path.rsplit('/').next().unwrap_or(path)
                                ));
                            }
                            if let Some(c) = rc {
                                line.push_str(&format!(" rc={c}"));
                            }
                            let color = match rc {
                                Some(0) => egui::Color32::from_rgb(160, 210, 160),
                                Some(_) => egui::Color32::from_rgb(220, 120, 120),
                                None => egui::Color32::from_rgb(150, 150, 160),
                            };
                            ui.label(
                                egui::RichText::new(line)
                                    .monospace()
                                    .size(11.5)
                                    .color(color),
                            );
                        }
                    }
                    ui.separator();
                }
            });
    }
}

/// 最小的 URL 转义（路径里可能有空格/中文；✗ 不引依赖）。
fn url_escape(s: &str) -> String {
    let mut out = String::new();
    for b in s.as_bytes() {
        match b {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' | b'/' => {
                out.push(*b as char)
            }
            _ => out.push_str(&format!("%{:02X}", b)),
        }
    }
    out
}

/// strip_repo —— 仓内相对路径（仓外路径原样返回，树里不会命中）。
fn strip_repo(p: &str) -> String {
    p.strip_prefix(&format!(
        "{}/00Zerg/",
        std::env::var("HOME").unwrap_or_default()
    ))
    .unwrap_or(p)
    .to_string()
}

/// local_hms —— RFC3339（UTC）⇒ 本机钟点 `HH:MM:SS`（✗ 直接打 Z 串：人看不懂「比我们慢 8 小时」）。
fn local_hms(rfc3339: &str) -> String {
    match chrono::DateTime::parse_from_rfc3339(rfc3339) {
        Ok(d) => d
            .with_timezone(&chrono::Local)
            .format("%H:%M:%S")
            .to_string(),
        Err(_) => rfc3339.to_string(),
    }
}
