package laravelpurifier_test

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-purifier"
	"github.com/bowerbird-si/laravel-go-purifier/laravelpurifier"
)

func TestDefaultRegistration(t *testing.T) {
	pkg := &laravelpurifier.Package{}
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}})
	ctx := app.Context()

	cfg := laravelpurifier.ConfigFrom(ctx)
	if cfg.Purifier.Encoding() != "UTF-8" || !cfg.Purifier.Finalize() || cfg.Purifier.IgnoreNonStrings() {
		t.Fatal("unexpected default settings")
	}
	assertValue(t, pkg.Provides(), []string{"purifier"})
	service := laravelpurifier.ServiceFrom(ctx)
	if p := laravelpurifier.From(ctx); p == nil || p != service.Purifier() || service != laravelpurifier.ServiceFrom(ctx) {
		t.Fatal("purifier and service must resolve to their app singletons")
	}
	for _, name := range []string{"default", "test", "youtube"} {
		if !laravelpurifier.HasProfile(ctx, name) || !service.HasProfile(name) {
			t.Errorf("missing default profile %q", name)
		}
	}
	for _, name := range []string{"", "Default", "unknown"} {
		if laravelpurifier.HasProfile(ctx, name) || service.HasProfile(name) {
			t.Errorf("unexpected profile %q", name)
		}
	}
}

func TestEnvironmentAndConfigure(t *testing.T) {
	env := laraveltest.Env(map[string]string{
		"PURIFIER_ENCODING":           "Windows-1252",
		"PURIFIER_FINALIZE":           "off",
		"PURIFIER_IGNORE_NON_STRINGS": "yes",
	})
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{laravelpurifier.New()}}, env)
	ctx := app.Context()
	c := laravelpurifier.ConfigFrom(ctx).Purifier
	if c.Encoding() != "Windows-1252" || c.Finalize() || !c.IgnoreNonStrings() {
		t.Fatal("environment settings were not loaded")
	}

	svc := laravelpurifier.ServiceFrom(ctx)
	input := []byte("<p>caf\xe9</p>")
	got, err := svc.CleanBytes(input, nil)
	if err != nil || !bytes.Equal(got, input) {
		t.Fatalf("Windows-1252 round trip: %q, %v", got, err)
	}
	out, err := svc.CleanValue(23, nil)
	if err != nil || out != 23 {
		t.Fatalf("ignoreNonStrings: %#v, %v", out, err)
	}
	out, err = svc.CleanWithHook("<b>Oak</b>", purifier.SelectDefault(), func(e *purifier.PolicyEditor) error {
		return e.Set("HTML.Allowed", "i")
	})
	if err != nil || out != "Oak" {
		t.Fatalf("disabled finalization: %#v, %v", out, err)
	}

	pkg := laravelpurifier.New(func(cfg *laravelpurifier.Config) {
		cfg.Purifier = cfg.Purifier.WithEncoding("UTF-8").WithFinalize(true).WithIgnoreNonStrings(false)
	}, nil, func(cfg *laravelpurifier.Config) {
		cfg.Purifier = cfg.Purifier.WithProfile("wiki", purifier.DirectiveMap{"HTML.Allowed": "h2"})
	})
	other := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}}, env)
	overrides := laravelpurifier.ConfigFrom(other.Context()).Purifier
	if overrides.Encoding() != "UTF-8" || !overrides.Finalize() || overrides.IgnoreNonStrings() {
		t.Fatal("configure callbacks did not override environment settings")
	}
	if !laravelpurifier.HasProfile(other.Context(), "wiki") || laravelpurifier.HasProfile(ctx, "wiki") {
		t.Fatal("custom profile must belong to its own app")
	}
}

func TestConfigFromIsolation(t *testing.T) {
	var configuring *laravelpurifier.Config
	pkg := laravelpurifier.New(func(cfg *laravelpurifier.Config) {
		configuring = cfg
		cfg.Purifier = cfg.Purifier.WithProfile("wiki", purifier.DirectiveMap{"HTML.Allowed": "h2"})
	})
	opts := laravel.Options{Packages: []laravel.Package{pkg}}
	first := laraveltest.New(t, opts)
	second := laraveltest.New(t, opts)
	ctx := second.Context()
	cfg := laravelpurifier.ConfigFrom(ctx)
	again := laravelpurifier.ConfigFrom(ctx)
	if cfg.Purifier == again.Purifier || cfg.Purifier == configuring.Purifier {
		t.Fatal("ConfigFrom must return a fresh core config")
	}
	cfg.Purifier = cfg.Purifier.WithEncoding("UTF-16")
	configuring.Purifier = nil
	if err := cfg.Validate(); !errors.Is(err, purifier.ErrUnsupportedEncoding) {
		t.Errorf("invalid clone should fail validation, got %v", err)
	}
	if err := laravelpurifier.ConfigFrom(ctx).Validate(); err != nil {
		t.Fatalf("service settings were altered: %v", err)
	}

	if laravelpurifier.From(first.Context()) == laravelpurifier.From(ctx) {
		t.Fatal("each application must build its own purifier")
	}
	got, err := laravelpurifier.Clean(ctx, "<h2>Draft</h2><u>note</u>", purifier.SelectProfile("wiki"))
	if err != nil || got != "<h2>Draft</h2>note" {
		t.Fatalf("configured profile changed: %q, %v", got, err)
	}
}

func TestInvalidConfigFailsStartup(t *testing.T) {
	if err := (laravelpurifier.Config{}).Validate(); !errors.Is(err, purifier.ErrMissingConfig) {
		t.Errorf("nil purifier config: %v", err)
	}
	if err := (*laravelpurifier.Package)(nil).Register(nil); err == nil {
		t.Error("nil package Register must return an error")
	}
	for _, tc := range []struct {
		name string
		pkg  *laravelpurifier.Package
		env  map[string]string
		want error
		text string
	}{
		{name: "nil package", text: "Options.Packages[0] is nil"},
		{
			name: "nil purifier",
			pkg:  laravelpurifier.New(func(cfg *laravelpurifier.Config) { cfg.Purifier = nil }),
			want: purifier.ErrMissingConfig,
		},
		{
			name: "invalid encoding",
			pkg:  laravelpurifier.New(),
			env:  map[string]string{"PURIFIER_ENCODING": "UTF-16"},
			want: purifier.ErrUnsupportedEncoding,
		},
		{
			name: "invalid finalize",
			pkg:  laravelpurifier.New(),
			env:  map[string]string{"PURIFIER_FINALIZE": "perhaps"},
			text: "PURIFIER_FINALIZE",
		},
		{
			name: "invalid ignore non-strings",
			pkg:  laravelpurifier.New(),
			env:  map[string]string{"PURIFIER_IGNORE_NON_STRINGS": "perhaps"},
			text: "PURIFIER_IGNORE_NON_STRINGS",
		},
		{
			name: "invalid profile",
			pkg: laravelpurifier.New(func(cfg *laravelpurifier.Config) {
				cfg.Purifier = cfg.Purifier.WithProfile("bad", purifier.DirectiveMap{"HTML.Allowed": true})
			}),
			want: purifier.ErrInvalidSetting,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := laravel.New(laravel.Options{
				Packages: []laravel.Package{tc.pkg},
				Env:      config.NewEnv(tc.env),
			})
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) ||
				(tc.text != "" && !strings.Contains(err.Error(), tc.text)) {
				t.Fatalf("startup error = %v, want %v %q", err, tc.want, tc.text)
			}
		})
	}
}

func TestRouteCleaning(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{laravelpurifier.New()},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/clean", cleanRoute)
			},
		},
	})
	app.PostJSON("/api/clean", map[string]string{"html": "<p>Oak<script>bad()</script></p>"}).
		AssertOK().AssertSee("<p>Oak</p>")
	app.PostJSON("/api/clean", map[string]string{"html": strings.Repeat("x", 1024*1024+1)}).
		AssertStatus(http.StatusRequestEntityTooLarge)
}

func TestFromRequiresRegistration(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{})
	defer func() {
		if recover() == nil {
			t.Error("From did not panic for an app without the purifier package")
		}
	}()
	laravelpurifier.From(app.Context())
}

func TestCastNilPolicyUsesConfiguredDefault(t *testing.T) {
	t.Parallel()

	app := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laravelpurifier.New(func(cfg *laravelpurifier.Config) {
				cfg.Purifier = cfg.Purifier.WithProfile("default", purifier.DirectiveMap{
					"HTML.Allowed": "b",
				})
			}),
		},
	})
	ctx := app.Context()
	svc := laravelpurifier.From(ctx)
	raw := "<h2>Draft</h2><b>Oak</b>"
	want := "Draft<b>Oak</b>"

	both := laravelpurifier.NewCleanHtml(nil)
	if got, err := both.Get(svc, raw); err != nil || got != want {
		t.Fatalf("CleanHtml(nil).Get = %q (%v), want %q", got, err, want)
	}
	if got, err := both.Set(svc, raw); err != nil || got != want {
		t.Fatalf("CleanHtml(nil).Set = %q (%v), want %q", got, err, want)
	}
	if got, err := both.GetContext(ctx, raw); err != nil || got != want {
		t.Fatalf("CleanHtml(nil).GetContext = %q (%v), want %q", got, err, want)
	}
	if got, err := both.SetContext(ctx, raw); err != nil || got != want {
		t.Fatalf("CleanHtml(nil).SetContext = %q (%v), want %q", got, err, want)
	}

	inputCast := laravelpurifier.NewCleanHtmlInput(nil)
	if got := inputCast.Get(raw); got != raw {
		t.Fatalf("CleanHtmlInput(nil).Get = %q, want %q", got, raw)
	}
	if got, err := inputCast.Set(svc, raw); err != nil || got != want {
		t.Fatalf("CleanHtmlInput(nil).Set = %q (%v), want %q", got, err, want)
	}
	if got, err := inputCast.SetContext(ctx, raw); err != nil || got != want {
		t.Fatalf("CleanHtmlInput(nil).SetContext = %q (%v), want %q", got, err, want)
	}

	outputCast := laravelpurifier.NewCleanHtmlOutput(nil)
	if got := outputCast.Set(raw); got != raw {
		t.Fatalf("CleanHtmlOutput(nil).Set = %q, want %q", got, raw)
	}
	if got, err := outputCast.Get(svc, raw); err != nil || got != want {
		t.Fatalf("CleanHtmlOutput(nil).Get = %q (%v), want %q", got, err, want)
	}
	if got, err := outputCast.GetContext(ctx, raw); err != nil || got != want {
		t.Fatalf("CleanHtmlOutput(nil).GetContext = %q (%v), want %q", got, err, want)
	}
}

func cleanRoute(r *web.Request) *web.Response {
	var body struct {
		HTML string `json:"html"`
	}
	if err := r.JSONInto(&body); err != nil {
		return web.Fail(err)
	}
	cleaned, err := laravelpurifier.Clean(r.Context(), body.HTML, nil)
	if errors.Is(err, purifier.ErrResourceLimit) {
		response := web.Text(err.Error())
		response.Status = http.StatusRequestEntityTooLarge
		return response
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.Text(cleaned)
}
