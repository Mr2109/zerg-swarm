//! 顶部状态条（status_bar.rs——仅新建，不动既有件）
//! 一行不换行、不撑高：显示四态计数（需你 · 卡住 · 在跑 · 完成）。
//! 色值用本地语义常量，不引用 theme.rs（避免与另一路撞依赖）。

use eframe::egui;

// ── 语义色常量（本地定义，不依赖 theme.rs）────────────────────────────
const WARN: egui::Color32 = egui::Color32::from_rgb(0xcf, 0x80, 0x6d); // 需你 / 卡住（醒目）
const NEUTRAL: egui::Color32 = egui::Color32::from_rgb(120, 120, 120); // 中性灰（弱化）

/// 状态四态计数。
#[derive(Default, Clone, Copy, PartialEq, Eq, Debug)]
pub struct StatusSummary {
    pub needs_you: usize, // 需你（脑等你拍板）
    pub running: usize,   // 在跑
    pub stuck: usize,     // 卡住（系统出问题，与会上面那个严格区分）
    pub done: usize,      // 完成
    /// F2（2026-12-01）：本会话当前任务的步进度。
    /// ★ 分子 step_done / 分母 step_total —— 分母来自后端 steps（提交时冻结，模型改不了）。
    /// ★ step_total == 0 ⇒ 没有可信分母 ⇒ 不画这一格（调研铁律：没分母不许渲染 X/Y）。
    pub step_done: usize,
    pub step_total: usize,
}

impl StatusSummary {
    /// 四态总数（供参考）。
    /// ★ 步进度不计入计数：它是**同一路任务的内部进度**，不是第五种态
    ///   （计进来会让「在跑 1」和「步 1/3」叠成 2，语义就混了）。
    pub fn total(&self) -> usize {
        self.needs_you + self.running + self.stuck + self.done
    }

    /// 有没有任何东西可画（含步进度）—— all_quiet 的判据用它。
    pub fn is_empty(&self) -> bool {
        self.total() == 0 && self.step_total == 0
    }

    /// 什么都没有可画 = 无人待命、无任务在跑/卡住/完成、也没有步进度。
    pub fn all_quiet(&self) -> bool {
        self.is_empty()
    }
}

/// 纯函数：四态计数 → 文案与是否醒目的有序列表。
/// 顺序固定：需你 · 卡住 · 在跑 · 完成（前两个是「要人看」，排前面）。
/// 计数为 0 的态不出现（零值文案被过滤）。
pub fn summary_text(s: &StatusSummary) -> Vec<(String, bool)> {
    // 过滤口径 = 计数为 0 才隐藏；醒目口径 = 只有「需你 / 卡住」。
    // （旧实现在这里把「醒目」当归一条件，导致「在跑 / 完成」全被吞掉，与自带用例冲突。）
    vec![
        // (文案, 是否醒目, 计数)；醒目 = 只有「需你 / 卡住」（要人看的两种）
        (format!("需你 {}", s.needs_you), true, s.needs_you),
        (format!("卡住 {}", s.stuck), true, s.stuck),
        (format!("在跑 {}", s.running), false, s.running),
        // F2：步进度 —— 只有分母可信（>0）才画。
        // ★ 文案必须带标签「步」：不能和上面的计数共用语义（调研铁律③）。
        (
            format!("步 {}/{}", s.step_done, s.step_total),
            false,
            u8::from(s.step_total > 0) as usize,
        ),
        (format!("完成 {}", s.done), false, s.done),
    ]
    .into_iter()
    .filter(|(_, _, n)| *n > 0)
    .map(|(text, highlight, _)| (text, highlight))
    .collect()
}

/// 渲染：一行、不换行、不撑高（高度 ≤ 一行文本）。
/// `stale` = 24 小时窗口外的历史暂停条数（Mr2109 2026-12-01 定：不进主数字，只走悬停）。
pub fn draw(ui: &mut egui::Ui, s: &StatusSummary, stale: usize) {
    // 全零时显示「一切正常」（弱化），不许什么都不画。
    if s.all_quiet() {
        let hover = if stale > 0 {
            format!(
                "24 小时内无需你 / 卡住 / 在跑 的任务\n另有 {stale} 条 24 小时前的历史暂停（已不计入）"
            )
        } else {
            "暂无需你 / 卡住 / 在跑 / 完成 的任务".to_string()
        };
        let _ = ui
            .add(egui::Label::new(
                egui::RichText::new("一切正常").color(NEUTRAL).small(),
            ))
            .on_hover_text(hover);
        return;
    }

    // 固定一行、禁止换行（溢出截断）：临时把 wrap 改成 Truncate，
    // 画完一行后还原，避免影响相邻组件的换行行为。
    let prev_wrap = ui.style().wrap_mode;
    ui.style_mut().wrap_mode = Some(egui::TextWrapMode::Truncate);
    ui.horizontal(|ui| {
        let items = summary_text(s);
        for (i, (text, highlight)) in items.iter().enumerate() {
            if i > 0 {
                let _ = ui.add(egui::Label::new(egui::RichText::new("·").color(NEUTRAL)));
            }
            let color = if *highlight { WARN } else { NEUTRAL };
            let rt = egui::RichText::new(text.clone()).color(color).small();
            let _ = ui.add(egui::Label::new(rt).sense(egui::Sense::hover()));
        }
        if stale > 0 {
            // 悬停补一句历史欠账 —— 主数字只说「现在」，历史不丢。
            let _ = ui
                .add(egui::Label::new(egui::RichText::new("").small()).sense(egui::Sense::hover()))
                .on_hover_text(format!("另有 {stale} 条 24 小时前的历史暂停（已不计入）"));
        }
    });
    ui.style_mut().wrap_mode = prev_wrap;
}

// ── F3 卡住判据（心跳停推，而不是「耗时超 N 分钟」）──────────────────────
//
// 为什么不用耗时：大模型一轮思考 3~5 分钟是正常的，用耗时会把慢任务判成卡死，
// 界面天天报警 ⇒ 人对警报脱敏 ⇒ 真出事也不看。
// 判据：只在「在跑」时才可能卡住；连续 `STUCK_AFTER_SECS` 秒没有心跳 ⇒ 卡住。
pub const STUCK_AFTER_SECS: f64 = 8.0; // 心跳 2s 一推 ⇒ 4 个周期没来才算卡

/// `last_ping` 为最近一次 `tool_ping` 的时刻（秒，取自 `ui.input(|i| i.time)`）。
pub fn is_stuck(running: bool, last_ping: Option<f64>, now: f64) -> bool {
    if !running {
        return false; // 没在跑就不存在「卡住」
    }
    match last_ping {
        // 在跑但从未见过心跳：给一个宽限期，不立刻判卡（可能刚起步）
        None => false,
        Some(t) => now - t > STUCK_AFTER_SECS,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn all_quiet_true_when_all_zero() {
        let s = StatusSummary::default();
        assert!(s.all_quiet());
        assert_eq!(s.total(), 0);
    }

    #[test]
    fn all_quiet_false_when_any_nonzero() {
        assert!(!StatusSummary {
            needs_you: 1,
            ..Default::default()
        }
        .all_quiet());
        assert!(!StatusSummary {
            running: 2,
            ..Default::default()
        }
        .all_quiet());
        assert!(!StatusSummary {
            stuck: 3,
            ..Default::default()
        }
        .all_quiet());
        assert!(!StatusSummary {
            done: 4,
            ..Default::default()
        }
        .all_quiet());
    }

    #[test]
    fn total_counts_all_states() {
        let s = StatusSummary {
            needs_you: 1,
            running: 2,
            stuck: 3,
            done: 4,
            ..Default::default()
        };
        assert_eq!(s.total(), 10);
    }

    #[test]
    fn summary_text_order_and_flags() {
        // 四态均有：顺序固定为 需你·卡住·在跑·完成；醒目只有前两个（设计：在跑/完成弱化）。
        let s = StatusSummary {
            needs_you: 1,
            running: 2,
            stuck: 3,
            done: 4,
            ..Default::default()
        };
        let items = summary_text(&s);
        assert_eq!(items.len(), 4);
        assert_eq!(items[0], ("需你 1".to_string(), true));
        assert_eq!(items[1], ("卡住 3".to_string(), true));
        assert_eq!(items[2], ("在跑 2".to_string(), false));
        assert_eq!(items[3], ("完成 4".to_string(), false));
    }

    #[test]
    fn summary_text_only_nonzero_appear() {
        // 全零 → summary_text 为空（但 draw 会兜底「一切正常」）。
        let s = StatusSummary::default();
        assert!(summary_text(&s).is_empty());

        // 仅完成非零 → 只剩「完成 N」，且非醒目。
        let s = StatusSummary {
            done: 5,
            ..Default::default()
        };
        let items = summary_text(&s);
        assert_eq!(items.len(), 1);
        assert_eq!(items[0], ("完成 5".to_string(), false));
    }

    #[test]
    fn summary_text_zero_value_hidden() {
        // 计数为 0 的态不出现（零值文案被过滤）。
        let s = StatusSummary {
            needs_you: 0,
            running: 0,
            stuck: 1,
            done: 2,
            ..Default::default()
        };
        let items = summary_text(&s);
        let joined: Vec<String> = items.iter().map(|(t, _)| t.clone()).collect();
        assert!(joined.iter().any(|t| t.starts_with("卡住")));
        assert!(joined.iter().any(|t| t.starts_with("完成")));
        assert!(!joined.iter().any(|t| t.starts_with("需你")));
        assert!(!joined.iter().any(|t| t.starts_with("在跑")));
    }

    #[test]
    fn stuck_needs_running() {
        // 没在跑 ⇒ 永不算卡
        assert!(!is_stuck(false, Some(0.0), 999.0));
    }

    #[test]
    fn stuck_only_after_threshold() {
        // 心跳新鲜（2s 前）⇒ 不卡
        assert!(!is_stuck(true, Some(100.0), 102.0));
        // 心跳停了超过阈值 ⇒ 卡
        assert!(is_stuck(true, Some(100.0), 100.0 + STUCK_AFTER_SECS + 0.1));
        // 边界：刚好等于阈值 ⇒ 还不算卡（用 > 而不是 >=）
        assert!(!is_stuck(true, Some(100.0), 100.0 + STUCK_AFTER_SECS));
    }

    #[test]
    fn stuck_without_any_ping_is_not_stuck() {
        // 在跑但从没见过心跳 ⇒ 宽限，不判卡
        assert!(!is_stuck(true, None, 999.0));
    }
}
