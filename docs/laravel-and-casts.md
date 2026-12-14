# Laravel integration and casts

Register laravelpurifier in Laravel for Go, configure options via environment variables or callbacks, call context helpers and apply CleanHtml casts.

## Registering `laravelpurifier.Package`

Add `laravelpurifier.New(...)` to `laravel.Options.Packages`. `Package.Provides()` reports `[]string{"purifier"}`. During `Register`, the package reads environment variables, runs each configure callback in order, compiles every profile into an immutable `*purifier.Purifier`, and registers it with the application:

```go
package main

import (
	laravel "go.laravel.com"

	"github.com/bowerbird-si/laravel-go-purifier"
	"github.com/bowerbird-si/laravel-go-purifier/laravelpurifier"
)

func options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{
			laravelpurifier.New(func(cfg *laravelpurifier.Config) {
				cfg.Purifier = cfg.Purifier.
					WithProfile("notes", purifier.DirectiveMap{
						"HTML.Allowed": "p,strong,em",
					}).
					WithIgnoreNonStrings(true)
			}),
		},
	}
}
```

If any environment variable, profile directive, or encoding is invalid (or if `cfg.Purifier` is set to `nil`), `Register` returns an error and stops application startup rather than failing on the first request.

## Environment variables

`laravelpurifier` reads three optional environment variables before running configure callbacks:

| Variable | Type | Default | Meaning |
| --- | --- | --- | --- |
| `PURIFIER_ENCODING` | string | `"UTF-8"` | WHATWG encoding label used by `CleanBytes`. |
| `PURIFIER_FINALIZE` | bool | `true` | Blocks directive mutations in `CleanWithHook` when `true`. |
| `PURIFIER_IGNORE_NON_STRINGS` | bool | `false` | Leaves non-string scalars unchanged in `CleanValue` when `true`. |

Configure callbacks run after environment variables are read, so programmatic callbacks can inspect or override those values.

## Resolving the service and calling helpers

Inside any request or application context where `laravelpurifier.Package` is registered:

- `laravelpurifier.Clean(ctx, html, sel)` sanitizes a UTF-8 HTML fragment (equivalent to PHP's `clean()` helper and `Purifier::clean()` facade).
- `laravelpurifier.CleanValue(ctx, value, sel)` sanitizes nested slices, maps and `purifier.OrderedObject` values.
- `laravelpurifier.CleanBytes(ctx, data, sel)` decodes, sanitizes and re-encodes bytes in the configured encoding.
- `laravelpurifier.CleanWithHook(ctx, value, sel, hook)` runs a per-call `*purifier.PolicyEditor` callback for scalar inputs with a non-nil selector.
- `laravelpurifier.HasProfile(ctx, name)` checks whether `name` exists in the configured profiles.
- `laravelpurifier.From(ctx)` returns the application's singleton `*purifier.Purifier`.
- `laravelpurifier.ServiceFrom(ctx)` returns the `laravelpurifier.Service` interface backed by the same singleton (`ServiceFrom(ctx).Purifier() == From(ctx)`).
- `laravelpurifier.ConfigFrom(ctx)` returns a cloned copy of the validated `laravelpurifier.Config`.

Like `laravel.ServicesOf`, `From(ctx)` panics if `ctx` does not carry an application that registered `laravelpurifier.Package`.

## Model cast wrappers (`CleanHtml`, `CleanHtmlInput`, `CleanHtmlOutput`)

The adapter ships three typed wrappers matching `mews/purifier`'s Eloquent casts. Pass a `*purifier.PolicySelector` to `NewCleanHtml`, `NewCleanHtmlInput`, or `NewCleanHtmlOutput` (`nil` selects `"default"`):

| Wrapper | `Set` / `SetContext` (write) | `Get` / `GetContext` (read) | Typical use |
| --- | --- | --- | --- |
| `CleanHtml` | Sanitizes via `CleanValue` | Sanitizes via `CleanValue` | Defense-in-depth cleaning on both storage and read. |
| `CleanHtmlInput` | Sanitizes via `CleanValue` | Returns value unchanged | Clean once before storage; serve stored HTML directly. |
| `CleanHtmlOutput` | Returns value unchanged | Sanitizes via `CleanValue` | Store raw input; sanitize on every read. |

Pass-through methods (`CleanHtmlInput.Get` and `CleanHtmlOutput.Set`) return the input unchanged and do not sanitize HTML.

## Nested collections and key order

`CleanValue` recursively cleans `[]any`, `map[string]any`, and `purifier.OrderedObject`:

- Use `purifier.OrderedObject` (`[]purifier.OrderedField`) when marshaling back to JSON in exact insertion order.
- With `IgnoreNonStrings = false` (default), numbers, `true` (`"1"`), `false` (`""`), and `nil` (`""`) convert to strings and are sanitized.
- With `WithIgnoreNonStrings(true)`, non-string scalar leaves pass through unchanged while string leaves are sanitized.
