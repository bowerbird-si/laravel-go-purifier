package purifier

import (
	"errors"
	"strings"
	"testing"
)

func TestResourceLimits(t *testing.T) {
	d := DefaultResourceLimits()
	if d.MaxBytes() != 1<<20 || d.MaxNodes() != 8192 || d.MaxMarkup() != 8192 || d.MaxTagAttrs() != 128 || d.MaxTotalAttrs() != 8192 || d.MaxDepth() != 128 {
		t.Fatal(d)
	}
	cfg := DefaultConfig()
	policy := mustPurifier(t, cfg).DefaultPolicy()
	for _, tc := range []struct {
		set     func(int) ResourceLimits
		ceiling int
	}{
		{d.WithMaxBytes, 64 << 20}, {d.WithMaxNodes, 1 << 20}, {d.WithMaxMarkup, 1 << 20}, {d.WithMaxTagAttrs, 4096}, {d.WithMaxTotalAttrs, 1 << 20}, {d.WithMaxDepth, 512},
	} {
		for _, n := range []int{-1, 0, 1, tc.ceiling, tc.ceiling + 1} {
			l := tc.set(n)
			c := cfg.WithResourceLimits(l)
			p, err := New(c)
			copyPolicy, perr := policy.WithResourceLimits(l)
			if n < 1 || n > tc.ceiling {
				if !errors.Is(err, ErrInvalidSetting) || !errors.Is(perr, ErrInvalidSetting) {
					t.Fatalf("%v: %v %v", l, err, perr)
				}
			} else if err != nil || perr != nil || p.ResourceLimits() != l || c.ResourceLimits() != l || copyPolicy.ResourceLimits() != l || p.DefaultPolicy().ResourceLimits() != l {
				t.Fatalf("%v: %v %v", l, err, perr)
			}
		}
	}
	if cfg.ResourceLimits() != d || policy.ResourceLimits() != d {
		t.Fatal("changed original")
	}
}

func TestBudgetAcrossSelectors(t *testing.T) {
	d := DefaultResourceLimits()
	for _, tc := range []struct {
		l     ResourceLimits
		input string
	}{
		{d.WithMaxBytes(3), "four"}, {d.WithMaxNodes(1), "<b>x</b>"}, {d.WithMaxMarkup(1), "<b>x</b>"}, {d.WithMaxDepth(1), "<b><i>x</i></b>"}, {d.WithMaxTagAttrs(1), "<b a b>x</b>"}, {d.WithMaxTotalAttrs(1), "<b a><i b>x</i></b>"},
	} {
		p := mustPurifier(t, DefaultConfig().WithResourceLimits(tc.l))
		check := func(err error) {
			t.Helper()
			if !errors.Is(err, ErrResourceLimit) {
				t.Fatalf("%v %q: %v", tc.l, tc.input, err)
			}
		}
		for _, sel := range []*PolicySelector{nil, SelectProfile("test"), SelectProfile("missing"), SelectInline(DirectiveMap{"HTML.Allowed": "b"})} {
			_, err := p.Clean(tc.input, sel)
			check(err)
		}
		_, err := p.DefaultPolicy().Clean(tc.input)
		check(err)
		_, err = p.CleanValue(tc.input, nil)
		check(err)
		_, err = p.CleanWithHook(tc.input, SelectDefault(), func(*PolicyEditor) error { return nil })
		check(err)
		_, err = p.CleanBytes([]byte(tc.input), nil)
		check(err)
	}
	p := mustPurifier(t, DefaultConfig().WithResourceLimits(d.WithMaxDepth(1)))
	if _, err := p.CleanValue([]any{[]any{"x"}}, nil); !errors.Is(err, ErrResourceLimit) {
		t.Fatal(err)
	}
	p = mustPurifier(t, DefaultConfig().WithResourceLimits(d.WithMaxBytes(10)))
	if _, err := p.CleanValue([]any{"abcd"}, SelectProfile("test")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CleanValue([]any{"abcd", ""}, SelectProfile("test")); !errors.Is(err, ErrResourceLimit) {
		t.Fatal(err)
	}
	gb := mustPurifier(t, DefaultConfig().WithEncoding("GB18030").WithResourceLimits(d.WithMaxBytes(10)))
	if _, err := gb.CleanBytes([]byte("\x84\x31\xa4\x37"), nil); !errors.Is(err, ErrResourceLimit) {
		t.Fatal(err)
	}
	large := strings.Repeat("x", maxBytes+1)
	p = mustPurifier(t, DefaultConfig().WithResourceLimits(d.WithMaxBytes(len(large)+7)))
	assertClean(t, p, large, nil, "<p>"+large+"</p>")
}
