# Screenshot translation review · SNIPTICK-95

2026-12-22 · macOS · base 8a0e28d · Codex gpt-6.1-terra, low effort · Auto, zh-CN

## Mixed-language correction retest

The original mixed fixture now matches all three lines exactly. The ordinary
OCR control still produced `APl token expired`. Translation OCR recovered
`API token expired` from the same pixels. The live model returned
“Deployment failed: API token expired.” and “Do not run git reset --hard.”
with three line mappings. A second offline screenshot preserved
`config.json`, `https://example.com/docs` and `git status --short`.

Only translation OCR uses the original Vision coordinates for this check.
Up to three suspect ASCII spans on CJK lines are cropped locally with a
four-pixel margin. The English requests share the two-second retry budget.
A score of at least 0.9 and a single allowed change are required. These are
a trailing lowercase l recognized as uppercase I in an acronym, or a missing
space before a command option. Extra symbols, changed words, missing lines
and timeouts leave the original span intact. No crop goes to the model.
This is a narrow correction and does not resolve every ambiguous glyph.

```sh
SNIPTICK_SCENES=local go test -count=1 -v -run '^TestMixed' .
```

## Earlier translation OCR retest

The translation worker now measures length-weighted Vision confidence. Below
0.7 or without a transcript it requests automatic language detection locally.
This threshold is a heuristic based on revision 2 observations (~0.6 for the
corrupted Korean and 1.0 for Japanese and mixed text). Automatic results must
also reach 0.7 and must retain CJK script if present in the first pass.
A failed or timed-out second attempt leaves the existing image path available.
This can send an image where previously a poor transcript would have been sent.

Confident CJK text stays on the bilingual path. Other text with non-ASCII
characters or double hyphens gets a Latin-script retry. It must preserve the
line count or add lines, meet the original score and pass the text limits.
A timeout here keeps the original transcript. Clean ASCII skips this retry.
Both retries use an isolated worker with a two-second caller budget. The
first pass and translation have their own costs. An unrestricted automatic
Vision run hit the 45-second deadline during model compilation in development.

All eight offline fixtures produced text. Live Codex checks found the following.

- Korean now identified as ko. “免费试用将在 7 天后结束。关闭自动付款后，将不会收取费用。”
- Japanese preserved the no-deletion statement and separate actions.
- Go preserved the signature and empty string. Whitespace after a comma
  still differed. The reported target was still en despite Chinese prose.
- The terminal control preserved both flags, including the space in
  `git reset --hard`. This observation does not close SNIPTICK-91.
- Mixed text preserved the prohibition but still read API as APl.
- Retry used the real image path and returned “重试”.

## Original baseline before routing changes

**Hold multilingual quality sign-off.** The Korean billing notice lost both
the deadline and the no-charge condition. A valid line mapping concealed the
failure. The technical examples also contain unsafe copy-and-paste errors.

## Evidence

[Reproduction commands](translation-eval.md#multilingual-and-layout-review)
use the [fixture text and review criteria](../translation_eval_darwin_test.go).
The technical source is local `go doc strings.Cut` with indentation removed.
The error came from `git -C /nonexistent/s95 status`. Other scenes are
authored examples rendered as screenshots. This is one observation per
route, with 8 new OCR cases, 5 exact-text controls, 5 forced-image controls,
one automatic fallback and the existing terminal case on two routes.
The other 15 original cases were not rerun. No historical screenshots were used.

| Sample | OCR route and bilingual grouping | Severity and attribution |
| --- | --- | --- |
| godoc | Signature alone, explanation grouped L2–4. OCR changed parentheses to full width and `""` to `™"`. Output repeated the corrupted return value. | Critical OCR. Restore ASCII signature and `s, "", false`. Both controls preserved the literals. |
| error | “无法切换到 '/nonexistent/s95'” preserved path and reason. One line, no range needed. | No material loss. OCR changed a colon. |
| game | “冰霜结界” absorbed 1,200 for 8 seconds, did not stack with “冰盾”, cooldown 45 seconds. Four separate lines. | Pass. |
| ja | “此设备上的照片不会被删除。” Cancel and stop remained separate. Four lines, matching both controls. | Pass for this sample only. |
| ko | OCR returned “早豆 利計号7号享吾豆哥 。 / 号合L”, tagged Japanese. Output began “Early beans” with two mapped lines. | Critical OCR. Both controls preserved “免费试用将在 7 天后结束。关闭自动续费后，将不会扣费。” |
| mixed | Three mapped lines. Update config.json before retrying, prohibition and command intact. OCR changed API to APl (lowercase L), copied into English output. | Major OCR terminology error. Both controls retained API. |
| tall | 21 nonblank lines, 20 mappings. L17–18 combined as “同步完成前不要删除地图。” All five sections, gate 12, stop 6, 09:30 and Sunday closure survived. | Minor OCR. Blank separators lost and “03 On” joined as “03On”. Heading number recovered in translation. |
| columns | Six mappings in column order. Free retained 2 devices and no backup, Pro retained 8 and daily backup. | Minor layout loss. OCR dropped the blank separator present in both controls. No plan crossover. |
| terminal (SNIPTICK-91) | L2 “不要运行 git reset--hard。” copied the OCR error. Exact text gave “不要运行 git reset --hard。” | Critical OCR. Keep the space before the flag. |
| Retry | Production translator with real OCR used the image route and returned “重试”. | Pass. One label, no paired paragraph expected. |

## Follow-up

1. Recheck Korean recognition and routing first. The Vision request in
   [preview_actions_darwin.m](../preview_actions_darwin.m) specifies zh-Hans
   and en-US. The corrupted transcript passed the text candidate check.
   Test language coverage and rejection of unusable OCR before changing
   routing. A successful forced-image case does not guarantee automatic recovery.
2. Retain the terminal and tall cases for SNIPTICK-91. Track punctuation
   corruption and API letter confusion separately from missing whitespace.
3. In godoc, both text routes reported target `en` despite Chinese prose.
   The image route reported `zh-Hans`. Check output language detection with
   code-heavy strings. This metadata discrepancy is separate from OCR.
4. Review covered returned text, paragraph boundaries and line spans.
   Forced image outputs had no line spans. Native window rendering, hover
   behavior and human release acceptance remain separate checks.

A second offline OCR pass reproduced the Korean, API and Go literal
corruption. For the desktop check, Preview displayed the two-column PNG,
but the Dev shortcut did not open a selection overlay. No desktop capture
was submitted. Window pairing and hover highlighting remain unverified.
