package laravelpurifier_test

import (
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

func TestCookbookWikiProfile(t *testing.T) {
	t.Parallel()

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
		t.Fatal(err)
	}
	sel := purifier.SelectProfile("wiki")
	input := `<h2 id="intro">Guide</h2><p id="intro">Read <a href="https://example.test/docs">docs</a> or <a href="http://insecure.test/">plain</a><script>alert(1)</script></p>`
	cleaned, err := p.Clean(input, sel)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<h2 id="doc-intro">Guide</h2>`, `<p>Read `, `href="https://example.test/docs"`, `target="_blank"`, `noopener`, `nofollow`} {
		if !strings.Contains(cleaned, want) {
			t.Fatalf("missing %q in %q", want, cleaned)
		}
	}
	for _, unwanted := range []string{"http://insecure.test/", "<script"} {
		if strings.Contains(cleaned, unwanted) {
			t.Fatalf("unexpected %q in %q", unwanted, cleaned)
		}
	}
	again, err := p.Clean(cleaned, sel)
	if err != nil || again != cleaned {
		t.Fatalf("wiki clean not idempotent: %q => %q (%v)", cleaned, again, err)
	}
}

func TestCookbookVideoEmbeds(t *testing.T) {
	t.Parallel()

	p, err := purifier.New(purifier.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	youtube := purifier.SelectProfile("youtube")

	valid := `<iframe src="https://www.youtube.com/embed/demo123"></iframe>`
	out, err := p.Clean(valid, youtube)
	if err != nil || out != valid {
		t.Fatalf("got %q (%v), want %q", out, err, valid)
	}

	spoofed := `<iframe src="https://www.youtube.com.evil.example/embed/demo123"></iframe>`
	out, err = p.Clean(spoofed, youtube)
	if err != nil || out != "<iframe></iframe>" {
		t.Fatalf("got %q (%v), want empty iframe", out, err)
	}

	_, err = p.Clean("<iframe></iframe>", purifier.SelectInline(purifier.DirectiveMap{
		"HTML.SafeIframe":      true,
		"URI.SafeIframeRegexp": `player\.example\.test`,
	}))
	if !errors.Is(err, purifier.ErrInvalidIframePattern) {
		t.Fatalf("got %v, want ErrInvalidIframePattern", err)
	}

	custom := purifier.SelectInline(purifier.DirectiveMap{
		"HTML.SafeIframe":      true,
		"URI.SafeIframeRegexp": `^https://player\.example\.test/embed/`,
	})
	frame := `<iframe src="https://player.example.test/embed/clip"></iframe>`
	out, err = p.Clean(frame, custom)
	if err != nil || out != frame {
		t.Fatalf("got %q (%v), want %q", out, err, frame)
	}
}

func TestCookbookStructuredPayload(t *testing.T) {
	t.Parallel()

	cfg := purifier.DefaultConfig().WithIgnoreNonStrings(true)
	p, err := purifier.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	payload := purifier.OrderedObject{
		{Key: "title", Value: "<strong>Field notes</strong><script>bad()</script>"},
		{Key: "revision", Value: 3},
		{Key: "published", Value: true},
		{Key: "tags", Value: []any{"<em>Go</em>", "<b>HTML</b>"}},
	}
	cleaned, err := p.CleanValue(payload, nil)
	if err != nil {
		t.Fatal(err)
	}
	obj := cleaned.(purifier.OrderedObject)
	if obj[0].Value != "<p><strong>Field notes</strong></p>" || obj[1].Value != 3 || obj[2].Value != true {
		t.Fatalf("unexpected cleaned object: %#v", obj)
	}
	tags := obj[3].Value.([]any)
	if tags[0] != "<p><em>Go</em></p>" || tags[1] != "<p><b>HTML</b></p>" {
		t.Fatalf("unexpected tags: %#v", tags)
	}
}

func TestCookbookPerCallHook(t *testing.T) {
	t.Parallel()

	cfg := purifier.DefaultConfig().WithFinalize(false)
	p, err := purifier.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cleaned, err := p.CleanWithHook("<b>Oak</b><p>Pine</p>", purifier.SelectDefault(), func(editor *purifier.PolicyEditor) error {
		return editor.Set("HTML.Allowed", "b,i")
	})
	if err != nil {
		t.Fatal(err)
	}
	if cleaned != "<b>Oak</b>Pine" {
		t.Fatalf("got %q, want %q", cleaned, "<b>Oak</b>Pine")
	}
	defaultOut, err := p.Clean("<b>Oak</b>", nil)
	if err != nil || defaultOut != "<p><b>Oak</b></p>" {
		t.Fatalf("default policy mutated: %q (%v)", defaultOut, err)
	}
}

func TestCookbookCustomCallout(t *testing.T) {
	t.Parallel()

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
		t.Fatal(err)
	}
	p, err := purifier.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	in := `<note-callout tone="info" data-revision="7"><strong>Tip</strong></note-callout><note-callout>Missing tone</note-callout>`
	out, err := p.Clean(in, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `<note-callout tone="info" data-revision="7"><strong>Tip</strong></note-callout>`
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestCookbookLaravelRouteAndCasts(t *testing.T) {
	t.Parallel()

	opts := laravel.Options{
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

	client := laraveltest.New(t, opts)
	client.PostJSON("/api/notes", map[string]string{
		"profile": "notes",
		"html":    "<p><strong>Note</strong><script>alert(1)</script></p>",
	}).AssertOK().AssertSee("<p><strong>Note</strong></p>")

	client.PostJSON("/api/notes", map[string]string{
		"profile": "",
		"html":    "<strong>Default note</strong>",
	}).AssertOK().AssertSee("<p><strong>Default note</strong></p>")

	client.PostJSON("/api/notes", map[string]string{
		"profile": "missing",
		"html":    "<p>Note</p>",
	}).AssertStatus(http.StatusUnprocessableEntity)
}
