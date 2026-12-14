# 0001. Sanitize HTML5 fragments before serializing them

The core package `purifier` parses untrusted fragments in an HTML `<body>` context using
`golang.org/x/net/html` (`html.ParseFragment`). Before parsing, a linear-time byte preflight
enforces the 1 MiB input cap, markup opener cap (8,192), per-tag attribute cap (128), and total
attribute cap (8,192). After parsing, an iterative walk enforces the DOM node cap (8,192), DOM
payload byte cap (2 MiB), and nesting depth cap (128) without recursion.

To match the fixture observations that distinguish explicit `<tbody>`, `<p>`, and formatting tags
(`a`, `b`, `big`, `em`, `i`, `s`, `small`, `strike`, `strong`, `tt`, `u`) from elements implied or
reconstructed by the HTML5 tree builder (for example implicit `<tbody>` inside `<table><tr>...` or
reconstructed `<i>` in `<b>Oak<i>Pine</b>Elm</i>`), the core records explicit HTML start tags from
the HTML5 tokenizer alongside the parsed tree and unwraps synthetic nodes without mutating raw
input.

After parsing, the core applies fixed eligible element and attribute definitions narrowed by the
compiled policy. Inline CSS `style` attributes are tokenized with a CSS Syntax Level 3 declaration
parser (resolving CSS escapes, stripping comments, and rejecting functions, at-rules, and blocks)
and rebuilt from strict per-property grammars using the W3C CSS Color 4 named-color table. URIs are
validated against RFC 3986 with strict authority checks. Iframes require an absolute HTTP(S) or
network-path URI without dot-segment or percent-encoded traversal and an anchored (`^` or `\A`)
RE2 regex match at offset 0. Only fixed-point idempotent output is returned (bounded at 4 passes).

Two frozen scalar observations conflict with the security boundary (shared with the Rust twin).
The synced fixtures remain unchanged and conformance tests assert both the PHP observation and the
Go result:

- Disabled `iframe` and `object` subtrees are discarded, including fallback text.
- An explicit `URI.AllowedSchemes` list is exact: HTTPS-only policies remove explicit `http://`
  links while allowing relative references according to attribute context.

The Laravel for Go adapter (`laravelpurifier`) registers the configured purifier as an immutable
application service on `go.laravel.com v0.3.0`. Publishing PHP config files and creating disk
cache directories have no Go side effects. Definitions compile in memory and do not execute PHP
validator classes or PHP content-model grammars.
