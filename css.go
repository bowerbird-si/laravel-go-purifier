package purifier

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxStyleBytes = 16 * 1024
	maxCSSTokens  = 64
)

type cssKind byte

const (
	cssBad cssKind = iota
	cssIdent
	cssString
	cssHash
	cssDimension
	cssNumber
	cssPercent
	cssComma
	cssSlash
	cssColon
	cssSemicolon
	cssAt
	cssOpen
	cssClose
)

type cssToken struct {
	kind    cssKind
	text    string
	num     float32
	integer bool
}

type cssLexer struct {
	source string
}

var cssNewlines = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\f", "\n", "\x00", "\uFFFD")

func sanitizeCSS(input string, p *Policy) string {
	if len(input) > maxStyleBytes {
		return ""
	}
	lexer := cssLexer{cssNewlines.Replace(input)}
	var out strings.Builder
	var tokens [maxCSSTokens + 2]cssToken // includes property name and colon
	var blocks []byte
	count, rejected, atRule := 0, false, false
	for lexer.skipSpace() {
		token := lexer.next()
		switch token.kind {
		case cssOpen:
			blocks = append(blocks, token.text[0])
			rejected = true
		case cssClose:
			if n := len(blocks); n > 0 && blocks[n-1] == token.text[0] {
				blocks = blocks[:n-1]
				if len(blocks) == 0 && atRule && token.text == "}" {
					count, rejected, atRule = 0, false, false
				}
			} else {
				rejected = true
			}
		case cssSemicolon:
			if len(blocks) == 0 {
				if !rejected {
					writeCSSDeclaration(&out, tokens[:count], p)
				}
				count, rejected, atRule = 0, false, false
			}
		case cssAt:
			if len(blocks) == 0 && count == 0 && !rejected {
				atRule = true
			}
			rejected = true
		case cssBad:
			rejected = true
		default:
			if rejected {
				continue
			}
			if count == len(tokens) {
				rejected = true
				continue
			}
			tokens[count] = token
			count++
		}
	}
	if !rejected {
		writeCSSDeclaration(&out, tokens[:count], p)
	}
	return out.String()
}

func writeCSSDeclaration(out *strings.Builder, tokens []cssToken, p *Policy) {
	if len(tokens) < 3 || tokens[0].kind != cssIdent || tokens[1].kind != cssColon {
		return
	}
	name := asciiLower(tokens[0].text)
	if p.css != nil && !p.css.has(name) {
		return
	}
	value := cssProperty(name, tokens[2:])
	if value != "" {
		out.WriteString(name)
		out.WriteByte(':')
		out.WriteString(value)
		out.WriteByte(';')
	}
}

func (l *cssLexer) skipSpace() bool {
	for len(l.source) > 0 {
		switch {
		case cssSpace(l.source[0]):
			l.source = l.source[1:]
		case strings.HasPrefix(l.source, "/*"):
			end := strings.Index(l.source[2:], "*/")
			if end < 0 {
				l.source = ""
				return false
			}
			l.source = l.source[end+4:]
		default:
			return true
		}
	}
	return false
}

func (l *cssLexer) next() cssToken {
	c := l.source[0]
	if startsCSSNumber(l.source) {
		return l.number()
	}
	if startsCSSIdent(l.source) {
		name := l.name()
		// Adjacent '(' is a function token. The opener is processed next
		// so declaration recovery still balances its arguments.
		if strings.HasPrefix(l.source, "(") {
			return cssToken{kind: cssBad}
		}
		return cssToken{kind: cssIdent, text: name}
	}
	l.source = l.source[1:]
	switch c {
	case '#':
		if len(l.source) > 0 && (cssNameByte(l.source[0]) || cssEscape(l.source)) {
			return cssToken{kind: cssHash, text: l.name()}
		}
	case '"', '\'':
		return l.quoted(c)
	case '@':
		return cssToken{kind: cssAt}
	case ',':
		return cssToken{kind: cssComma}
	case '/':
		return cssToken{kind: cssSlash}
	case ':':
		return cssToken{kind: cssColon}
	case ';':
		return cssToken{kind: cssSemicolon}
	case '(':
		return cssToken{kind: cssOpen, text: ")"}
	case '[':
		return cssToken{kind: cssOpen, text: "]"}
	case '{':
		return cssToken{kind: cssOpen, text: "}"}
	case ')', ']', '}':
		return cssToken{kind: cssClose, text: string(c)}
	}
	return cssToken{kind: cssBad}
}

func cssSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\t' }

func cssNameStart(c byte) bool { return asciiLetter(c) || c == '_' || c >= utf8.RuneSelf }
func cssNameByte(c byte) bool  { return cssNameStart(c) || asciiDigit(c) || c == '-' }
func cssEscape(s string) bool  { return len(s) >= 2 && s[0] == '\\' && s[1] != '\n' }

func startsCSSIdent(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '-' {
		s = s[1:]
		return s != "" && (s[0] == '-' || cssNameStart(s[0]) || cssEscape(s))
	}
	return cssNameStart(s[0]) || cssEscape(s)
}

func startsCSSNumber(s string) bool {
	if s != "" && (s[0] == '+' || s[0] == '-') {
		s = s[1:]
	}
	return s != "" && (asciiDigit(s[0]) || s[0] == '.' && len(s) > 1 && asciiDigit(s[1]))
}

func (l *cssLexer) name() string {
	var out strings.Builder
	start := 0
	for i := 0; i < len(l.source); {
		if cssNameByte(l.source[i]) {
			i++
			continue
		}
		if !cssEscape(l.source[i:]) {
			out.WriteString(l.source[start:i])
			l.source = l.source[i:]
			return out.String()
		}
		out.WriteString(l.source[start:i])
		ch, remainder := consumeCSSEscape(l.source[i+1:])
		out.WriteRune(ch)
		i = len(l.source) - len(remainder)
		start = i
	}
	out.WriteString(l.source[start:])
	l.source = ""
	return out.String()
}

func consumeCSSEscape(s string) (rune, string) {
	i := 0
	for i < min(len(s), 6) && hexDigit(s[i]) {
		i++
	}
	if i == 0 {
		ch, width := utf8.DecodeRuneInString(s)
		return ch, s[width:]
	}
	number, _ := strconv.ParseUint(s[:i], 16, 32)
	ch := rune(number)
	if ch == 0 || !utf8.ValidRune(ch) {
		ch = utf8.RuneError
	}
	if i < len(s) && cssSpace(s[i]) {
		i++
	}
	return ch, s[i:]
}

func (l *cssLexer) quoted(quote byte) cssToken {
	var out strings.Builder
	for i := 0; i < len(l.source); {
		switch l.source[i] {
		case quote:
			l.source = l.source[i+1:]
			return cssToken{kind: cssString, text: out.String()}
		case '\n':
			l.source = l.source[i:]
			return cssToken{kind: cssBad}
		case '\\':
			i++
			if i == len(l.source) {
				break
			}
			if l.source[i] == '\n' {
				i++
				continue
			}
			ch, remainder := consumeCSSEscape(l.source[i:])
			out.WriteRune(ch)
			i = len(l.source) - len(remainder)
		default:
			out.WriteByte(l.source[i])
			i++
		}
	}
	l.source = ""
	return cssToken{kind: cssString, text: out.String()}
}

func (l *cssLexer) number() cssToken {
	s := l.source
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	i = digitsEnd(s, i)
	integer := true
	if i+1 < len(s) && s[i] == '.' && asciiDigit(s[i+1]) {
		i = digitsEnd(s, i+1)
		integer = false
	}
	if i+1 < len(s) && (s[i] == 'e' || s[i] == 'E') {
		exponent := i + 1
		if s[exponent] == '+' || s[exponent] == '-' {
			exponent++
		}
		if end := digitsEnd(s, exponent); end > exponent {
			i, integer = end, false
		}
	}
	// CSS percentages have a fractional value (100% is 1.0).
	number, _ := strconv.ParseFloat(s[:i], 64)
	l.source = s[i:]
	switch {
	case startsCSSIdent(l.source):
		return cssToken{kind: cssDimension, text: l.name(), num: float32(number)}
	case strings.HasPrefix(l.source, "%"):
		l.source = l.source[1:]
		return cssToken{kind: cssPercent, num: float32(number / 100)}
	default:
		return cssToken{kind: cssNumber, num: float32(number), integer: integer}
	}
}

func digitsEnd(s string, i int) int {
	for i < len(s) && asciiDigit(s[i]) {
		i++
	}
	return i
}

func cssProperty(name string, tokens []cssToken) string {
	switch name {
	case "font-family":
		return cssFamily(tokens)
	case "font":
		return cssFont(tokens)
	case "text-decoration":
		if len(tokens) == 1 && cssKeyword(tokens[0], "none") != "" {
			return "none"
		}
		if len(tokens) > 4 {
			return ""
		}
		var list []string
		for _, token := range tokens {
			item := cssKeyword(token, "underline", "overline", "line-through")
			if item == "" || slices.Contains(list, item) {
				return ""
			}
			list = append(list, item)
		}
		return strings.Join(list, " ")
	}
	if len(tokens) != 1 {
		return ""
	}
	t := tokens[0]
	switch name {
	case "color", "background-color":
		return cssColor(t)
	case "font-weight":
		return cssWeight(t)
	case "font-style":
		return cssKeyword(t, "normal", "italic", "oblique")
	case "font-size":
		return cssFontSize(t)
	case "text-align":
		return cssKeyword(t, "left", "right", "center", "justify", "start", "end")
	case "padding-left":
		return cssLength(t)
	}
	return ""
}

func cssKeyword(t cssToken, known ...string) string {
	if t.kind == cssIdent {
		if keyword := asciiLower(t.text); slices.Contains(known, keyword) {
			return keyword
		}
	}
	return ""
}

func cssColor(t cssToken) string {
	switch t.kind {
	case cssIdent:
		name := asciiLower(t.text)
		if name == "transparent" || name == "currentcolor" {
			return name
		}
		return cssNamedColors[name]
	case cssHash:
		value := t.text
		for i := 0; i < len(value); i++ {
			if !hexDigit(value[i]) {
				return ""
			}
		}
		switch len(value) {
		case 3, 4:
			var full strings.Builder
			for i := 0; i < len(value); i++ {
				full.WriteByte(value[i])
				full.WriteByte(value[i])
			}
			value = full.String()
		case 6, 8:
		default:
			return ""
		}
		value = strings.ToUpper(value)
		if len(value) == 8 && value[6:] == "FF" {
			value = value[:6]
		}
		return "#" + value
	}
	return ""
}

func cssLength(t cssToken) string {
	switch {
	case t.kind == cssDimension && t.num >= 0 && t.num <= 1000:
		unit := asciiLower(t.text)
		switch unit {
		case "px", "em", "rem", "pt", "pc", "ex", "ch", "in", "cm", "mm":
			return cssFloat(t.num) + unit
		}
	case t.kind == cssPercent && t.num >= 0 && t.num <= 10:
		rounded := math.Round(float64(t.num)*100000) / 1000
		return strconv.FormatFloat(rounded, 'f', -1, 64) + "%"
	case t.kind == cssNumber && t.num == 0:
		return "0"
	}
	return ""
}

func cssFloat(number float32) string { return strconv.FormatFloat(float64(number), 'f', -1, 32) }

func cssFontSize(t cssToken) string {
	if size := cssLength(t); size != "" {
		return size
	}
	return cssKeyword(t, "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "smaller", "larger")
}

func cssWeight(t cssToken) string {
	if t.kind == cssNumber && t.integer && t.num >= 100 && t.num <= 900 && int(t.num)%100 == 0 {
		return cssFloat(t.num)
	}
	return cssKeyword(t, "normal", "bold", "bolder", "lighter")
}

func cssFamily(tokens []cssToken) string {
	var out strings.Builder
	for {
		end := slices.IndexFunc(tokens, func(t cssToken) bool { return t.kind == cssComma })
		if end < 0 {
			end = len(tokens)
		}
		group := tokens[:end]
		switch {
		case len(group) == 0:
			return ""
		case len(group) == 1 && group[0].kind == cssString:
			value := group[0].text
			if value == "" || strings.ContainsFunc(value, unicode.IsControl) {
				return ""
			}
			out.WriteByte('"')
			for _, ch := range value {
				if ch == '\\' || ch == '"' {
					out.WriteByte('\\')
				}
				out.WriteRune(ch)
			}
			out.WriteByte('"')
		default:
			for i, t := range group {
				if t.kind != cssIdent || t.text == "" || !asciiLetter(t.text[0]) {
					return ""
				}
				for j := 1; j < len(t.text); j++ {
					if !asciiAlnum(t.text[j]) && t.text[j] != '-' {
						return ""
					}
				}
				if i != 0 {
					out.WriteByte(' ')
				}
				out.WriteString(t.text)
			}
		}
		if end == len(tokens) {
			return out.String()
		}
		out.WriteByte(',')
		tokens = tokens[end+1:]
	}
}

func cssFont(tokens []cssToken) string {
	var prefix []string
	seenStyle, seenWeight := false, false
	for i, token := range tokens {
		if size := cssFontSize(token); size != "" {
			tail := tokens[i+1:]
			if len(tail) >= 2 && tail[0].kind == cssSlash {
				height := cssLength(tail[1])
				if height == "" && tail[1].kind == cssNumber && tail[1].num >= 0 && tail[1].num <= 10 {
					height = cssFloat(tail[1].num)
				}
				if height == "" {
					height = cssKeyword(tail[1], "normal")
				}
				if height == "" {
					return ""
				}
				size += "/" + height
				tail = tail[2:]
			}
			if family := cssFamily(tail); family != "" {
				return strings.Join(append(prefix, size, family), " ")
			}
			return ""
		}
		if style := cssKeyword(token, "normal", "italic", "oblique"); style != "" && !seenStyle {
			seenStyle = true
			prefix = append(prefix, style)
		} else if weight := cssWeight(token); weight != "" && !seenWeight {
			seenWeight = true
			prefix = append(prefix, weight)
		} else {
			return ""
		}
	}
	return ""
}

// CSS Color 4 named colors, https://www.w3.org/TR/css-color-4/#named-colors.
var cssNamedColors = map[string]string{
	"aliceblue":            "#F0F8FF",
	"antiquewhite":         "#FAEBD7",
	"aqua":                 "#00FFFF",
	"aquamarine":           "#7FFFD4",
	"azure":                "#F0FFFF",
	"beige":                "#F5F5DC",
	"bisque":               "#FFE4C4",
	"black":                "#000000",
	"blanchedalmond":       "#FFEBCD",
	"blue":                 "#0000FF",
	"blueviolet":           "#8A2BE2",
	"brown":                "#A52A2A",
	"burlywood":            "#DEB887",
	"cadetblue":            "#5F9EA0",
	"chartreuse":           "#7FFF00",
	"chocolate":            "#D2691E",
	"coral":                "#FF7F50",
	"cornflowerblue":       "#6495ED",
	"cornsilk":             "#FFF8DC",
	"crimson":              "#DC143C",
	"cyan":                 "#00FFFF",
	"darkblue":             "#00008B",
	"darkcyan":             "#008B8B",
	"darkgoldenrod":        "#B8860B",
	"darkgray":             "#A9A9A9",
	"darkgreen":            "#006400",
	"darkgrey":             "#A9A9A9",
	"darkkhaki":            "#BDB76B",
	"darkmagenta":          "#8B008B",
	"darkolivegreen":       "#556B2F",
	"darkorange":           "#FF8C00",
	"darkorchid":           "#9932CC",
	"darkred":              "#8B0000",
	"darksalmon":           "#E9967A",
	"darkseagreen":         "#8FBC8F",
	"darkslateblue":        "#483D8B",
	"darkslategray":        "#2F4F4F",
	"darkslategrey":        "#2F4F4F",
	"darkturquoise":        "#00CED1",
	"darkviolet":           "#9400D3",
	"deeppink":             "#FF1493",
	"deepskyblue":          "#00BFFF",
	"dimgray":              "#696969",
	"dimgrey":              "#696969",
	"dodgerblue":           "#1E90FF",
	"firebrick":            "#B22222",
	"floralwhite":          "#FFFAF0",
	"forestgreen":          "#228B22",
	"fuchsia":              "#FF00FF",
	"gainsboro":            "#DCDCDC",
	"ghostwhite":           "#F8F8FF",
	"gold":                 "#FFD700",
	"goldenrod":            "#DAA520",
	"gray":                 "#808080",
	"green":                "#008000",
	"greenyellow":          "#ADFF2F",
	"grey":                 "#808080",
	"honeydew":             "#F0FFF0",
	"hotpink":              "#FF69B4",
	"indianred":            "#CD5C5C",
	"indigo":               "#4B0082",
	"ivory":                "#FFFFF0",
	"khaki":                "#F0E68C",
	"lavender":             "#E6E6FA",
	"lavenderblush":        "#FFF0F5",
	"lawngreen":            "#7CFC00",
	"lemonchiffon":         "#FFFACD",
	"lightblue":            "#ADD8E6",
	"lightcoral":           "#F08080",
	"lightcyan":            "#E0FFFF",
	"lightgoldenrodyellow": "#FAFAD2",
	"lightgray":            "#D3D3D3",
	"lightgreen":           "#90EE90",
	"lightgrey":            "#D3D3D3",
	"lightpink":            "#FFB6C1",
	"lightsalmon":          "#FFA07A",
	"lightseagreen":        "#20B2AA",
	"lightskyblue":         "#87CEFA",
	"lightslategray":       "#778899",
	"lightslategrey":       "#778899",
	"lightsteelblue":       "#B0C4DE",
	"lightyellow":          "#FFFFE0",
	"lime":                 "#00FF00",
	"limegreen":            "#32CD32",
	"linen":                "#FAF0E6",
	"magenta":              "#FF00FF",
	"maroon":               "#800000",
	"mediumaquamarine":     "#66CDAA",
	"mediumblue":           "#0000CD",
	"mediumorchid":         "#BA55D3",
	"mediumpurple":         "#9370DB",
	"mediumseagreen":       "#3CB371",
	"mediumslateblue":      "#7B68EE",
	"mediumspringgreen":    "#00FA9A",
	"mediumturquoise":      "#48D1CC",
	"mediumvioletred":      "#C71585",
	"midnightblue":         "#191970",
	"mintcream":            "#F5FFFA",
	"mistyrose":            "#FFE4E1",
	"moccasin":             "#FFE4B5",
	"navajowhite":          "#FFDEAD",
	"navy":                 "#000080",
	"oldlace":              "#FDF5E6",
	"olive":                "#808000",
	"olivedrab":            "#6B8E23",
	"orange":               "#FFA500",
	"orangered":            "#FF4500",
	"orchid":               "#DA70D6",
	"palegoldenrod":        "#EEE8AA",
	"palegreen":            "#98FB98",
	"paleturquoise":        "#AFEEEE",
	"palevioletred":        "#DB7093",
	"papayawhip":           "#FFEFD5",
	"peachpuff":            "#FFDAB9",
	"peru":                 "#CD853F",
	"pink":                 "#FFC0CB",
	"plum":                 "#DDA0DD",
	"powderblue":           "#B0E0E6",
	"purple":               "#800080",
	"rebeccapurple":        "#663399",
	"red":                  "#FF0000",
	"rosybrown":            "#BC8F8F",
	"royalblue":            "#4169E1",
	"saddlebrown":          "#8B4513",
	"salmon":               "#FA8072",
	"sandybrown":           "#F4A460",
	"seagreen":             "#2E8B57",
	"seashell":             "#FFF5EE",
	"sienna":               "#A0522D",
	"silver":               "#C0C0C0",
	"skyblue":              "#87CEEB",
	"slateblue":            "#6A5ACD",
	"slategray":            "#708090",
	"slategrey":            "#708090",
	"snow":                 "#FFFAFA",
	"springgreen":          "#00FF7F",
	"steelblue":            "#4682B4",
	"tan":                  "#D2B48C",
	"teal":                 "#008080",
	"thistle":              "#D8BFD8",
	"tomato":               "#FF6347",
	"turquoise":            "#40E0D0",
	"violet":               "#EE82EE",
	"wheat":                "#F5DEB3",
	"white":                "#FFFFFF",
	"whitesmoke":           "#F5F5F5",
	"yellow":               "#FFFF00",
	"yellowgreen":          "#9ACD32",
}
