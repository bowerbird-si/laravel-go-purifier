# laravel-go-purifier

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-purifier/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-purifier/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-purifier) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-purifier/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2087%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Independent Go implementation of the behaviour of [`mews/purifier`](https://github.com/mewebstudio/Purifier) for sanitizing rich-text
HTML in Laravel for Go. Community package, not affiliated with Laravel.

**Status:** alpha. Full PHP parity against `mews/purifier` 3.4.4,
with Go native fuzz targets for HTML, CSS, URI, and legacy encoding handling.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-purifier
```

```go
package purifier_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-purifier"
)

func Example() {
	p, err := purifier.New(purifier.DefaultConfig())
	if err != nil {
		panic(err)
	}
	out, err := p.Clean("<strong>Field notes</strong>", nil)
	if err != nil {
		panic(err)
	}
	fmt.Println(out)
	// Output: <p><strong>Field notes</strong></p>
}
```

The standalone example runs in CI. The [Laravel for Go route example](laravelpurifier/example_test.go)
shows how to register the purifier and clean HTML from a request context.

## PHP parity

<!-- kit:parity -->
Follows [mews/purifier](https://github.com/mewebstudio/Purifier) 3.4.4 (commit `b2705cc6c832`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 57 | 46 | 11 | 0 | 87 | 2026-12-14 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-purifier/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- **Laravel configuration publication.** Set options in the package's configure callbacks or through
  `PURIFIER_*` environment variables. Laravel for Go has no PHP configuration file to publish.
- **Lumen boot.** The adapter integrates with Laravel for Go. PHP Lumen boot hooks are outside its scope.
- **Package discovery.** Register `laravelpurifier.New()` in `laravel.Options.Packages`. Composer
  auto-discovery applies to PHP applications.
- **`youtube` profile.** Go checks the exact YouTube or Vimeo embed host and path boundary. A
  lookalike hostname cannot inherit permission.
- **Cache directory.** Go compiles definitions in memory. PHP's `cachePath` setting has no effect.
- **Cache permissions.** No serializer cache files are written, so PHP's `cacheFileMode` has no effect.
- **Custom definitions.** Go validates `id`, `rev`, and the optional `debug` flag before compiling the
  supported custom elements and attributes in memory. The metadata has no effect on a disk cache.
- **Custom elements.** Use lowercase ASCII names with a hyphen, the `Block` or `Inline` category,
  and the `Flow` or `Inline` child model. Elements can inherit `Common` attributes or use an empty
  attribute collection. Inline declarations use the same validators as custom attributes.
- **Custom attributes.** Go supports `Text` (including `CDATA`), `Integer`, `Bool`, and `Enum` for
  `data-*`, `aria-*`, eligible custom-element attributes, and an enum for anchor `target`.
- **URI schemes.** An HTTPS-only policy strips explicit HTTP links. Relative and network-path
  references are evaluated according to the attribute.
- **Active markup.** Go drops blocked object and iframe elements together with their fallback text.

## Installation and configuration

Register `laravelpurifier.New()` to use the purifier in a Laravel for Go app. The adapter reads
`PURIFIER_ENCODING`, `PURIFIER_FINALIZE`, and `PURIFIER_IGNORE_NON_STRINGS` before applying any
configure callbacks. Use `laravelpurifier.Config.Purifier` to configure named profiles and other
core settings in those callbacks.

See the [guide](https://github.com/bowerbird-si/laravel-go-purifier/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-purifier` | `go.laravel.com` v0.4.0 | v0.4.0 | v0.4.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
47 tests · 87 PHP fixtures · 3 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-purifier`](https://github.com/bowerbird-si/laravel-rust-purifier) ([docs](https://oss.bowerbird.si/purifier/)): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Compatibility reference: [mews/purifier](https://github.com/mewebstudio/Purifier), which uses
[ezyang/htmlpurifier](https://github.com/ezyang/htmlpurifier). See [NOTICE](NOTICE).

## Provenance

This is an independent implementation under the MIT license, written from public specifications and observed behaviour.
It contains no code from either mews/purifier or ezyang/htmlpurifier. The spec and PHP-generated
fixtures record behaviour for synthetic inputs. The Go implementer works from those records,
the MIT-licensed Rust twin design, and public standards without reading the upstream source or tests.

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
