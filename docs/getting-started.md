# Getting started

Install laravel-go-purifier, sanitize a rich-text HTML fragment with the framework-free core package, and wire the adapter into Laravel for Go.

## Prerequisites

- Go 1.27 or newer
- `go.laravel.com` v0.3.0 when using the `laravelpurifier` adapter subpackage

## Installation

Add the module to your Go project:

```shellscript
go get github.com/bowerbird-si/laravel-go-purifier
```

Import the root package `github.com/bowerbird-si/laravel-go-purifier` (`purifier`) when you want HTML body sanitization without a web framework. Import `github.com/bowerbird-si/laravel-go-purifier/laravelpurifier` to register the service inside a Laravel for Go application.

## Clean your first HTML fragment

Construct a `*purifier.Purifier` from `purifier.DefaultConfig()` and call `Clean`. The curated `"default"` profile permits basic formatting tags and strips scripts, event handlers and disallowed elements:

```go
package main

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-purifier"
)

func main() {
	p, err := purifier.New(purifier.DefaultConfig())
	if err != nil {
		log.Fatal(err)
	}
	out, err := p.Clean("<strong>Field notes</strong><script>alert(1)</script>", nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(out)
	// Output: <p><strong>Field notes</strong></p>
}
```

Pass `nil` as the second argument to use the compiled `"default"` profile. Passing `purifier.SelectProfile("youtube")` or `purifier.SelectInline(directives)` selects another policy for that call without mutating the shared `*purifier.Purifier`.

## Register in Laravel for Go

Add `laravelpurifier.New()` to `laravel.Options.Packages` so the application compiles all configured profiles once at startup and exposes them to route handlers through the request context:

```go
package main

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-purifier/laravelpurifier"
)

func appOptions() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{laravelpurifier.New()},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/notes", func(r *web.Request) *web.Response {
					var body struct {
						HTML string `json:"html"`
					}
					if err := r.JSONInto(&body); err != nil {
						return web.Fail(err)
					}
					clean, err := laravelpurifier.Clean(r.Context(), body.HTML, nil)
					if err != nil {
						return web.Fail(err)
					}
					return web.Text(clean)
				})
			},
		},
	}
}
```

The standalone example lives in [`example_test.go`](../example_test.go) and the route example lives in [`laravelpurifier/example_test.go`](../laravelpurifier/example_test.go); CI compiles both.

## Next

- Configure custom profiles, directives and hooks in [Profiles and directives](profiles-and-directives.md).
- Wire environment variables and `CleanHtml*` casts in [Laravel integration and casts](laravel-and-casts.md).
- Review output context rules and resource limits in [Security and limits](security.md).
