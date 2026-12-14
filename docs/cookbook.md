# Cookbook

Compiled recipes for wiki profiles, anchored iframe embeds, nested payloads, per-call hooks, custom elements and Laravel for Go casts.

Every recipe below is compiled and verified in [`laravelpurifier/cookbook_test.go`](../laravelpurifier/cookbook_test.go).

## 1. Configure a wiki profile with HTTPS-only links and prefixed IDs

**Goal:** Add a named `"wiki"` profile that permits article headings, code blocks and links, strips insecure `http://` links, deduplicates and prefixes IDs, and adds `noopener noreferrer nofollow` to external links.

```go
package example

import (
	"github.com/bowerbird-si/laravel-go-purifier"
)

func cleanWikiArticle(input string) (string, error) {
	cfg := purifier.DefaultConfig().WithProfile("wiki", purifier.DirectiveMap{
		"HTML.Allowed":       "h2[id],p[id],strong,code,pre,a[href|target|rel]",
		"URI.AllowedSchemes": []string{"https"},
		"Attr.EnableID":      true,
		"Attr.IDPrefix":      "doc-",
		"HTML.TargetBlank":   true,
		"HTML.Nofollow":      true,
	})
	p, err := purifier.New(cfg)
	if err != nil {
		return "", err
	}
	return p.Clean(input, purifier.SelectProfile("wiki"))
}
```

**How it works and pitfalls:** Duplicate IDs within a fragment keep only the first occurrence, and re-cleaning output never doubles the `doc-` prefix. Under an HTTPS-only `URI.AllowedSchemes` list, explicit `http://` links lose their `href` while keeping their link text.

## 2. Allow YouTube embeds or a custom anchored iframe host

**Goal:** Permit hosted video embeds with the built-in `"youtube"` profile or a custom anchored RE2 pattern in `URI.SafeIframeRegexp`, rejecting lookalike hostnames and unanchored regexes.

```go
package example

import (
	"errors"
	"fmt"

	"github.com/bowerbird-si/laravel-go-purifier"
)

func cleanEmbeds() error {
	p, err := purifier.New(purifier.DefaultConfig())
	if err != nil {
		return err
	}
	youtube := purifier.SelectProfile("youtube")

	valid := `<iframe src="https://www.youtube.com/embed/demo123"></iframe>`
	out, err := p.Clean(valid, youtube)
	if err != nil {
		return err
	}
	if out != valid {
		return fmt.Errorf("got %q, want %q", out, valid)
	}

	// Lookalike hostnames lose their src attribute.
	spoofed := `<iframe src="https://www.youtube.com.evil.example/embed/demo123"></iframe>`
	out, err = p.Clean(spoofed, youtube)
	if err != nil {
		return err
	}
	if out != "<iframe></iframe>" {
		return fmt.Errorf("got %q, want empty iframe", out)
	}

	// Unanchored patterns fail policy compilation explicitly.
	_, err = p.Clean("<iframe></iframe>", purifier.SelectInline(purifier.DirectiveMap{
		"HTML.SafeIframe":      true,
		"URI.SafeIframeRegexp": `player\.example\.test`,
	}))
	if !errors.Is(err, purifier.ErrInvalidIframePattern) {
		return fmt.Errorf("got %v, want ErrInvalidIframePattern", err)
	}

	// Anchored pattern allows only the matching embed prefix.
	custom := purifier.SelectInline(purifier.DirectiveMap{
		"HTML.SafeIframe":      true,
		"URI.SafeIframeRegexp": `^https://player\.example\.test/embed/`,
	})
	frame := `<iframe src="https://player.example.test/embed/clip"></iframe>`
	out, err = p.Clean(frame, custom)
	if err != nil {
		return err
	}
	if out != frame {
		return fmt.Errorf("got %q, want %q", out, frame)
	}
	return nil
}
```

**How it works and pitfalls:** Always anchor `URI.SafeIframeRegexp` with `^` or `\A` and match the exact host and path prefix. Dot segments (`..`) and percent-encoded path separators (`%2e`, `%2f`, `%5c`, `%25`) in iframe paths are rejected automatically.

## 3. Sanitize nested payloads while preserving non-string fields and key order

**Goal:** Clean structured JSON-like documents containing both HTML strings and non-string metadata (`int`, `bool`, `nil`), keeping object field order intact with `purifier.OrderedObject`.

```go
package example

import (
	"github.com/bowerbird-si/laravel-go-purifier"
)

func cleanStructuredPayload() (purifier.OrderedObject, error) {
	cfg := purifier.DefaultConfig().WithIgnoreNonStrings(true)
	p, err := purifier.New(cfg)
	if err != nil {
		return nil, err
	}

	payload := purifier.OrderedObject{
		{Key: "title", Value: "<strong>Field notes</strong><script>bad()</script>"},
		{Key: "revision", Value: 3},
		{Key: "published", Value: true},
		{Key: "tags", Value: []any{"<em>Go</em>", "<b>HTML</b>"}},
	}
	cleaned, err := p.CleanValue(payload, nil)
	if err != nil {
		return nil, err
	}
	return cleaned.(purifier.OrderedObject), nil
}
```

**How it works and pitfalls:** With `WithIgnoreNonStrings(true)`, `3` and `true` pass through unchanged and are not sanitized HTML. Keep `IgnoreNonStrings` off (`false`) if every scalar leaf must be converted to a cleaned HTML string.

## 4. Adjust directives for one scalar call with `CleanWithHook`

**Goal:** Temporarily adjust a policy for one scalar call without mutating the shared `*purifier.Purifier`.

```go
package example

import (
	"github.com/bowerbird-si/laravel-go-purifier"
)

func cleanWithPerCallHook(input string) (string, error) {
	cfg := purifier.DefaultConfig().WithFinalize(false)
	p, err := purifier.New(cfg)
	if err != nil {
		return "", err
	}
	cleaned, err := p.CleanWithHook(input, purifier.SelectDefault(), func(editor *purifier.PolicyEditor) error {
		return editor.Set("HTML.Allowed", "b,i")
	})
	if err != nil {
		return "", err
	}
	return cleaned.(string), nil
}
```

**How it works and pitfalls:** Hooks require three things: `WithFinalize(false)` to allow edits, a non-nil selector (such as `purifier.SelectDefault()`), and a scalar input (collections skip the hook). Subsequent calls on the same `*purifier.Purifier` keep the original compiled default policy.

## 5. Register custom elements and typed attributes

**Goal:** Permit a custom hyphenated callout element with validated attributes using `ConfigFromSettings`.

```go
package example

import (
	"github.com/bowerbird-si/laravel-go-purifier"
)

func cleanCustomCallout(input string) (string, error) {
	cfg, err := purifier.ConfigFromSettings(map[string]any{
		"settings": purifier.DirectiveMap{
			"custom_elements": []any{
				[]any{"note-callout", "Block", "Flow", "Common"},
			},
			"custom_attributes": []any{
				[]any{"note-callout", "tone", "Enum#info,warn", true},
				[]any{"*", "data-revision", "Integer"},
			},
			"default": purifier.DirectiveMap{
				"HTML.Allowed": "note-callout[tone|data-revision],p[data-revision],strong",
			},
		},
	})
	if err != nil {
		return "", err
	}
	p, err := purifier.New(cfg)
	if err != nil {
		return "", err
	}
	return p.Clean(input, nil)
}
```

**How it works and pitfalls:** Defining a custom element or attribute makes it eligible, but `HTML.Allowed` must still list it. Any `<note-callout>` missing its required `tone` attribute or carrying a value outside `Enum#info,warn` is dropped.

## 6. Wire `laravelpurifier` and `CleanHtml*` casts in a Laravel for Go route

**Goal:** Register `laravelpurifier.New(...)` with a named profile, validate profile names with `HasProfile`, handle `ErrResourceLimit` with HTTP 422, and apply `CleanHtmlInput` / `CleanHtmlOutput` casts.

```go
package example

import (
	"errors"
	"net/http"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-purifier"
	"github.com/bowerbird-si/laravel-go-purifier/laravelpurifier"
)

func blogOptions() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{
			laravelpurifier.New(func(cfg *laravelpurifier.Config) {
				cfg.Purifier = cfg.Purifier.WithProfile("notes", purifier.DirectiveMap{
					"HTML.Allowed": "p,strong,em",
				})
			}),
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/notes", func(r *web.Request) *web.Response {
					var body struct {
						Profile string `json:"profile"`
						HTML    string `json:"html"`
					}
					if err := r.JSONInto(&body); err != nil {
						return web.Fail(err)
					}
					var sel *purifier.PolicySelector
					if body.Profile != "" {
						if !laravelpurifier.HasProfile(r.Context(), body.Profile) {
							resp := web.Text("unknown profile")
							resp.Status = http.StatusUnprocessableEntity
							return resp
						}
						sel = purifier.SelectProfile(body.Profile)
					}
					onWrite := laravelpurifier.NewCleanHtmlInput(sel)
					cleaned, err := onWrite.SetContext(r.Context(), body.HTML)
					if err != nil {
						if errors.Is(err, purifier.ErrResourceLimit) || errors.Is(err, purifier.ErrUnstableFragment) {
							resp := web.Text(err.Error())
							resp.Status = http.StatusUnprocessableEntity
							return resp
						}
						return web.Fail(err)
					}
					return web.Text(cleaned.(string))
				})
			},
		},
	}
}
```

**How it works and pitfalls:** Checking `laravelpurifier.HasProfile(r.Context(), body.Profile)` before selecting a user-supplied profile prevents an unknown profile name from falling back to engine defaults. Always fail closed on `ErrResourceLimit` and `ErrUnstableFragment` with HTTP 422 rather than returning raw input.
