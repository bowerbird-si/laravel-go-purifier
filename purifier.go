package purifier

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// Version is the version of this Go module implementing PHP's Purifier API.
const Version = "0.1.0"

const (
	maxBytes = 1024 * 1024
	maxDepth = 128
)

// Purifier is the immutable, concurrency-safe equivalent of PHP's configured purifier service.
type Purifier struct {
	config                *Config
	encoding              byteEncoding
	defaultPolicy, engine *Policy
	profiles              map[string]*Policy
}

// New compiles PHP's packaged or application-defined policies.
// A typical service is constructed with New(DefaultConfig()).
func New(cfg *Config) (*Purifier, error) {
	if cfg == nil {
		return nil, ErrMissingConfig
	}
	cfg = cfg.Clone()
	encoding, err := resolveEncoding(cfg.encoding)
	if err != nil {
		return nil, err
	}
	engine, err := compilePolicy(nil, cfg.definitions, cfg.limits)
	if err != nil {
		return nil, err
	}
	p := &Purifier{config: cfg, encoding: encoding, engine: engine, defaultPolicy: engine}
	p.profiles = make(map[string]*Policy, len(cfg.profiles))
	for _, name := range slices.Sorted(maps.Keys(cfg.profiles)) {
		policy, err := compilePolicy(cfg.profiles[name], cfg.definitions, cfg.limits)
		if err != nil {
			return nil, err
		}
		p.profiles[name] = policy
	}
	if policy := p.profiles["default"]; policy != nil {
		p.defaultPolicy = policy
	}
	return p, nil
}

// HasProfile checks for an exact, nonempty name under PHP's settings.
// For example, p.HasProfile("youtube") reports true on DefaultConfig().
func (p *Purifier) HasProfile(name string) bool {
	return p != nil && name != "" && p.profiles[name] != nil
}

// DefaultPolicy returns the stable default policy, like PHP's getInstance.
// For example, p.DefaultPolicy().Clean("<b>Oak</b>") reuses the default policy directly.
func (p *Purifier) DefaultPolicy() *Policy {
	if p == nil {
		return nil
	}
	return p.defaultPolicy
}

// Clean sanitizes a UTF-8 body fragment, like PHP's scalar Purifier::clean.
// Pass nil for the application default, or SelectProfile("youtube") for a named profile.
func (p *Purifier) Clean(input string, sel *PolicySelector) (string, error) {
	policy, err := p.policy(sel)
	if err != nil {
		return "", err
	}
	return policy.Clean(input)
}

func (p *Purifier) policy(sel *PolicySelector) (*Policy, error) {
	if p == nil || p.config == nil || p.defaultPolicy == nil {
		return nil, ErrMissingConfig
	}
	switch {
	case sel == nil:
		return p.defaultPolicy, nil
	case len(sel.inline) != 0:
		return compilePolicy(sel.inline, p.config.definitions, p.config.limits)
	case sel.name != "":
		if policy := p.profiles[sel.name]; policy != nil {
			return policy, nil
		}
		return p.engine, nil
	default:
		return p.defaultPolicy, nil
	}
}

// CleanValue handles PHP's recursive Purifier::clean API for strings, []any,
// map[string]any, and OrderedObject. PHP's ignoreNonStrings controls scalar conversion.
// For example, cleaned, err := p.CleanValue([]any{"<b>Oak</b>", 42}, nil) returns a cleaned copy.
func (p *Purifier) CleanValue(input any, sel *PolicySelector) (any, error) {
	policy, err := p.policy(sel)
	if err != nil {
		return nil, err
	}
	budget := policy.limits.maxBytes
	if !debit(&budget, 1) {
		return nil, ErrResourceLimit
	}
	return cleanValue(policy, input, p.config.ignoreNonStrings, 0, &budget)
}

// CleanWithHook invokes PHP's third-argument callback equivalent for scalars
// with an explicit selector. For example, use SelectDefault() to edit the default
// directives for a single call when finalize is disabled.
func (p *Purifier) CleanWithHook(input any, sel *PolicySelector, hook func(*PolicyEditor) error) (any, error) {
	if p == nil || p.config == nil || p.defaultPolicy == nil {
		return nil, ErrMissingConfig
	}
	if sel == nil || hook == nil {
		return p.CleanValue(input, sel)
	}
	switch input.(type) {
	case []any, map[string]any, OrderedObject:
		return p.CleanValue(input, sel)
	}
	directives := sel.inline
	if len(directives) == 0 {
		name := sel.name
		if name == "" {
			name = "default"
		}
		directives = p.config.profiles[name]
	}
	editor := &PolicyEditor{directives.Clone(), p.config.finalize}
	if err := hook(editor); err != nil {
		return nil, err
	}
	policy, err := compilePolicy(editor.directives, p.config.definitions, p.config.limits)
	if err != nil {
		return nil, err
	}
	budget := policy.limits.maxBytes
	if !debit(&budget, 1) {
		return nil, ErrResourceLimit
	}
	return cleanValue(policy, input, p.config.ignoreNonStrings, 0, &budget)
}

func debit(budget *int, n int) bool {
	if n < 0 || n > *budget {
		return false
	}
	*budget -= n
	return true
}

func cleanValue(policy *Policy, input any, ignore bool, depth int, budget *int) (any, error) {
	if depth > policy.limits.maxDepth {
		return nil, ErrResourceLimit
	}
	switch v := input.(type) {
	case []any:
		// Reserve one unit per child slot before allocating so nested or
		// cyclic slices cannot reserve the same remaining budget twice.
		if !debit(budget, len(v)) {
			return nil, ErrResourceLimit
		}
		out := make([]any, 0, min(len(v), 64))
		for _, item := range v {
			cleaned, err := cleanValue(policy, item, ignore, depth+1, budget)
			if err != nil {
				return nil, err
			}
			out = append(out, cleaned)
		}
		return out, nil
	case map[string]any:
		if !debit(budget, len(v)) {
			return nil, ErrResourceLimit
		}
		out := make(map[string]any, min(len(v), 64))
		for key, item := range v {
			if !debit(budget, len(key)) {
				return nil, ErrResourceLimit
			}
			cleaned, err := cleanValue(policy, item, ignore, depth+1, budget)
			if err != nil {
				return nil, err
			}
			out[key] = cleaned
		}
		return out, nil
	case OrderedObject:
		if !debit(budget, len(v)) {
			return nil, ErrResourceLimit
		}
		out := make(OrderedObject, 0, min(len(v), 64))
		for _, field := range v {
			if !debit(budget, len(field.Key)) {
				return nil, ErrResourceLimit
			}
			cleaned, err := cleanValue(policy, field.Value, ignore, depth+1, budget)
			if err != nil {
				return nil, err
			}
			out = append(out, OrderedField{field.Key, cleaned})
		}
		return out, nil
	}

	source, isString := input.(string)
	if !isString {
		if ignore {
			return input, nil
		}
		source = scalarString(input)
	}
	if !debit(budget, len(source)) {
		return nil, ErrResourceLimit
	}
	out, err := policy.Clean(source)
	if err != nil {
		return nil, err
	}
	if !debit(budget, len(out)) {
		return nil, ErrResourceLimit
	}
	return out, nil
}

func scalarString(input any) string {
	switch v := input.(type) {
	case bool:
		if v {
			return "1"
		}
	case json.Number:
		return string(v)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, uintptr:
		return fmt.Sprint(v)
	case float32:
		return strconv.FormatFloat(float64(v), 'g', -1, 32)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	return ""
}
