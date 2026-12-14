# Migrating from PHP

Map mews/purifier calls to laravel-go-purifier and account for differences in policy compilation, custom definitions and encodings.

## Side-by-side example

PHP (`mews/purifier`):

```php
use Mews\Purifier\Facades\Purifier;

$clean = Purifier::clean($input, 'wiki');
```

Go (`laravel-go-purifier`):

```go
import (
	"github.com/bowerbird-si/laravel-go-purifier"
	"github.com/bowerbird-si/laravel-go-purifier/laravelpurifier"
)

clean, err := laravelpurifier.Clean(ctx, input, purifier.SelectProfile("wiki"))
```

## Call mapping

| PHP (`mews/purifier`) | Go (`laravel-go-purifier`) |
| --- | --- |
| `Purifier::clean($html)` | `p.Clean(html, nil)` or `laravelpurifier.Clean(ctx, html, nil)` |
| `clean($html, 'wiki')` | `laravelpurifier.Clean(ctx, html, purifier.SelectProfile("wiki"))` |
| `Purifier::clean($array)` | `p.CleanValue(value, nil)` or `laravelpurifier.CleanValue(ctx, value, nil)` |
| `Purifier::clean($html, $config, $hook)` | `p.CleanWithHook(value, sel, hook)` or `laravelpurifier.CleanWithHook(ctx, value, sel, hook)` |
| `Purifier::getInstance()` | `p.DefaultPolicy()` or `laravelpurifier.From(ctx)` |
| `CleanHtml`, `CleanHtmlInput`, `CleanHtmlOutput` | `laravelpurifier.NewCleanHtml(sel)`, `NewCleanHtmlInput(sel)`, `NewCleanHtmlOutput(sel)` |
| `PurifierServiceProvider` and `app('purifier')` | `laravelpurifier.New(...)` in `laravel.Options.Packages`; resolve via `From(ctx)` or `ServiceFrom(ctx)` |
| `config/purifier.php` | `purifier.DefaultConfig().WithProfile(...)`, `purifier.ConfigFromSettings(settings)`, or `PURIFIER_*` env vars |

## Configuration merging and hooks

- `purifier.ConfigFromSettings` merges top-level keys (`encoding`, `finalize`, `ignoreNonStrings`), while supplying a `settings` object replaces all packaged profiles and custom definitions. Use `purifier.DefaultConfig().WithProfile("wiki", directives)` to add one profile without replacing `default`, `test` and `youtube`.
- Hooks in `CleanWithHook` run only for scalar inputs with a non-nil selector and can edit directives only when `Finalize` is `false`.
- `IgnoreNonStrings` preserves non-string leaves without sanitizing them. On a scalar call with a non-nil selector, the hook still runs before this bypass and any hook error propagates.
- `CleanHtmlInput.Get` and `CleanHtmlOutput.Set` return the original value unchanged without sanitizing.

## Policy and runtime differences

- **No config publish, Lumen boot, Composer discovery or disk cache:** Register `laravelpurifier.New()` explicitly in `laravel.Options.Packages`. Configure options with `PURIFIER_*` environment variables and configure callbacks. Legacy `cachePath`, `cacheFileMode`, `Cache.SerializerPath`, `Cache.SerializerPermissions` and `Core.Encoding` keys are accepted for migration and ignored at runtime; custom definition metadata (`id`, `rev`, optional `debug`) is validated and discarded.
- **Blocked embeds drop fallback text:** Prohibited `object`, `iframe` and `svg` elements are removed together with their fallback text so blocked embed content is not carried into surrounding HTML.
- **Strict HTTPS schemes and iframe boundaries:** HTTPS-only `URI.AllowedSchemes` lists strip explicit `http://` links (relative and network-path references are evaluated separately). The packaged `youtube` profile matches exact YouTube and Vimeo embed host and path prefixes, rejecting lookalike hostnames.
- **Restricted HTML, CSS and URI grammars:** Allowlists narrow eligible definitions rather than enabling arbitrary attributes, CSS functions, or URI schemes. Percent-encode non-ASCII URI components. `URI.SafeIframeRegexp` must be anchored (`^` or `\A`) and use Go RE2 syntax.
- **Custom elements and attributes:** Custom elements require lowercase ASCII names containing a hyphen, `Block`/`Inline` categories, `Flow`/`Inline` child models, and `Common` or `""`. Custom attributes use native `Text` (`CDATA`), `Integer`, `Bool`, or `Enum#...` validators in restricted scopes rather than PHP validator classes, and still require allowlisting in `HTML.Allowed`.
- **Legacy encodings via `CleanBytes`:** The string API (`Clean`) is always UTF-8. Use `CleanBytes` for configured legacy encodings; unrepresentable output returns `purifier.ErrUnrepresentableOutput` instead of emitting silent replacements.
- **Per-fragment IDs:** IDs are prefixed once and deduplicated per fragment, including on re-clean.

See [Profiles and directives](profiles-and-directives.md), [Security and limits](security.md), and [Troubleshooting](troubleshooting.md) for details.
