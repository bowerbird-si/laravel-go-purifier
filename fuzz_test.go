package purifier

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var (
	fuzzDefaultTags  = newSet("div", "b", "strong", "i", "em", "u", "a", "ul", "ol", "li", "p", "br", "span", "img")
	fuzzDefaultAttrs = map[string]stringSet{
		"a":    newSet("href", "title"),
		"p":    newSet("style"),
		"span": newSet("style"),
		"img":  newSet("src", "alt", "width", "height"),
	}
	fuzzDefaultSchemes = newSet("http", "https", "mailto", "ftp", "nntp", "news", "tel")
	fuzzDefaultCSS     = newSet(
		"font", "font-size", "font-weight", "font-style", "font-family",
		"text-decoration", "padding-left", "color", "background-color", "text-align",
	)
	fuzzForbiddenSchemes = []string{"javascript:", "vbscript:", "data:"}
	fuzzForbiddenCSS     = []string{"url(", "expression(", "@import", "var(", "javascript:"}
	fuzzIframePrefixes   = []string{
		"https://www.youtube.com/embed/",
		"http://www.youtube.com/embed/",
		"//www.youtube.com/embed/",
		"https://player.vimeo.com/video/",
		"http://player.vimeo.com/video/",
		"//player.vimeo.com/video/",
	}
)

func fuzzStripQuotedCSS(t *testing.T, css, cleaned string) string {
	t.Helper()
	var out strings.Builder
	out.Grow(len(css))
	for i := 0; i < len(css); i++ {
		if css[i] != '"' {
			out.WriteByte(css[i])
			continue
		}
		closed := false
		for i++; i < len(css); i++ {
			if css[i] == '\\' {
				i++
				if i >= len(css) {
					t.Fatalf("dangling CSS escape in style %q: %q", css, cleaned)
				}
				continue
			}
			if css[i] == '"' {
				closed = true
				break
			}
		}
		if !closed {
			t.Fatalf("unterminated quoted CSS string in style %q: %q", css, cleaned)
		}
		out.WriteString(`""`)
	}
	return out.String()
}

func fuzzURIScheme(raw string) (string, bool) {
	trimmed := strings.TrimFunc(raw, func(c rune) bool {
		return htmlSpace(c) || unicode.IsControl(c)
	})
	main := trimmed
	if idx := strings.IndexAny(main, "?#"); idx >= 0 {
		main = main[:idx]
	}
	scheme, _, ok := strings.Cut(main, ":")
	if !ok || strings.Contains(scheme, "/") {
		return "", false
	}
	return asciiLower(scheme), true
}

func checkOutputDOM(t *testing.T, p *Policy, out string, scripting, defaultProfile bool, idPrefix string, allowedSchemes stringSet) {
	t.Helper()
	if strings.Contains(asciiLower(out), "<script") {
		t.Fatalf("surviving <script in output: %q", out)
	}
	context := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	walk, err := html.ParseFragmentWithOptions(strings.NewReader(out), context, html.ParseOptionEnableScripting(scripting))
	if err != nil {
		t.Fatal(err)
	}
	seenIDs := newSet()
	for len(walk) > 0 {
		node := walk[len(walk)-1]
		walk = walk[:len(walk)-1]
		switch node.Type {
		case html.TextNode:
		case html.CommentNode, html.DoctypeNode, html.DocumentNode:
			t.Fatalf("unexpected non-element node type %v survived in %q", node.Type, out)
		case html.ElementNode:
			tag := node.Data
			if node.Namespace != "" || trashTags.has(tag) || (tag == "iframe" && !p.safeIframe) {
				t.Fatalf("forbidden element <%s> (ns=%q) survived in %q", tag, node.Namespace, out)
			}
			if defaultProfile && !fuzzDefaultTags.has(tag) {
				t.Fatalf("disallowed element <%s> survived default policy in %q", tag, out)
			}
			targetBlank := false
			var relVal string
			for _, attr := range node.Attr {
				if attr.Namespace != "" || strings.HasPrefix(asciiLower(attr.Key), "on") || !p.permitsAttr(tag, attr.Key) {
					t.Fatalf("unexpected attribute %s on <%s> in %q", attr.Key, tag, out)
				}
				if defaultProfile {
					allowed := fuzzDefaultAttrs[tag]
					if allowed == nil || !allowed.has(attr.Key) {
						t.Fatalf("attribute %s disallowed on <%s> under default policy in %q", attr.Key, tag, out)
					}
				}
				val := attr.Val
				switch {
				case attr.Key == "id":
					if idPrefix != "" && !strings.HasPrefix(val, idPrefix) {
						t.Fatalf("id %q missing prefix %q in %q", val, idPrefix, out)
					}
					if seenIDs.has(val) {
						t.Fatalf("duplicate id %q survived in %q", val, out)
					}
					seenIDs[val] = struct{}{}
				case tag == "iframe" && attr.Key == "src":
					matched := false
					for _, prefix := range fuzzIframePrefixes {
						if strings.HasPrefix(val, prefix) {
							matched = true
							break
						}
					}
					if !matched {
						t.Fatalf("untrusted iframe src %q survived in %q", val, out)
					}
					pathPart := asciiLower(val)
					if idx := strings.IndexAny(pathPart, "?#"); idx >= 0 {
						pathPart = pathPart[:idx]
					}
					for seg := range strings.SplitSeq(pathPart, "/") {
						if seg == "." || seg == ".." {
							t.Fatalf("dot traversal survived in iframe src %q", val)
						}
					}
					for _, bad := range []string{"%2e", "%2f", "%5c", "%25"} {
						if strings.Contains(pathPart, bad) {
							t.Fatalf("encoded traversal %s survived in iframe src %q", bad, val)
						}
					}
				case attr.Key == "href" || attr.Key == "src" || attr.Key == "cite" || attr.Key == "poster":
					if strings.ContainsFunc(val, unicode.IsControl) {
						t.Fatalf("control character survived in %s=%q in %q", attr.Key, val, out)
					}
					lower := strings.TrimFunc(asciiLower(val), htmlSpace)
					for _, bad := range fuzzForbiddenSchemes {
						if strings.HasPrefix(lower, bad) {
							t.Fatalf("forbidden scheme %s survived in %s=%q in %q", bad, attr.Key, val, out)
						}
					}
					if scheme, ok := fuzzURIScheme(val); ok && allowedSchemes != nil && !allowedSchemes.has(scheme) {
						t.Fatalf("disallowed scheme %q survived in %s=%q in %q", scheme, attr.Key, val, out)
					}
				case tag == "a" && attr.Key == "target" && asciiLower(val) == "_blank":
					targetBlank = true
				case tag == "a" && attr.Key == "rel":
					relVal = val
				case attr.Key == "style":
					unquoted := fuzzStripQuotedCSS(t, val, out)
					unquotedLower := asciiLower(unquoted)
					for _, bad := range fuzzForbiddenCSS {
						if strings.Contains(unquotedLower, bad) {
							t.Fatalf("forbidden CSS token %s survived in style %q: %q", bad, val, out)
						}
					}
					for decl := range strings.SplitSeq(unquoted, ";") {
						if decl == "" {
							continue
						}
						prop, _, ok := strings.Cut(decl, ":")
						if !ok {
							t.Fatalf("malformed CSS declaration %q in %q", decl, out)
						}
						if defaultProfile && !fuzzDefaultCSS.has(prop) {
							t.Fatalf("disallowed CSS property %q survived in %q", prop, out)
						}
					}
				}
			}
			if targetBlank {
				tokens := strings.Fields(relVal)
				if !slices.Contains(tokens, "noopener") || !slices.Contains(tokens, "noreferrer") {
					t.Fatalf("target=_blank missing noopener/noreferrer in %q", out)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk = append(walk, child)
		}
	}
}

func FuzzCleanDefaultAndBytes(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte("<b>Oak<i>Pine</b>Elm</i>"),
		[]byte("<table>Label<tr><td>Oak<td>Pine</table>"),
		[]byte("<p>Oak</p><pre>\n\nPine</pre>"),
		[]byte("<p title='Notes'>Oak &amp; Pine</p>"),
		[]byte("<svg><script>alert(1)</script></svg>"),
		[]byte(`<p style="font-family: 'Oak &#165; Pine'">Note</p>`),
		[]byte("<p>\x88\x62</p>"),
		[]byte("<p>\xc3C</p>"),
		[]byte("<p>\xe9\x80</p>"),
	} {
		f.Add(seed)
	}
	packaged, err := New(DefaultConfig())
	if err != nil {
		f.Fatal(err)
	}
	var encoded []*Purifier
	for _, name := range []string{"UTF-8", "ISO-8859-1", "Windows-1252", "Shift_JIS", "EUC-JP", "Big5"} {
		p, err := New(DefaultConfig().WithEncoding(name))
		if err != nil {
			f.Fatal(err)
		}
		encoded = append(encoded, p)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		input := strings.ToValidUTF8(string(data), "\uFFFD")
		if out, err := packaged.Clean(input, nil); err == nil {
			assertClean(t, packaged, out, nil, out)
			for _, scripting := range []bool{false, true} {
				checkOutputDOM(t, packaged.DefaultPolicy(), out, scripting, true, "", fuzzDefaultSchemes)
			}
		}
		for _, p := range encoded {
			out, err := p.CleanBytes(data, nil)
			if err != nil {
				continue
			}
			if p.config.Encoding() == "UTF-8" && !utf8.Valid(out) {
				t.Fatalf("UTF-8 CleanBytes returned invalid UTF-8: %x", out)
			}
			again, err := p.CleanBytes(out, nil)
			if err != nil || !bytes.Equal(out, again) {
				t.Fatalf("%s CleanBytes not idempotent: %q => %q (%v)", p.config.Encoding(), out, again, err)
			}
			text, ok := p.encoding.decode(out)
			if !ok {
				t.Fatalf("%s CleanBytes produced undecodable output", p.config.Encoding())
			}
			for _, scripting := range []bool{false, true} {
				checkOutputDOM(t, p.DefaultPolicy(), text, scripting, true, "", fuzzDefaultSchemes)
			}
		}
	})
}

func FuzzCleanCustomPolicy(f *testing.F) {
	for _, seed := range []string{
		`<p id="a">1</p><p id="a">2</p><a href="https://example.test" target="_blank">x</a>`,
		`<iframe src="https://www.youtube.com/embed/abc"></iframe><iframe src="https://evil.example/embed/abc"></iframe>`,
		`<x-note data-level="info" aria-label="note">Body</x-note>`,
	} {
		f.Add(seed)
	}
	rich, err := CompilePolicy(DirectiveMap{
		"HTML.Doctype":             "HTML5",
		"HTML.SafeIframe":          true,
		"URI.SafeIframeRegexp":     `^(?:https?:)?//(?:www\.youtube\.com/embed/|player\.vimeo\.com/video/)`,
		"CSS.AllowedProperties":    []string{"font", "font-size", "font-weight", "font-style", "font-family", "text-decoration", "padding-left", "color", "background-color", "text-align"},
		"Attr.EnableID":            true,
		"Attr.IDPrefix":            "user_",
		"Attr.AllowedFrameTargets": []string{"_blank", "_self", "_parent", "_top"},
		"AutoFormat.AutoParagraph": true,
		"AutoFormat.RemoveEmpty":   true,
		"HTML.TargetBlank":         true,
		"HTML.Nofollow":            true,
	})
	if err != nil {
		f.Fatal(err)
	}
	scoped, err := CompilePolicy(DirectiveMap{
		"HTML.Doctype":             "HTML 4.01 Transitional",
		"HTML.Allowed":             "div[style|id|class],p[style|id],span[style|class],a[href|title|target|rel|id],img[src|alt|width|height],iframe[src|width|height|allowfullscreen],b,strong,i,em,u,ul,ol,li,br",
		"HTML.SafeIframe":          true,
		"URI.SafeIframeRegexp":     `^https://(?:www\.youtube\.com/embed/|player\.vimeo\.com/video/)`,
		"CSS.AllowedProperties":    []string{"font", "font-size", "font-weight", "font-style", "font-family", "text-decoration", "padding-left", "color", "background-color", "text-align"},
		"Attr.EnableID":            true,
		"Attr.IDPrefix":            "sec_",
		"Attr.AllowedFrameTargets": []string{"_blank"},
		"AutoFormat.AutoParagraph": false,
		"AutoFormat.RemoveEmpty":   false,
		"HTML.TargetBlank":         true,
		"HTML.Nofollow":            true,
	})
	if err != nil {
		f.Fatal(err)
	}
	customCfg, err := ConfigFromSettings(map[string]any{
		"settings": DirectiveMap{
			"custom_elements": []any{
				[]any{"x-note", "Block", "Flow", "Common", DirectiveMap{"data-level": "Enum#info,warn"}},
			},
			"custom_attributes": []any{
				[]any{"*", "aria-label", "Text"},
			},
			"default": DirectiveMap{
				"HTML.Doctype":             "XHTML 1.0 Strict",
				"Attr.EnableID":            true,
				"Attr.IDPrefix":            "doc_",
				"Attr.AllowedFrameTargets": []string{"_blank"},
				"AutoFormat.AutoParagraph": true,
				"AutoFormat.RemoveEmpty":   true,
				"HTML.TargetBlank":         true,
				"HTML.Nofollow":            true,
			},
		},
	})
	if err != nil {
		f.Fatal(err)
	}
	customPurifier, err := New(customCfg)
	if err != nil {
		f.Fatal(err)
	}
	cases := []struct {
		policy   *Policy
		idPrefix string
	}{
		{rich, "user_"},
		{scoped, "sec_"},
		{customPurifier.DefaultPolicy(), "doc_"},
	}
	f.Fuzz(func(t *testing.T, input string) {
		for _, tc := range cases {
			out, err := tc.policy.Clean(input)
			if err != nil {
				continue
			}
			again, err := tc.policy.Clean(out)
			if err != nil || again != out {
				t.Fatalf("custom policy not idempotent: %q => %q (%v)", out, again, err)
			}
			for _, scripting := range []bool{false, true} {
				checkOutputDOM(t, tc.policy, out, scripting, false, tc.idPrefix, fuzzDefaultSchemes)
			}
		}
	})
}

func FuzzCSSAndURI(f *testing.F) {
	for _, seed := range []string{
		`color: #ABC; font: italic 12px/1.5 "Oak; Pine",serif;`,
		`/*note*/\63 olor:R\45 D; padding-left:1em`,
		`background: url(javascript:alert(1)); color: red`,
		`https://example.test/a?b=c#d`,
		`https://www.youtube.com/embed/demo/../watch`,
		`javascript:alert(1)`,
		`http://example.test/insecure`,
	} {
		f.Add(seed)
	}
	cssURIPolicy, err := CompilePolicy(DirectiveMap{
		"HTML.Doctype":             "HTML5",
		"HTML.SafeIframe":          true,
		"URI.SafeIframeRegexp":     `^(?:https?:)?//(?:www\.youtube\.com/embed/|player\.vimeo\.com/video/)`,
		"CSS.AllowedProperties":    []string{"font", "font-size", "font-weight", "font-style", "font-family", "text-decoration", "padding-left", "color", "background-color", "text-align"},
		"AutoFormat.AutoParagraph": false,
		"AutoFormat.RemoveEmpty":   false,
	})
	if err != nil {
		f.Fatal(err)
	}
	httpsOnly, err := CompilePolicy(DirectiveMap{
		"HTML.Doctype":             "HTML5",
		"URI.AllowedSchemes":       []string{"https"},
		"AutoFormat.AutoParagraph": false,
		"AutoFormat.RemoveEmpty":   false,
	})
	if err != nil {
		f.Fatal(err)
	}
	httpsSet := newSet("https")
	f.Fuzz(func(t *testing.T, raw string) {
		safe := decodeUTF8([]byte(raw))
		if out := sanitizeCSS(safe, cssURIPolicy); len(out) <= maxStyleBytes {
			if again := sanitizeCSS(out, cssURIPolicy); again != out {
				t.Fatalf("canonical CSS changed: %q => %q", out, again)
			}
		}
		if uri, ok := validateURI(safe, cssURIPolicy); ok {
			if again, valid := validateURI(uri.value, cssURIPolicy); !valid || again != uri {
				t.Fatalf("canonical URI changed: %#v => %#v", uri, again)
			}
		}
		if frame, ok := iframeURI(safe, cssURIPolicy); ok {
			if again, valid := iframeURI(frame, cssURIPolicy); !valid || frame != again {
				t.Fatalf("canonical iframe URI changed: %q => %q", frame, again)
			}
		}
		literal := escapeAttr.Replace(safe)
		entities := strings.ReplaceAll(safe, `"`, "&quot;")
		for _, fragment := range []string{
			`<p style="` + literal + `">x</p>`,
			`<span style="` + entities + `">x</span>`,
			`<a href="` + literal + `">x</a>`,
			`<a href="` + entities + `">x</a>`,
			`<img src="` + literal + `" alt="x">`,
			`<iframe src="` + literal + `"></iframe>`,
		} {
			if out, err := cssURIPolicy.Clean(fragment); err == nil {
				if again, err := cssURIPolicy.Clean(out); err != nil || again != out {
					t.Fatalf("css/uri fragment not idempotent: %q => %q (%v)", out, again, err)
				}
				checkOutputDOM(t, cssURIPolicy, out, true, false, "", fuzzDefaultSchemes)
			}
		}
		for _, fragment := range []string{
			`<a href="` + literal + `">x</a>`,
			`<a href="` + entities + `">x</a>`,
		} {
			if out, err := httpsOnly.Clean(fragment); err == nil {
				if again, err := httpsOnly.Clean(out); err != nil || again != out {
					t.Fatalf("https-only fragment not idempotent: %q => %q (%v)", out, again, err)
				}
				checkOutputDOM(t, httpsOnly, out, true, false, "", httpsSet)
			}
		}
	})
}
