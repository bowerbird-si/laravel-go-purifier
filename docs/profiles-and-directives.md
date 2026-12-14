# Profiles and directives

Configure named profiles, inline policies, supported HTML/CSS/URI directives, per-call policy hooks and custom elements or attributes.

## Packaged profiles

`purifier.DefaultConfig()` compiles three named profiles with `Encoding = "UTF-8"`, `Finalize = true`, and `IgnoreNonStrings = false`:

| Profile | Key directives |
| --- | --- |
| `"default"` | `HTML.Doctype = "HTML 4.01 Transitional"`, `HTML.Allowed = "div,b,strong,i,em,u,a[href\|title],ul,ol,li,p[style],br,span[style],img[src\|alt\|width\|height]"`, 10 typography and color `CSS.AllowedProperties`, `AutoFormat.AutoParagraph = true`, `AutoFormat.RemoveEmpty = true`. |
| `"test"` | `Attr.EnableID = true` against engine defaults. |
| `"youtube"` | `HTML.SafeIframe = true` and `URI.SafeIframeRegexp` matching exact `www.youtube.com/embed/` and `player.vimeo.com/video/` prefixes. |

## Selecting a policy (`PolicySelector`)

Call `p.HasProfile(name)` (or `laravelpurifier.HasProfile(ctx, name)`) to check whether a profile is configured before selecting it. The lookup is case-sensitive and returns `false` for an empty string or any unconfigured name.

| Selector | Effective policy |
| --- | --- |
| `nil` or `purifier.SelectDefault()` | Compiled `"default"` profile (or engine defaults if `"default"` was removed via `ConfigFromSettings`). |
| `purifier.SelectProfile(name)` | Named profile if present in `Config`; **engine defaults** if `name` is unknown; `"default"` if `name` is empty. |
| `purifier.SelectInline(directives)` | Compiles `directives` against engine defaults for this call only; selects `"default"` if `directives` is empty. |

Call `purifier.CompilePolicy(directives)` directly when you want a standalone reusable `*purifier.Policy` compiled against engine defaults without creating a full `*purifier.Purifier`.

## Building configuration: builders vs `ConfigFromSettings`

Use builder methods on `purifier.DefaultConfig()` when adjusting options without dropping the packaged profiles. Each builder clones the configuration so existing snapshots stay immutable:

- `cfg.WithProfile(name, directives)` inserts or replaces one named profile.
- `cfg.WithEncoding("Shift_JIS")` sets the WHATWG encoding label used by `CleanBytes`.
- `cfg.WithFinalize(false)` allows per-call edits inside `CleanWithHook`.
- `cfg.WithIgnoreNonStrings(true)` keeps numbers, booleans and `nil` unchanged in `CleanValue`.

Use `purifier.ConfigFromSettings(settings)` to load a PHP-shaped `purifier` configuration map (`encoding`, `finalize`, `ignoreNonStrings`, optional ignored `cachePath`/`cacheFileMode`, and `settings`). Supplying `settings` replaces all packaged profiles and custom definitions, so declare `"default"` inside `settings` if you want to retain a curated default profile.

## Supported directives

Every directive key is validated at compile time; unknown keys or mistyped values return `*purifier.SettingError` (matching `errors.Is(err, purifier.ErrInvalidSetting)`):

| Directive | Accepted values | Behavior |
| --- | --- | --- |
| `HTML.Allowed` | Comma-separated tags with optional `tag[attr1\|attr2]` | Sets both allowed elements and scoped attributes. |
| `HTML.AllowedElements` | String list, `[]string`, `[]any`, or `map[string]bool` | Overrides allowed lowercase tag names. |
| `HTML.AllowedAttributes` | String list, `[]string`, `[]any`, or `map[string]bool` | Overrides allowed attributes (`tag.attr`, `*.attr`, or bare `attr`). |
| `HTML.Doctype` | `"HTML 4.01 Strict"`, `"HTML 4.01 Transitional"`, `"XHTML 1.0 Strict"`, `"XHTML 1.1"`, `"XHTML 1.0 Transitional"`, `"HTML5"` | Controls strict mode and void element serialization (`>` vs ` />`). |
| `HTML.SafeIframe` | `bool` | Permits `<iframe>` elements; `src` is retained only when `URI.SafeIframeRegexp` matches (a rejected or missing `src` leaves a source-less `<iframe>` element, retaining other allowed attributes such as `width` or `height`). |
| `URI.SafeIframeRegexp` | Anchored Go RE2 regex string (optional `%...%` delimiters) or `nil` | Must start with `^` or `\A`, max 4,096 bytes. |
| `URI.AllowedSchemes` | Subset of `http`, `https`, `mailto`, `ftp`, `nntp`, `news`, `tel` | Restricts explicit URI schemes; unknown schemes are rejected. |
| `CSS.AllowedProperties` | String list, `[]string`, `[]any`, or `map[string]bool` | Restricts allowed inline CSS properties within the package's CSS grammar. |
| `AutoFormat.AutoParagraph` | `bool` | Wraps top-level text and inline runs in `<p>...</p>`. |
| `AutoFormat.RemoveEmpty` | `bool` | Drops empty formatting elements. |
| `Attr.AllowedFrameTargets` | String list, `[]string`, `[]any`, or `map[string]bool` | Restricts built-in anchor `target` validation when no custom `a.target` definition overrides it. Note: `DefaultConfig()` includes a packaged `a.target` enum (`_blank`, `_self`, `_parent`, `_top`) that takes precedence over `Attr.AllowedFrameTargets`; replace `settings` via `ConfigFromSettings` (for example with `"custom_attributes": []`) to use `Attr.AllowedFrameTargets` alone. |
| `Attr.EnableID` | `bool` | Permits `id` attributes, deduplicated per fragment. |
| `Attr.IDPrefix` | Valid HTML ID prefix string | Prefixes allowed `id` values once (idempotent on re-clean). |
| `HTML.TargetBlank` | `bool` | Adds `target="_blank"` (with `rel="noreferrer noopener"`) to external links. |
| `HTML.Nofollow` | `bool` | Adds `nofollow` to external links. |
| `Core.Encoding`, `Cache.SerializerPath`, `Cache.SerializerPermissions` | Accepted for migration | Ignored at runtime (definitions compile in memory). |

## Per-call hooks (`CleanWithHook`)

`p.CleanWithHook(value, sel, hook)` passes a `*purifier.PolicyEditor` (`editor.Directives()`, `editor.IsFinalized()`, `editor.Set(key, val)`) for one call without mutating the shared `*purifier.Purifier`:

- Hooks run **only** for scalar inputs when `sel != nil` and `hook != nil`. Passing `nil` as `sel` or passing a slice, map or `OrderedObject` skips the hook and delegates to `CleanValue`.
- `editor.Set(...)` returns `purifier.ErrFinalizedPolicy` unless `WithFinalize(false)` was configured.
- When `IgnoreNonStrings` is `true`, the hook still runs before bypassing non-string scalars, so an error returned by the hook still aborts the call.

## Custom elements and attributes

Register custom elements and attributes under `settings.custom_elements`, `settings.custom_attributes`, or `settings.custom_definition` in `purifier.ConfigFromSettings`:

- **Custom elements:** `[name, category, children, common, optionalAttrsMap]`. `name` must be lowercase ASCII containing a hyphen (for example `"note-callout"`). `category` is `"Block"` or `"Inline"`, `children` is `"Flow"` or `"Inline"`, and `common` is `"Common"` or `""`.
- **Custom attributes:** `[scope, attr, constraint, optionalRequiredBool]`. Constraints are `"Text"` (or `"CDATA"`), `"Integer"`, `"Bool"`, or `"Enum#a,b,c"`.
- **Guardrails:** Event attributes (`on*`) are rejected. Extensions are limited to `data-*`, `aria-*`, inert application-defined attributes on registered custom elements (blocking `href`, `src`, `srcdoc`, `style`, `id`, `name`, `class`, `rel`, `target`, `is`, `slot`, etc.), or an `Enum#...` constraint for `a.target`.
- **Allowlist requirement:** When an active profile sets an explicit allowlist (`HTML.Allowed`, `HTML.AllowedElements`, or `HTML.AllowedAttributes`), custom elements and attributes must also be listed there. Under engine defaults (no element or attribute allowlist), registered custom definitions are eligible directly.
