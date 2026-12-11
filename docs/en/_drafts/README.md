---
title: Drafts directory rules (docs/en/_drafts)
type: reference
status: draft
source_of_truth: Zerg-docs/01-设计/设计-文档体系-v1.0.md
owner: Mr2109
updated_at: 2026-09-18
ai_assisted: ai
summary: Rules for the English machine-draft holding pen, plus the review aids and known gaps of the sample pair.
---

# `docs/en/_drafts/` — English machine drafts (holding pen)

> Directory law for the **draft face**. Source of the rules: `Zerg-docs/01-设计/设计-文档体系-v1.0.md`
> §5.6② + §2.3 of `Zerg-docs/调研/调研-文档分块落地-检索与双语.md`.

## 1. Why this directory exists

Machine translations are **not** allowed straight into the published face (MDN precedent: machine
translated locales are "managed in separate repositories"; Vue stopped accepting official
translations altogether). The rule this repository adopts is narrower and cheaper: **a machine draft
lives here, and only a human sign-off moves it into the published face.** One glossary and one
translation-status field are what make that affordable.

| State | Where the page lives | `translation_status` |
|---|---|---|
| AI first pass | `docs/en/_drafts/` (**never** in `docs_dir` of the site export) | `machine_draft` |
| Human draft | `docs/en/_drafts/` | `human_draft` |
| Reviewed | `docs/en/<mirrored path>` (published face) | `reviewed` |
| Approved | `docs/en/<mirrored path>` | `approved` |

## 2. Directory law (six rules)

1. **Mirror the source path.** A draft of `docs/zh/架构-总览.md` is `docs/en/_drafts/架构-总览.md`;
   a draft of a section of `docs/01-设计/x.md` keeps the source basename. No renames in the draft face.
2. **No draft enters the site export.** `docs/site/export-and-build.sh` copies only the `nav:`
   whitelist; `_drafts/` is not in it. A draft that shows up on the built site is a bug.
3. **Frontmatter is the same contract as the published face** (`docs/site/frontmatter-schema.json`,
   six required keys) plus the translation keys: `source_lang`, `translation_of`,
   `translation_status`, and `ai_assisted`. Undeclared keys are rejected by the metadata gate — which
   is why the drift pair's `source_commit` lives in a comment marker for now (see §4, gap 3).
4. **Preserve the source paragraph by paragraph as HTML comments** (§2.4③). One comment block per
   draft, holding the Chinese source verbatim, plus the machine markers
   (`source:`, `source_section:`, `source_commit:`, `source_collected:`).
5. **The body is a pure translation.** Do not add code spans that the source does not have: the
   zero-change check (`core/cmd/zerg/check_glossary.go` — Go half of the retired `scripts/gates/check-glossary.py`, tier T1 item B5) demands **exact set equality** of
   inline-code spans between the body and the source comments. Review aids, banners and gap lists
   belong in *this* README, not in the draft.
6. **Anchors are frozen, not translated.** A published translation carries the same explicit anchor as
   its Chinese page (`## 中文标题 {: #slug }`), so that `path#slug` is byte-identical across the two
   language trees and one anchor table serves both.

## 3. Review aids for the sample pair in this directory

Sample: `docs/en/_drafts/设计-文档体系-v1.0.md` (a section-level AI first pass of §5.6③ of
`Zerg-docs/01-设计/设计-文档体系-v1.0.md`, source lines 651–657).

| Report (§5.6② / §2.3) | Command |
|---|---|
| Glossary hit rate + zero-change list, blocking tier | `zerg gate check check-glossary --lang en` |
| Same, with the term tier promoted to blocking | `zerg gate check check-glossary --lang en --enforce` |
| Existence pairing + commit-level staleness + source comments | `zerg gate check check-i18n-drift` (phases `exist`, `stale`, `comment`) |
| Frontmatter contract of every page in this tree | `zerg gate check check-doc-meta --target docs/en` |

The **pair** is `Zerg-docs/01-设计/设计-文档体系-v1.0.md` §5.6③ (Chinese source, unchanged, 过程档案)
↔ this draft (English first pass). The Chinese half is *not* copied into `docs/zh/`: the source page
is a process-archive document, and §0.6 ① restricts bilingual pages to the published face.

## 4. Known gaps of the sample (recorded, not hidden)

1. **Section-level, not page-level.** Only §5.6③ is translated, so `translation_of` points at a page
   whose coverage is deliberately partial.
2. **Exercise material.** The source is a process-archive section (never to be published bilingual);
   the sample demonstrates the *pipeline*, not a deliverable translation.
3. **`source_commit` has no frontmatter home yet.** `docs/site/frontmatter-schema.json` is
   `additionalProperties: false` and does not declare `source_commit`, so writing it into the
   frontmatter would fail the metadata gate. It lives in the comment marker instead, where
   `zerg gate check check-i18n-drift` reads it. **Adding it to the schema needs one sentence from Mr2109.**
4. **Placeholder anchor.** The frozen anchor on the sample's H1 is invented here; the real anchor
   belongs to the published-face page, which does not exist yet.
5. **Commit-level staleness cannot see uncommitted source edits.** `source_commit` was captured from
   the working tree at collection time; the drift script adds a best-effort warning for pending edits.
6. **`_drafts/README.md` has no source comments**, so the identifier check reports it as "no source
   comments" (tier T3, non-blocking). That is by design: a directory-law page is not a translation.
