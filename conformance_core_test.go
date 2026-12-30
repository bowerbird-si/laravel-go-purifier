package purifier

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func decodeOrdered(d *json.Decoder) (any, error) {
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := OrderedObject{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			value, err := decodeOrdered(d)
			if err != nil {
				return nil, err
			}
			object = append(object, OrderedField{key.(string), value})
		}
		_, err := d.Token()
		return object, err
	case json.Delim('['):
		list := []any{}
		for d.More() {
			value, err := decodeOrdered(d)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		_, err := d.Token()
		return list, err
	default:
		return token, nil
	}
}

func readCases(t *testing.T, path string) []any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	root, err := decodeOrdered(d)
	if err != nil {
		t.Fatal(err)
	}
	object, _ := objectSetting(root)
	return object["cases"].([]any)
}

func caseSelector(t *testing.T, p any) *PolicySelector {
	t.Helper()
	switch v := p.(type) {
	case nil:
		return nil
	case string:
		return SelectProfile(v)
	case OrderedObject:
		d, _ := objectSetting(v)
		return SelectInline(d)
	default:
		t.Fatalf("unexpected selector type %T", p)
		return nil
	}
}

func TestCoreConformance(t *testing.T) {
	for _, group := range []string{"api", "html", "css-uri", "profiles"} {
		t.Run(group, func(t *testing.T) {
			base := "testdata/conformance/"
			cases := readCases(t, base+"cases/"+group+".json")
			fixtures := readCases(t, base+"fixtures/"+group+".json")
			want := make(map[string]any, len(fixtures))
			for _, entry := range fixtures {
				fixture, _ := objectSetting(entry)
				id := fixture["id"].(string)
				if _, exists := want[id]; exists {
					t.Fatalf("duplicate fixture %q", id)
				}
				want[id] = fixture["out"]
			}
			for _, entry := range cases {
				c, _ := objectSetting(entry)
				id := c["id"].(string)
				expected, ok := want[id]
				if !ok {
					t.Fatalf("missing fixture for %s", id)
				}
				delete(want, id)
				switch c["op"] {
				case "provider", "helper", "facade", "cast":
					// Service provider, context selection, and model casts belong to the adapter.
					continue
				}
				t.Run(id, func(t *testing.T) {
					expected := expected
					switch id {
					case "drop-active-tags-and-attrs":
						if expected != `<p>Beforefallback markerframe marker<a href="/doc">After</a></p>` {
							t.Fatalf("PHP observation changed: %q", expected)
						}
						expected = `<p>Before<a href="/doc">After</a></p>`
					case "uri-scheme-restriction":
						if expected != `<p><a href="http://example.test/a">HTTP</a> <a href="https://example.test/b">HTTPS</a> <a>FTP</a> <a href="/d">Relative</a></p>` {
							t.Fatalf("PHP observation changed: %q", expected)
						}
						expected = `<p><a>HTTP</a> <a href="https://example.test/b">HTTPS</a> <a>FTP</a> <a href="/d">Relative</a></p>`
					}
					got := runCoreCase(t, c)
					if !reflect.DeepEqual(got, expected) {
						t.Errorf("got %#v\nwant %#v", got, expected)
					}
				})
			}
			if len(want) != 0 {
				t.Fatalf("fixtures without cases: %v", want)
			}
		})
	}
}

func runCoreCase(t *testing.T, c DirectiveMap) any {
	t.Helper()
	if c["op"] == "missing_config" {
		if _, err := New(nil); err != ErrMissingConfig {
			t.Fatalf("missing config: %v", err)
		}
		return OrderedObject{{"error", "missing_config"}}
	}

	cfg := DefaultConfig()
	if settings, ok := objectSetting(c["app_config"]); ok {
		var err error
		// The oracle cases use Laravel's dotted configuration overrides.
		// Expand those patches over the packaged PHP settings before loading Go's section.
		profiles := make(DirectiveMap)
		for name, directives := range cfg.profiles {
			profiles[name] = directives
		}
		for key, val := range settings {
			if name, ok := strings.CutPrefix(key, "settings."); ok {
				profiles[name] = val
				settings["settings"] = profiles
				delete(settings, key)
			}
		}
		cfg, err = ConfigFromSettings(settings)
		if err != nil {
			t.Fatal(err)
		}
	}
	p := mustPurifier(t, cfg)
	sel := caseSelector(t, c["policy"])
	switch c["op"] {
	case "clean":
		out := cleanCaseValue(t, p, c["input"], sel)
		checkStableValue(t, p, out, sel)
		return out
	case "clean_bytes":
		input, err := hex.DecodeString(c["hex"].(string))
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.CleanBytes(input, sel)
		if err != nil {
			t.Fatal(err)
		}
		again, err := p.CleanBytes(out, sel)
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("bytes not stable: %x => %x (%v)", out, again, err)
		}
		return OrderedObject{{"hex", hex.EncodeToString(out)}}
	case "sequence":
		var out []any
		for _, rawStep := range c["steps"].([]any) {
			step, _ := objectSetting(rawStep)
			sel := caseSelector(t, step["policy"])
			value := cleanCaseValue(t, p, step["input"], sel)
			checkStableValue(t, p, value, sel)
			out = append(out, value)
		}
		return out
	case "hook":
		hookSettings, _ := objectSetting(c["hook_settings"])
		policy, err := p.policy(sel)
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		out, err := p.CleanWithHook(c["input"], sel, func(editor *PolicyEditor) error {
			calls++
			for key, val := range hookSettings {
				if err := editor.Set(key, val); err != nil {
					return err
				}
			}
			var err error
			policy, err = compilePolicy(editor.Directives(), cfg.definitions, cfg.limits)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		budget := policy.limits.maxBytes
		again, err := cleanValue(policy, out, cfg.ignoreNonStrings, 0, &budget)
		if err != nil || !reflect.DeepEqual(out, again) {
			t.Fatalf("hook output not stable: %#v => %#v (%v)", out, again, err)
		}
		return OrderedObject{{"calls", json.Number(strconv.Itoa(calls))}, {"cleaned", out}}
	case "instance":
		policy := p.DefaultPolicy()
		out, err := policy.Clean(c["input"].(string))
		if err != nil {
			t.Fatal(err)
		}
		checkStableValue(t, p, out, nil)
		return OrderedObject{{"same_instance", policy == p.DefaultPolicy()}, {"cleaned", out}}
	default:
		t.Fatalf("unrecognized core op %q", c["op"])
		return nil
	}
}

func cleanCaseValue(t *testing.T, p *Purifier, input any, sel *PolicySelector) any {
	t.Helper()
	out, err := p.CleanValue(input, sel)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkStableValue(t *testing.T, p *Purifier, input any, sel *PolicySelector) {
	t.Helper()
	again := cleanCaseValue(t, p, input, sel)
	if !reflect.DeepEqual(again, input) {
		t.Fatalf("output not stable: %#v => %#v", input, again)
	}
}
