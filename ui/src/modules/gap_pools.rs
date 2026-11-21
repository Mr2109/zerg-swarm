//! 意见池 / 缺口账（只读页）—— 2026-11-21
//!
//! 干什么：把 `~/.zerg/state` 下两个池子的最近条目显示出来，一个标签页一个池：
//!   · 意见池 = `zerg-cli-gap-candidates.jsonl`（执行者边干边报的建议，候选，不进正式账）
//!   · 缺口账 = `zerg-cli-gaps.jsonl`（正式缺口账，带 handmade/impact/prio）
//!
//! 只读：本页**没有**接受/丢弃按钮（口径：池子改态走 CLI，UI 不做第二套写路径）。
//! 取数走主控 `/api/gap-pools/<pool>`（服务端只给 tail 若干行原文，UI 只负责解析与显示）。

use egui::RichText;
use rust_i18n::t; // 文件级导入——否则 t!() 报 cannot find macro
use serde_json::Value;
use std::sync::Mutex;

use crate::api::{self, SharedResult};

#[derive(Clone, Copy, PartialEq, Eq)]
enum Pool {
    Candidates,
    Gaps,
}

impl Pool {
    fn id(self) -> &'static str {
        match self {
            Pool::Candidates => "gap-candidates",
            Pool::Gaps => "gaps",
        }
    }
    fn label(self) -> String {
        match self {
            Pool::Candidates => t!("gap_pools.tab_candidates").to_string(),
            Pool::Gaps => t!("gap_pools.tab_gaps").to_string(),
        }
    }
}

struct St {
    pool: Pool,
    slot: Option<SharedResult<Value>>,
    data: Option<Result<Value, String>>,
}

static ST: Mutex<Option<St>> = Mutex::new(None);

fn with<R>(f: impl FnOnce(&mut St) -> R) -> R {
    let mut g = ST.lock().unwrap_or_else(|e| e.into_inner());
    if g.is_none() {
        *g = Some(St {
            pool: Pool::Candidates,
            slot: None,
            data: None,
        });
    }
    f(g.as_mut().unwrap())
}

/// 发起取数（同一池只允许一路在飞）。
fn start(pool: Pool) {
    let slot = api::fetch_gap_pool_async(pool.id());
    with(|st| {
        st.data = None;
        st.slot = Some(slot);
    });
}

/// 每帧把异步结果搬进 data（失败不静默：错误原文要显示出来）。
fn pump() {
    let ready = with(|st| {
        let Some(slot) = st.slot.as_ref() else {
            return None;
        };
        let got = slot.lock().unwrap_or_else(|e| e.into_inner()).take();
        got
    });
    if let Some(res) = ready {
        with(|st| {
            st.data = Some(res);
            st.slot = None;
        });
    }
}

fn status_color(s: &str) -> egui::Color32 {
    match s {
        "pending" => egui::Color32::from_rgb(200, 160, 40),
        "promoted" | "accepted" => egui::Color32::from_rgb(70, 160, 90),
        "merged" => egui::Color32::from_rgb(70, 130, 200),
        "expired" | "discarded" => egui::Color32::from_gray(130),
        _ => egui::Color32::from_gray(170),
    }
}

fn short(s: &str, max: usize) -> String {
    let n = s.chars().count();
    if n <= max {
        return s.to_string();
    }
    let mut out: String = s.chars().take(max).collect();
    out.push('…');
    out
}

/// 一条池记录 → (cid, status, 正文, 时间)
fn row_of(line: &str) -> (String, String, String, String) {
    let Ok(v) = serde_json::from_str::<Value>(line) else {
        return (
            String::from("?"),
            String::new(),
            short(line, 90),
            String::new(),
        );
    };
    let cid = v
        .get("cid")
        .or_else(|| v.get("id"))
        .and_then(|x| x.as_str())
        .unwrap_or("?")
        .to_string();
    let status = v
        .get("status")
        .or_else(|| v.get("state"))
        .and_then(|x| x.as_str())
        .unwrap_or("")
        .to_string();
    let body = v
        .get("want")
        .or_else(|| v.get("symptom"))
        .and_then(|x| x.as_str())
        .unwrap_or("")
        .to_string();
    let when = v
        .get("created_at")
        .or_else(|| v.get("found_at"))
        .and_then(|x| x.as_str())
        .unwrap_or("")
        .chars()
        .take(10)
        .collect::<String>();
    (cid, status, body, when)
}

pub fn ui(ui: &mut egui::Ui) {
    pump();

    // 第一次进来：起取数
    let need_first = with(|st| st.data.is_none() && st.slot.is_none());
    if need_first {
        let p = with(|st| st.pool);
        start(p);
    }

    // ── 顶栏：两个标签页 + 刷新 + 总条数 ──
    let mut switch_to: Option<Pool> = None;
    ui.horizontal(|ui| {
        for p in [Pool::Candidates, Pool::Gaps] {
            let cur = with(|st| st.pool) == p;
            if ui.selectable_label(cur, p.label()).clicked() && !cur {
                switch_to = Some(p);
            }
        }
        ui.separator();
        if ui.button(t!("gap_pools.refresh").to_string()).clicked() {
            switch_to = Some(with(|st| st.pool));
            with(|st| {
                st.slot = None;
                st.data = None;
            });
        }
        if let Some(total) = with(|st| {
            st.data
                .as_ref()
                .and_then(|d| d.as_ref().ok())
                .and_then(|v| v.get("total"))
                .and_then(|x| x.as_i64())
        }) {
            ui.label(RichText::new(format!("{} {}", t!("gap_pools.total"), total)).weak());
        }
    });

    if let Some(p) = switch_to {
        with(|st| st.pool = p);
        start(p);
    }

    ui.separator();

    // ── 主体 ──
    let data = with(|st| st.data.clone());
    match data {
        None => {
            ui.label(RichText::new(t!("gap_pools.loading").to_string()).weak());
        }
        Some(Err(e)) => {
            ui.label(
                RichText::new(format!("{}: {}", t!("gap_pools.err"), short(&e, 300)))
                    .color(egui::Color32::from_rgb(200, 80, 80)),
            );
        }
        Some(Ok(v)) => {
            if v.get("missing").and_then(|x| x.as_bool()).unwrap_or(false) {
                ui.label(
                    RichText::new(format!(
                        "{} {}",
                        t!("gap_pools.missing"),
                        v.get("path").and_then(|x| x.as_str()).unwrap_or("")
                    ))
                    .color(egui::Color32::from_rgb(200, 140, 60)),
                );
            }
            let lines: Vec<String> = v
                .get("lines")
                .and_then(|x| x.as_array())
                .map(|arr| {
                    arr.iter()
                        .filter_map(|x| x.as_str().map(|s| s.to_string()))
                        .collect()
                })
                .unwrap_or_default();
            if lines.is_empty() {
                ui.label(RichText::new(t!("gap_pools.empty").to_string()).weak());
                return;
            }
            egui::ScrollArea::vertical()
                .auto_shrink([false, false])
                .show(ui, |ui| {
                    for line in &lines {
                        let (cid, status, body, when) = row_of(line);
                        ui.horizontal_wrapped(|ui| {
                            ui.label(RichText::new(cid).monospace().weak());
                            if !status.is_empty() {
                                ui.label(RichText::new(&status).color(status_color(&status)));
                            }
                            ui.label(short(&body, 140));
                            if !when.is_empty() {
                                ui.label(RichText::new(when).weak());
                            }
                        });
                    }
                });
        }
    }
}
