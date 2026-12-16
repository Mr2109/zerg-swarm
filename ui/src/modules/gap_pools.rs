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
use std::borrow::Cow;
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
    offset: usize,
    limit: usize,
    total: Option<i64>,
    loading_more: bool,
}

static ST: Mutex<Option<St>> = Mutex::new(None);

fn with<R>(f: impl FnOnce(&mut St) -> R) -> R {
    let mut g = ST.lock().unwrap_or_else(|e| e.into_inner());
    if g.is_none() {
        *g = Some(St {
            pool: Pool::Candidates,
            slot: None,
            data: None,
            offset: 0,
            limit: 200,
            total: None,
            loading_more: false,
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
        st.offset = 0;
        st.total = None;
        st.loading_more = false;
    });
}

/// 分页取数（offset/limit 由 UI 传）——同族 fetch_gap_pool_async。
fn start_at(pool: Pool, offset: usize, limit: usize) {
    let slot = api::fetch_gap_pool_async_at(pool.id(), offset, limit);
    with(|st| {
        st.slot = Some(slot);
        st.loading_more = true;
    });
}

/// 每帧把异步结果搬进 data（失败不静默：错误原文要显示出来）。
/// 追加模式：把新页 lines 接到已有 data 的 lines 后面。
fn pump() {
    let ready = with(|st| {
        let slot = st.slot.as_ref()?;
        let got = slot.lock().unwrap_or_else(|e| e.into_inner()).take();
        got
    });
    if let Some(res) = ready {
        with(|st| {
            let more = st.loading_more;
            match res {
                Ok(v) => {
                    if let Some(total) = v.get("total").and_then(|x| x.as_i64()) {
                        st.total = Some(total);
                    }
                    if more {
                        if let Some(Ok(ref mut data)) = st.data {
                            if let Some(existing) =
                                data.get_mut("lines").and_then(|x| x.as_array_mut())
                            {
                                let new_lines: Vec<Value> = v
                                    .get("lines")
                                    .and_then(|x| x.as_array())
                                    .map(|arr| {
                                        arr.iter()
                                            .map(|x| Value::String(line_to_string(x)))
                                            .collect()
                                    })
                                    .unwrap_or_default();
                                existing.extend(new_lines);
                            }
                        }
                    } else {
                        st.data = Some(Ok(v));
                    }
                    st.offset += st.limit;
                    st.loading_more = false;
                }
                Err(e) => {
                    st.data = Some(Err(e));
                    st.loading_more = false;
                }
            }
            st.slot = None;
        });
    }
}

/// 状态中文化（未知值前缀「未映射:」，绝不直接显示英文原值）。
fn status_zh(s: &str) -> Cow<'static, str> {
    match s {
        "pending" => Cow::Borrowed("待处理"),
        "converted" => Cow::Borrowed("已转报告"),
        "merged" => Cow::Borrowed("已合并"),
        "expired" => Cow::Borrowed("已过期"),
        "promoted" | "accepted" => Cow::Borrowed("已接纳"),
        "queued" => Cow::Borrowed("排队中"),
        "in-progress" | "in_progress" | "running" => Cow::Borrowed("进行中"),
        "done" => Cow::Borrowed("已完成"),
        "failed" => Cow::Borrowed("失败"),
        "cancelled" => Cow::Borrowed("已取消"),
        "superseded" => Cow::Borrowed("已替代"),
        "duplicate" => Cow::Borrowed("重复"),
        "obsolete" => Cow::Borrowed("已过时"),
        "abandoned" => Cow::Borrowed("已放弃"),
        "blocked" => Cow::Borrowed("受阻"),
        // ★ 缺口账用 state 三值（中文），与意见池的英文 status 不同 —— 不再显示「未映射:仍缺」
        "仍缺" => Cow::Borrowed("仍缺"),
        "已解" => Cow::Borrowed("已解"),
        "不做" => Cow::Borrowed("不做"),
        _ => Cow::Owned(format!("未映射:{}", s)),
    }
}

fn status_color(s: &str) -> egui::Color32 {
    match s {
        "pending" => egui::Color32::from_rgb(200, 160, 40),
        "promoted" | "accepted" => egui::Color32::from_rgb(70, 160, 90),
        "merged" => egui::Color32::from_rgb(70, 130, 200),
        "expired" | "discarded" => egui::Color32::from_gray(130),
        // 缺口账三值：仍缺要最醒目（未解决）、已解绿、不做灰
        "仍缺" => egui::Color32::from_rgb(220, 120, 60),
        "已解" => egui::Color32::from_rgb(70, 160, 90),
        "不做" => egui::Color32::from_gray(130),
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

/// 池回执的单条 → 可解析的 JSON 文本。
///
/// ★ 2026-11-24 实测：后端把 `lines` 从「JSON 字符串数组」改成了「对象数组」
/// （cid/status/body/when 四字段）。UI 仍按 `as_str()` 取 ⇒ 全部落空 ⇒ **页面空白**。
/// ⇒ 这里两种形态都吃：对象用 to_string 还原成 JSON 文本，字符串原样。
/// 服务端不必回退成字符串数组（那是把"结构化"退回"让前端自己猜"）。
fn line_to_string(v: &Value) -> String {
    if let Some(s) = v.as_str() {
        return s.to_string();
    }
    serde_json::to_string(v).unwrap_or_default()
}

/// 缺口账单条的「已解时刻」（意见池没有 ⇒ 空）。
fn solved_at_of(line: &str) -> String {
    serde_json::from_str::<Value>(line)
        .ok()
        .and_then(|v| {
            v.get("solved_at")
                .and_then(|x| x.as_str())
                .map(|s| s.to_string())
        })
        .unwrap_or_default()
}

/// `YYYY-MM-DD` → 距 1970 的天数（民用历算法；解析不了返回 None，绝不猜）。
fn days_from_date(d: &str) -> Option<i64> {
    let date = d.split('T').next().unwrap_or(d);
    let mut it = date.split('-');
    let y: i64 = it.next()?.parse().ok()?;
    let m: i64 = it.next()?.parse().ok()?;
    let day: i64 = it.next()?.parse().ok()?;
    if !(1..=12).contains(&m) || !(1..=31).contains(&day) {
        return None;
    }
    let y2 = if m <= 2 { y - 1 } else { y };
    let era = if y2 >= 0 { y2 } else { y2 - 399 } / 400;
    let yoe = y2 - era * 400;
    let mp = (m + 9) % 12;
    let doy = (153 * mp + 2) / 5 + day - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    Some(era * 146097 + doe - 719468)
}

/// 今天距 1970 的天数（本机时钟）。
fn today_days() -> i64 {
    let secs = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs() as i64)
        .unwrap_or(0);
    secs / 86400
}

/// 归档判定（Mr2109 2026-11-24 定）：**已解时间超过一个月 ⇒ 归档**。
/// 解不出来（无 solved_at / 格式怪）⇒ 不归档（宁可留在「已解」组，也不把它藏起来）。
fn is_archived(solved_at: &str, now_days: i64) -> bool {
    match days_from_date(solved_at) {
        Some(d) => now_days - d > 30,
        None => false,
    }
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
        .and_then(|x| x.as_str())
        .unwrap_or("?")
        .to_string();
    let status = v
        .get("status")
        .and_then(|x| x.as_str())
        .unwrap_or("")
        .to_string();
    let body = v
        .get("body")
        .and_then(|x| x.as_str())
        .unwrap_or("")
        .to_string();
    let when = v
        .get("when")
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
                st.offset = 0;
                st.total = None;
                st.loading_more = false;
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
                .map(|arr| arr.iter().map(line_to_string).collect())
                .unwrap_or_default();
            if lines.is_empty() {
                ui.label(RichText::new(t!("gap_pools.empty").to_string()).weak());
                return;
            }
            egui::ScrollArea::vertical()
                .auto_shrink([false, false])
                .show(ui, |ui| {
                    // ★ 2026-11-24 Mr2109 定：缺口账**按状态分组**展示，顺序固定：
                    //   仍缺 → 已立项 → 已解 → 归档 → 不做；
                    //   其中「已解时间超过一个月」的并入「归档」。
                    //   意见池保持原样（它的状态种类多，分组反而增加噪音）。
                    let now_days = today_days();
                    // 行 = (cid, status, body, when)；抽别名避免 clippy type_complexity
                    type GapRow = (String, String, String, String);
                    let mut groups: Vec<(&str, Vec<GapRow>)> = vec![
                        ("仍缺", vec![]),
                        ("已立项", vec![]),
                        ("已解", vec![]),
                        ("归档", vec![]),
                        ("不做", vec![]),
                    ];
                    for line in &lines {
                        let (cid, status, body, when) = row_of(line);
                        let gi = match status.as_str() {
                            "仍缺" => 0,
                            "已立项" => 1,
                            "不做" => 4,
                            "已解" if is_archived(&solved_at_of(line), now_days) => 3,
                            "已解" => 2,
                            // 认不出的状态：仍展示（并入已解组尾），不隐藏
                            _ => 2,
                        };
                        groups[gi].1.push((cid, status, body, when));
                    }
                    for (title, rows) in &groups {
                        if rows.is_empty() {
                            continue;
                        }
                        ui.add_space(3.0);
                        ui.label(
                            RichText::new(format!("{} · {}", title, rows.len()))
                                .strong()
                                .size(11.0),
                        );
                        for (cid, status, body, when) in rows {
                            ui.horizontal_wrapped(|ui| {
                                ui.label(RichText::new(cid).monospace().weak());
                                if !status.is_empty() {
                                    ui.label(
                                        RichText::new(status_zh(status))
                                            .color(status_color(status)),
                                    );
                                }
                                ui.label(short(body, 140));
                                if !when.is_empty() {
                                    ui.label(RichText::new(when).weak());
                                }
                            });
                        }
                    }
                });

            // ── 翻页：加载更多 ──
            let (offset, total, loading) = with(|st| (st.offset, st.total, st.loading_more));
            if loading {
                ui.label(RichText::new(t!("gap_pools.loading_more").to_string()).weak());
            } else if let Some(total) = total {
                if (offset as i64) < total {
                    if ui.button(t!("gap_pools.load_more").to_string()).clicked() {
                        with(|st| {
                            start_at(st.pool, st.offset, st.limit);
                        });
                    }
                    ui.label(RichText::new(format!("已加载 {} / {}", lines.len(), total)).weak());
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{days_from_date, is_archived, line_to_string, row_of, status_zh};

    #[test]
    fn test_status_zh() {
        // 11 条映射
        assert_eq!(status_zh("pending"), "待处理");
        assert_eq!(status_zh("queued"), "排队中");
        assert_eq!(status_zh("in-progress"), "进行中");
        assert_eq!(status_zh("in_progress"), "进行中");
        assert_eq!(status_zh("running"), "进行中");
        assert_eq!(status_zh("done"), "已完成");
        assert_eq!(status_zh("failed"), "失败");
        assert_eq!(status_zh("cancelled"), "已取消");
        assert_eq!(status_zh("superseded"), "已替代");
        assert_eq!(status_zh("duplicate"), "重复");
        assert_eq!(status_zh("obsolete"), "已过时");
        assert_eq!(status_zh("abandoned"), "已放弃");
        assert_eq!(status_zh("blocked"), "受阻");
        // 1 个未知值
        assert_eq!(status_zh("whatever"), "未映射:whatever");
    }

    #[test]
    fn line_to_string_handles_object_and_string() {
        use serde_json::json;
        // 对象形态（后端现在的写法）
        let obj =
            json!({"cid":"g1","status":"pending","body":"一条建议","when":"2026-11-24T10:00:00Z"});
        let s = line_to_string(&obj);
        let (cid, status, body, when) = row_of(&s);
        assert_eq!(cid, "g1");
        assert_eq!(status, "pending");
        assert_eq!(body, "一条建议");
        assert_eq!(when, "2026-11-24");

        // 字符串形态（旧写法，仍要兼容）
        let raw = json!("{\"cid\":\"g2\",\"status\":\"done\",\"body\":\"旧形态\"}");
        let s2 = line_to_string(&raw);
        let (cid2, status2, body2, _) = row_of(&s2);
        assert_eq!(cid2, "g2");
        assert_eq!(status2, "done");
        assert_eq!(body2, "旧形态");
    }

    #[test]
    fn gap_state_values_are_mapped() {
        // 缺口账用中文 state 三值，必须原样给出、不许落进「未映射:」
        assert_eq!(status_zh("仍缺").as_ref(), "仍缺");
        assert_eq!(status_zh("已解").as_ref(), "已解");
        assert_eq!(status_zh("不做").as_ref(), "不做");
        // 真未知才打「未映射:」前缀
        assert!(status_zh("weird").starts_with("未映射:"));
    }

    #[test]
    fn archive_rule_is_one_month() {
        // 2026-11-24 为今天
        let today = days_from_date("2026-11-24").unwrap();
        // 刚解（1 天内）⇒ 不归档
        assert!(!is_archived("2026-11-24T19:38:00.16977+08:00", today));
        // 30 天前 ⇒ 仍在「已解」（规则是"超过一个月"）
        assert!(!is_archived("2026-10-25T00:00:00Z", today));
        // 超过一个月 ⇒ 归档
        assert!(is_archived("2026-10-20T00:00:00Z", today));
        // 解不出来 ⇒ 不归档（绝不把它藏起来）
        assert!(!is_archived("", today));
        assert!(!is_archived("垃圾", today));
    }

    #[test]
    fn days_from_date_basics() {
        assert_eq!(days_from_date("1970-01-01"), Some(0));
        assert_eq!(
            days_from_date("2026-11-24").unwrap() - days_from_date("2026-10-25").unwrap(),
            30
        );
    }
}
