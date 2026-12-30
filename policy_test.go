package purifier

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func mustPurifier(t *testing.T, cfg *Config) *Purifier {
	t.Helper()
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func assertClean(t *testing.T, p *Purifier, input string, sel *PolicySelector, want string) {
	t.Helper()
	got, err := p.Clean(input, sel)
	if err != nil || got != want {
		t.Fatalf("Clean(%q) = %q, %v; want %q", input, got, err, want)
	}
}

func assertCleanError(t *testing.T, p *Purifier, input string, sel *PolicySelector, want error) {
	t.Helper()
	if _, err := p.Clean(input, sel); !errors.Is(err, want) {
		t.Fatalf("got %v; want %v", err, want)
	}
}

func TestConfiguredProfileNames(t *testing.T) {
	cfg := DefaultConfig().WithProfile("wiki", nil).WithProfile("youtube", nil).WithProfile("", nil)
	p := mustPurifier(t, cfg)
	for _, name := range []string{"default", "test", "youtube", "wiki"} {
		if !p.HasProfile(name) {
			t.Errorf("missing profile %q", name)
		}
	}
	for _, name := range []string{"Wiki", "unknown", ""} {
		if p.HasProfile(name) {
			t.Errorf("unexpected profile %q", name)
		}
	}
}

func TestExcessiveNesting(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	assertCleanError(t, p, strings.Repeat("<div>", 512)+"Oak"+strings.Repeat("</div>", 512), nil, ErrResourceLimit)
	assertCleanError(t, p, strings.Repeat("x", maxBytes+1), nil, ErrResourceLimit)
	var value any = "Oak"
	for range 256 {
		value = []any{value}
	}
	if _, err := p.CleanValue(value, nil); !errors.Is(err, ErrResourceLimit) {
		t.Fatalf("nested collection: %v", err)
	}
}

func TestOversizedAttributeLists(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	var attrs strings.Builder
	for i := range 128 {
		fmt.Fprintf(&attrs, " data-note-%d", i)
	}
	tag := "<p" + attrs.String() + ">Oak</p>"
	assertClean(t, p, tag, nil, "<p>Oak</p>")
	assertCleanError(t, p, "<p title='>'"+attrs.String()+">Oak</p>", nil, ErrResourceLimit)
	assertCleanError(t, p, strings.Repeat(tag, 65), nil, ErrResourceLimit)
}

func TestExcessiveTreeNodes(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	if _, err := p.Clean(strings.Repeat("<br>Oak", 4093), nil); err != nil {
		t.Fatal(err)
	}
	for _, tail := range []string{"<br>Elm", "<template>Pine</template>"} {
		assertCleanError(t, p, strings.Repeat("<br>Oak", 4094)+tail, nil, ErrResourceLimit)
	}
}

func TestLegacyEncodingPreservesQuotedFontFamily(t *testing.T) {
	input := `<p style="font-family: 'Oak &#165; Pine'">Note</p>`
	utf8 := mustPurifier(t, DefaultConfig())
	const sanitized = `<p style="font-family:&quot;Oak ¥ Pine&quot;;">Note</p>`
	assertClean(t, utf8, input, nil, sanitized)
	for _, label := range []string{"Shift_JIS", "EUC-JP"} {
		t.Run(label, func(t *testing.T) {
			p := mustPurifier(t, DefaultConfig().WithEncoding(label))
			want := strings.ReplaceAll(sanitized, "¥", "&#165;")
			assertBytes(t, p, input, nil, want)
			assertClean(t, utf8, want, nil, sanitized)
			assertBytes(t, p, want, nil, want)
		})
	}
}

func assertBytes(t *testing.T, p *Purifier, input string, selectPolicy *PolicySelector, want string) {
	t.Helper()
	got, err := p.CleanBytes([]byte(input), selectPolicy)
	if err != nil || string(got) != want {
		t.Fatalf("CleanBytes(%q) = %q, %v; want %q", input, got, err, want)
	}
}

func TestStableOutputAndPerFragmentIDs(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	sel := SelectInline(DirectiveMap{
		"HTML.Allowed":  "p[id],b,i,pre,table,tr,td,a[href|target|rel]",
		"Attr.EnableID": true, "Attr.IDPrefix": "note-", "HTML.TargetBlank": true, "HTML.Nofollow": true,
	})
	for _, input := range []string{
		"<p id=oak>A</p><p id=oak>B</p><p id=note-pine>C</p>",
		"<table>Label<tr><td>Oak<td>Pine</table>",
		"<b>Bold<i>Both</b>Pine</i>",
		"<!-- note --><pre>\n\nOak\nPine</pre>",
		"<a href='https://example.test/guide' target='_blank' rel='nofollow'>Oak</a>",
	} {
		once, err := p.Clean(input, sel)
		if err != nil {
			t.Fatal(err)
		}
		assertClean(t, p, once, sel, once)
	}
	input := []any{"<p id=oak>A</p>", OrderedObject{{"nested", "<p id=oak>B</p>"}}}
	want := []any{`<p id="note-oak">A</p>`, OrderedObject{{"nested", `<p id="note-oak">B</p>`}}}
	if got := cleanCaseValue(t, p, input, sel); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v; want %#v", got, want)
	}
}

func TestIndependentPolicyBoundaries(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	sel := SelectInline(DirectiveMap{
		"HTML.Allowed":          "p[style],a[href|target|rel],img[src|alt]",
		"CSS.AllowedProperties": []string{"color", "font-weight"},
		"URI.AllowedSchemes":    []string{"https"},
	})
	assertClean(t, p, `<p style="\63 olor:R\45 D; font-weight:normal; font-weight:var(--weight);" onclick="note">Oak<a href="http://example.test/">Guide</a></p>`, sel,
		`<p style="color:#FF0000;font-weight:normal;">Oak<a>Guide</a></p>`)
	assertClean(t, p, "<p>Oak<object>Object fallback</object><iframe>Frame fallback</iframe><svg><title>Foreign text</title></svg></p>", sel,
		"<p>Oak</p>")
	assertClean(t, p, "<p><a href='/guide' target='_blank' rel='opener ugc'>Guide</a></p>", sel,
		`<p><a href="/guide" target="_blank" rel="ugc noreferrer noopener">Guide</a></p>`)
}

func TestIframePolicyRequiresAnchoredPattern(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	assertCleanError(t, p, "<iframe></iframe>", SelectInline(DirectiveMap{
		"HTML.SafeIframe": true, "URI.SafeIframeRegexp": "video",
	}), ErrInvalidIframePattern)
	youtube := SelectProfile("youtube")
	allowed := `<iframe src="https://www.youtube.com/embed/demo"></iframe>`
	assertClean(t, p, allowed, youtube, allowed)
	for _, url := range []string{
		"https://www.youtube.com/watch/demo",
		"https://www.youtube.com.evil.example/embed/abc",
	} {
		assertClean(t, p, `<iframe src="`+url+`"></iframe>`, youtube, "<iframe></iframe>")
	}
}

func TestHookFinalizationAndErrors(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	explicit := SelectDefault()
	_, err := p.CleanWithHook("Oak", explicit, func(editor *PolicyEditor) error {
		if !editor.IsFinalized() {
			t.Error("policy must be finalized")
		}
		return editor.Set("HTML.Allowed", "b")
	})
	if !errors.Is(err, ErrFinalizedPolicy) {
		t.Fatalf("finalized hook: %v", err)
	}
	hook := func(*PolicyEditor) error { return ErrHookRejected }
	if _, err := p.CleanWithHook("Oak", explicit, hook); !errors.Is(err, ErrHookRejected) {
		t.Fatalf("rejected hook: %v", err)
	}
	if got, err := p.CleanWithHook("Oak", nil, hook); err != nil || got != "<p>Oak</p>" {
		t.Fatalf("implicit selection: %q, %v", got, err)
	}
	assertClean(t, p, "Oak", nil, "<p>Oak</p>")
}

func TestHookRunsBeforeScalarBypass(t *testing.T) {
	cfg, err := ConfigFromSettings(map[string]any{"ignoreNonStrings": true})
	if err != nil {
		t.Fatal(err)
	}
	p := mustPurifier(t, cfg)
	explicit := SelectDefault()
	reject := func(*PolicyEditor) error { return ErrHookRejected }
	for _, input := range []any{42, false, nil} {
		calls := 0
		got, err := p.CleanWithHook(input, explicit, func(*PolicyEditor) error {
			calls++
			return nil
		})
		if err != nil || got != input || calls != 1 {
			t.Fatalf("input %#v: got %#v, %v, %d calls", input, got, err, calls)
		}
		if _, err := p.CleanWithHook(input, explicit, reject); !errors.Is(err, ErrHookRejected) {
			t.Fatalf("input %#v: %v", input, err)
		}
	}
	for _, input := range []any{[]any{42}, map[string]any{"value": 42}, OrderedObject{{"value", 42}}} {
		got, err := p.CleanWithHook(input, explicit, reject)
		if err != nil || !reflect.DeepEqual(got, input) {
			t.Fatalf("input %#v: got %#v, %v", input, got, err)
		}
	}
}

func TestSettingsReplacePackagedProfiles(t *testing.T) {
	cfg, err := ConfigFromSettings(map[string]any{"settings": map[string]any{
		"default": DirectiveMap{"HTML.Allowed": "b"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := mustPurifier(t, cfg)
	assertClean(t, p, "<b>Oak</b><i>Pine</i>", nil, "<b>Oak</b>Pine")
	assertClean(t, p, "<p id=oak>Oak</p>", SelectProfile("test"), "<p>Oak</p>")
	_, err = CompilePolicy(DirectiveMap{"HTML.Doctype": 42})
	var setting *SettingError
	if !errors.As(err, &setting) || setting.Key != "HTML.Doctype" || !errors.Is(err, ErrInvalidSetting) {
		t.Fatalf("doctype: %v", err)
	}
}

func TestDefinitionExtensionsObeyRequiredAttributesAndAllowlists(t *testing.T) {
	cfg, err := ConfigFromSettings(map[string]any{"settings": DirectiveMap{
		"custom_elements": []any{[]string{"garden-note", "Block", "Inline", "Common"}},
		"custom_attributes": [][]any{
			{"garden-note", "tone", "Enum#quiet,loud", true},
			{"*", "data-state", "Enum#draft,final"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := mustPurifier(t, cfg)
	input := "<garden-note tone=quiet data-state=draft>Oak</garden-note><garden-note>Pine</garden-note><p data-state=final>Elm</p>"
	assertClean(t, p, input, SelectInline(DirectiveMap{"HTML.Allowed": "garden-note[tone|data-state],p[data-state]"}),
		`<garden-note tone="quiet" data-state="draft">Oak</garden-note><p data-state="final">Elm</p>`)
	assertClean(t, p, input, SelectInline(DirectiveMap{"HTML.Allowed": "garden-note,p"}), "<p>Elm</p>")
}

func TestBig5RejectsUnrepresentableIframeRawText(t *testing.T) {
	p := mustPurifier(t, DefaultConfig().WithEncoding("Big5"))
	assertBytes(t, p, "<p>\x88\x62</p>", nil, "<p>&#202;&#772;</p>")
	assertBytes(t, p, "<p>&#202;&#772;</p>", nil, "<p>&#202;&#772;</p>")
	assertBytes(t, p, "<p>\xfc\xe2</p>", nil, "<p>\xb4\xb8</p>")
	input := "<iframe src=\"https://www.youtube.com/embed/abc\">\x88\x62</iframe>"
	if _, err := p.CleanBytes([]byte(input), SelectProfile("youtube")); !errors.Is(err, ErrUnrepresentableOutput) {
		t.Fatalf("Big5 iframe raw text: %v", err)
	}
}

func TestAllowedIframeRawTextFallbackRoundTrips(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	for _, input := range []string{
		`<iframe src="https://www.youtube.com/embed/abc">Watch & listen</iframe>`,
		`<iframe src="https://www.youtube.com/embed/abc">Watch &amp; listen</iframe>`,
		`<iframe src="https://www.youtube.com/embed/abc">a < b & c > d</iframe>`,
	} {
		assertClean(t, p, input, SelectProfile("youtube"), input)
	}

	// Direct serializer checks: a closing tag split across text chunks or adjacent
	// text nodes must fail closed, and element children inside iframe must be rejected.
	splitChunks := &cleanNode{
		children: []*cleanNode{{
			tag:      "iframe",
			children: []*cleanNode{{text: []string{"ok </if", "rame> bad"}}},
		}},
	}
	if _, err := DefaultResourceLimits().serializeHTML(splitChunks, true); !errors.Is(err, ErrUnstableFragment) {
		t.Fatalf("split iframe closing tag chunks: got %v, want ErrUnstableFragment", err)
	}
	splitNodes := &cleanNode{
		children: []*cleanNode{{
			tag: "iframe",
			children: []*cleanNode{
				{text: []string{"ok </IF"}},
				{text: []string{"RAME > bad"}},
			},
		}},
	}
	if _, err := DefaultResourceLimits().serializeHTML(splitNodes, true); !errors.Is(err, ErrUnstableFragment) {
		t.Fatalf("split iframe closing tag nodes: got %v, want ErrUnstableFragment", err)
	}
	elemChild := &cleanNode{
		children: []*cleanNode{{
			tag:      "iframe",
			children: []*cleanNode{{tag: "b", children: []*cleanNode{{text: []string{"x"}}}}},
		}},
	}
	if _, err := DefaultResourceLimits().serializeHTML(elemChild, true); !errors.Is(err, ErrUnstableFragment) {
		t.Fatalf("element child inside iframe: got %v, want ErrUnstableFragment", err)
	}
}

func TestCSSDeclarationGrammar(t *testing.T) {
	p, err := CompilePolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, input, want string }{
		{"escapes", `/* note */\63 olor:R\45 D; Font-Size:1.6E1PX;`, "color:#FF0000;font-size:16px;"},
		{"named colors", "color:aliceblue;background-color:rebeccapurple;color:darkgrey", "color:#F0F8FF;background-color:#663399;color:#A9A9A9;"},
		{"hex and keywords", "color:#AbC8;background-color:#abcdefFF;color:#abcdEf42;color:transparent;color:currentColor", "color:#AABBCC88;background-color:#ABCDEF;color:#ABCDEF42;color:transparent;color:currentcolor;"},
		{"font shorthand", `font: italic 700 12px/1.5 "Oak; \"Pine\"", sans-serif;`, `font:italic 700 12px/1.5 "Oak; \"Pine\"",sans-serif;`},
		{"family escapes", `font-family: "Oak \A5 Pine", \43 entury Gothic, serif`, `font-family:"Oak ¥Pine",Century Gothic,serif;`},
		{"flat grammar", `font-weight:700.0;color:rgb(1 2 3);color:#ab;padding-left:1001px;font-family:_Oak;text-decoration:underline underline;text-align:START`, "text-align:start;"},
		{"recovery", `color:blocked([{";"}]); color:navy; @thing { font-family: "x;y" } text-decoration:underline overline; color:/*;*/ teal`, "color:#000080;text-decoration:underline overline;color:#008080;"},
		{"bad string recovery", "font-family:'Oak\n; color:green", "color:#008000;"},
		{"token budget recovery", "font-family:" + strings.Repeat("Oak ", 65) + ";color:lime", "color:#00FF00;"},
		{"input budget", strings.Repeat(" ", maxStyleBytes) + "color:navy", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := sanitizeCSS(test.input, p); got != test.want {
				t.Errorf("got %q; want %q", got, test.want)
			}
			if again := sanitizeCSS(test.want, p); again != test.want {
				t.Errorf("canonical declaration list changed to %q", again)
			}
		})
	}
	if len(cssNamedColors) != 148 {
		t.Errorf("have %d named colors; want 148", len(cssNamedColors))
	}
}

func TestURIBoundaries(t *testing.T) {
	p, err := CompilePolicy(DirectiveMap{
		"URI.SafeIframeRegexp": `%\Ahttps://video\.example\.test/embed/%`,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, uri := range []string{
		"", "/notes/a:b", "?subject=Oak", "#part?x", "https://[2001:db8::1]:65535/a",
		"https://[::ffff:192.0.2.1]/", "https://example.test/a%2Fb?sort=1#notes",
		"mailto:editor@example.test", "//example.test/path",
	} {
		if _, ok := validateURI(uri, p); !ok {
			t.Errorf("expected valid URI %q", uri)
		}
	}
	for _, uri := range []string{
		"http:/example.test", "https:///path", "https://[2001:db8::1", "https://[::1]:65536/",
		"https://example.test:+80/", "https://editor@example.test/", "https://example%2Etest/",
		"https://example.test/a%2", "#a#b", "x[y]", "?key[]=value", "/a b", "a\\b", "1a:path",
	} {
		if _, ok := validateURI(uri, p); ok {
			t.Errorf("expected invalid URI %q", uri)
		}
	}
	prefix := "https://video.example.test/embed/"
	for _, path := range []string{"notes", "notes?preview=yes"} {
		if _, ok := iframeURI(prefix+path, p); !ok {
			t.Errorf("expected valid iframe path %q", path)
		}
	}
	for _, path := range []string{".", "../notes", "a/%2E", "%2Fnotes", "%5cnotes", "%252e", strings.Repeat("x", 4096)} {
		if _, ok := iframeURI(prefix+path, p); ok {
			t.Errorf("expected invalid iframe path of %d bytes", len(path))
		}
	}
	empty, err := CompilePolicy(DirectiveMap{"URI.SafeIframeRegexp": "^"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := iframeURI(prefix+"notes", empty); ok {
		t.Error("empty match accepted")
	}
	for _, pattern := range []string{"note", "%^note", "^(", strings.Repeat("^", 4097)} {
		if _, err := CompilePolicy(DirectiveMap{"URI.SafeIframeRegexp": pattern}); !errors.Is(err, ErrInvalidIframePattern) {
			t.Errorf("pattern of %d bytes: %v", len(pattern), err)
		}
	}
}

func TestEncodingBoundaries(t *testing.T) {
	for _, label := range []string{"ISO-2022-JP", "UTF-16BE", "UTF-16LE", "replacement", "unknown", "\u00A0utf-8"} {
		if _, err := New(DefaultConfig().WithEncoding(label)); !errors.Is(err, ErrUnsupportedEncoding) {
			t.Errorf("encoding %q: %v", label, err)
		}
	}
	for _, test := range []struct{ label, invalid string }{
		{"Shift_JIS", "\x82"}, {"EUC-JP", "\x8e\x20"}, {"Big5", "\x81\x20"},
		{"ISO-8859-3", "\xa5"}, {"GB18030", "\x84\x31\xa4"},
	} {
		t.Run(test.label, func(t *testing.T) {
			p := mustPurifier(t, DefaultConfig().WithEncoding(test.label))
			if _, err := p.CleanBytes([]byte(test.invalid), nil); !errors.Is(err, ErrUnsupportedEncoding) {
				t.Errorf("invalid bytes %x: %v", test.invalid, err)
			}
		})
	}
	utf8 := mustPurifier(t, DefaultConfig())
	assertBytes(t, utf8, "<p>A\xffB\xc3C</p>", nil, "<p>AB</p>")
	for _, ch := range []byte{'<', '>', '&', '"', '\'', 0, ' '} {
		input := []byte{0xf0, 0x9f, ch, 'o'}
		if got, want := decodeUTF8(input), string([]byte{ch, 'o'}); got != want {
			t.Errorf("decodeUTF8(%x) = %q; want %q", input, got, want)
		}
	}
	gb := mustPurifier(t, DefaultConfig().WithEncoding("GB18030"))
	assertBytes(t, gb, "<p>\x84\x31\xa4\x37</p>", nil, "<p>\x84\x31\xa4\x37</p>")
	if _, err := gb.CleanBytes([]byte("\x84\x31\xa4\x37\xff"), nil); !errors.Is(err, ErrUnsupportedEncoding) {
		t.Errorf("literal U+FFFD followed by decoding error: %v", err)
	}
	windows := mustPurifier(t, DefaultConfig().WithEncoding(" windows-1252\t"))
	assertBytes(t, windows, "<p>\x81\xe9\x80</p>", nil, "<p>\x81\xe9\x80</p>")
	assertBytes(t, windows, "<p>&#128512; \x81</p>", nil, "<p>&#128512; \x81</p>")
	euc := mustPurifier(t, DefaultConfig().WithEncoding("EUC-JP"))
	assertBytes(t, euc, "<p>\x8f\xa2\xaf</p>", nil, "<p>&#728;</p>")
	shift := mustPurifier(t, DefaultConfig().WithEncoding("Shift_JIS"))
	assertBytes(t, shift, "<p>\x80</p>", nil, "<p>\x80</p>")
	if _, err := shift.CleanBytes([]byte("<p>&#129;</p>"), nil); !errors.Is(err, ErrUnrepresentableOutput) {
		t.Errorf("unrepresentable C1 reference: %v", err)
	}
	userDefined := mustPurifier(t, DefaultConfig().WithEncoding("x-user-defined"))
	assertBytes(t, userDefined, "<p>\x80\xff</p>", nil, "<p>\x80\xff</p>")
}

func TestExplicitAndSyntheticElements(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	sel := SelectInline(DirectiveMap{"HTML.Allowed": "p,b,i,table,tbody,tr,td,a[href|title]"})
	for _, test := range []struct{ input, want string }{
		{"Oak</p><p>Pine</p>", "Oak<p>Pine</p>"},
		{"<select><p></select></p><p>Pine</p>", "<p>Pine</p>"},
		{"<table><tr><td>Oak<tbody><tr><td>Pine</table>", "<table><tr><td>Oak</td></tr><tbody><tr><td>Pine</td></tr></tbody></table>"},
		{"<table><tbody><tr><td>Oak</tbody><tr><td>Pine</table>", "<table><tbody><tr><td>Oak</td></tr></tbody><tr><td>Pine</td></tr></table>"},
		{"<b>Oak<i>Pine</b>Elm</i><i>Birch</i>", "<b>Oak<i>Pine</i></b>Elm<i>Birch</i>"},
		{`<a title="Oak" href="/notes">Pine</a>`, `<a title="Oak" href="/notes">Pine</a>`},
		{`<a href="/oak" href="/pine">Notes</a>`, `<a href="/oak">Notes</a>`},
	} {
		assertClean(t, p, test.input, sel, test.want)
	}
}

func TestSettingIntegersAndIsolation(t *testing.T) {
	for _, value := range []any{int(1), int64(1), uint64(1), json.Number("1"), float64(1)} {
		for _, settings := range []map[string]any{
			{"cacheFileMode": value},
			{"settings": DirectiveMap{"custom_definition": DirectiveMap{"id": "test", "rev": value}}},
		} {
			if _, err := ConfigFromSettings(settings); err != nil {
				t.Errorf("valid integer (%T) %v: %v", value, value, err)
			}
		}
	}
	for _, value := range []any{-1, json.Number("-1"), json.Number("1.2"), math.NaN(), math.Inf(1), 0x1p64, 0.5} {
		for _, settings := range []map[string]any{
			{"cacheFileMode": value},
			{"settings": DirectiveMap{"custom_definition": DirectiveMap{"id": "test", "rev": value}}},
		} {
			if _, err := ConfigFromSettings(settings); !errors.Is(err, ErrInvalidSetting) {
				t.Errorf("invalid integer (%T) %v: %v", value, value, err)
			}
		}
	}
	if _, err := ConfigFromSettings(map[string]any{"cacheFileMode": 0o10000}); !errors.Is(err, ErrInvalidSetting) {
		t.Errorf("oversized cache mode: %v", err)
	}
	if _, err := ConfigFromSettings(map[string]any{"settings": DirectiveMap{
		"custom_definition": DirectiveMap{"id": "test", "rev": uint64(math.MaxUint64)},
	}}); err != nil {
		t.Errorf("maximum revision: %v", err)
	}

	properties := []string{"color"}
	d := DirectiveMap{"HTML.Allowed": "p[style]", "CSS.AllowedProperties": properties}
	cfg := DefaultConfig().WithProfile("notes", d).WithFinalize(false)
	p := mustPurifier(t, cfg.Clone())
	properties[0] = "font-weight"
	d["HTML.Allowed"] = "strong"
	input := `<p style="color:red;font-weight:bold;">Notes</p>`
	selection := SelectProfile("notes")
	want := `<p style="color:#FF0000;">Notes</p>`
	assertClean(t, p, input, selection, want)
	got, err := p.CleanWithHook(input, selection, func(editor *PolicyEditor) error {
		editor.Directives()["CSS.AllowedProperties"].([]string)[0] = "font-weight"
		return editor.Set("HTML.Allowed", "strong")
	})
	if err != nil || got != "Notes" {
		t.Fatalf("local edit: %q, %v", got, err)
	}
	assertClean(t, p, input, selection, want)
}

func TestOrderedObjectJSON(t *testing.T) {
	object := OrderedObject{
		{"z", "first"},
		{"a", []any{OrderedObject{{"b", 1}, {"a", 2}}}},
		{"4", "last"},
	}
	got, err := json.Marshal(object)
	if err != nil || string(got) != `{"z":"first","a":[{"b":1,"a":2}],"4":"last"}` {
		t.Fatalf("ordered JSON: %s, %v", got, err)
	}
}

func TestOrderedObjectJSONRejectsCycles(t *testing.T) {
	object := OrderedObject{{Key: "nested"}}
	object[0].Value = []any{object}
	if _, err := json.Marshal(object); err == nil {
		t.Fatal("marshal accepted a cyclic ordered object")
	}
}

func TestAutoParagraphRespectsNodeBudget(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	// Plain text with thousands of blank-line-separated paragraphs starts as a
	// single DOM text node. Call sanitizeHTML directly (pass 1 only, before any
	// second-pass re-parse) and autoParagraph directly so the test proves the
	// formatter stops when the node budget is exhausted rather than relying on
	// a later pass or serializer check.
	input := strings.Repeat("a\n\n", 5000)
	if _, err := sanitizeHTML(p.DefaultPolicy(), input); !errors.Is(err, ErrResourceLimit) {
		t.Fatalf("sanitizeHTML first-pass autoParagraph budget: got %v, want ErrResourceLimit", err)
	}
	root := &cleanNode{block: true, children: []*cleanNode{{text: []string{input}}}}
	if err := DefaultResourceLimits().autoParagraph(root); !errors.Is(err, ErrResourceLimit) {
		t.Fatalf("autoParagraph direct node budget: got %v, want ErrResourceLimit", err)
	}
	if len(root.children) > maxNodes {
		t.Fatalf("autoParagraph exceeded maxNodes: got %d children", len(root.children))
	}
}

func TestCleanValueReservesBudgetBeforeAllocating(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	policy := p.DefaultPolicy()

	// Upfront reservation rejects slices, maps, and OrderedObject before
	// allocating or visiting entries when len(collection) exceeds budget.
	budget := 5
	if _, err := cleanValue(policy, []any{1, 2, 3, 4, 5, 6}, true, 0, &budget); !errors.Is(err, ErrResourceLimit) || budget != 5 {
		t.Fatalf("slice upfront reservation: err=%v budget=%d, want ErrResourceLimit and budget=5", err, budget)
	}
	budget = 5
	bigMap := map[string]any{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6}
	if _, err := cleanValue(policy, bigMap, true, 0, &budget); !errors.Is(err, ErrResourceLimit) || budget != 5 {
		t.Fatalf("map upfront reservation: err=%v budget=%d, want ErrResourceLimit and budget=5", err, budget)
	}
	budget = 5
	bigObj := OrderedObject{{"a", 1}, {"b", 2}, {"c", 3}, {"d", 4}, {"e", 5}, {"f", 6}}
	if _, err := cleanValue(policy, bigObj, true, 0, &budget); !errors.Is(err, ErrResourceLimit) || budget != 5 {
		t.Fatalf("OrderedObject upfront reservation: err=%v budget=%d, want ErrResourceLimit and budget=5", err, budget)
	}

	// Nested reservation debits outer slots (4) before recursing, so inner child
	// needing 3 fails immediately against the remaining budget (1) without
	// double-reserving the parent's slots.
	budget = 5
	nestedSlice := []any{make([]any, 3), nil, nil, nil}
	if _, err := cleanValue(policy, nestedSlice, true, 0, &budget); !errors.Is(err, ErrResourceLimit) || budget != 1 {
		t.Fatalf("nested slice upfront reservation: err=%v budget=%d, want ErrResourceLimit and budget=1", err, budget)
	}
	budget = 5
	nestedObj := OrderedObject{{"a", make([]any, 3)}, {"b", nil}, {"c", nil}, {"d", nil}}
	if _, err := cleanValue(policy, nestedObj, true, 0, &budget); !errors.Is(err, ErrResourceLimit) || budget != 0 {
		t.Fatalf("nested OrderedObject upfront reservation: err=%v budget=%d, want ErrResourceLimit and budget=0", err, budget)
	}

	// Self-referential slice fails closed cleanly through the public API.
	cycle := make([]any, 16384)
	cycle[0] = cycle
	if _, err := p.CleanValue(cycle, nil); !errors.Is(err, ErrResourceLimit) {
		t.Fatalf("cyclic slice: got %v, want ErrResourceLimit", err)
	}
}

func TestNilAndZeroReceiversFailClosed(t *testing.T) {
	var nilPurifier *Purifier
	var zeroPurifier Purifier
	for _, p := range []*Purifier{nilPurifier, &zeroPurifier} {
		if p.HasProfile("default") {
			t.Fatal("nil/zero purifier reported profile")
		}
		if p.DefaultPolicy() != nil {
			t.Fatal("nil/zero purifier returned non-nil default policy")
		}
		if _, err := p.Clean("Oak", nil); !errors.Is(err, ErrMissingConfig) {
			t.Fatalf("Clean on nil/zero purifier = %v, want ErrMissingConfig", err)
		}
		if _, err := p.CleanBytes([]byte("Oak"), nil); !errors.Is(err, ErrMissingConfig) {
			t.Fatalf("CleanBytes on nil/zero purifier = %v, want ErrMissingConfig", err)
		}
		if _, err := p.CleanValue("Oak", nil); !errors.Is(err, ErrMissingConfig) {
			t.Fatalf("CleanValue on nil/zero purifier = %v, want ErrMissingConfig", err)
		}
		if _, err := p.CleanWithHook("Oak", SelectDefault(), func(*PolicyEditor) error { return nil }); !errors.Is(err, ErrMissingConfig) {
			t.Fatalf("CleanWithHook on nil/zero purifier = %v, want ErrMissingConfig", err)
		}
	}
	var nilPolicy *Policy
	var zeroPolicy Policy
	for _, p := range []*Policy{nilPolicy, &zeroPolicy} {
		if _, err := p.Clean("Oak"); !errors.Is(err, ErrMissingConfig) {
			t.Fatalf("Clean on nil/zero policy = %v, want ErrMissingConfig", err)
		}
	}
}

func TestPackagedTargetEnumTakesPrecedenceOverAllowedFrameTargets(t *testing.T) {
	p := mustPurifier(t, DefaultConfig())
	sel := SelectInline(DirectiveMap{
		"HTML.Allowed":             "p,a[href|target|rel]",
		"Attr.AllowedFrameTargets": []string{"chapter"},
	})
	// DefaultConfig ships the packaged a.target enum (_blank, _self, _parent, _top),
	// which takes precedence over Attr.AllowedFrameTargets unless settings are replaced.
	assertClean(
		t, p,
		`<p><a href="/a" target="_blank">A</a> <a href="/b" target="chapter">B</a></p>`,
		sel,
		`<p><a href="/a" target="_blank" rel="noreferrer noopener">A</a> <a href="/b">B</a></p>`,
	)
}
