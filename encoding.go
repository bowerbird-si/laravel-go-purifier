package purifier

import (
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/simplifiedchinese"
)

type byteEncoding struct {
	eucJP, shiftJIS     bool
	encoder, decoder    encoding.Encoding
	utf8, gb18030, big5 bool
	singleByte          *charmap.Charmap
	c1Identity          bool
}

func resolveEncoding(label string) (byteEncoding, error) {
	label = strings.Trim(label, "\t\n\f\r ")
	if strings.ContainsFunc(label, func(ch rune) bool { return ch > 127 }) || strings.TrimSpace(label) != label {
		return byteEncoding{}, ErrUnsupportedEncoding
	}
	enc, err := htmlindex.Get(label)
	if err != nil {
		return byteEncoding{}, ErrUnsupportedEncoding
	}
	name, err := htmlindex.Name(enc)
	if err != nil {
		return byteEncoding{}, ErrUnsupportedEncoding
	}
	name = asciiLower(name)
	switch name {
	case "utf-8":
		return byteEncoding{utf8: true}, nil
	case "iso-2022-jp", "utf-16le", "utf-16be", "replacement":
		return byteEncoding{}, ErrUnsupportedEncoding
	}
	var ascii [128]byte
	for n := range ascii {
		ascii[n] = byte(n)
	}
	encoded, err := enc.NewEncoder().Bytes(ascii[:])
	if err != nil || !bytes.Equal(encoded, ascii[:]) {
		return byteEncoding{}, ErrUnsupportedEncoding
	}
	decoded, err := enc.NewDecoder().Bytes(ascii[:])
	if err != nil || !bytes.Equal(decoded, ascii[:]) {
		return byteEncoding{}, ErrUnsupportedEncoding
	}
	out := byteEncoding{
		encoder: enc, decoder: enc,
		big5: name == "big5", eucJP: name == "euc-jp", shiftJIS: name == "shift_jis",
	}
	out.singleByte, _ = enc.(*charmap.Charmap)
	out.c1Identity = strings.HasPrefix(name, "iso-8859-") || strings.HasPrefix(name, "windows-")
	// The WHATWG GBK decoder is GB18030, with a more limited output encoder.
	if name == "gbk" || name == "gb18030" {
		out.decoder = simplifiedchinese.GB18030
		out.gb18030 = true
	}
	return out, nil
}

// CleanBytes cleans and re-encodes a fragment using PHP's application encoding.
// For example, a Windows-1252 service accepts and returns Windows-1252 bytes.
func (p *Purifier) CleanBytes(input []byte, sel *PolicySelector) ([]byte, error) {
	policy, err := p.policy(sel)
	if err != nil {
		return nil, err
	}
	if len(input) > policy.limits.maxBytes {
		return nil, ErrResourceLimit
	}
	decoded, ok := p.encoding.decode(input)
	if !ok {
		return nil, ErrUnsupportedEncoding
	}
	cleaned, err := policy.Clean(decoded)
	if err != nil {
		return nil, err
	}
	if encoded, ok := p.encoding.encodeExact(cleaned); ok {
		if len(encoded) > policy.limits.maxBytes {
			return nil, ErrResourceLimit
		}
		return encoded, nil
	}
	var escaped strings.Builder
	escaped.Grow(len(cleaned))
	encoder := p.encoding.encoder.NewEncoder()
	decoder := p.encoding.decoder.NewDecoder()
	for _, ch := range cleaned {
		switch {
		case ch < utf8.RuneSelf || p.encoding.runeRoundTrips(encoder, decoder, ch):
			escaped.WriteRune(ch)
		case ch >= 0x80 && ch <= 0x9f:
			// HTML character references remap C1 controls.
			return nil, ErrUnrepresentableOutput
		default:
			escaped.WriteString("&#")
			escaped.WriteString(strconv.FormatInt(int64(ch), 10))
			escaped.WriteByte(';')
		}
		if escaped.Len() > policy.limits.maxBytes {
			return nil, ErrResourceLimit
		}
	}
	encoded, ok := p.encoding.encodeExact(escaped.String())
	if !ok {
		return nil, ErrUnrepresentableOutput
	}
	if len(encoded) > policy.limits.maxBytes {
		return nil, ErrResourceLimit
	}
	// encodeExact already verifies that the encoded bytes decode to escaped.
	recleaned, err := policy.Clean(escaped.String())
	if err == ErrResourceLimit {
		return nil, err
	}
	if err != nil || recleaned != cleaned {
		return nil, ErrUnrepresentableOutput
	}
	return encoded, nil
}

func (enc byteEncoding) encodeExact(expected string) ([]byte, bool) {
	if enc.utf8 {
		return []byte(expected), true
	}
	if enc.singleByte != nil {
		out := make([]byte, 0, len(expected))
		for _, ch := range expected {
			b, ok := enc.encodeSingleByte(ch)
			if !ok {
				return nil, false
			}
			out = append(out, b)
		}
		return out, true
	}
	out, err := enc.encodeLegacy(expected)
	if err != nil || !enc.canonicalOutput(out) {
		return nil, false
	}
	decoded, ok := enc.decode(out)
	return out, ok && decoded == expected
}

func (enc byteEncoding) encodeLegacy(input string) ([]byte, error) {
	encoder := enc.encoder.NewEncoder()
	if !enc.shiftJIS || !strings.ContainsRune(input, 0x80) {
		return encoder.Bytes([]byte(input))
	}
	// The WHATWG Shift_JIS encoder maps U+0080 directly to byte 0x80.
	out := make([]byte, 0, len(input))
	first := true
	for segment := range strings.SplitSeq(input, "\u0080") {
		if !first {
			out = append(out, 0x80)
		}
		first = false
		if segment == "" {
			continue
		}
		encoded, err := encoder.Bytes([]byte(segment))
		if err != nil {
			return nil, err
		}
		out = append(out, encoded...)
	}
	return out, nil
}

func (enc byteEncoding) canonicalOutput(out []byte) bool {
	// EUC-JP can decode JIS X 0212, but the WHATWG encoder uses only JIS X 0208.
	if enc.eucJP && bytes.IndexByte(out, 0x8f) >= 0 {
		return false
	}
	return !enc.big5 || canonicalBig5Output(out)
}

func (codec byteEncoding) runeRoundTrips(enc *encoding.Encoder, dec *encoding.Decoder, ch rune) bool {
	if codec.singleByte != nil {
		_, ok := codec.encodeSingleByte(ch)
		return ok
	}
	if codec.shiftJIS && ch == 0x80 {
		return true
	}
	var buf, encoded, decoded [8]byte
	source := utf8.AppendRune(buf[:0], ch)
	enc.Reset()
	n, read, err := enc.Transform(encoded[:], source, true)
	if err != nil || read != len(source) || !codec.canonicalOutput(encoded[:n]) {
		return false
	}
	dec.Reset()
	written, read, err := dec.Transform(decoded[:], encoded[:n], true)
	return err == nil && read == n && bytes.Equal(decoded[:written], source)
}

func (enc byteEncoding) decode(input []byte) (string, bool) {
	if enc.utf8 {
		return decodeUTF8(input), true
	}
	if enc.singleByte != nil {
		var out strings.Builder
		out.Grow(len(input))
		for _, b := range input {
			ch := enc.decodeSingleByte(b)
			if ch == utf8.RuneError {
				return "", false
			}
			out.WriteRune(ch)
		}
		return out.String(), true
	}
	out, err := enc.decoder.NewDecoder().Bytes(input)
	if err != nil {
		return "", false
	}
	if bytes.Contains(out, []byte("\uFFFD")) {
		// x/text replaces malformed sequences. Among these encodings only
		// GB18030 has a literal U+FFFD mapping, at pointer 39417.
		if !enc.gb18030 || !validGBReplacement(input, bytes.Count(out, []byte("\uFFFD"))) {
			return "", false
		}
	}
	return string(out), true
}

// The WHATWG ISO-8859 and Windows indexes assign unmapped C1 bytes
// to their corresponding controls. x/text's charmaps leave those slots empty.
func (enc byteEncoding) decodeSingleByte(b byte) rune {
	ch := enc.singleByte.DecodeByte(b)
	if ch == utf8.RuneError && enc.c1Identity && b >= 0x80 && b <= 0x9f {
		return rune(b)
	}
	return ch
}

func (enc byteEncoding) encodeSingleByte(ch rune) (byte, bool) {
	if ch == utf8.RuneError {
		return 0, false
	}
	if b, ok := enc.singleByte.EncodeRune(ch); ok && enc.decodeSingleByte(b) == ch {
		return b, true
	}
	if ch >= 0x80 && ch <= 0x9f && enc.decodeSingleByte(byte(ch)) == ch {
		return byte(ch), true
	}
	return 0, false
}

// x/text chooses a different pointer for these duplicate mappings. The WHATWG
// encoder takes the first published pointer (after its six last-pointer exceptions).
// https://encoding.spec.whatwg.org/#index-big5-pointer
var big5CanonicalPairs = map[uint16]uint16{
	0xc6de: 0xa1b2, 0xc969: 0xc6df, 0xf9fa: 0xa27e, 0xf9fb: 0xa2a1,
	0xf9fc: 0xa2a2, 0xf9fd: 0xa2a3, 0xfa5f: 0xadc5, 0xfa66: 0xb0b0,
	0xfabd: 0xa55d, 0xfac5: 0xa2cd, 0xfad5: 0xadeb, 0xfbb8: 0xb440,
	0xfbf3: 0xc9db, 0xfbfd: 0xc6cf, 0xfc4f: 0xd8f4, 0xfcb9: 0xbcb5,
	0xfcd3: 0xc6d3, 0xfce2: 0xb4b8, 0xfcf1: 0xa7fb, 0xfdb7: 0xcb58,
	0xfdb8: 0xb4fc, 0xfdbb: 0xb4e4, 0xfdf1: 0xb54e, 0xfe6f: 0xb7ec,
	0xfeaa: 0xa260, 0xfec1: 0xc6d5, 0xfedd: 0xcff1,
}

// The WHATWG Big5 encoder excludes pointers below (0xA1 - 0x81) * 157.
func canonicalBig5Output(encoded []byte) bool {
	for len(encoded) != 0 {
		switch {
		case encoded[0] < utf8.RuneSelf:
			encoded = encoded[1:]
		case encoded[0] < 0xa1 || len(encoded) < 2:
			return false
		default:
			pair := uint16(encoded[0])<<8 | uint16(encoded[1])
			if canonical, ok := big5CanonicalPairs[pair]; ok {
				encoded[0], encoded[1] = byte(canonical>>8), byte(canonical)
			}
			encoded = encoded[2:]
		}
	}
	return true
}

func validGBReplacement(input []byte, count int) bool {
	for len(input) > 0 {
		width := 1
		if input[0] >= 0x81 && input[0] <= 0xfe && len(input) >= 2 {
			switch c := input[1]; {
			case c >= '0' && c <= '9' && len(input) >= 4 &&
				input[2] >= 0x81 && input[2] <= 0xfe && asciiDigit(input[3]):
				width = 4
				if bytes.Equal(input[:4], []byte{0x84, 0x31, 0xa4, 0x37}) {
					count--
				}
			case c >= 0x40 && c <= 0xfe && c != 0x7f:
				width = 2
			}
		}
		input = input[width:]
	}
	return count == 0
}

func decodeUTF8(input []byte) string {
	if utf8.Valid(input) {
		return string(input)
	}
	var out strings.Builder
	out.Grow(len(input))
	for len(input) != 0 {
		ch, width := utf8.DecodeRune(input)
		if ch != utf8.RuneError || width != 1 {
			out.Write(input[:width])
			input = input[width:]
			continue
		}
		nominal := 1
		switch first := input[0]; {
		case first >= 0xc2 && first <= 0xdf:
			nominal = 2
		case first >= 0xe0 && first <= 0xef:
			nominal = 3
		case first >= 0xf0 && first <= 0xf4:
			nominal = 4
		}
		for width < min(nominal, len(input)) {
			c := input[width]
			if c <= 0x20 || strings.ContainsRune(`<>&"'`, rune(c)) {
				break
			}
			width++
		}
		input = input[width:]
	}
	return out.String()
}
