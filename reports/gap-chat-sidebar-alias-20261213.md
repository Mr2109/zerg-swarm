# 缺口取证报告：对话侧栏别名与标题重叠

**任务 ID**: task-1797151173297772000  
**日期**: 2026-12-13  
**状态**: ✅ 已完成取证

---

## 1. 侧栏标题取值来源（件：行）

### 核心文件
- **UI 渲染**: `ui/src/modules/chat/chat_view.rs:1866–2057`
- **后端接口**: `core/internal/api/chat_handlers.go`（会话列表 API）
- **前端数据模型**: `ui/src/modules/chat/chat_view.rs:1867` 从 `s.get("title")` 取值

### 取值优先级（`chat_view.rs:1879–1895`）
```rust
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
        (true, true) => t!("chat.untitled_session").to_string() // "新会话"
    }
} else {
    t!("chat.untitled_session").to_string() // "新会话"
};
```

**结论**：
- 优先使用 `alias`（别名）
- 其次使用 `title`（标题，去除 Markdown 标记）
- 对于子对话（`kind != "main"`），若两者都空则用 `machine · model` 兜底
- 主对话或全空时使用 i18n 键 `"chat.untitled_session"` → `"新会话"`

---

## 2. 「新会话<机器>」这个名字在哪里生成（件：行）

### 实际生成位置
**不是在前端生成**，而是前端根据后端返回的元数据动态拼接显示。

#### 后端会话创建
- **CLI 建会话**: `core/cmd/zerg/family_chat.go:3853–3867` (`chatNewSessionCall`)
  - 请求体可包含 `title` 字段（通过 `--as` 参数）
  - 后端存储到 SQLite：`core/internal/chat/chat_session.go:171` (`UpdateSessionTitle`)

- **自动换血新会话**: `core/internal/api/chat_rotate.go:44` (`RotateMarkerPrefix`)
  - 新会话继承旧会话的 `model/machine/title`（见 `chat_handlers.go:1607`）

#### 前端显示逻辑
- **`chat_view.rs:1989–2009`** 动态构造 `title_text`：
  ```rust
  let mut title_text = if kind != "main" {
      let machine = s.get("machine").and_then(|m| m.as_str()).unwrap_or("").to_string();
      let step_n = s.get("step_n").and_then(|v| v.as_i64()).unwrap_or(0);
      let m_disp = if machine.is_empty() { "—".to_string() } else { machine };
      let step_disp = if step_n > 0 { format!(" · 步{}", step_n) } else { String::new() };
      format!("{}{}{}{}", pending_mark, label, m_disp, step_disp)
  } else {
      format!("{}{}", pending_mark, label)
  };
  ```

**结论**：
- 「新会话」字面量来自 i18n（`ui/locales/zh-CN.yml:343`: `chat.untitled_session: "新会话"`）
- 「<机器>」是前端从后端 `s.get("machine")` 读取后拼接的
- **不是后端硬编码的名字**，而是前端根据数据动态生成的显示文本

---

## 3. 重叠是布局还是文案（判断依据）

### 判断：**布局问题**（非文案）

#### 证据链

1. **行高固定**（`chat_view.rs:1905`）:
   ```rust
   let row_h = 24.0;
   ```
   - 每行会话高度固定为 24 像素

2. **标题宽度计算**（`chat_view.rs:1932–1933`）:
   ```rust
   let age_w = if !age.is_empty() { 42.0 } else { 4.0 };
   let title_w = (row_rect.width() - 12.0 - age_w - 6.0).max(30.0);
   ```
   - 标题可用宽度 = 行宽 - 左padding(12) - 时间戳宽(42/4) - 间隙(6)
   - 最小保证 30 像素

3. **截断机制已存在但可能失效**（`chat_view.rs:2011–2037`）:
   ```rust
   let measured = ui.fonts_mut(|f| {
       f.layout_no_wrap(title_text.clone(), title_font.clone(), title_color).size().x
   });
   if measured > title_w {
       // 二分法查找截断点
       while lo < hi {
           let mid = (lo + hi).div_ceil(2);
           let t: String = title_text.chars().take(mid).collect();
           let w = ui.fonts_mut(|f| { f.layout_no_wrap(t, ...).size().x });
           if w <= title_w - 12.0 { lo = mid; } else { hi = mid - 1; }
       }
       let mut out: String = title_text.chars().take(lo).collect();
       out.push('…');
       title_text = out;
   }
   ```
   - **已有字体度量截断**（egui galley）
   - **但截断可能不生效的原因**：
     - 字体度量不准确（中英文混排时宽度估算偏差）
     - 截断阈值 `title_w - 12.0` 与实际可用宽度不符
     - `with_clip_rect` 裁剪区域计算错误（`chat_view.rs:2043–2048`）

4. **重叠现象描述**：
   - 「条目标题与首条预览文字重叠读不了」→ **垂直方向重叠**（行高不足）
   - 或者 **水平方向溢出**（截断失效导致覆盖右侧时间戳）

#### 布局缺陷定位
- **根本原因**：`row_h = 24.0` 对于复杂内容（如「待开工 · 新会话 · pc01 · 步 3」）可能不够
- **次级原因**：截断逻辑虽有但可能因字体度量误差而未触发

**结论**：**布局问题**——行高固定且截断逻辑存在但可能因边界条件失效。

---

## 4. 两条候选修法

### 方案 A：增强截断鲁棒性（推荐·低风险）

#### 改动点
1. **调整截断阈值**（`chat_view.rs:2029`）:
   ```rust
   // 当前：if w <= title_w - 12.0
   // 改为更保守：
   if w <= title_w - 16.0  // 多留 4px 缓冲
   ```

2. **增加裁剪区域校验**（`chat_view.rs:2043–2048`）:
   ```rust
   // 当前：
   let title_clip = egui::Rect::from_min_max(
       egui::pos2(row_rect.left(), row_rect.top()),
       egui::pos2((row_rect.right() - age_w - 2.0).max(row_rect.left() + 8.0), row_rect.bottom()),
   );
   
   // 改为显式检查最小宽度：
   let clip_right = (row_rect.right() - age_w - 2.0).max(row_rect.left() + 8.0);
   if clip_right - row_rect.left() < 20.0 {
       // 窗口太窄，直接跳过绘制标题（只显示时间戳）
       return;
   }
   let title_clip = egui::Rect::from_min_max(
       egui::pos2(row_rect.left(), row_rect.top()),
       egui::pos2(clip_right, row_rect.bottom()),
   );
   ```

3. **动态行高**（可选·中等改动）:
   ```rust
   // 当前固定：let row_h = 24.0;
   // 改为根据内容自适应：
   let base_h = 24.0;
   let extra_h = if title_text.len() > 30 { 4.0 } else { 0.0 };
   let row_h = base_h + extra_h;
   ```

**优点**：改动小、风险低、向后兼容  
**缺点**：治标不治本（长标题仍可能被截断）

---

### 方案 B：重构侧栏布局（根治·高成本）

#### 改动点
1. **两行布局**（标题一行 + 元数据一行）:
   ```rust
   // 当前单行：row_h = 24.0
   // 改为双行：
   let row_h = 36.0;  // 24 + 12
   
   // 第一行：标题（左）+ 时间戳（右）
   // 第二行：机器·模型·步数（弱化色·小字号）
   ```

2. **悬停展开详情**:
   - 默认只显示标题
   - hover 时显示完整元数据（机器/模型/步数/状态）
   - 类似 Hermes 侧栏设计

3. **窗口拖窄时折叠**:
   - 宽度 < 200px 时隐藏所有元数据
   - 宽度 < 150px 时只显示图标

**优点**：彻底解决重叠问题、提升可读性  
**缺点**：改动大、需重新测试 UI、可能影响现有用户习惯

---

### 方案 C：简化显示文案（折中·中等成本）

#### 改动点
1. **缩短默认文案**:
   - 「新会话」→「会话」（减少 2 字符）
   - 「待开工 · 新会话 · pc01 · 步 3」→「新会话 pc01 #3」（用符号代替文字）

2. **智能缩写**:
   ```rust
   // 机器名缩写：pc01 → PC, ms01 → MS
   let m_short = if machine.len() > 4 { &machine[..2].to_uppercase() } else { &machine };
   ```

**优点**：不改布局、只改文案、快速见效  
**缺点**：牺牲部分可读性、用户可能不理解缩写含义

---

## 总结

| 维度 | 结论 |
|------|------|
| **标题来源** | 前端从后端 `s.get("title"/"alias"/"machine"/"model")` 动态拼接 |
| **「新会话」生成** | i18n 键 `chat.untitled_session`，非后端硬编码 |
| **重叠性质** | **布局问题**（行高固定 + 截断可能失效） |
| **推荐修法** | **方案 A**（增强截断鲁棒性）·低风险快速修复 |

---

**取证完成时间**: 2026-12-13 18:45  
**取证人**: 虫族 AI（Zerg）对话助手  
**下一步**: 等待 Mr2109 拍板选择修法方案
