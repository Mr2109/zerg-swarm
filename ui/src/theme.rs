// 虫族 UI 设计令牌收口（theme.rs —— Mr2109 2026-11-24）
// 唯一常量源：下表的 # 值逐字照抄，不许改。
// 只覆盖颜色，不改字号/间距/圆角（那些留给后续）。

// ★ 2026-11-25：令牌表是**唯一常量源**，若干角色尚未接线 ⇒ clippy 会报 never used。
//   模块级放行 dead_code：删掉未用令牌等于毁掉唯一源，接线时又要重新抄一遍色值。
#![allow(dead_code)]

use egui::{Color32, Context, Ui, Visuals};

// ── 设计令牌（逐字照抄，不许改）────────────────────────────────────────────
const FG: &str = "#17171a";
const ACCENT: &str = "#0053fd";
const ACCENT_SOFT: &str = "#edf3ff";
const BG: &str = "#f8faff";
const SIDEBAR_BG: &str = "#f3f7ff";
const CARD_BG: &str = "#ffffff";
const BUBBLE_BG: &str = "#f0f5ff";
const WARN: &str = "#cf806d";

const BG_DARK: &str = "#0d0d0e";
const SIDEBAR_BG_DARK: &str = "#0a0a0b";
const CARD_BG_DARK: &str = "#161618";

// ── 角色枚举 ────────────────────────────────────────────────────────────────
#[derive(Copy, Clone, Debug, PartialEq, Eq)]
pub enum Role {
    Fg,
    Accent,
    AccentSoft,
    Bg,
    SidebarBg,
    CardBg,
    BubbleBg,
    Warn,
}

/// 把 `#RRGGBB` 解析成 `Color32`（令牌表里全是 6 位 hex）。
fn hex_color(hex: &str) -> Color32 {
    let s = hex.strip_prefix('#').unwrap_or(hex);
    let r = u8::from_str_radix(&s[0..2], 16).unwrap();
    let g = u8::from_str_radix(&s[2..4], 16).unwrap();
    let b = u8::from_str_radix(&s[4..6], 16).unwrap();
    Color32::from_rgb(r, g, b)
}

/// 一个角色在亮/暗两态下的令牌值（无暗态变体的角色沿用亮态值）。
fn role_color(role: Role, dark: bool) -> Color32 {
    if dark {
        match role {
            Role::Fg => hex_color(FG),
            Role::Accent => hex_color(ACCENT),
            Role::AccentSoft => hex_color(ACCENT_SOFT),
            Role::Bg => hex_color(BG_DARK),
            Role::SidebarBg => hex_color(SIDEBAR_BG_DARK),
            Role::CardBg => hex_color(CARD_BG_DARK),
            Role::BubbleBg => hex_color(BUBBLE_BG),
            Role::Warn => hex_color(WARN),
        }
    } else {
        match role {
            Role::Fg => hex_color(FG),
            Role::Accent => hex_color(ACCENT),
            Role::AccentSoft => hex_color(ACCENT_SOFT),
            Role::Bg => hex_color(BG),
            Role::SidebarBg => hex_color(SIDEBAR_BG),
            Role::CardBg => hex_color(CARD_BG),
            Role::BubbleBg => hex_color(BUBBLE_BG),
            Role::Warn => hex_color(WARN),
        }
    }
}

/// 暗态视觉：底近黑、侧栏更深、链接用主色。
fn dark_visuals() -> Visuals {
    let mut v = Visuals::dark();
    v.panel_fill = hex_color(SIDEBAR_BG_DARK);
    v.window_fill = hex_color(BG_DARK);
    v.hyperlink_color = hex_color(ACCENT);
    v
}

/// 亮态视觉：底浅蓝、侧栏更浅、链接用主色。
fn light_visuals() -> Visuals {
    let mut v = Visuals::light();
    v.panel_fill = hex_color(SIDEBAR_BG);
    v.window_fill = hex_color(BG);
    v.hyperlink_color = hex_color(ACCENT);
    v
}

/// 应用设计令牌到 egui 上下文。
///
/// 暗态：`Visuals::dark()` 基础上覆盖三色（window 底 + sidebar panel + 链接主色）。
/// 亮态：`Visuals::light()` 基础上覆盖 window/panel 底 + `hyperlink_color=ACCENT`。
/// 只覆盖颜色，不改字号/间距/圆角（那些留给后续）。
pub fn apply(ctx: &Context) {
    // egui 0.36 双主题：两套同时注册，跟随系统亮暗自动切。
    // ✗ 不要用 set_visuals（会把当前主题钉死）。
    ctx.set_visuals_of(egui::Theme::Dark, dark_visuals());
    ctx.set_visuals_of(egui::Theme::Light, light_visuals());
}

/// 按角色取色，跟随 `ui.visuals().dark_mode` 切亮/暗。
pub fn color(ui: &Ui, role: Role) -> Color32 {
    role_color(role, ui.visuals().dark_mode)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// 8 个 Role 在亮/暗两态下与令牌表逐字对照。
    #[test]
    fn roles_match_tokens_word_by_word() {
        // 令牌表（逐字照抄，不许改）
        let fg = hex_color("#17171a");
        let accent = hex_color("#0053fd");
        let accent_soft = hex_color("#edf3ff");
        let bg = hex_color("#f8faff");
        let sidebar_bg = hex_color("#f3f7ff");
        let card_bg = hex_color("#ffffff");
        let bubble_bg = hex_color("#f0f5ff");
        let warn = hex_color("#cf806d");

        // 暗态三色变体
        let bg_dark = hex_color("#0d0d0e");
        let sidebar_bg_dark = hex_color("#0a0a0b");
        let card_bg_dark = hex_color("#161618");

        let roles: Vec<(Role, Color32, Color32)> = vec![
            (Role::Fg, fg, fg),
            (Role::Accent, accent, accent),
            (Role::AccentSoft, accent_soft, accent_soft),
            (Role::Bg, bg, bg_dark),
            (Role::SidebarBg, sidebar_bg, sidebar_bg_dark),
            (Role::CardBg, card_bg, card_bg_dark),
            (Role::BubbleBg, bubble_bg, bubble_bg),
            (Role::Warn, warn, warn),
        ];

        for (role, light, dark) in roles {
            assert_eq!(
                role_color(role, false),
                light,
                "亮态 {:?} 应与令牌表一致",
                role
            );
            assert_eq!(
                role_color(role, true),
                dark,
                "暗态 {:?} 应与令牌表一致",
                role
            );
        }

        // 逐字校验每个令牌解析结果，防止 hex 拼错
        assert_eq!(hex_color(FG), Color32::from_rgb(0x17, 0x17, 0x1a));
        assert_eq!(hex_color(ACCENT), Color32::from_rgb(0x00, 0x53, 0xfd));
        assert_eq!(hex_color(ACCENT_SOFT), Color32::from_rgb(0xed, 0xf3, 0xff));
        assert_eq!(hex_color(BG), Color32::from_rgb(0xf8, 0xfa, 0xff));
        assert_eq!(hex_color(SIDEBAR_BG), Color32::from_rgb(0xf3, 0xf7, 0xff));
        assert_eq!(hex_color(CARD_BG), Color32::from_rgb(0xff, 0xff, 0xff));
        assert_eq!(hex_color(BUBBLE_BG), Color32::from_rgb(0xf0, 0xf5, 0xff));
        assert_eq!(hex_color(WARN), Color32::from_rgb(0xcf, 0x80, 0x6d));
        assert_eq!(hex_color(BG_DARK), Color32::from_rgb(0x0d, 0x0d, 0x0e));
        assert_eq!(
            hex_color(SIDEBAR_BG_DARK),
            Color32::from_rgb(0x0a, 0x0a, 0x0b)
        );
        assert_eq!(hex_color(CARD_BG_DARK), Color32::from_rgb(0x16, 0x16, 0x18));
    }
}
