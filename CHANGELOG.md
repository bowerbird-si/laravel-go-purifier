# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.3.1] - 2026-12-30

### Added

- Configure byte, node, markup, attribute and depth budgets with `WithResourceLimits` on a configuration or policy. The defaults stay the same.

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-purifier v0.2.1
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-purifier@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-purifier v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.1] - 2026-12-22

### Fixed

- Serialize fallback text inside allowed `<iframe>` elements as HTML5 raw text with a closing-tag guard so `&` and entities round-trip stably without returning `ErrUnstableFragment`, while preserving legacy-encoding round-trip checks (closes #5).

### Changed

- Added inline Go doc examples on exported methods in `purifier.go` and `config.go`.
- Upgraded the package kit to v0.3.31 and added community support links (`SUPPORT.md` and README badge).

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-purifier v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-purifier@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-purifier v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-14

### Added

- Framework-free `purifier` core package with HTML5 fragment sanitization (`golang.org/x/net/html`), CSS Syntax Level 3 declaration validation, RFC 3986 URI and anchored iframe enforcement, WHATWG legacy byte round-trip encoding (`golang.org/x/text`), resource budgets, nested `CleanValue`/`OrderedObject` cleaning, per-call `CleanWithHook` hooks, and `HasProfile` lookup.
- `laravelpurifier` adapter for `go.laravel.com` v0.3.0 with `Package` registration, `PURIFIER_*` environment variables, context helpers, and `CleanHtml`, `CleanHtmlInput`, and `CleanHtmlOutput` cast wrappers.
- Full parity coverage across 57 ability rows (46 covered, 11 documented divergences) verified against 87 frozen PHP-generated fixtures synced from `bowerbird-si/laravel-rust-purifier` v0.2.1, plus 3 Go native fuzz targets and documentation in `docs/`.
