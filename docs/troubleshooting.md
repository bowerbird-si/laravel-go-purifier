# Troubleshooting

Common fixes for unknown profile fallbacks, ConfigFromSettings overrides, ErrFinalizedPolicy, ErrInvalidIframePattern, custom elements and encoding errors.

## Sentinel error reference

| Sentinel error | Cause | Fix |
| --- | --- | --- |
| `purifier.ErrMissingConfig` | `purifier.New(nil)`, `ConfigFromSettings(nil)`, `Config.Purifier == nil`, or `nil` `*Purifier` passed to a cast | Pass `purifier.DefaultConfig()` or a non-nil `*purifier.Config` |
| `purifier.ErrInvalidSetting` (`*purifier.SettingError`) | Directive or config key has an unsupported type or value | Check `err.Key` (via `errors.As`) against [Profiles and directives](profiles-and-directives.md) |
| `purifier.ErrInvalidIframePattern` | `URI.SafeIframeRegexp` is unanchored, invalid Go RE2 syntax, or exceeds 4,096 bytes | Anchor with `^` or `\A` and keep the expression concise |
| `purifier.ErrUnsupportedEncoding` | Configured encoding is not an ASCII-compatible WHATWG encoding (or is `ISO-2022-JP`), or legacy bytes failed strict decode | Use UTF-8 (`Clean`) or a supported ASCII-compatible encoding in `CleanBytes` |
| `purifier.ErrUnrepresentableOutput` | Sanitized output cannot round-trip losslessly in the configured legacy encoding | Prefer UTF-8 or reject the input instead of substituting replacement characters |
| `purifier.ErrFinalizedPolicy` | `CleanWithHook` attempted `editor.Set(...)` while `Finalize` is `true` | Configure `WithFinalize(false)` or `PURIFIER_FINALIZE=false` |
| `purifier.ErrResourceLimit` | Input/output exceeded 1 MiB, nesting exceeded 128 levels, or DOM/collection counts exceeded bounds | Reject with HTTP 422; never fall back to rendering unsanitized input |
| `purifier.ErrUnstableFragment` | Sanitized HTML did not stabilize within 4 passes | Reject the malformed fragment rather than returning raw input |
| `purifier.ErrHookRejected` | Application-supplied hook returned `ErrHookRejected` | Inspect the application hook logic |

## Unknown profile name allows unexpected tags

**Symptom:** Passing `purifier.SelectProfile("wiki")` before registering `"wiki"` allows tags such as `<h2>` or `<table>` that the curated `"default"` profile strips.

**Cause:** Matching `mews/purifier` behavior, an unknown profile name compiles against **engine defaults**, not the curated `"default"` profile.

**Fix:** Register every profile with `WithProfile`, and check `p.HasProfile(name)` (or `laravelpurifier.HasProfile(ctx, name)`) before selecting a caller-supplied profile name.

## `ConfigFromSettings` removes the `default`, `test` or `youtube` profiles

**Symptom:** After calling `purifier.ConfigFromSettings(map[string]any{"settings": purifier.DirectiveMap{"wiki": ...}})`, `Clean(..., nil)` or `SelectProfile("youtube")` no longer applies the packaged profiles.

**Cause:** Supplying a `settings` map in `ConfigFromSettings` replaces all packaged profiles and custom definitions.

**Fix:** Call `purifier.DefaultConfig().WithProfile("wiki", directives)` to keep the packaged profiles, or declare `"default"` inside `settings`.

## `CleanWithHook` returns `ErrFinalizedPolicy` or skips the callback

**Symptom:** Calling `editor.Set(...)` returns `purifier.ErrFinalizedPolicy`, or the callback never executes.

**Cause:** Three rules govern hooks:
1. `purifier.DefaultConfig()` sets `Finalize = true`, which blocks mutations in hooks.
2. Passing `nil` as the selector skips the hook.
3. Passing a `[]any`, `map[string]any` or `purifier.OrderedObject` skips the hook (hooks apply only to scalar inputs).

**Fix:** Call `WithFinalize(false)`, pass an explicit selector such as `purifier.SelectDefault()`, and pass a scalar input.

## `URI.SafeIframeRegexp` fails with `ErrInvalidIframePattern`

**Symptom:** Compiling a policy with `HTML.SafeIframe = true` and a custom `URI.SafeIframeRegexp` returns `purifier.ErrInvalidIframePattern`.

**Cause:** Iframe patterns must be anchored at the start (`^` or `\A`), use valid Go RE2 syntax (optional `%...%` delimiters are stripped), and be at most 4,096 bytes.

**Fix:** Anchor the pattern explicitly, for example `` `^https://player\.example\.test/embed/` ``.

## Custom element or `data-*` attribute is stripped despite being registered

**Symptom:** A custom element or `data-*` attribute registered in `custom_elements` / `custom_attributes` still disappears from sanitized output.

**Cause:** Registering a definition makes it eligible, but an active `HTML.Allowed` (or `HTML.AllowedElements` / `HTML.AllowedAttributes`) allowlist still filters out tags and attributes not listed there. Custom elements missing a required attribute are also dropped, and custom element names must be lowercase ASCII containing a hyphen.

**Fix:** Register the custom element or attribute and include it in `HTML.Allowed` (for example `"note-callout[tone|data-revision],p"`).

## Plain text is wrapped in `<p>...</p>`

**Symptom:** `p.Clean("<strong>Field notes</strong>", nil)` returns `"<p><strong>Field notes</strong></p>"`.

**Cause:** The curated `"default"` profile enables `AutoFormat.AutoParagraph = true`.

**Fix:** Set `"AutoFormat.AutoParagraph": false` in your profile or inline directive map when you want inline fragments without paragraph wrapping.

## `laravelpurifier.From(ctx)` or `laravelpurifier.Clean(ctx, ...)` panics

**Symptom:** Calling `laravelpurifier.Clean(ctx, ...)` in a unit test or background goroutine panics inside `laravel.ServicesOf`.

**Cause:** The context does not carry a booted Laravel for Go application with `laravelpurifier.New()` registered in `laravel.Options.Packages`.

**Fix:** Register `laravelpurifier.New()` in your app options (or `laraveltest.New` in tests), or construct a standalone `*purifier.Purifier` directly with `purifier.New(purifier.DefaultConfig())`.
