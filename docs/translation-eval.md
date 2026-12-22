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
