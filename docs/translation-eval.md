# Screenshot translation evaluation (macOS)

## Quality first

Select a verified Codex connection in SnipTick Dev. Each quality run sends
16 synthetic English samples to that account unless filtered. Each case
consumes quota. The model sees only the production translation prompt and
input, never the semantic checklist. Ordinary tests skip live evaluation.

```sh
# Exercise OCR and translation together.
SNIPTICK_QUALITY=ocr go test -v -count=1 -run '^TestTranslationQuality$' .
# Isolate a possible OCR issue using the exact original text.
SNIPTICK_QUALITY=text go test -v -count=1 -run '^TestTranslationQuality$/^terminal$' .
```

Review fixture, actual input, final translation and line mappings together.
Record the exact offending span and proposed correction for each issue.
Check meaning first (especially negation, conditions, numbers, instructions
and omissions), then idiomatic phrasing, consistent terminology and grouping
of controls versus visual line wraps. Mark changed behavior or broken commands
as critical, lost information as major, awkward phrasing as minor. Attribute
errors already present in the input to OCR separately. Repeat ambiguous cases
because model output varies. Compare the same inputs across prompt versions.

Literal and alignment warnings are review cues. PASS only means the request
and replay succeeded. It does not certify semantic accuracy. These samples
cover English to Simplified Chinese, not mixed languages or image fallback.

## Multilingual and layout review

The [scene report](translation-quality.md) covers eight more fixtures and a
short-label routing check. Run from the repository root on macOS with Swift
and AppKit. The renderer uses system font fallback and draws independent
columns. It does not read the screen or screenshot history.

```sh
# Offline, render all eight PNGs and inspect the local OCR transcripts.
SNIPTICK_SCENES=local go test -count=1 -v -run '^TestTranslationScenes$' .
# Live, send OCR text only. Empty OCR fails without sending an image.
SNIPTICK_SCENES=ocr go test -count=1 -v -run '^TestTranslationScenes$' .
# Compare exact text and a forced OCR miss on the same Korean example.
SNIPTICK_SCENES=text go test -count=1 -v -run '^TestTranslationScenes$/^ko$' .
SNIPTICK_SCENES=image go test -count=1 -v -run '^TestTranslationScenes$/^ko$' .
# Live, let the app route a short label through actual OCR and image fallback.
SNIPTICK_SCENES=fallback go test -count=1 -v -run '^TestTranslationShortFallback$' .
```

Each live case uses the verified Dev Codex account and consumes quota.
Only image and fallback modes send generated pictures. Keep the test name
filter. Image mode deliberately substitutes empty OCR and calls the vision
backend directly. Only the short-label test exercises automatic routing.
Compare the input, reported target, actual output and nonblank line ranges.
A successful request can still lose the entire meaning.

## Latency diagnostics

From the repository root, run the synthetic OCR fixtures offline:

```sh
SNIPTICK_EVAL=local go test -v -count=3 -run '^TestTranslationEval$' .
```

To measure real translations, select a verified Codex connection in SnipTick Dev.
Each pass sends three synthetic English transcripts to that account and consumes
quota. The target is Auto with a Simplified Chinese app locale. No screenshot
history or API keys are needed. Ordinary tests skip the evaluation.

```sh
SNIPTICK_EVAL=codex go test -v -count=1 -run '^TestTranslationEval$' .
```

Append /button, /wrapped or /article to the test name after the dollar sign
inside the quotes to isolate a fixture. Use a new process for a cold OCR worker.
Repeated passes in one process may reuse it until the idle timeout.

- OCR includes worker startup if needed. Language covers normalization and
  detection. Fixture generation is excluded. Check OCR mismatch warnings.
- Each fixture starts a fresh Codex app server. Init includes the startup
  handshake. Account measures the account/read RPC including any server wait.
  Thread measures ephemeral thread creation. Capture selection can overlap
  these phases in the app, so do not sum them as observed user wait.
- Delta, text, last and done are offsets from the start of the translation
  turn. Text excludes alignment tags and whitespace. Done includes final
  parsing, not process cleanup. A dash means no corresponding stream event.
  The turn includes transport and service time, not just inference.
- Decode is cumulative alignment decoder time. Ranges counts valid mappings,
  not translation quality. A single line normally needs no mapping.
- The 60 Hz replay uses recorded deltas and the app's reveal logic. It reports
  the first nonblank glyph and the first frame with all final text after done.
  It excludes opacity settling, main-thread contention, layout and drawing.
  It does not measure real screen presentation.

Compare like fixtures, model and effort. Report failures separately. Small
runs are diagnostics, not estimates of tail latency. This harness does not
exercise other providers or image fallback.

## Live card latency (macOS, opt-in)

Run each protocol separately in a fresh process with exactly one verified
Dev connection for that protocol. This opens real translation windows and
uses quota for two translations of a generated “Save changes” PNG into
Simplified Chinese. The test uses Dev credentials, may prompt for Keychain
access, and leaves the saved active connection unchanged. No capture history
is read. Do not interact with the cards during the test.

```sh
for protocol in codex responses gemini; do
  SNIPTICK_EVAL_CARD=$protocol go test -count=1 -v -run '^TestTranslationCardLatency$' .
done
```

Set `SNIPTICK_TRANSLATION_METRICS=1` for the same per-request diagnostics
in the app. The shortcut clock starts before cropping the confirmed region,
markup before flattening/encoding, recent captures before file loading,
and preview before anchor lookup. The fixture starts with PNG bytes ready,
without selection-time Codex preparation or startup OCR warming. A repeated
pass opens a new card in the same process. The OCR worker can expire after
10 seconds idle. Each Codex translation still owns a separate process.

- Window, first nonblank translated glyph and full final text are offsets at
  view construction while the native window is visible. They exclude
  compositor presentation and opacity settling. Done measures worker return.
- OCR is a duration including queueing. Source ready is the offset when the
  main thread receives recognized text and language. The source pane starts
  collapsed, so this does not imply the original was displayed.
- A dash denotes a missing event. Canceled or superseded cards may have no
  final log. A retry with cached text skips OCR. No text is logged by the timer.

### SNIPTICK-94 measurements, 2026-12-22

Apple M2 Max, macOS 27.2.1. Baseline 3195abc with timing instrumentation.
The change starts OCR alongside window setup and overlaps a missing Codex
handshake with recognition. Each cell shows before → after in milliseconds.
One observation per condition. First-pass API times include interactive
Keychain access and cannot isolate service performance.

| Connection and pass | Window | OCR | Source ready | First glyph | Full |
|---|---:|---:|---:|---:|---:|
| Codex cold | 155 → 259 | 511 → 278 | 620 → 569 | 4262 → 3489 | 4434 → 3652 |
| Codex repeat | 13 → 83 | 40 → 58 | 50 → 203 | 3933 → 3951 | 4033 → 4107 |
| Responses cold | 102 → 201 | 255 → 229 | 315 → 285 | 9194 → 7776 | 9292 → 7871 |
| Responses repeat | 22 → 52 | 98 → 95 | 108 → 104 | 853 → 760 | 995 → 846 |
| Gemini cold | 317 → 223 | 266 → 228 | 592 → 556 | 10268 → 15282 | 10362 → 15363 |
| Gemini repeat | 36 → — | 101 → — | 127 → — | 6172 → — | 6255 → — |

Models were gpt-6.1-terra (low), gpt-5.6-terra and gemini-flash-lite-latest,
respectively. The second Gemini pass after the change produced no complete
frame record within the 50 s harness deadline. No provider error was recorded.
The first pass exceeded the OCR idle timeout, so worker reuse was not assured.
Do not treat that missing sample as a provider timeout or as a measured duration.

All recorded cold windows exceeded the 100 ms reference. Window setup and
first layout remain on the main thread. Starting OCR concurrently did not
consistently improve this stage. OCR itself was under 500 ms after the change,
but language detection and main-thread delivery pushed two source-ready
offsets above 500 ms. Only repeat Responses met both 1.5 s first glyph and
3 s full text. Codex spent at least 2.9 s between source readiness and
first glyph, including connection, service and rendering work. The repeat
was slightly slower. These samples cannot establish a general speedup.

### Shortcut preparation follow-up, 2026-12-22

Run the same test with `SNIPTICK_EVAL_SHORTCUT=1` to simulate a 750 ms
selection interval. The shortcut starts the local Codex stdio handshake,
warms OCR using a transparent pixel, and creates a hidden empty window.
Account verification, ephemeral thread creation and translation wait for
confirmation. Canceling releases the process. No prior conversation or
screenshot is reused. Other entry points retain their existing preparation.

```sh
SNIPTICK_EVAL_SHORTCUT=1 SNIPTICK_EVAL_CARD=codex go test -count=1 -v -run '^TestTranslationCardLatency$' .
```

Same Mac, fixture and Codex model as above, two live requests per build.
Before uses the preceding iteration without shortcut preparation. Timing
starts with PNG bytes ready in both builds, so the measured interval
excludes dragging, cropping and PNG encoding. No artificial delay is added
to the app. This test does not measure actual mouse-up to display latency.

| Pass (ms), before → after | Window | OCR | Source ready | First glyph | Full |
|---|---:|---:|---:|---:|---:|
| First | 218 → 24 | 875 → 83 | 886 → 88 | 4341 → 3122 | 4485 → 3337 |
| Repeat | 20 → 14 | 53 → 54 | 56 → 55 | 3870 → 2922 | 4037 → 3076 |

As a separate local control, a stdio fixture delayed initialization by 250 ms
and returned a fixed answer immediately after turn start. Three alternating
process pairs used the same OCR and window code. Median first-window time
was 113 → 30 ms and repeat first glyph was 285 → 65 ms. These numbers
measure overlap with selection, not Codex service speed. Very short selections
can still expose startup work. The live runs spent 3034 and 2867 ms from
source readiness to first glyph. Both missed the 1500 ms first-glyph and
3000 ms full-text references. The live sample cannot separate network and
model variability from the local improvement.

### Matched Codex and Responses comparison, 2026-12-22

```sh
SNIPTICK_EVAL_PAIR=1 go test -v -count=1 -run '^TestMatchedTranslation$' .
```

This opt-in test uses one verified Dev connection per protocol and consumes
quota for 18 synthetic translations. It prefers the configured Codex model
when listed by both providers. This run requested gpt-6.1-terra at low effort,
with identical English transcripts, Simplified Chinese target, base instructions
and streaming prompts. The Responses test explicitly sets effort and instructions
to match Codex. The normal API path leaves those fields unset. Server-side
routing and effective settings cannot be independently verified.

Three paired rounds per fixture alternated the leading provider. Timing starts
with text ready. First measures decoded nonblank text without alignment tags,
and done includes final parsing. Excludes credential lookup, model discovery,
OCR, window layout, playback and cleanup. The API uses a shared HTTP client
after model discovery. Codex starts a fresh process and ephemeral thread per
sample, including initialization that may overlap selection in the shortcut.

| Fixture | Codex first / done (ms) | Responses first / done (ms) |
|---|---|---|
| Button | 3793/3858, 3500/3573, 3361/3476 | 2839/2935, 1329/1359, 1181/1272 |
| Paragraph | 3698/4274, 3648/4355, 3176/4035 | 2639/3366, 1190/1849, 1828/2332 |
| Article | 4707/8201, 3793/7237, 3407/6972 | 1096/3246, 1324/3452, 1177/3514 |

All 18 streams completed. Responses was faster in all nine pairs. Median
first text was 1324 ms versus 3648 ms for Codex. The slowest first text was
2839 versus 4707 ms. Codex median initialization took 96 ms, account/read
1508 ms (1408–1995 ms), thread creation 25 ms and turn to first text 1866 ms.
These are separate medians. The account call includes any server wait.
Process reuse alone cannot be assigned the entire account delay.

Both paths preserved the sync negation and 30-day condition, the rejection
threshold, paths, commands and prohibition against resetting. Minor differences
included formal versus informal address. Three samples per fixture cannot
establish tail latency or general quality parity.
