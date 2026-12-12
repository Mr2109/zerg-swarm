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

/// 左树一次最多画多少行（3.8k 全画会掉帧；用过滤框缩窄）。
const TREE_RENDER_CAP: usize = 800;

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

    /// 顶条：在跑什么、最后动了哪个文件。
    fn runbar(&mut self, ui: &mut egui::Ui, acts: &[(String, Value)]) {
        ui.horizontal_wrapped(|ui| {
            ui.strong("工作台");
            ui.weak("· 只读视图（写操作走 CLI）");
            ui.separator();
            if acts.is_empty() {
                ui.weak("当前没有在跑的任务");
                return;
            }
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
                    .map(|s| s.to_string())
                    .unwrap_or_default();
                let dot = if stale >= 0 && stale < 60 {
                    "●"
                } else {
                    "○"
                };
                ui.label(format!("{dot} 任务 …{short} · {tool}"));
                if !path.is_empty() {
                    let name = path.rsplit('/').next().unwrap_or(path);
                    if ui.link(name).clicked() {
                        // 点一下就跳到该文件（工作台自己不写任何东西）
                        self.sel = path
                            .strip_prefix("~/00Zerg/")
                            .unwrap_or(path)
                            .to_string();
                    }
                }
                if stale >= 0 {
                    ui.weak(format!("静默 {stale}s"));
                }
                ui.separator();
            }
        });
    }

    /// 左：文件面。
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
                if let Some(rel) = p.strip_prefix("~/00Zerg/") {
                    hot.push(rel.to_string());
                } else {
                    hot.push(p.to_string());
                }
            }
            if let Some(rec) = a.get("recent").and_then(|x| x.as_array()) {
                for r in rec {
                    if let Some(p) = r.get("path").and_then(|x| x.as_str()) {
                        if let Some(rel) = p.strip_prefix("~/00Zerg/") {
                            hot.push(rel.to_string());
                        }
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
        let needle = self.filter.to_lowercase();
        let mut shown = 0usize;
        let mut total = 0usize;
        egui::ScrollArea::vertical()
            .auto_shrink([false, false])
            .show(ui, |ui| {
                for (p, tracked, status) in entries {
                    if !needle.is_empty() && !p.to_lowercase().contains(&needle) {
                        continue;
                    }
                    total += 1;
                    if shown >= TREE_RENDER_CAP {
                        continue;
                    }
                    shown += 1;
                    let is_hot = hot.iter().any(|h| h == p);
                    let mut label = String::new();
                    if is_hot {
                        label.push_str("● ");
                    }
                    label.push_str(p);
                    let mut rt = egui::RichText::new(label).monospace().size(12.0);
                    if is_hot {
                        rt = rt.color(egui::Color32::from_rgb(120, 220, 160));
                    } else if !*tracked {
                        rt = rt.color(egui::Color32::from_rgb(200, 180, 90));
                    } else if !status.is_empty() {
                        rt = rt.color(egui::Color32::from_rgb(230, 170, 90));
                    }
                    if ui.selectable_label(self.sel == *p, rt).clicked() {
                        self.sel = p.clone();
                    }
                }
            });
        ui.separator();
        ui.weak(format!(
            "显示 {shown} / 匹配 {total} 件（共 {} 件已跟踪）",
            entries.len()
        ));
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
                        ui.label(egui::RichText::new(line).monospace().size(12.5));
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
                            let at = r.get("at").and_then(|x| x.as_str()).unwrap_or("");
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
