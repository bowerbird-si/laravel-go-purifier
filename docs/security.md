# Security and limits

Understand the HTML body output contract, resource budgets, blocked embeds, iframe and URI guardrails, and round-trip legacy byte encoding.

Report security vulnerabilities privately through GitHub private vulnerability reporting as described in [SECURITY.md](../SECURITY.md). See [the threat model](../design/threat-model.md) for the full threat analysis.

## HTML body output contract

Output from `Clean` and `CleanBytes` is sanitized for insertion into an **HTML element body** (for example, inside `<div>...</div>` or `<article>...</article>`). For `CleanValue`, that HTML-body guarantee applies only to sanitized string leaves: `map[string]any` and `purifier.OrderedObject` keys are preserved unchanged, and non-string leaves returned unchanged under `WithIgnoreNonStrings(true)` are not sanitized HTML.

Do not interpolate purified output raw into:

- `<script>` blocks or inline JavaScript event handlers
- `<style>` blocks
- URL attributes (`href`, `src`) or CSS values
- Unquoted or quoted HTML attribute values without HTML attribute escaping

Deploy Content-Security-Policy (CSP) headers alongside sanitization as defense in depth.

## Resource budgets and fail-closed handling

Every pass enforces these defaults. To change one budget, pass `purifier.DefaultResourceLimits().WithMaxBytes(2 << 20)` to `cfg.WithResourceLimits` before calling `purifier.New`. A compiled policy also accepts `policy.WithResourceLimits(limits)`. Both constructors return `ErrInvalidSetting` for zero, negative or excessive limits.

The ceilings are 64 MiB for bytes, 1,048,576 each for nodes, markup openers and total attributes, 4,096 attributes per tag and 512 nesting levels. Parsed DOM payload is capped at twice the byte budget. The byte limit applies to decoded, escaped and final encoded output. Value traversal shares one budget across slots, keys, input and output.

| Budget | Limit | Error returned |
| --- | --- | --- |
| Fragment / payload bytes | 1 MiB (`1048576` bytes) across input, output, and `CleanValue` keys/leaves | `purifier.ErrResourceLimit` |
| Parsed DOM payload | 2 MiB across node data and attribute names/values | `purifier.ErrResourceLimit` |
| Nesting depth | 128 levels (HTML element tree and `CleanValue` nesting) | `purifier.ErrResourceLimit` |
| Tree nodes, openers and attributes | 8,192 openers/nodes/total attributes; 128 attributes per tag | `purifier.ErrResourceLimit` |
| Inline `style` length and tokens | 16 KiB per `style` attribute; 64 tokens per CSS declaration | Declaration or attribute dropped |
| Serialization stability | Fixed-point re-parse check across at most 4 passes | `purifier.ErrUnstableFragment` |
| Iframe regex size | Anchored Go RE2 pattern <= 4,096 bytes | `purifier.ErrInvalidIframePattern` |

Never fall back to displaying raw unsanitized input when `Clean` returns an error. Reject the submission (HTTP 422) or render an error placeholder.

## Blocked embeds, links and CSS guardrails

- **Blocked embeds:** Prohibited `<object>`, `<iframe>`, `<svg>`, `<math>`, `<script>`, `<style>`, `<template>`, and form elements are removed together with their subtree and fallback text so untrusted content cannot leak into surrounding prose.
- **Anchored iframes:** `HTML.SafeIframe` permits `<iframe>` `src` only when `URI.SafeIframeRegexp` is anchored (`^` or `\A`) and matches at index 0, the URI uses an HTTP(S) or network-path authority <= 4,096 bytes, and the path contains no `.` or `..` segments or `%2e`, `%2f`, `%5c`, or `%25` escapes. The packaged `"youtube"` profile enforces exact `www.youtube.com/embed/` and `player.vimeo.com/video/` host and path boundaries.
- **Explicit URI schemes:** `URI.AllowedSchemes` accepts only a subset of `http`, `https`, `mailto`, `ftp`, `nntp`, `news` and `tel`. Under an HTTPS-only policy (`[]string{"https"}`), explicit `http://` links are stripped rather than left clickable. `javascript:`, `vbscript:` and `data:` are always rejected.
- **External link hardening:** Links with `target="_blank"` (explicitly allowed or added via `HTML.TargetBlank`) receive `noreferrer` and `noopener` in `rel`, and `opener` is stripped. If `rel` is not permitted by the policy, `target` is dropped.
- **Restricted CSS grammar:** Inline `style` declarations are tokenized against CSS Syntax Level 3 with a strict flat token allowlist. Functions (`url(...)`, `expression(...)`, `var(...)`), at-rules (`@import`), nested blocks and unsupported properties are dropped.
- **ID deduplication:** `Attr.EnableID` defaults to `false` to prevent DOM clobbering. When enabled, IDs are prefixed at most once (`Attr.IDPrefix`) and deduplicated per fragment.

## UTF-8 strings vs `CleanBytes` legacy encodings

- **`Clean(string, ...)`** always accepts and returns UTF-8. Invalid UTF-8 leading bytes drop up to the interrupted sequence's nominal UTF-8 byte width (matching the PHP UTF-8 fixture) while stopping immediately before ASCII markup delimiters (`<`, `>`, `&`, `"`, `'`) and control or space bytes (`0x00..=0x20`).
- **`CleanBytes([]byte, ...)`** decodes and re-encodes using `Config.WithEncoding(...)` (any ASCII-compatible WHATWG encoding resolved by `golang.org/x/text/encoding/htmlindex`, rejecting `ISO-2022-JP` and non-ASCII-compatible encodings such as UTF-16 with `purifier.ErrUnsupportedEncoding`).
- For legacy encodings (such as `Windows-1252`, `Shift_JIS`, `EUC-JP` or `Big5`), malformed input bytes are rejected with `purifier.ErrUnsupportedEncoding`.
- Non-ASCII characters outside the target encoding are emitted as numeric HTML character references (`&#...;`) **only if** encoding, strictly decoding without replacement, and re-sanitizing produces the exact same fragment. If a character sits inside a raw-text context (such as an allowed `<iframe>`) where numeric references would change meaning, or is a C1 control (`U+0080..=U+009F`), `CleanBytes` returns `purifier.ErrUnrepresentableOutput`.
