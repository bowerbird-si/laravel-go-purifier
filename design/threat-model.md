# Threat model

This document describes the security boundaries, threats, and mitigations for `laravel-go-purifier`
(`security_sensitive = true`). An HTML sanitizer sits directly on the boundary between
attacker-controlled rich text and victim browsers rendering application pages. Any bypass results
in stored or reflected cross-site scripting (XSS), session hijacking, or denial of service.

## 1. Assets and security goals

- **Browser execution integrity:** Output from `Purifier.Clean` (or `Policy.Clean` / `laravelpurifier.Clean`)
  must never execute script in any standards-compliant HTML5 browser when inserted into an HTML body
  context, unless the caller explicitly configures unsafe directives.
- **Policy confinement:** Only elements, attributes, URI schemes, CSS properties, and `<iframe>`
  origins explicitly allowed by the active policy may survive sanitization.
- **Availability:** Untrusted, deeply nested, malformed, or huge HTML/CSS/URI inputs must not panic,
  exhaust stack space, trigger quadratic backtracking, or allocate unbounded memory.
- **Application confidentiality:** Configuration details or local filesystem paths must never be
  exposed through sanitized markup or error diagnostics.

## 2. Trust boundaries and entry points

1. **Untrusted HTML fragments** passed to `purifier` or `laravelpurifier` (`Clean`, `CleanBytes`,
   `CleanValue`, `CleanWithHook`, and casts `CleanHtml` / `CleanHtmlInput` / `CleanHtmlOutput`).
   Inputs may contain arbitrary UTF-8, invalid byte sequences, NUL bytes, control characters,
   malformed tags, HTML comments, CDATA/SVG/MathML foreign content, inline `style` attributes, and
   obfuscated URIs.
2. **Trusted application policy configuration** supplied via `Config` profiles (`default`, named
   profiles, or directive maps). Policy strings, `URI.SafeIframeRegexp`, and custom element
   definitions are developer-controlled and must never be populated directly from untrusted user
   input.
3. **Pass-through boundary:** When `IgnoreNonStrings` is enabled, non-string collection leaves are
   returned unchanged and are not sanitized HTML. Similarly, `CleanHtmlInput.Get` and
   `CleanHtmlOutput.Set` return values unchanged; callers must know which branch sanitizes.

## 3. Threats and mitigations

### T1. Cross-site scripting (XSS) via active markup and event handlers

- **Risk:** `<script>`, `<style>`, `<object>`, `<embed>`, `<applet>`, `<base>`, `<meta>`, `<link>`,
  `<form>`, `<svg>`, `<math>`, `<template>`, `<noscript>`, and `on*` event handler attributes
  execute JavaScript or hijack page navigation.
- **Mitigation:**
  - Enforce strict default-deny allowlisting for elements and attributes.
  - For raw-text, foreign, form, and dangerous containers (`script`, `style`, `iframe` when
    disabled, `object`, `embed`, `svg`, `math`, `template`, `noscript`, `xmp`, `textarea`, `title`,
    `plaintext`, `form`, `input`, `select`, `button`, `option`, `optgroup`, etc.), discard the
    element and its entire subtree so payloads cannot leak into body text or survive re-parsing.
  - Reject every `on*` attribute, every namespaced/prefixed attribute, and any attribute outside
    the element's explicit allowlist (matching ASCII case-insensitively).

### T2. Mutation XSS (mXSS) and HTML5 parser-differential attacks

- **Risk:** Browsers parse HTML5 using foster-parenting, adoption-agency, and foreign-content rules.
  Regex or XML sanitizers can emit output that reparses into executable markup in the browser.
- **Mitigation:**
  - Parse untrusted fragments with `golang.org/x/net/html` (`html.ParseFragment`) in an HTML
    `<body>` context rather than regexes or XML parsers.
  - Serialize from the sanitized tree with canonical HTML5 escaping for text nodes (`&`, `<`, `>`)
    and double-quoted attribute values (`&`, `<`, `>`, `"`). Inside an explicitly allowed
    `<iframe>`, serialize fallback text as HTML5 raw text, reject element children, and validate
    the complete concatenated fallback across text boundaries so any `</iframe` closing-tag
    sequence fails closed with `ErrUnstableFragment`.
  - Strip HTML comments, doctypes, and processing instructions unconditionally.
  - Enforce fixed-point idempotence (`Clean(Clean(x)) == Clean(x)`) within a bounded pass limit
    (`maxPasses = 4`), failing closed with `ErrUnstableFragment` if output does not stabilize.
  - Verify idempotence and independent HTML5 DOM re-parse safety (both scripting-enabled and
    scripting-disabled) across Go native fuzz targets.

### T3. URI scheme smuggling and unsafe `<iframe>` origins

- **Risk:** `javascript:`, `vbscript:`, `data:text/html`, `blob:`, and `file:` URIs in `href`,
  `src`, `cite`, or `poster` execute code or exfiltrate data. Attackers obfuscate schemes with
  controls, whitespace, mixed case, backslashes, or HTML entities. Overly broad
  `URI.SafeIframeRegexp` patterns allow attacker origins or path-traversal bypasses (`..`, `%2e`,
  `%2f`, `%5c`, `%25`).
- **Mitigation:**
  - HTML5 parsing decodes character references before URI validation.
  - Validate URIs strictly against RFC 3986 character sets and authority syntax (rejecting raw
    backslashes, controls, credentials in host, percent-escapes in host, and invalid IPv6/ports).
  - Match explicit schemes case-insensitively against `URI.AllowedSchemes` (a subset of `http`,
    `https`, `mailto`, `ftp`, `nntp`, `news`, `tel`; `data:` is unconditionally rejected).
  - Require `<iframe>` `src` to be an HTTP(S) or network-path authority URI <= 4,096 bytes with no
    `.` / `..` path segments or `%2e`/`%2f`/`%5c`/`%25` escapes, matching an anchored (`^` or `\A`)
    `URI.SafeIframeRegexp` at index 0.
  - Enforce `rel="noreferrer noopener"` (and `nofollow` when `HTML.Nofollow` is set) whenever a
    non-self/parent/top `target` (including `_blank`) is permitted, dropping `target` if `rel` is
    not permitted by the policy.

### T4. CSS injection via inline `style` attributes

- **Risk:** Inline `style` declarations can exfiltrate data (`url(...)`, `@import`), invoke legacy
  script (`expression(...)`), or spoof UI (`position: fixed`).
- **Mitigation:**
  - Parse inline `style` values with a CSS Syntax Level 3 declaration-list tokenizer resolving CSS
    escapes and skipping comments and invalid blocks safely.
  - Enforce a strict flat token whitelist (Ident, QuotedString, Hash, Dimension, Number, Percentage,
    Comma, Delim `/`) — any function token (`url(`, `var(`, `expression(`), at-rule, or nested block
    rejects that declaration.
  - Validate each allowed property against strict per-property grammars and canonicalize values
    (uppercase hex colors, serialized quoted font families, bounded lengths).

### T5. DOM clobbering via `id` and `name` attributes

- **Risk:** User-controlled `id` or `name` attributes can shadow global `window`/`document`
  properties.
- **Mitigation:**
  - `Attr.EnableID` defaults to `false`; `id` and `name` are stripped unless `id` is explicitly
    enabled.
  - When enabled, `id` values are validated, prefixed at most once with `Attr.IDPrefix`, and
    deduplicated per fragment.

### T6. Legacy encoding round-trip smuggling

- **Risk:** Legacy encodings (such as `Shift_JIS`, `EUC-JP`, `Big5`, `ISO-2022-JP`) can turn
  fallback/replacement characters or unrepresentable codepoints inside raw-text elements (such as
  `<iframe>`) into markup delimiters or alter meaning on re-parse.
- **Mitigation:**
  - Reject `ISO-2022-JP` and all non-ASCII-compatible encodings at `New` (`ErrUnsupportedEncoding`).
  - For UTF-8 `CleanBytes`, drop invalid UTF-8 bytes without swallowing adjacent ASCII markup
    delimiters (`<`, `>`, `&`, `"`, `'`, `0x00..=0x20`).
  - For legacy encodings, reject invalid input bytes, reject C1 control numeric-reference fallbacks
    (`U+0080..=U+009F`), and verify that encoding, decoding without replacement, and re-sanitizing
    produces the exact same cleaned fragment, otherwise failing closed with
    `ErrUnrepresentableOutput`.

### T7. Denial of service (stack overflow, algorithmic complexity, ReDoS, memory exhaustion)

- **Risk:** Deeply nested HTML, oversized attribute lists, node amplification, or catastrophic regex
  backtracking can crash or stall the process.
- **Mitigation:**
  - Validate explicit budgets against hard ceilings before use. Default budgets are 1 MiB input/output/collection payload limit, 2 MiB parsed DOM
    payload limit, 8,192 markup openers/nodes/total attributes, 128 attributes per tag, 128 nesting
    depth, 16 KiB style attribute cap, 64 CSS tokens per declaration, 4,096-byte iframe regex cap.
  - Use iterative tree traversal and iterative serialization (no unbounded recursion).
  - Go's standard `regexp` package implements RE2 (guaranteed linear-time matching, immune to ReDoS).
  - Maintain Go native fuzz targets covering default HTML + multi-encoding `CleanBytes` with
    independent HTML5 DOM verification, permissive/custom policies, and isolated CSS/URI payloads.

### T8. Supply-chain and memory safety

- **Mitigation:**
  - Pure-Go dependencies only (`golang.org/x/net/html`, `golang.org/x/text` — both BSD-3-Clause;
    `go.laravel.com` in the adapter subpackage only). No CGO, no `unsafe`, no network or filesystem
    access during purification.

## 4. Residual risks and non-goals

- Purification protects against script execution in an HTML body context only. Callers inserting
  strings into JavaScript literals, `<style>` blocks, URLs, or HTML attributes must use
  context-appropriate escaping.
- Overly permissive custom allowlists or broad `URI.SafeIframeRegexp` patterns widen an application's
  attack surface; safe defaults remain the baseline.
- `laravel-go-purifier` does not replace Content-Security-Policy (CSP) headers; deploy both as
  defense in depth.
