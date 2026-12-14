package laravelpurifier

import (
	"go.laravel.com/config"

	"github.com/bowerbird-si/laravel-go-purifier"
)

// Config holds PHP's purifier application settings for one Laravel app.
// Use [DefaultConfig] and the core configuration's With methods to customize it.
type Config struct {
	// Purifier holds PHP's purifier section, including named policies.
	Purifier *purifier.Config
}

// DefaultConfig returns the settings that PHP's PurifierServiceProvider loads
// by default.
func DefaultConfig() Config {
	return Config{Purifier: purifier.DefaultConfig()}
}

// Clone returns a snapshot of PHP's purifier settings that callers can
// customize independently of the registered service.
func (c Config) Clone() Config {
	return Config{Purifier: c.Purifier.Clone()}
}

// Validate checks that PHP's purifier settings are present and can be compiled.
func (c Config) Validate() error {
	_, err := purifier.New(c.Purifier)
	return err
}

func (c *Config) readFrom(env *config.Env) error {
	if encoding, ok := env.Lookup("PURIFIER_ENCODING"); ok {
		c.Purifier = c.Purifier.WithEncoding(encoding)
	}
	if _, ok := env.Lookup("PURIFIER_FINALIZE"); ok {
		c.Purifier = c.Purifier.WithFinalize(env.Bool("PURIFIER_FINALIZE", c.Purifier.Finalize()))
	}
	if _, ok := env.Lookup("PURIFIER_IGNORE_NON_STRINGS"); ok {
		c.Purifier = c.Purifier.WithIgnoreNonStrings(env.Bool("PURIFIER_IGNORE_NON_STRINGS", c.Purifier.IgnoreNonStrings()))
	}
	return env.Err()
}
