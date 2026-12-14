# laravel-go-purifier

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-purifier/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-purifier/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-purifier/blob/main/docs/index.md) [![PHP parity: partial](https://img.shields.io/badge/parity-partial%20%C2%B7%2087%20fixtures-yellow?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Independent Go implementation of the behaviour of [`mews/purifier`](https://github.com/mewebstudio/Purifier) for sanitizing rich-text
HTML in Laravel for Go. Community package, not affiliated with Laravel.

**Status:** in development, not released yet.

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

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [mews/purifier](https://github.com/mewebstudio/Purifier) 3.4.4 (commit `b2705cc6c832`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| partial | 57 | 0 | 0 | 57 | 87 | 2026-12-14 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-purifier/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

None yet. Every deliberate difference is listed here, with its reason.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-purifier/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-purifier` | none | — | — | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
24 tests · 87 PHP fixtures · 3 fuzz targets (counted by `kit readme`)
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
