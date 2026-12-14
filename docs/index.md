# laravel-go-purifier

Independent Go implementation of the behaviour of [`mews/purifier`](https://github.com/mewebstudio/Purifier) for sanitizing rich-text HTML in Laravel for Go.

| If you want to… | Read |
| --- | --- |
| Install the module and sanitize your first HTML fragment | [Getting started](getting-started.md) |
| Configure named profiles, directives, hooks and custom elements | [Profiles and directives](profiles-and-directives.md) |
| Register the package in Laravel for Go and use cast wrappers | [Laravel integration and casts](laravel-and-casts.md) |
| Copy tested end-to-end recipes for wikis, embeds and payloads | [Cookbook](cookbook.md) |
| Map PHP calls and account for deliberate differences | [Migrating from PHP](migrating-from-php.md) |
| Review trust boundaries, resource budgets and legacy encodings | [Security and limits](security.md) |
| Fix profile, hook, iframe, encoding or resource-limit errors | [Troubleshooting](troubleshooting.md) |

## Libraries used

- [`golang.org/x/net/html`](https://pkg.go.dev/golang.org/x/net/html) (BSD-3-Clause): WHATWG HTML5 fragment parsing and tokenization.
- [`golang.org/x/text`](https://pkg.go.dev/golang.org/x/text) (BSD-3-Clause): WHATWG encoding resolution for legacy `CleanBytes` round-trip encoding.
- [`go.laravel.com`](https://pkg.go.dev/go.laravel.com) (MIT, adapter package `laravelpurifier` only): Laravel for Go package registration and context service lookup.

Community package, not affiliated with Laravel.
