package purifier

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// DirectiveMap maps PHP HTMLPurifier_Config directive names to values.
// For example, DirectiveMap{"HTML.Allowed": "p,strong"} restricts the allowed markup.
type DirectiveMap map[string]any

// Clone copies the PHP directives and their nested setting values.
// For example, copy := directives.Clone() isolates per-call edits from shared profiles.
func (d DirectiveMap) Clone() DirectiveMap {
	out := make(DirectiveMap, len(d))
	for key, value := range d {
		out[key] = cloneSetting(value)
	}
	return out
}

func cloneSetting(value any) any {
	switch v := value.(type) {
	case DirectiveMap:
		return v.Clone()
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = cloneSetting(item)
		}
		return out
	case map[string]bool:
		return maps.Clone(v)
	case map[string]string:
		return maps.Clone(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = cloneSetting(item)
		}
		return out
	case [][]any:
		out := make([][]any, len(v))
		for i, row := range v {
			out[i] = cloneSetting(row).([]any)
		}
		return out
	case []string:
		return slices.Clone(v)
	case OrderedObject:
		out := make(OrderedObject, len(v))
		for i, field := range v {
			out[i] = OrderedField{field.Key, cloneSetting(field.Value)}
		}
		return out
	default:
		return value
	}
}

// PolicySelector represents the second argument to PHP's Purifier::clean.
// Its zero value selects the application default.
type PolicySelector struct {
	name   string
	inline DirectiveMap
}

// SelectDefault explicitly selects PHP's default profile, enabling a scalar hook.
// For example, with Config.WithFinalize(false), p.CleanWithHook("<b>Oak</b>", SelectDefault(), hook) edits the default profile.
func SelectDefault() *PolicySelector { return &PolicySelector{} }

// SelectProfile selects a PHP settings profile by name, such as SelectProfile("youtube").
// An unknown nonempty name uses engine defaults.
func SelectProfile(name string) *PolicySelector { return &PolicySelector{name: name} }

// SelectInline replaces PHP's per-call directives. An empty map selects the default.
// For example, SelectInline(DirectiveMap{"HTML.Allowed": "p,b"}) overrides the profile for one call.
func SelectInline(directives DirectiveMap) *PolicySelector {
	return &PolicySelector{inline: directives.Clone()}
}

// OrderedField is a key and value in a PHP-style associative array.
type OrderedField struct {
	// Key is the PHP associative array key, represented as a JSON string.
	Key string
	// Value is the PHP associative array value.
	Value any
}

// OrderedObject represents a PHP associative array in insertion order.
// For example, OrderedObject{{Key: "draft", Value: "<b>Oak</b>"}} preserves its key when cleaned.
type OrderedObject []OrderedField

// MarshalJSON serializes the PHP associative array as a JSON object in field order.
// For example, json.Marshal(OrderedObject{{Key: "a", Value: 1}}) emits {"a":1}.
func (o OrderedObject) MarshalJSON() ([]byte, error) {
	return jsonv2.Marshal(o, json.DefaultOptionsV1())
}

// MarshalJSONTo writes the PHP associative array in insertion order using the
// caller's encoder, which also handles nested values and cycle detection.
// For example, OrderedObject{{Key: "a", Value: 1}}.MarshalJSONTo(enc) writes {"a":1} to enc.
func (o OrderedObject) MarshalJSONTo(out *jsontext.Encoder) error {
	if err := out.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, field := range o {
		if err := out.WriteToken(jsontext.String(field.Key)); err != nil {
			return err
		}
		if err := jsonv2.MarshalEncode(out, field.Value); err != nil {
			return err
		}
	}
	return out.WriteToken(jsontext.EndObject)
}

// Config holds PHP's purifier application settings. Start with DefaultConfig or ConfigFromSettings.
type Config struct {
	limits                     ResourceLimits
	encoding                   string
	finalize, ignoreNonStrings bool
	profiles                   map[string]DirectiveMap
	definitions                definitions
}

// DefaultConfig returns PHP's packaged purifier configuration and profiles.
// For example, p, err := New(DefaultConfig()) initializes a ready-to-use service.
func DefaultConfig() *Config {
	return &Config{limits: DefaultResourceLimits(),
		encoding: "UTF-8", finalize: true,
		profiles: map[string]DirectiveMap{
			"default": {
				"HTML.Doctype":             "HTML 4.01 Transitional",
				"HTML.Allowed":             "div,b,strong,i,em,u,a[href|title],ul,ol,li,p[style],br,span[style],img[src|alt|width|height]",
				"CSS.AllowedProperties":    "font,font-size,font-weight,font-style,font-family,text-decoration,padding-left,color,background-color,text-align",
				"AutoFormat.AutoParagraph": true,
				"AutoFormat.RemoveEmpty":   true,
			},
			"test": {"Attr.EnableID": true},
			"youtube": {
				"HTML.SafeIframe":      true,
				"URI.SafeIframeRegexp": `^(?:https?:)?//(?:www\.youtube\.com/embed/|player\.vimeo\.com/video/)`,
			},
		},
		definitions: definitions{attrs: map[attrKey]attributeRule{
			{"a", "target"}: {kind: "Enum", values: newSet("_blank", "_self", "_parent", "_top")},
		}},
	}
}

// ConfigFromSettings loads PHP's purifier section, merging its top-level defaults.
// For example, ConfigFromSettings(map[string]any{"ignoreNonStrings": true}) keeps scalar numbers.
func ConfigFromSettings(settings map[string]any) (*Config, error) {
	if settings == nil {
		return nil, ErrMissingConfig
	}
	cfg := DefaultConfig()
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		value := settings[key]
		var ok bool
		switch key {
		case "encoding":
			cfg.encoding, ok = value.(string)
		case "finalize":
			cfg.finalize, ok = value.(bool)
		case "ignoreNonStrings":
			cfg.ignoreNonStrings, ok = value.(bool)
		case "cachePath":
			_, ok = value.(string)
		case "cacheFileMode":
			mode, valid := unsignedSetting(value)
			if !valid || mode > 0o7777 {
				return nil, invalid("purifier")
			}
			ok = true
		case "settings":
			profiles, valid := objectSetting(value)
			if !valid {
				return nil, invalid(key)
			}
			defs, err := loadDefinitions(profiles)
			if err != nil {
				return nil, err
			}
			cfg.definitions = defs
			cfg.profiles = make(map[string]DirectiveMap)
			for name, val := range profiles {
				switch name {
				case "custom_definition", "custom_elements", "custom_attributes":
					continue
				}
				profile, valid := objectSetting(val)
				if !valid {
					return nil, invalid(key)
				}
				cfg.profiles[name] = profile.Clone()
			}
			ok = true
		default:
			return nil, invalid("purifier")
		}
		if !ok {
			return nil, invalid(key)
		}
	}
	return cfg, nil
}

// Clone returns a copy of the PHP purifier configuration.
// For example, copy := cfg.Clone() lets callers derive independent service configs.
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	copy := *c
	copy.profiles = make(map[string]DirectiveMap, len(c.profiles))
	for name, directives := range c.profiles {
		copy.profiles[name] = directives.Clone()
	}
	// The compiled definitions are private and read-only.
	return &copy
}

// WithEncoding copies the configuration with PHP's encoding label set, for example "Windows-1252".
func (c *Config) WithEncoding(label string) *Config {
	out := c.Clone()
	if out == nil {
		out = DefaultConfig()
	}
	out.encoding = label
	return out
}

// WithFinalize copies the configuration with PHP's finalize option set.
// For example, DefaultConfig().WithFinalize(false) enables directive edits in CleanWithHook.
func (c *Config) WithFinalize(finalize bool) *Config {
	out := c.Clone()
	if out == nil {
		out = DefaultConfig()
	}
	out.finalize = finalize
	return out
}

// WithIgnoreNonStrings copies the configuration with PHP's ignoreNonStrings option set.
// For example, DefaultConfig().WithIgnoreNonStrings(true) preserves numbers in CleanValue.
func (c *Config) WithIgnoreNonStrings(ignore bool) *Config {
	out := c.Clone()
	if out == nil {
		out = DefaultConfig()
	}
	out.ignoreNonStrings = ignore
	return out
}

// WithProfile copies the configuration and inserts a named profile under PHP's settings.
// For example, DefaultConfig().WithProfile("notes", DirectiveMap{"HTML.Allowed": "p,em"}) registers "notes".
func (c *Config) WithProfile(name string, directives DirectiveMap) *Config {
	out := c.Clone()
	if out == nil {
		out = DefaultConfig()
	}
	out.profiles[name] = directives.Clone()
	return out
}

// Encoding returns PHP's configured encoding label, such as "UTF-8".
func (c *Config) Encoding() string {
	if c == nil {
		return ""
	}
	return c.encoding
}

// Finalize returns PHP's finalize setting (true by default on DefaultConfig()).
func (c *Config) Finalize() bool {
	if c == nil {
		return false
	}
	return c.finalize
}

// IgnoreNonStrings returns PHP's ignoreNonStrings setting (false by default on DefaultConfig()).
func (c *Config) IgnoreNonStrings() bool {
	if c == nil {
		return false
	}
	return c.ignoreNonStrings
}

// PolicyEditor is the per-call configuration view passed to PHP's clean callback equivalent.
type PolicyEditor struct {
	directives DirectiveMap
	finalized  bool
}

// Directives returns a snapshot of the effective PHP directives.
// For example, editor.Directives()["HTML.Allowed"] inspects the current allowlist inside a hook.
func (e *PolicyEditor) Directives() DirectiveMap { return e.directives.Clone() }

// IsFinalized reports whether PHP's finalize setting prohibits edits (true on DefaultConfig()).
func (e *PolicyEditor) IsFinalized() bool { return e.finalized }

// Set changes a PHP directive for this invocation. Values are validated after the hook.
// For example, with Config.WithFinalize(false), editor.Set("HTML.Allowed", "p,strong") narrows allowed elements for one call.
func (e *PolicyEditor) Set(key string, value any) error {
	if e.finalized {
		return ErrFinalizedPolicy
	}
	if e.directives == nil {
		e.directives = make(DirectiveMap)
	}
	e.directives[key] = cloneSetting(value)
	return nil
}

type stringSet map[string]struct{}

func newSet(items ...string) stringSet {
	s := make(stringSet, len(items))
	for _, item := range items {
		s[item] = struct{}{}
	}
	return s
}

func (s stringSet) has(key string) bool {
	_, ok := s[key]
	return ok
}

type attrKey struct{ scope, name string }
type attributeRule struct {
	kind     string
	values   stringSet
	required bool
}
type elementRule struct {
	block, inlineChildren, common bool
}
type definitions struct {
	elements map[string]elementRule
	attrs    map[attrKey]attributeRule
	required map[string][]string
}

func loadDefinitions(settings DirectiveMap) (definitions, error) {
	d := definitions{
		elements: make(map[string]elementRule),
		attrs:    make(map[attrKey]attributeRule),
		required: make(map[string][]string),
	}
	if input, ok := settings["custom_definition"]; ok {
		const key = "settings.custom_definition"
		def, valid := objectSetting(input)
		id, _ := def["id"].(string)
		_, rev := unsignedSetting(def["rev"])
		if !valid || id == "" || !rev {
			return d, invalid(key)
		}
		if debug, exists := def["debug"]; exists {
			if _, ok := debug.(bool); !ok {
				return d, invalid(key)
			}
		}
		if err := d.addElements(def, "elements", key); err != nil {
			return d, err
		}
		if err := d.addAttributes(def, "attributes", key); err != nil {
			return d, err
		}
	}
	if err := d.addElements(settings, "custom_elements", "settings.custom_elements"); err != nil {
		return d, err
	}
	if err := d.addAttributes(settings, "custom_attributes", "settings.custom_attributes"); err != nil {
		return d, err
	}
	for pair, rule := range d.attrs {
		if rule.required {
			d.required[pair.scope] = append(d.required[pair.scope], pair.name)
		}
	}
	return d, nil
}

func (d definitions) addElements(input DirectiveMap, field, key string) error {
	rows, exists := input[field]
	if !exists {
		return nil
	}
	entries, ok := arraySetting(rows)
	if !ok {
		return invalid(key)
	}
	for _, entry := range entries {
		row, _ := arraySetting(entry)
		if len(row) < 4 || len(row) > 5 {
			return invalid(key)
		}
		name, _ := row[0].(string)
		category, _ := row[1].(string)
		children, _ := row[2].(string)
		common, ok := row[3].(string)
		if !validName(name) || !strings.Contains(name, "-") ||
			(category != "Block" && category != "Inline") ||
			(children != "Flow" && children != "Inline") ||
			!ok || (common != "" && common != "Common") {
			return invalid(key)
		}
		d.elements[name] = elementRule{category == "Block", children == "Inline", common == "Common"}
		if len(row) == 5 {
			attrs, ok := objectSetting(row[4])
			if !ok {
				return invalid(key)
			}
			for attr, value := range attrs {
				kind, _ := value.(string)
				if err := d.addAttribute(name, attr, kind, false, key); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (d definitions) addAttributes(input DirectiveMap, field, key string) error {
	rows, exists := input[field]
	if !exists {
		return nil
	}
	entries, ok := arraySetting(rows)
	if !ok {
		return invalid(key)
	}
	for _, entry := range entries {
		row, _ := arraySetting(entry)
		if len(row) < 3 || len(row) > 4 {
			return invalid(key)
		}
		scope, _ := row[0].(string)
		attr, _ := row[1].(string)
		kind, _ := row[2].(string)
		required := false
		if len(row) == 4 {
			required, ok = row[3].(bool)
			if !ok {
				return invalid(key)
			}
		}
		if err := d.addAttribute(scope, attr, kind, required, key); err != nil {
			return err
		}
	}
	return nil
}

var reservedCustomAttrs = newSet(
	"is", "slot", "part", "exportparts", "autofocus", "contenteditable", "accesskey",
	"id", "name", "style", "href", "src", "srcdoc", "rel", "target", "class",
)

func (d definitions) addAttribute(scope, attr, kind string, required bool, key string) error {
	_, custom := d.elements[scope]
	safe := strings.HasPrefix(attr, "data-") || strings.HasPrefix(attr, "aria-") ||
		(custom && !reservedCustomAttrs.has(attr)) ||
		(scope == "a" && attr == "target" && strings.HasPrefix(kind, "Enum#"))
	if (scope != "*" && !validName(scope)) || !validName(attr) || strings.HasPrefix(attr, "on") || !safe {
		return invalid(key)
	}
	rule := attributeRule{kind: kind, required: required}
	switch {
	case kind == "Text" || kind == "CDATA" || kind == "Integer" || kind == "Bool":
	case strings.HasPrefix(kind, "Enum#"):
		rule.kind = "Enum"
		rule.values = newSet()
		for value := range strings.SplitSeq(kind[5:], ",") {
			value = strings.TrimSpace(value)
			if value == "" {
				return invalid(key)
			}
			rule.values[value] = struct{}{}
		}
	default:
		return invalid(key)
	}
	d.attrs[attrKey{scope, attr}] = rule
	return nil
}

// Policy is a compiled, immutable equivalent of PHP's HTMLPurifier_Config and engine.
type Policy struct {
	limits                                               ResourceLimits
	compiled                                             bool
	elements, attributes                                 stringSet
	definitions                                          definitions
	strict, bareVoid, paragraph, removeEmpty, safeIframe bool
	iframePattern                                        *regexp.Regexp
	schemes, css, targets                                stringSet
	enableID, targetBlank, nofollow                      bool
	idPrefix                                             string
}

var allowedSchemes = newSet("http", "https", "mailto", "ftp", "nntp", "news", "tel")

// CompilePolicy compiles PHP directives against engine defaults.
// For example, CompilePolicy(DirectiveMap{"HTML.Allowed": "p"}) permits paragraph markup.
func CompilePolicy(directives DirectiveMap) (*Policy, error) {
	return compilePolicy(directives, DefaultConfig().definitions, DefaultResourceLimits())
}

func compilePolicy(directives DirectiveMap, defs definitions, limits ResourceLimits) (*Policy, error) {
	if err := limits.validate(); err != nil {
		return nil, err
	}
	p := &Policy{limits: limits, compiled: true, definitions: defs, schemes: allowedSchemes}
	if allowed, exists := directives["HTML.Allowed"]; exists {
		text, ok := allowed.(string)
		if !ok {
			return nil, invalid("HTML.Allowed")
		}
		var err error
		p.elements, p.attributes, err = allowedMarkup(text)
		if err != nil {
			return nil, err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(directives)) {
		if err := p.setDirective(key, directives[key]); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (p *Policy) setDirective(key string, value any) error {
	var flag *bool
	var list *stringSet
	switch key {
	case "HTML.Allowed", "Core.Encoding", "Cache.SerializerPath", "Cache.SerializerPermissions":
		return nil
	case "HTML.AllowedElements":
		list = &p.elements
	case "HTML.AllowedAttributes":
		list = &p.attributes
	case "URI.AllowedSchemes":
		list = &p.schemes
	case "CSS.AllowedProperties":
		list = &p.css
	case "Attr.AllowedFrameTargets":
		list = &p.targets
	case "HTML.SafeIframe":
		flag = &p.safeIframe
	case "AutoFormat.AutoParagraph":
		flag = &p.paragraph
	case "AutoFormat.RemoveEmpty":
		flag = &p.removeEmpty
	case "Attr.EnableID":
		flag = &p.enableID
	case "HTML.TargetBlank":
		flag = &p.targetBlank
	case "HTML.Nofollow":
		flag = &p.nofollow
	case "HTML.Doctype":
		switch value {
		case "HTML 4.01 Strict":
			p.strict, p.bareVoid = true, true
		case "HTML 4.01 Transitional", "XHTML 1.0 Transitional":
		case "XHTML 1.0 Strict", "XHTML 1.1":
			p.strict = true
		case "HTML5":
			p.bareVoid = true
		default:
			return invalid(key)
		}
		return nil
	case "URI.SafeIframeRegexp":
		if value == nil {
			return nil
		}
		pattern, ok := value.(string)
		if !ok {
			return invalid(key)
		}
		var err error
		p.iframePattern, err = compileIframePattern(pattern)
		return err
	case "Attr.IDPrefix":
		text, ok := value.(string)
		if !ok || (text != "" && !validID(text)) {
			return invalid(key)
		}
		p.idPrefix = text
		return nil
	default:
		return invalid("directive")
	}
	if flag != nil {
		set, ok := value.(bool)
		if !ok {
			return invalid(key)
		}
		*flag = set
		return nil
	}
	values, ok := directiveList(value)
	if !ok {
		return invalid(key)
	}
	normalized := newSet()
	for name := range values {
		if key != "Attr.AllowedFrameTargets" {
			name = asciiLower(name)
		}
		switch key {
		case "HTML.AllowedElements":
			if !validName(name) {
				return invalid(key)
			}
		case "HTML.AllowedAttributes":
			name, ok = scopedAttr(name)
			if !ok {
				return invalid(key)
			}
		case "URI.AllowedSchemes":
			if !allowedSchemes.has(name) {
				return invalid(key)
			}
		}
		normalized[name] = struct{}{}
	}
	*list = normalized
	return nil
}

func (p *Policy) permitsElement(tag string) bool {
	return p.elements == nil || p.elements.has(tag)
}

func (p *Policy) permitsAttr(tag, attr string) bool {
	return p.attributes == nil || p.attributes.has(tag+"."+attr) || p.attributes.has("*."+attr)
}

func compileIframePattern(pattern string) (*regexp.Regexp, error) {
	if tail, ok := strings.CutPrefix(pattern, "%"); ok {
		pattern, ok = strings.CutSuffix(tail, "%")
		if !ok {
			return nil, ErrInvalidIframePattern
		}
	}
	if len(pattern) > 4096 || !(strings.HasPrefix(pattern, "^") || strings.HasPrefix(pattern, `\A`)) {
		return nil, ErrInvalidIframePattern
	}
	expr, err := regexp.Compile(pattern)
	if err != nil {
		return nil, ErrInvalidIframePattern
	}
	return expr, nil
}

func allowedMarkup(input string) (stringSet, stringSet, error) {
	const key = "HTML.Allowed"
	elements, attrs := newSet(), newSet()
	for item := range strings.SplitSeq(input, ",") {
		item = asciiLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		tag, names, scoped := strings.Cut(item, "[")
		if !validName(tag) {
			return nil, nil, invalid(key)
		}
		elements[tag] = struct{}{}
		if scoped {
			names, ok := strings.CutSuffix(names, "]")
			if !ok {
				return nil, nil, invalid(key)
			}
			for attr := range strings.SplitSeq(names, "|") {
				attr, ok := scopedAttr(tag + "." + strings.TrimSpace(attr))
				if !ok {
					return nil, nil, invalid(key)
				}
				attrs[attr] = struct{}{}
			}
		}
	}
	return elements, attrs, nil
}

func scopedAttr(name string) (string, bool) {
	tag, attr, ok := strings.Cut(name, ".")
	if !ok {
		tag, attr = "*", name
	}
	return tag + "." + attr, (tag == "*" || validName(tag)) && validName(attr)
}

func directiveList(input any) (stringSet, bool) {
	switch v := input.(type) {
	case string:
		out := newSet()
		for item := range strings.SplitSeq(v, ",") {
			if item = strings.TrimSpace(item); item != "" {
				out[item] = struct{}{}
			}
		}
		return out, true
	case []string:
		return newSet(v...), true
	case []any:
		out := newSet()
		for _, item := range v {
			name, ok := item.(string)
			if !ok {
				return nil, false
			}
			out[name] = struct{}{}
		}
		return out, true
	case map[string]bool:
		out := newSet()
		for name, include := range v {
			if include {
				out[name] = struct{}{}
			}
		}
		return out, true
	}
	object, ok := objectSetting(input)
	if !ok {
		return nil, false
	}
	out := newSet()
	for name, item := range object {
		include, ok := item.(bool)
		if !ok {
			return nil, false
		}
		if include {
			out[name] = struct{}{}
		}
	}
	return out, true
}

func objectSetting(input any) (DirectiveMap, bool) {
	switch val := input.(type) {
	case DirectiveMap:
		return val, true
	case map[string]any:
		return val, true
	case map[string]string:
		out := make(DirectiveMap, len(val))
		for key, value := range val {
			out[key] = value
		}
		return out, true
	case OrderedObject:
		out := make(DirectiveMap, len(val))
		for _, field := range val {
			out[field.Key] = field.Value
		}
		return out, true
	default:
		return nil, false
	}
}

func arraySetting(input any) ([]any, bool) {
	switch val := input.(type) {
	case []any:
		return val, true
	case [][]any:
		return boxSlice(val), true
	case []string:
		return boxSlice(val), true
	default:
		return nil, false
	}
}

func boxSlice[T any](items []T) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

func unsignedSetting(input any) (uint64, bool) {
	switch v := input.(type) {
	case int:
		return uint64(v), v >= 0
	case int8:
		return uint64(v), v >= 0
	case int16:
		return uint64(v), v >= 0
	case int32:
		return uint64(v), v >= 0
	case int64:
		return uint64(v), v >= 0
	case uint:
		return uint64(v), true
	case uint8:
		return uint64(v), true
	case uint16:
		return uint64(v), true
	case uint32:
		return uint64(v), true
	case uint64:
		return v, true
	case uintptr:
		return uint64(v), true
	case json.Number:
		n, err := strconv.ParseUint(string(v), 10, 64)
		return n, err == nil
	case float32:
		return unsignedSetting(float64(v))
	case float64:
		if v >= 0 && v < 0x1p64 && v == math.Trunc(v) {
			return uint64(v), true
		}
	}
	return 0, false
}

func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			out := []byte(s)
			for j := i; j < len(out); j++ {
				if out[j] >= 'A' && out[j] <= 'Z' {
					out[j] += 'a' - 'A'
				}
			}
			return string(out)
		}
	}
	return s
}

func asciiLetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }
func asciiDigit(c byte) bool  { return c >= '0' && c <= '9' }
func asciiAlnum(c byte) bool  { return asciiLetter(c) || asciiDigit(c) }

func validName(s string) bool {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || asciiDigit(c) || c == '-') {
			return false
		}
	}
	return true
}

func validID(s string) bool {
	if s == "" || !asciiLetter(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !asciiAlnum(s[i]) && !strings.ContainsRune("_-:.", rune(s[i])) {
			return false
		}
	}
	return true
}
