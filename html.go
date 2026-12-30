package purifier

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	maxMarkup     = 8192
	maxTagAttrs   = 128
	maxTotalAttrs = 8192
	maxNodes      = 8192

	maxPasses = 4
)

var (
	voidTags  = newSet("area", "br", "col", "hr", "img", "source", "track", "wbr")
	blockTags = newSet(
		"address", "article", "aside", "blockquote", "caption", "center", "colgroup", "dd", "details",
		"div", "dl", "dt", "figcaption", "figure", "footer", "h1", "h2", "h3", "h4", "h5", "h6",
		"header", "hr", "li", "main", "nav", "ol", "p", "pre", "section", "summary", "table", "tbody",
		"td", "tfoot", "th", "thead", "tr", "ul",
	)
	inlineTags = newSet(
		"a", "abbr", "area", "audio", "b", "bdi", "bdo", "big", "br", "cite", "code", "col", "del",
		"dfn", "em", "i", "iframe", "img", "ins", "kbd", "mark", "q", "rp", "rt", "ruby", "s", "samp",
		"small", "source", "span", "strike", "strong", "sub", "sup", "time", "track", "tt", "u", "var",
		"video", "wbr",
	)
	transitionalTags = newSet("big", "center", "s", "strike", "tt", "u", "iframe")
	trashTags        = newSet(
		"applet", "base", "embed", "frame", "frameset", "link", "math", "meta", "noembed", "noframes",
		"noscript", "object", "plaintext", "script", "style", "svg", "template", "textarea", "title",
		"xmp", "form", "input", "select", "button", "option", "optgroup",
	)
	trackedTags = newSet("tbody", "p", "a", "b", "big", "em", "i", "s", "small", "strike", "strong", "tt", "u")
)

// Clean sanitizes a UTF-8 body fragment with the compiled PHP policy equivalent.
func (p *Policy) Clean(input string) (string, error) {
	if p == nil || !p.compiled {
		return "", ErrMissingConfig
	}
	if len(input) > p.limits.maxBytes {
		return "", ErrResourceLimit
	}
	if !utf8.ValidString(input) {
		input = decodeUTF8([]byte(input))
	}
	for i := 0; i < maxPasses; i++ {
		next, err := sanitizeHTML(p, input)
		if err != nil {
			return "", err
		}
		if next == input {
			return next, nil
		}
		input = next
	}
	return "", ErrUnstableFragment
}

type cleanNode struct {
	tag                   string
	attrs                 []html.Attribute
	text                  []string
	children              []*cleanNode
	block, inlineChildren bool
}

type sanitizeVisit struct {
	source         *html.Node
	parent, finish *cleanNode
}

func sanitizeHTML(p *Policy, input string) (string, error) {
	if !p.limits.withinTokenBudget(input) {
		return "", ErrResourceLimit
	}
	source, err := parseBody(input)
	if err != nil {
		return "", err
	}
	if !p.limits.withinDOMBudget(source) {
		return "", ErrResourceLimit
	}
	explicit := explicitElements(input, source)
	root := &cleanNode{block: true}
	var walk []sanitizeVisit
	for _, node := range slices.Backward(source) {
		walk = append(walk, sanitizeVisit{source: node, parent: root})
	}
	ids := newSet()
	for len(walk) > 0 {
		visit := walk[len(walk)-1]
		walk = walk[:len(walk)-1]
		parent := visit.parent
		if node := visit.finish; node != nil {
			if !p.removeEmpty || keepNonempty(node) {
				parent.children = append(parent.children, node)
			}
			continue
		}

		node := visit.source
		switch node.Type {
		case html.TextNode:
			appendText(parent, node.Data)
			continue
		case html.ElementNode:
		default:
			continue
		}
		tag := node.Data
		if node.Namespace != "" || trashTags.has(tag) || tag == "iframe" && !p.safeIframe {
			continue
		}
		order, sourceTag := explicit[node]
		custom, defined := p.definitions.elements[tag]
		block := blockTags.has(tag) || custom.block
		if (!trackedTags.has(tag) || sourceTag) &&
			(block || inlineTags.has(tag) || defined) &&
			(!p.strict || !transitionalTags.has(tag)) && p.permitsElement(tag) &&
			!(block && parent.inlineChildren) {
			attrs := node.Attr
			if order != nil {
				attrs = order
			}
			filtered, ok := sanitizeAttrs(p, tag, attrs, ids)
			if !ok {
				continue
			}
			child := &cleanNode{
				tag: tag, attrs: filtered, block: block,
				inlineChildren: parent.inlineChildren || custom.inlineChildren,
			}
			walk = append(walk, sanitizeVisit{parent: parent, finish: child})
			parent = child
		} else if tag == "iframe" {
			continue
		}
		for child := node.LastChild; child != nil; child = child.PrevSibling {
			walk = append(walk, sanitizeVisit{source: child, parent: parent})
		}
	}

	if p.paragraph && p.permitsElement("p") {
		if err := p.limits.autoParagraph(root); err != nil {
			return "", err
		}
	}
	return p.limits.serializeHTML(root, p.bareVoid)
}

func parseBody(input string) ([]*html.Node, error) {
	context := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(input), context)
	// x/net returns the open-element cap error without an exported sentinel.
	if err != nil && err.Error() == "html: open stack of elements exceeds 512 nodes" {
		return nil, ErrResourceLimit
	}
	return nodes, err
}

type domVisit struct {
	node  *html.Node
	depth int
}

func (l ResourceLimits) withinDOMBudget(root []*html.Node) bool {
	// Include the document, HTML root and fragment context used by the parser.
	nodes, payload := 3, 0
	var walk []domVisit
	for _, node := range root {
		walk = append(walk, domVisit{node, 2})
	}
	for len(walk) > 0 {
		visit := walk[len(walk)-1]
		walk = walk[:len(walk)-1]
		node := visit.node
		nodes++
		if node.Type == html.ElementNode && node.DataAtom == atom.Template && node.Namespace == "" {
			nodes++ // HTML template contents have a separate fragment root.
		}
		if nodes > l.maxNodes || visit.depth > l.maxDepth || len(node.Attr) > l.maxTagAttrs {
			return false
		}
		payload += len(node.Data)
		for _, attr := range node.Attr {
			payload += len(attr.Namespace) + len(attr.Key) + len(attr.Val)
		}
		if payload > 2*l.maxBytes {
			return false
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk = append(walk, domVisit{child, visit.depth + 1})
		}
	}
	return true
}

// Check every potential opener, even within quotes, comments, and raw text.
// Charge overlapping candidates to one scan budget.
func (l ResourceLimits) withinTokenBudget(input string) bool {
	if len(input) > l.maxBytes {
		return false
	}
	angles, attrsLeft, scanLeft := 0, l.maxTotalAttrs, 4*l.maxBytes
	for i := 0; i < len(input); i++ {
		if input[i] != '<' {
			continue
		}
		angles++
		if angles > l.maxMarkup {
			return false
		}
		tail := strings.TrimPrefix(input[i+1:], "/")
		if tail != "" && asciiLetter(tail[0]) && !l.withinTagBudget(tail, &attrsLeft, &scanLeft) {
			return false
		}
	}
	return true
}

func (l ResourceLimits) withinTagBudget(input string, attrsLeft, scanLeft *int) bool {
	const (
		tagName = iota
		beforeAttr
		attrName
		afterAttr
		beforeValue
		quoted
		unquoted
	)
	state, attrs := tagName, 0
	var quote byte
	for i := 0; i < len(input); i++ {
		if !debit(scanLeft, 1) {
			return false
		}
		c := input[i]
		if c == '>' && state != quoted {
			return true
		}
		space := htmlSpace(rune(c))
		switch state {
		case tagName:
			if space || c == '/' {
				state = beforeAttr
			}
		case beforeAttr, afterAttr:
			switch {
			case c == '/':
				state = beforeAttr
			case space:
			case c == '=' && state == afterAttr:
				state = beforeValue
			default:
				attrs++
				if attrs > l.maxTagAttrs || !debit(attrsLeft, 1) {
					return false
				}
				state = attrName
			}
		case attrName:
			switch {
			case space:
				state = afterAttr
			case c == '/':
				state = beforeAttr
			case c == '=':
				state = beforeValue
			}
		case beforeValue:
			switch {
			case space:
			case c == '\'' || c == '"':
				state, quote = quoted, c
			default:
				state = unquoted
			}
		case quoted:
			if c == quote {
				state = beforeAttr
			}
		case unquoted:
			if space {
				state = beforeAttr
			}
		}
	}
	return true
}

type sourceTag struct {
	tag   string
	attrs []html.Attribute
	end   int
}

func explicitElements(input string, roots []*html.Node) map[*html.Node][]html.Attribute {
	z := html.NewTokenizer(strings.NewReader(input))
	sources := make(map[string][]sourceTag)
	var starts []sourceTag
	offset := 0
	for kind := z.Next(); kind != html.ErrorToken; kind = z.Next() {
		offset += len(z.Raw())
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := z.Token()
		if !trackedTags.has(token.Data) {
			continue
		}
		start := sourceTag{token.Data, token.Attr, offset}
		key := tagSignature(start.tag, start.attrs)
		sources[key] = append(sources[key], start)
		starts = append(starts, start)
	}

	if len(starts) == 0 {
		return nil
	}
	if annotated, ok := locateSourceTags(input, roots, starts); ok {
		return annotated
	}

	// Some insertion modes ignore a source start tag and then place its
	// witness differently. If the witness parse changes the tree, fall back
	// to correlating the original tree with the source names and attributes.
	out := make(map[*html.Node][]html.Attribute)
	var walk []*html.Node
	for _, node := range slices.Backward(roots) {
		walk = append(walk, node)
	}
	for len(walk) > 0 {
		node := walk[len(walk)-1]
		walk = walk[:len(walk)-1]
		if node.Type == html.ElementNode && node.Namespace == "" && trackedTags.has(node.Data) {
			key := tagSignature(node.Data, node.Attr)
			queue := sources[key]
			if len(queue) != 0 {
				out[node] = uniqueAttrs(queue[0].attrs)
				sources[key] = queue[1:]
			}
		}
		for child := node.LastChild; child != nil; child = child.PrevSibling {
			walk = append(walk, child)
		}
	}
	return out
}

func uniqueAttrs(attrs []html.Attribute) []html.Attribute {
	seen := newSet()
	out := make([]html.Attribute, 0, len(attrs))
	for _, attr := range attrs {
		if !seen.has(attr.Key) {
			out = append(out, attr)
			seen[attr.Key] = struct{}{}
		}
	}
	return out
}

func attrOrder(a, b html.Attribute) int {
	if order := strings.Compare(a.Namespace, b.Namespace); order != 0 {
		return order
	}
	if order := strings.Compare(a.Key, b.Key); order != 0 {
		return order
	}
	return strings.Compare(a.Val, b.Val)
}

func tagSignature(tag string, attrs []html.Attribute) string {
	sorted := slices.Clone(attrs)
	slices.SortFunc(sorted, attrOrder)
	var key strings.Builder
	key.WriteString(tag)
	for _, attr := range sorted {
		key.WriteByte(0)
		key.WriteString(attr.Key)
		key.WriteByte(0)
		key.WriteString(strconv.Itoa(len(attr.Val)))
		key.WriteByte(':')
		key.WriteString(attr.Val)
	}
	return key.String()
}

// Place a comment just after each tracked
// opening tag in a separate parse. The comment identifies the element that
// received the start tag; formatting reconstruction copies only attributes.
// Accept the provenance only when removing the comments gives the original DOM.
func locateSourceTags(input string, roots []*html.Node, starts []sourceTag) (map[*html.Node][]html.Attribute, bool) {
	const base = "purifier-source:"
	used := newSet()
	for part := range strings.SplitSeq(input, base) {
		name, _, ok := strings.Cut(part, ":")
		if ok && len(name) <= 6 {
			used[name] = struct{}{}
		}
	}
	nonce := 0
	for used.has(strconv.Itoa(nonce)) {
		nonce++
	}
	prefix := base + strconv.Itoa(nonce) + ":"
	var marked strings.Builder
	previous := 0
	for i, start := range starts {
		marked.WriteString(input[previous:start.end])
		marked.WriteString("<!--" + prefix)
		marked.WriteString(strconv.Itoa(i))
		marked.WriteString("-->")
		previous = start.end
	}
	marked.WriteString(input[previous:])
	annotated, err := parseBody(marked.String())
	if err != nil {
		return nil, false
	}

	markerIndex := func(node *html.Node) int {
		if node.Type != html.CommentNode {
			return -1
		}
		integer, ok := strings.CutPrefix(node.Data, prefix)
		if !ok {
			return -1
		}
		index, err := strconv.Atoi(integer)
		if err != nil || index < 0 || index >= len(starts) {
			return -1
		}
		return index
	}

	type pair struct{ source, other *html.Node }
	var walk []pair
	for i, next := len(roots)-1, len(annotated)-1; i >= 0 || next >= 0; next-- {
		if next >= 0 && markerIndex(annotated[next]) >= 0 {
			continue
		}
		if i < 0 || next < 0 {
			return nil, false
		}
		walk = append(walk, pair{roots[i], annotated[next]})
		i--
	}
	explicit := make(map[*html.Node][]html.Attribute)
	for len(walk) > 0 {
		current := walk[len(walk)-1]
		walk = walk[:len(walk)-1]
		node, other := current.source, current.other
		if node.Type != other.Type || node.Data != other.Data || node.Namespace != other.Namespace ||
			!slices.Equal(node.Attr, other.Attr) {
			return nil, false
		}
		a := node.LastChild
		for b := other.LastChild; b != nil; b = b.PrevSibling {
			if index := markerIndex(b); index >= 0 {
				start := starts[index]
				if node.Type == html.ElementNode && node.Namespace == "" && node.Data == start.tag &&
					tagSignature(node.Data, node.Attr) == tagSignature(start.tag, start.attrs) {
					explicit[node] = uniqueAttrs(start.attrs)
				}
				continue
			}
			if a == nil {
				return nil, false
			}
			walk = append(walk, pair{a, b})
			a = a.PrevSibling
		}
		if a != nil {
			return nil, false
		}
	}
	return explicit, true
}

func htmlSpace(c rune) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func appendText(parent *cleanNode, text string) {
	if text == "" {
		return
	}
	if n := len(parent.children); n > 0 && parent.children[n-1].tag == "" {
		last := parent.children[n-1]
		last.text = append(last.text, text)
		return
	}
	parent.children = append(parent.children, &cleanNode{text: []string{text}})
}

func meaningful(node *cleanNode) bool {
	if node.tag != "" {
		return true
	}
	for _, text := range node.text {
		if strings.TrimFunc(text, htmlSpace) != "" {
			return true
		}
	}
	return false
}

func keepNonempty(node *cleanNode) bool {
	if voidTags.has(node.tag) || node.tag == "iframe" || attrIndex(node.attrs, "id") >= 0 || attrIndex(node.attrs, "src") >= 0 {
		return true
	}
	return slices.ContainsFunc(node.children, meaningful)
}

func (l ResourceLimits) autoParagraph(root *cleanNode) error {
	original := root.children
	root.children = nil
	nodesLeft := l.maxNodes
	chargeNode := func() error {
		if !debit(&nodesLeft, 1) {
			return ErrResourceLimit
		}
		return nil
	}
	var run []*cleanNode
	push := func(node *cleanNode) error {
		if n := len(root.children); n > 0 && root.children[n-1].tag == "p" {
			if err := chargeNode(); err != nil {
				return err
			}
			appendText(root, "\n\n")
		}
		if err := chargeNode(); err != nil {
			return err
		}
		root.children = append(root.children, node)
		return nil
	}
	flush := func() error {
		if len(run) == 0 {
			return nil
		}
		if first := run[0]; first.tag == "" {
			first.text = []string{strings.TrimLeftFunc(strings.Join(first.text, ""), htmlSpace)}
		}
		if last := run[len(run)-1]; last.tag == "" {
			last.text = []string{strings.TrimRightFunc(strings.Join(last.text, ""), htmlSpace)}
		}
		if slices.ContainsFunc(run, meaningful) {
			if err := push(&cleanNode{tag: "p", children: run, block: true, inlineChildren: true}); err != nil {
				return err
			}
			run = nil
		} else {
			run = run[:0]
		}
		return nil
	}
	add := func(text string) error {
		if text != "" {
			if err := chargeNode(); err != nil {
				return err
			}
			run = append(run, &cleanNode{text: []string{text}})
		}
		return nil
	}
	for _, child := range original {
		switch {
		case child.block:
			if err := flush(); err != nil {
				return err
			}
			if err := push(child); err != nil {
				return err
			}
		case child.tag != "":
			if err := chargeNode(); err != nil {
				return err
			}
			run = append(run, child)
		default:
			text := strings.Join(child.text, "")
			start, newline := 0, -1
			for i, ch := range text {
				if ch == '\n' {
					if newline >= 0 {
						if err := add(text[start:newline]); err != nil {
							return err
						}
						if err := flush(); err != nil {
							return err
						}
						start, newline = i+1, -1
					} else {
						newline = i
					}
				} else if !htmlSpace(ch) {
					newline = -1
				}
			}
			if err := add(text[start:]); err != nil {
				return err
			}
		}
	}
	return flush()
}

var (
	escapeText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	escapeAttr = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")
)

func containsIframeEndTag(text string) bool {
	lower := asciiLower(text)
	for offset := 0; offset < len(lower); {
		idx := strings.Index(lower[offset:], "</iframe")
		if idx < 0 {
			return false
		}
		after := offset + idx + len("</iframe")
		if after < len(lower) {
			switch lower[after] {
			case ' ', '\t', '\n', '\r', '\f', '/', '>':
				return true
			}
		}
		offset = after
	}
	return false
}

func (l ResourceLimits) serializeHTML(root *cleanNode, bareVoid bool) (string, error) {
	type visit struct {
		node    *cleanNode
		closing bool
	}
	var out strings.Builder
	var walk []visit
	for _, child := range slices.Backward(root.children) {
		walk = append(walk, visit{node: child})
	}
	for len(walk) > 0 {
		current := walk[len(walk)-1]
		walk = walk[:len(walk)-1]
		node := current.node
		switch {
		case node.tag == "":
			for _, text := range node.text {
				_, _ = escapeText.WriteString(&out, text)
				if out.Len() > l.maxBytes {
					return "", ErrResourceLimit
				}
			}
		case current.closing:
			out.WriteString("</")
			out.WriteString(node.tag)
			out.WriteByte('>')
		default:
			out.WriteByte('<')
			out.WriteString(node.tag)
			for _, attr := range node.attrs {
				out.WriteByte(' ')
				out.WriteString(attr.Key)
				out.WriteString("=\"")
				_, _ = escapeAttr.WriteString(&out, attr.Val)
				out.WriteByte('"')
				if out.Len() > l.maxBytes {
					return "", ErrResourceLimit
				}
			}
			if voidTags.has(node.tag) {
				if !bareVoid {
					out.WriteString(" /")
				}
				out.WriteByte('>')
			} else if node.tag == "iframe" {
				out.WriteByte('>')
				var raw strings.Builder
				for _, child := range node.children {
					if child.tag != "" {
						return "", ErrUnstableFragment
					}
					for _, text := range child.text {
						raw.WriteString(text)
						if out.Len()+raw.Len() > l.maxBytes {
							return "", ErrResourceLimit
						}
					}
				}
				fallback := raw.String()
				if containsIframeEndTag(fallback) {
					return "", ErrUnstableFragment
				}
				out.WriteString(fallback)
				out.WriteString("</iframe>")
			} else {
				out.WriteByte('>')
				if node.tag == "pre" && len(node.children) > 0 {
					first := node.children[0]
					if len(first.text) > 0 && strings.HasPrefix(first.text[0], "\n") {
						out.WriteByte('\n')
					}
				}
				walk = append(walk, visit{node: node, closing: true})
				for _, child := range slices.Backward(node.children) {
					walk = append(walk, visit{node: child})
				}
			}
		}
		if out.Len() > l.maxBytes {
			return "", ErrResourceLimit
		}
	}
	return out.String(), nil
}

func sanitizeAttrs(p *Policy, tag string, input []html.Attribute, ids stringSet) ([]html.Attribute, bool) {
	var result []html.Attribute
	seen := newSet()
	for _, attr := range input {
		if seen.has(attr.Key) {
			continue
		}
		seen[attr.Key] = struct{}{}
		if attr.Namespace != "" || strings.HasPrefix(attr.Key, "on") || !p.permitsAttr(tag, attr.Key) {
			continue
		}
		if value, ok := attrValue(p, tag, attr.Key, attr.Val); ok {
			result = append(result, html.Attribute{Key: attr.Key, Val: value})
		}
	}

	switch tag {
	case "img", "source", "track":
		index := attrIndex(result, "src")
		if index < 0 || result[index].Val == "" {
			return nil, false
		}
	}
	for _, scope := range []string{tag, "*"} {
		for _, name := range p.definitions.required[scope] {
			if attrIndex(result, name) < 0 {
				return nil, false
			}
		}
	}
	result = slices.DeleteFunc(result, func(attr html.Attribute) bool {
		if attr.Key != "id" {
			return false
		}
		if ids.has(attr.Val) {
			return true
		}
		ids[attr.Val] = struct{}{}
		return false
	})
	if tag == "a" {
		result = linkAttrs(p, result)
	}
	return result, true
}

func attrValue(p *Policy, tag, name, value string) (string, bool) {
	value = strings.TrimFunc(value, htmlSpace)
	if strings.ContainsFunc(value, func(c rune) bool { return unicode.IsControl(c) && !htmlSpace(c) }) {
		return "", false
	}
	rule, custom := p.definitions.attrs[attrKey{tag, name}]
	if !custom {
		rule, custom = p.definitions.attrs[attrKey{"*", name}]
	}
	if custom {
		switch rule.kind {
		case "Text", "CDATA":
			return value, true
		case "Integer":
			return signedAttribute(value)
		case "Bool":
			return "", true
		case "Enum":
			return value, rule.values.has(value)
		}
	}
	if element, custom := p.definitions.elements[tag]; !custom || element.common {
		switch name {
		case "id":
			if !p.enableID || !validID(value) {
				return "", false
			}
			if !strings.HasPrefix(value, p.idPrefix) {
				value = p.idPrefix + value
			}
			return value, true
		case "class":
			words := strings.FieldsFunc(value, htmlSpace)
			for _, word := range words {
				if strings.ContainsFunc(word, func(c rune) bool {
					return !unicode.IsLetter(c) && !unicode.IsNumber(c) && c != '-' && c != '_'
				}) {
					return "", false
				}
			}
			return strings.Join(words, " "), len(words) != 0
		case "style":
			style := sanitizeCSS(value, p)
			return style, style != ""
		case "title":
			return value, true
		case "lang":
			return value, value != "" && !strings.ContainsFunc(value, func(c rune) bool {
				return c > 127 || !asciiAlnum(byte(c)) && c != '-'
			})
		case "dir":
			return enumAttribute(value, "ltr", "rtl", "auto")
		}
	}

	switch name {
	case "src":
		switch tag {
		case "iframe":
			return iframeURI(value, p)
		case "img", "audio", "video", "source", "track":
			return uriAttribute(value, p)
		}
	case "href":
		if tag == "a" {
			return uriAttribute(value, p)
		}
	case "cite":
		switch tag {
		case "blockquote", "q", "del", "ins":
			return uriAttribute(value, p)
		}
	case "poster":
		if tag == "video" {
			return uriAttribute(value, p)
		}
	case "target":
		if tag == "a" {
			return value, p.targets.has(value)
		}
	case "rel":
		if tag == "a" {
			normalized := relation(value)
			return normalized, normalized != ""
		}
	case "alt":
		return value, tag == "img"
	case "datetime":
		return value, tag == "time" || tag == "ins" || tag == "del"
	case "label", "srclang":
		return value, tag == "track"
	case "width", "height":
		switch tag {
		case "img", "iframe", "video", "table", "td", "th":
			return dimension(value)
		}
	case "border", "cellpadding", "cellspacing":
		if tag == "table" {
			return dimension(value)
		}
	case "rowspan", "colspan":
		if tag == "td" || tag == "th" {
			return spanAttribute(value)
		}
	case "span":
		if tag == "col" || tag == "colgroup" {
			return spanAttribute(value)
		}
	case "scope":
		if tag == "td" || tag == "th" {
			return enumAttribute(value, "row", "col", "rowgroup", "colgroup")
		}
	case "start":
		if tag == "ol" {
			return signedAttribute(value)
		}
	case "value":
		if tag == "li" {
			return signedAttribute(value)
		}
	case "allowfullscreen":
		return "", tag == "iframe"
	case "reversed":
		return "", tag == "ol"
	case "controls", "muted", "loop":
		return "", tag == "audio" || tag == "video"
	case "open":
		return "", tag == "details"
	case "default":
		return "", tag == "track"
	case "preload":
		if tag == "audio" || tag == "video" {
			return enumAttribute(value, "none", "metadata", "auto")
		}
	case "kind":
		if tag == "track" {
			return enumAttribute(value, "subtitles", "captions", "descriptions", "chapters", "metadata")
		}
	}
	return "", false
}

func uriAttribute(value string, p *Policy) (string, bool) {
	uri, ok := validateURI(value, p)
	return uri.value, ok
}

func signedAttribute(value string) (string, bool) {
	number, err := strconv.ParseInt(value, 10, 32)
	return strconv.FormatInt(number, 10), err == nil
}

func spanAttribute(value string) (string, bool) {
	number, err := strconv.ParseUint(strings.TrimPrefix(value, "+"), 10, 16)
	return strconv.FormatUint(number, 10), err == nil && number > 0 && number <= 1000
}

func dimension(value string) (string, bool) {
	if percent, ok := strings.CutSuffix(value, "%"); ok {
		number, err := strconv.ParseUint(strings.TrimPrefix(percent, "+"), 10, 8)
		return strconv.FormatUint(number, 10) + "%", err == nil && number <= 100
	}
	number, err := strconv.ParseUint(strings.TrimPrefix(value, "+"), 10, 16)
	return strconv.FormatUint(number, 10), err == nil
}

func enumAttribute(value string, allowed ...string) (string, bool) {
	value = asciiLower(value)
	return value, slices.Contains(allowed, value)
}

var linkRelations = newSet(
	"nofollow", "noreferrer", "noopener", "ugc", "sponsored", "external",
	"license", "tag", "author", "help", "bookmark",
)

func relation(value string) string {
	var out []string
	for _, token := range strings.FieldsFunc(value, htmlSpace) {
		token = asciiLower(token)
		if linkRelations.has(token) && !slices.Contains(out, token) {
			out = append(out, token)
		}
	}
	return strings.Join(out, " ")
}

func attrIndex(attrs []html.Attribute, key string) int {
	return slices.IndexFunc(attrs, func(attr html.Attribute) bool { return attr.Key == key })
}

func linkAttrs(p *Policy, attrs []html.Attribute) []html.Attribute {
	var external bool
	if i := attrIndex(attrs, "href"); i >= 0 {
		uri, ok := validateURI(attrs[i].Val, p)
		external = ok && uri.external
	}
	target := attrIndex(attrs, "target")
	allowRel := p.permitsAttr("a", "rel")
	if external && p.targetBlank && allowRel && p.permitsAttr("a", "target") {
		if target < 0 {
			target = len(attrs)
			attrs = append(attrs, html.Attribute{Key: "target", Val: "_blank"})
		} else {
			attrs[target].Val = "_blank"
		}
	}
	needsRel := false
	if target >= 0 {
		switch asciiLower(attrs[target].Val) {
		case "_self", "_parent", "_top":
		default:
			needsRel = true
		}
	}
	if needsRel && !allowRel {
		return slices.Delete(attrs, target, target+1)
	}
	nofollow := external && p.nofollow
	if !allowRel || !needsRel && !nofollow {
		return attrs
	}
	i := attrIndex(attrs, "rel")
	var tokens []string
	if i >= 0 {
		tokens = strings.Fields(attrs[i].Val)
	}
	if needsRel {
		tokens = slices.DeleteFunc(tokens, func(token string) bool {
			return token == "noreferrer" || token == "noopener"
		})
		tokens = append(tokens, "noreferrer", "noopener")
	}
	if nofollow && !slices.Contains(tokens, "nofollow") {
		tokens = append(tokens, "nofollow")
	}
	value := strings.Join(tokens, " ")
	if i >= 0 {
		attrs[i].Val = value
		return attrs
	}
	return append(attrs, html.Attribute{Key: "rel", Val: value})
}
