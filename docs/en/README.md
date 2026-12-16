---
title: Directory law for the bilingual docs tree (docs/en)
type: reference
status: draft
source_of_truth: Zerg-docs/01-设计/设计-文档体系-v1.0.md
owner: Mr2109
updated_at: 2026-09-18
ai_assisted: ai
source_lang: zh
translation_of: docs/zh/README.md
translation_status: human_draft
summary: Reading entry and directory law of the English tree — mirror paths, frozen anchors, drafts holding pen, and the four gates.
---

# Directory law · `docs/en/` — the English tree of the published face

> **Draft / 初稿 — read this banner first.** This page is the **reading entry of the English face**
> (`nav` group `English（英文面 · 初稿）`, rendered at `/en/`) *and* the directory law of this tree.
> It is **not** a published-face page: `status: draft`, `translation_status: human_draft`.
> The English face holds **no published page yet** — every English page that has not been signed off
> stays unpublished, and the machine draft in `docs/en/_drafts/` is **never** rendered by the site
> (口径 ㉒: 机翻稿另立目录、不进正式面). If this page ever claims otherwise, trust the
> drift run in §5, not the prose.

## 0. How to read the English face today (2026-09-18)

| What you want | Where it is | On the site? |
|---|---|---|
| The published face (authoritative text) | `docs/zh/` — 9 pages, `status: authoritative` | ✅ nav group `正式面（docs/zh · 中文源）` |
| The English tree: rules, status, reading order | this page (`docs/en/README.md`) | ✅ `/en/` (this page only) |
| English pages of the published face (signed off: `reviewed`/`approved`) | `docs/en/<mirrored path>` | ✅ once they exist (none yet) |
| AI first passes / human drafts | `docs/en/_drafts/` (+ its `README.md`) | ❌ **never** (holding pen, not in `nav`, not in the export tree) |
| The Chinese counterpart of this page | `docs/zh/README.md` | ❌ kept out of `nav` — the English side is a reading entry, its Chinese sibling is pure directory law |

- **Path pairing is the reading path.** An English page, when it appears, sits at the *same* relative
  path as its Chinese source: `docs/en/架构-总览.md` ↔ `docs/zh/架构-总览.md`. The 9 pairs that are
  still open are listed in §5 and by `zerg gate check check-i18n-drift`.
- **How this page relates to the Chinese tree**: it is the English-side sibling of `docs/zh/README.md`;
  `translation_of: docs/zh/README.md` records that pair (same path by the directory law in §2 rule 1).
  It is **not** a paragraph-level translation of the Chinese page, which is why it is `human_draft`
  and not `approved`; the paragraph-level variant is what §2 rule 5 will demand once a real
  published-face page is translated.
- **One mkdocs project, one language.** Material renders a single `language:` per project, so the
  English face is *linked*, not switched: the site is the Chinese published face, and `/en/` is this
  entry page. Rendering the English pages as a parallel site is a separate step (a second project
  with its own `mkdocs.yml`); until then an English page without sign-off is simply not rendered.

> Spec: `Zerg-docs/01-设计/设计-文档体系-v1.0.md` (v1.2) §0.6 P6 (bilingual) · §5.6② (side-by-side directories
> and frozen anchors) · §5.6③ (the glossary master table and its four exports) · §8.4③④.
> Research: `Zerg-docs/调研/调研-文档分块落地-检索与双语.md` §2.1–§2.4.
> The Chinese counterpart of this page is `docs/zh/README.md`; keep the two in step.

## 1. What this tree is

**Chinese is the source language, English is the translation.** This tree holds translations of the
*published face* only: architecture, modules, interfaces, concepts, operations, FAQ and version notes.
Process-archive documents (design notes, research notes, task tables, change logs, retrospectives) stay
Chinese and are never translated — the scale of the bilingual effort is therefore **published face × 2**,
not the whole repository.

## 2. Six rules

1. **Mirror the path.** `docs/en/<path>` must be byte-identical in its path to `docs/zh/<path>`
   (file names included). Translate the *prose*, never the path: the existence check then needs nothing
   but the same relative path, whereas translating paths forces a redirect table plus a whole-tree link
   recomputation (the lesson MDN published after allowing localized slugs).
2. **Freeze the anchor.** A translated page carries the *same* explicit anchor as its Chinese page
   (`## 中文标题 {: #slug }`), so `path#slug` is identical across both trees and a single anchor table
   serves search, cross-links and the pairing check.
3. **No machine draft here.** AI first passes live in `docs/en/_drafts/` with
   `translation_status: machine_draft`; only a human sign-off moves a page into this tree
   (see this tree's `_drafts/README.md`).
4. **Frontmatter is the same contract as the Chinese tree** (`docs/site/frontmatter-schema.json`), plus
   `source_lang`, `translation_of`, `translation_status`, `ai_assisted`.
5. **Keep the source paragraph by paragraph in HTML comments** (the third drift mechanism). That is what
   generates the source-to-draft diff, and it is what lets the zero-change check compare the inline-code
   spans of the body against the spans of the source: the two sets must be **equal**, or the section is
   sent back for a human rewrite.
6. **Nothing here is authoritative on its own.** A translation that lags behind its source is worse than
   no translation (the Vue argument in the spec): unapproved pages are downgraded in search, exported
   nowhere, and must not be used to overwrite the Chinese source.

## 3. Do not translate

Interface names, code identifiers, commands, configuration keys, paths and error codes appear in their
original English form in *both* trees. The single source of truth for terminology is
`docs/术语表.tsv` (columns `zh · en · id · do_not_translate · forbid_zh · forbid_en · owner · note`);
this page deliberately copies no term list, and a term whose `en` column is empty **must not appear in any
translation**.

## 4. Four gates

Four gates guard this tree. Every gate is one command and returns its own exit code — never chain them
into a single trailing soft check.

| Gate | Command | Tier |
|---|---|---|
| Terminology, forbidden wordings, empty-`en` leakage, translation frontmatter, zero-change of identifiers | `zerg gate check check-glossary --lang en` (`--enforce` promotes the term tier) | blocking tier T1; the term tier T2 starts non-blocking, per the spec's staged rollout |
| Drift trio (pairing, commit-level staleness, source comments) | `zerg gate check check-i18n-drift` | commit-gate tier = **blocking** (`tri`; tier name unified to "blocking" 2026-10-13); ① pairing and ② staleness are blocking phases; ③ source comments is the warn phase |
| Frontmatter contract | `zerg gate check check-doc-meta --target docs/en` | missing warns, invalid fails |
| Generated glossary exports match the master table | `zerg gate check gen-glossary-exports --check` | report-only |

## 5. Current state (read from disk, not a plan — run `zerg gate check check-i18n-drift` yourself)

Measured **2026-09-18** in the repo root (`zerg gate check check-i18n-drift`, HEAD `4823592`):

| Phase | Result | Blocking? |
|---|---|---|
| ① existence pairing | **9 pages have no English side** (scan 9 names, 9 missing half a pair) | yes (`rc=2`) |
| ② commit-level staleness | **1 translated page is stale** — `docs/en/_drafts/设计-文档体系-v1.0.md` (`source_commit=fd69646`; the source page `docs/01-设计/设计-文档体系-v1.0.md` moved between `fd69646..HEAD`) | yes (`rc=2`) |
| ③ source comments | 1 translated page, 0 missing comments | warn first (`rc=1`) |

- ★ **The 9 "missing English side" pages are registered as an exemption with a trace** (2026-10-13 decision,
  ledger `GAP-20261003-03`; the same decision renamed the step's tier label from "report-only" to "blocking").
  ★ **This does not relax the criterion**: the existence-pairing check is untouched (a *new* missing half still
  goes red). The 9-page list lives on the Chinese side (`docs/zh/README.md` §6); no fake English page is written
  to make the gate green. Same touch point: `docs/zh/README.md` §6.

The 9 open pairs (Chinese side exists, English side does not):

`参考-版本与锚` · `架构-总览` · `概念-虫卵与孵化` · `模块-主控` · `模块-任务与片` · `模块-子端` ·
`模块-网关与路由` · `用法-安装与启动` · `用法-对话链路` — i.e. **every** published-face page. That is
the expected state while the English face is filled page by page: one half of a pair being absent is
precisely what the pairing check exists to record, and **no** English page exists that lacks a Chinese
source (0 misses in the `en → zh` direction).

- The stale sample in ② is the deliberate exercise material, not a deliverable: it is section-level,
  its source is a process-archive page, and it sits in `_drafts/`. Re-collecting the marker is part of
  the translation workflow (`_drafts/README.md` §4 gap 3), not a fix to be made from this page.
- One wiring step is still open: in `docs/site/mkdocs.yml` the line
  `plugins.search.jieba_dict_user` is still a comment (the placeholder W1 left). The word list is
  already generated at `docs/术语表.jieba.txt`; connecting it is a separate step documented in
  `docs/术语表-说明.md`.
