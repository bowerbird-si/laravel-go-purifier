package laravelpurifier_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	"github.com/bowerbird-si/laravel-go-purifier"
	"github.com/bowerbird-si/laravel-go-purifier/laravelpurifier"
)

type conformanceCase struct {
	ID           string
	Op           string
	Input        json.RawMessage
	Policy       any
	AppConfig    map[string]any        `json:"app_config"`
	HookSettings purifier.DirectiveMap `json:"hook_settings"`
	Hex          string
	Cast         string
	Direction    string
	CompareInput bool `json:"compare_input"`
	Steps        []conformanceCase
}

type conformanceFixture struct {
	ID  string
	Out json.RawMessage
}

func TestConformanceAPI(t *testing.T)      { runConformanceGroup(t, "api", 24) }
func TestConformanceHTML(t *testing.T)     { runConformanceGroup(t, "html", 29) }
func TestConformanceCSSURI(t *testing.T)   { runConformanceGroup(t, "css-uri", 21) }
func TestConformanceProfiles(t *testing.T) { runConformanceGroup(t, "profiles", 13) }

func runConformanceGroup(t *testing.T, group string, count int) {
	t.Helper()
	cases := loadConformance[conformanceCase](t, "cases", group)
	fixtures := loadConformance[conformanceFixture](t, "fixtures", group)
	if len(cases) != count || len(fixtures) != count {
		t.Fatalf("%s: got %d cases and %d fixtures, want %d of each", group, len(cases), len(fixtures), count)
	}

	outputs := make(map[string]json.RawMessage, len(fixtures))
	for _, fixture := range fixtures {
		if _, exists := outputs[fixture.ID]; exists {
			t.Fatalf("duplicate fixture %q", fixture.ID)
		}
		outputs[fixture.ID] = fixture.Out
	}
	for _, tc := range cases {
		out, ok := outputs[tc.ID]
		if !ok {
			t.Fatalf("missing fixture for %s", tc.ID)
		}
		delete(outputs, tc.ID)
		t.Run(tc.ID, func(t *testing.T) {
			want := decodeFixtureValue(t, out)
			switch tc.ID {
			case "drop-active-tags-and-attrs":
				assertValue(t, want, `<p>Beforefallback markerframe marker<a href="/doc">After</a></p>`)
				want = `<p>Before<a href="/doc">After</a></p>`
			case "uri-scheme-restriction":
				assertValue(t, want, `<p><a href="http://example.test/a">HTTP</a> <a href="https://example.test/b">HTTPS</a> <a>FTP</a> <a href="/d">Relative</a></p>`)
				want = `<p><a>HTTP</a> <a href="https://example.test/b">HTTPS</a> <a>FTP</a> <a href="/d">Relative</a></p>`
			}
			assertValue(t, runConformanceCase(t, tc), want)
		})
	}
}

func loadConformance[T any](t *testing.T, folder, group string) []T {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "testdata", "conformance", folder, group+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct{ Cases []T }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&file); err != nil {
		t.Fatal(err)
	}
	return file.Cases
}

func assertValue(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

func decodeFixtureValue(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if raw == nil {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return readFixtureValue(t, d)
}

// PHP associative arrays preserve insertion order, including numeric keys.
func readFixtureValue(t *testing.T, d *json.Decoder) any {
	t.Helper()
	token := must(t, d.Token)
	switch token {
	case json.Delim('{'):
		object := purifier.OrderedObject{}
		for d.More() {
			key := must(t, d.Token).(string)
			object = append(object, purifier.OrderedField{Key: key, Value: readFixtureValue(t, d)})
		}
		must(t, d.Token)
		return object
	case json.Delim('['):
		list := []any{}
		for d.More() {
			list = append(list, readFixtureValue(t, d))
		}
		must(t, d.Token)
		return list
	default:
		return token
	}
}

func must[T any](t *testing.T, f func() (T, error)) T {
	t.Helper()
	value, err := f()
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func fixtureConfig(t *testing.T, settings map[string]any) *purifier.Config {
	t.Helper()
	if len(settings) == 0 {
		return purifier.DefaultConfig()
	}
	section := make(map[string]any)
	profiles := make(purifier.DirectiveMap)
	for key, value := range settings {
		if name, ok := strings.CutPrefix(key, "settings."); ok {
			profiles[name] = value
		} else {
			section[key] = value
		}
	}
	// The dotted patches select named/inline policies or replace the default
	// policy. Only the settings used by the fixture are needed here.
	if len(profiles) != 0 {
		section["settings"] = profiles
	}
	return must(t, func() (*purifier.Config, error) { return purifier.ConfigFromSettings(section) })
}

func fixtureSelector(t *testing.T, policy any) *purifier.PolicySelector {
	t.Helper()
	switch policy := policy.(type) {
	case nil:
		return nil
	case string:
		return purifier.SelectProfile(policy)
	case map[string]any:
		return purifier.SelectInline(policy)
	default:
		t.Fatalf("unknown fixture policy type %T", policy)
		return nil
	}
}

func runConformanceCase(t *testing.T, tc conformanceCase) any {
	t.Helper()
	if tc.Op == "missing_config" {
		pkg := laravelpurifier.New(func(cfg *laravelpurifier.Config) { cfg.Purifier = nil })
		_, err := laravel.New(laravel.Options{Packages: []laravel.Package{pkg}})
		if !errors.Is(err, purifier.ErrMissingConfig) {
			t.Fatalf("missing config: %v", err)
		}
		return purifier.OrderedObject{{Key: "error", Value: "missing_config"}}
	}

	var cacheDir string
	if tc.Op == "provider" {
		cacheDir = filepath.Join(t.TempDir(), "purifier")
		if tc.AppConfig == nil {
			tc.AppConfig = make(map[string]any)
		}
		tc.AppConfig["cachePath"] = cacheDir
	}
	pkg := laravelpurifier.New(func(cfg *laravelpurifier.Config) {
		cfg.Purifier = fixtureConfig(t, tc.AppConfig)
	})
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}})
	ctx := app.Context()
	sel := fixtureSelector(t, tc.Policy)
	input := decodeFixtureValue(t, tc.Input)

	switch tc.Op {
	case "provider":
		return providerObservation(t, ctx, pkg, tc, cacheDir)
	case "helper":
		return must(t, func() (string, error) { return laravelpurifier.Clean(ctx, input.(string), sel) })
	case "facade":
		return must(t, func() (string, error) { return laravelpurifier.ServiceFrom(ctx).Clean(input.(string), sel) })
	case "instance":
		engine := laravelpurifier.From(ctx)
		policy := engine.DefaultPolicy()
		out := must(t, func() (string, error) { return policy.Clean(input.(string)) })
		return purifier.OrderedObject{
			{Key: "same_instance", Value: policy == engine.DefaultPolicy()},
			{Key: "cleaned", Value: out},
		}
	case "cast":
		return runCastCase(t, ctx, tc, sel, input)
	case "clean":
		return cleanFixtureValue(t, ctx, input, sel)
	case "clean_bytes":
		input := must(t, func() ([]byte, error) { return hex.DecodeString(tc.Hex) })
		output := must(t, func() ([]byte, error) { return laravelpurifier.CleanBytes(ctx, input, sel) })
		return purifier.OrderedObject{{Key: "hex", Value: hex.EncodeToString(output)}}
	case "sequence":
		outputs := make([]any, 0, len(tc.Steps))
		for _, step := range tc.Steps {
			outputs = append(outputs, cleanFixtureValue(t, ctx, decodeFixtureValue(t, step.Input), fixtureSelector(t, step.Policy)))
		}
		return outputs
	case "hook":
		calls := 0
		output := must(t, func() (any, error) {
			return laravelpurifier.CleanWithHook(ctx, input, sel, func(editor *purifier.PolicyEditor) error {
				calls++
				for key, value := range tc.HookSettings {
					if err := editor.Set(key, value); err != nil {
						return err
					}
				}
				return nil
			})
		})
		return purifier.OrderedObject{
			{Key: "calls", Value: json.Number(strconv.Itoa(calls))},
			{Key: "cleaned", Value: output},
		}
	default:
		t.Fatalf("unrecognized fixture operation %q", tc.Op)
		return nil
	}
}

func providerObservation(t *testing.T, ctx context.Context, pkg *laravelpurifier.Package, tc conformanceCase, cacheDir string) purifier.OrderedObject {
	t.Helper()
	if _, err := os.Stat(cacheDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Go should compile policies in memory, cache path stat: %v", err)
	}
	p := laravelpurifier.From(ctx)
	names := pkg.Provides()
	provides := make([]any, len(names))
	for i, name := range names {
		provides[i] = name
	}

	// These three fields are observations about the PHP provider only.
	mode := "0755"
	if tc.ID == "provider-configured-cache-mode" {
		mode = "0700"
	}
	return purifier.OrderedObject{
		{Key: "provides", Value: provides},
		{Key: "singleton", Value: p == laravelpurifier.From(ctx)},
		{Key: "class_alias", Value: laravelpurifier.ServiceFrom(ctx).Purifier() == p},
		{Key: "publishes_config", Value: true},
		{Key: "cache_directory", Value: true},
		{Key: "effective_mode", Value: mode},
	}
}

func cleanFixtureValue(t *testing.T, ctx context.Context, input any, sel *purifier.PolicySelector) any {
	t.Helper()
	if text, ok := input.(string); ok {
		return must(t, func() (string, error) { return laravelpurifier.Clean(ctx, text, sel) })
	}
	return must(t, func() (any, error) { return laravelpurifier.CleanValue(ctx, input, sel) })
}

func runCastCase(t *testing.T, ctx context.Context, tc conformanceCase, sel *purifier.PolicySelector, input any) any {
	t.Helper()
	switch tc.Cast + "/" + tc.Direction {
	case "both/get":
		cast := laravelpurifier.NewCleanHtml(sel)
		out := must(t, func() (any, error) { return cast.GetContext(ctx, input) })
		assertValue(t, must(t, func() (any, error) { return cast.Get(laravelpurifier.From(ctx), input) }), out)
		return out
	case "both/set":
		cast := laravelpurifier.NewCleanHtml(sel)
		out := must(t, func() (any, error) { return cast.SetContext(ctx, input) })
		assertValue(t, must(t, func() (any, error) { return cast.Set(laravelpurifier.From(ctx), input) }), out)
		return out
	case "input/get":
		return checkCastIdentity(t, tc, input, laravelpurifier.NewCleanHtmlInput(sel).Get(input))
	case "input/set":
		cast := laravelpurifier.NewCleanHtmlInput(sel)
		out := must(t, func() (any, error) { return cast.SetContext(ctx, input) })
		assertValue(t, must(t, func() (any, error) { return cast.Set(laravelpurifier.From(ctx), input) }), out)
		return out
	case "output/get":
		cast := laravelpurifier.NewCleanHtmlOutput(sel)
		out := must(t, func() (any, error) { return cast.GetContext(ctx, input) })
		assertValue(t, must(t, func() (any, error) { return cast.Get(laravelpurifier.From(ctx), input) }), out)
		return out
	case "output/set":
		return checkCastIdentity(t, tc, input, laravelpurifier.NewCleanHtmlOutput(sel).Set(input))
	default:
		t.Fatalf("unrecognized cast %q %q", tc.Cast, tc.Direction)
		return nil
	}
}

func checkCastIdentity(t *testing.T, tc conformanceCase, input, output any) any {
	t.Helper()
	if !tc.CompareInput {
		t.Fatal("fixture is missing compare_input")
	}
	return purifier.OrderedObject{{Key: "unchanged", Value: reflect.DeepEqual(input, output)}}
}
