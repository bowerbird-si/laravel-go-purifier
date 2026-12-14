package laravelpurifier

import (
	"context"
	"errors"
	"fmt"
	"slices"

	laravel "go.laravel.com"

	"github.com/bowerbird-si/laravel-go-purifier"
)

// Service is the context-scoped equivalent of PHP's app("purifier") service.
type Service interface {
	// Purifier returns the configured sanitizer, like PHP's Purifier::getInstance.
	Purifier() *purifier.Purifier
	// HasProfile reports whether name exists in PHP's purifier settings.
	HasProfile(name string) bool
	// Clean sanitizes a UTF-8 string like PHP's Purifier::clean.
	Clean(input string, sel *purifier.PolicySelector) (string, error)
	// CleanValue sanitizes mixed values and nested collections like PHP's Purifier::clean.
	CleanValue(input any, sel *purifier.PolicySelector) (any, error)
	// CleanBytes sanitizes a PHP-style string in the configured byte encoding.
	CleanBytes(input []byte, sel *purifier.PolicySelector) ([]byte, error)
	// CleanWithHook accepts the equivalent of PHP's third argument to Purifier::clean.
	CleanWithHook(input any, sel *purifier.PolicySelector, hook func(*purifier.PolicyEditor) error) (any, error)
}

// Package is the Laravel for Go equivalent of PHP's PurifierServiceProvider.
// Its zero value installs the defaults, with any PURIFIER_* environment settings.
type Package struct {
	configure []func(cfg *Config)
}

var _ laravel.Package = (*Package)(nil)

// New constructs an equivalent of PHP's PurifierServiceProvider. Each callback
// runs in order after the PURIFIER_* environment settings are read.
//
//	laravelpurifier.New(func(cfg *laravelpurifier.Config) {
//		cfg.Purifier = cfg.Purifier.WithIgnoreNonStrings(true)
//	})
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Provides returns the service name advertised by PHP's PurifierServiceProvider::provides.
func (p *Package) Provides() []string {
	return []string{"purifier"}
}

// Register installs one validated purifier per app, like PHP's
// PurifierServiceProvider::register. Invalid settings prevent startup.
func (p *Package) Register(app *laravel.Registrar) error {
	if p == nil {
		return errors.New("laravelpurifier: nil package")
	}

	cfg := DefaultConfig()
	if err := cfg.readFrom(app.Env()); err != nil {
		return fmt.Errorf("laravelpurifier: %w", err)
	}
	for _, change := range p.configure {
		if change != nil {
			change(&cfg)
		}
	}
	snapshot := cfg.Clone()
	compiled, err := purifier.New(snapshot.Purifier)
	if err != nil {
		return fmt.Errorf("laravelpurifier: %w", err)
	}
	app.Services(&service{engine: compiled, config: snapshot})
	return nil
}

type engine = purifier.Purifier

type service struct {
	*engine
	config Config
}

func (s *service) Purifier() *purifier.Purifier { return s.engine }

func serviceFrom(ctx context.Context) *service {
	return laravel.ServicesOf[*service](ctx)
}

// From returns the application's sanitizer singleton, like PHP's
// Purifier::getInstance. Like [laravel.ServicesOf], it panics when the package
// is absent from the application context.
func From(ctx context.Context) *purifier.Purifier {
	return serviceFrom(ctx).Purifier()
}

// ServiceFrom resolves the application's purifier service, like PHP's
// app("purifier"). Its [Service.Purifier] returns the same pointer as [From].
func ServiceFrom(ctx context.Context) Service {
	return serviceFrom(ctx)
}

// ConfigFrom returns a cloned copy of PHP's purifier settings for the app.
func ConfigFrom(ctx context.Context) Config {
	return serviceFrom(ctx).config.Clone()
}

// HasProfile reports whether name exists in PHP's purifier settings.
func HasProfile(ctx context.Context, name string) bool {
	return From(ctx).HasProfile(name)
}

// Clean sanitizes a UTF-8 fragment like PHP's clean() helper and Purifier
// facade. Pass nil to use the application's default policy.
func Clean(ctx context.Context, input string, sel *purifier.PolicySelector) (string, error) {
	return From(ctx).Clean(input, sel)
}

// CleanValue handles scalars and nested collections like PHP's Purifier::clean.
func CleanValue(ctx context.Context, input any, sel *purifier.PolicySelector) (any, error) {
	return From(ctx).CleanValue(input, sel)
}

// CleanBytes sanitizes a PHP-style string in the app's configured encoding.
func CleanBytes(ctx context.Context, input []byte, sel *purifier.PolicySelector) ([]byte, error) {
	return From(ctx).CleanBytes(input, sel)
}

// CleanWithHook accepts the equivalent of PHP's third argument to Purifier::clean.
// Use [purifier.SelectDefault] to supply an explicit selector for the hook.
func CleanWithHook(ctx context.Context, input any, sel *purifier.PolicySelector, hook func(*purifier.PolicyEditor) error) (any, error) {
	return From(ctx).CleanWithHook(input, sel, hook)
}
