# Specification — HTML purification for Laravel for Go

This document records the observable contract of `mews/purifier` 3.4.4 with the pinned PHP engine
and runtime recorded in [the Rust twin's parity manifest](https://github.com/bowerbird-si/laravel-rust-purifier/blob/v0.2.1/parity.toml)
and shared through [parity.toml](../parity.toml). It is the specification for an independent Go
implementation, not a description of the upstream program's internal design. Go implementers and
reviewers work solely from this specification, the threat model, the synthetic conformance cases
and frozen PHP-generated fixtures, the MIT-licensed Rust twin design, and public standards, without
reading, fetching or running either upstream PHP package's source or tests.

## 1. Public specifications

- [HTML 5.2](https://www.w3.org/TR/2017/REC-html52-20171214/) and the [HTML Living Standard's
  parsing and fragment serialization rules](https://html.spec.whatwg.org/multipage/parsing.html)
  supply the markup vocabulary, content models, character references and parser recovery rules.
- [HTML 4.01](https://www.w3.org/TR/html401/) and [XHTML 1.0](https://www.w3.org/TR/xhtml1/)
  supply the legacy vocabulary, doctype variants and void-element syntax relevant to the PHP oracle.
- [CSS Syntax Level 3](https://www.w3.org/TR/css-syntax-3/), [CSS Style Attributes](https://www.w3.org/TR/css-style-attr/)
  and [CSS Color Module Level 4](https://www.w3.org/TR/css-color-4/) define declaration tokenization,
  escapes, named colors and value grammars.
- [RFC 3986](https://www.rfc-editor.org/rfc/rfc3986) defines URI component boundaries and relative
  references. [The Encoding Standard](https://encoding.spec.whatwg.org/) defines UTF-8 and legacy
  encoding labels.

## 2. Module and package boundary

- Root package `purifier` (`github.com/bowerbird-si/laravel-go-purifier`): framework-free HTML
  fragment sanitization core. Owns HTML5 fragment parsing (`golang.org/x/net/html`), typed
  HTML/CSS/URI policy compilation, profile selection, sanitization, formatting, serialization,
  legacy byte encodings (`golang.org/x/text/encoding`), nested collection traversal, per-call
  policy hooks, and sentinel errors. Has no `go.laravel.com` dependency and builds cleanly on 32-bit
  `GOARCH=386`.
- Subpackage `laravelpurifier` (`github.com/bowerbird-si/laravel-go-purifier/laravelpurifier`):
  Laravel for Go (`go.laravel.com v0.3.0`) adapter. Owns `Package` registration, context-scoped
  helpers (`From`, `Clean`, `CleanValue`, `CleanBytes`, `CleanWithHook`, `HasProfile`), and
  explicit model cast wrappers (`CleanHtml`, `CleanHtmlInput`, `CleanHtmlOutput`).

Use immutable, concurrency-safe compiled policies and sentinel/typed errors (`errors.Is` / `errors.As`).
Do not coerce arbitrary Go values to strings silently outside the explicit mixed-value API.

## 3. Observable behaviour summary

The Go package matches the Rust twin (`bowerbird-si/laravel-rust-purifier` v0.2.1) and the 87
frozen PHP fixtures across all 57 ability rows:

- **Service, profiles, hooks and casts:**
  - `New(cfg *Config)` requires non-nil configuration (`ErrMissingConfig` when nil), validates the
    encoding label (ASCII-compatible WHATWG encoding, rejecting `ISO-2022-JP` and non-ASCII-compatible
    encodings with `ErrUnsupportedEncoding`), and precompiles all configured profiles and the engine
    default policy.
  - `HasProfile(name string) bool` checks case-sensitive membership for nonempty configured profile
    names without resolving fallbacks.
  - `DefaultPolicy() *Policy` (equivalent to PHP's `getInstance`) returns the stable compiled
    default policy.
  - `Clean(input string, sel *PolicySelector) (string, error)` sanitizes UTF-8 HTML fragments.
  - `CleanBytes(input []byte, sel *PolicySelector) ([]byte, error)` decodes input using the
    configured encoding (dropping invalid UTF-8 bytes without swallowing markup delimiters; rejecting
    decode errors in legacy encodings), cleans the fragment, and encodes back to the target encoding.
    For legacy encodings, non-ASCII characters outside the encoding are emitted as numeric HTML
    character references only when decoding and re-sanitizing produces the exact same fragment; C1
    controls (`U+0080..=U+009F`) and raw-text contexts where references would change meaning fail
    with `ErrUnrepresentableOutput`.
  - `CleanValue(input any, sel *PolicySelector) (any, error)` recursively cleans slices, maps, and
    ordered objects (`OrderedObject`), preserving keys and order. When `IgnoreNonStrings` is true,
    non-string leaves pass through unchanged; otherwise numbers and booleans convert as in PHP
    (`true` -> `"1"`, `false`/nil -> `""`).
  - `CleanWithHook(input any, sel *PolicySelector, hook func(*PolicyEditor) error) (any, error)` runs
    the trusted callback only for scalar inputs with an explicit non-nil selector (including before
    bypassing non-string scalars when `IgnoreNonStrings` is true). When `Finalize` is true, setting
    a directive returns `ErrFinalizedPolicy`. Hook errors propagate without affecting later calls.
  - `CleanHtml`, `CleanHtmlInput`, and `CleanHtmlOutput` clean on read+write, write-only, and
    read-only respectively, passing through the non-cleaning direction unchanged.
- **Profiles, directives and custom definitions:**
  - Built-in profiles: `default` (HTML 4.01 Transitional narrow rich-text allowlist, 10 CSS
    properties, `AutoFormat.AutoParagraph`, `AutoFormat.RemoveEmpty`), `test` (`Attr.EnableID: true`),
    and `youtube` (`HTML.SafeIframe: true` with anchored YouTube/Vimeo embed host+path regex).
  - Top-level `ConfigFromSettings` merges top-level keys (`encoding`, `finalize`, `ignoreNonStrings`,
    legacy ignored `cachePath`/`cacheFileMode`) while supplying `settings` replaces packaged profiles
    and custom definitions.
  - Custom elements require lowercase ASCII hyphenated names, `Block`/`Inline` category,
    `Flow`/`Inline` child model, `Common` or `""` attributes. Custom attributes support `Text`
    (`CDATA`), `Integer`, `Bool`, and `Enum#...` validators in inert namespaces (`data-*`, `aria-*`),
    safe custom-element attributes, or `a.target` enum.
- **Security divergences (shared with the Rust twin):**
  - Prohibited `<object>`, `<iframe>` (when `HTML.SafeIframe` is false or unallowed), and `<svg>`
    elements are dropped together with their fallback text.
  - Explicit `URI.AllowedSchemes` lists are exact: HTTPS-only policies strip explicit `http://`
    links while permitting relative/network-path references according to attribute context.
  - The packaged `youtube` profile enforces exact embed host and path boundaries and rejects
    lookalike hostnames.
  - `URI.SafeIframeRegexp` must be anchored (`^` or `\A`), at most 4,096 bytes, and valid Go RE2
    syntax (guaranteed linear time).
  - No PHP config publication, Lumen boot hook, Composer discovery, or disk definition cache.

## Provenance / Session Log

- **2026-12-06 — Rust Twin Session 1, Spec Writer (`bowerbird-si/laravel-rust-purifier`).**
  Compatibility references: `mews/purifier` 3.4.4 (`b2705cc6c832ce7229373418e191d71b6c037841`, MIT)
  and `ezyang/htmlpurifier` 4.19.1 (LGPL-2.1-or-later). Authored the behaviour specification,
  coverage matrix, and synthetic conformance cases, and generated 87 frozen PHP fixtures in the
  pinned FrankenPHP container on CI.
- **2026-12-06 to 2026-12-14 — Rust Twin Session 2 (`bowerbird-si/laravel-rust-purifier` v0.2.1).**
  Independently implemented the Rust core and adapter without reading upstream PHP source or tests.
- **2026-12-14 — Go Twin Implementer (`bowerbird-si/laravel-go-purifier`).** Implemented the Go
  core (`purifier`) and Laravel for Go adapter (`laravelpurifier`) independently from this
  specification, the threat model, public web standards (WHATWG HTML, W3C CSS Syntax 3 / Color 4,
  RFC 3986, WHATWG Encoding), the MIT-licensed Rust twin design, and the 87 frozen synthetic
  fixtures synced from `bowerbird-si/laravel-rust-purifier` at `6f11ed043dcb`. Did not read,
  fetch, search or run either upstream PHP package's source or tests, nor the Rust twin's
  `conformance/php` harness.
