package purifier

import (
	"net/netip"
	"strconv"
	"strings"
)

type checkedURI struct {
	value, path            string
	external, webAuthority bool
}

func validateURI(input string, p *Policy) (checkedURI, bool) {
	value := strings.Trim(input, " \t\r\n\f")
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c == '%':
			if i+2 >= len(value) || !hexDigit(value[i+1]) || !hexDigit(value[i+2]) {
				return checkedURI{}, false
			}
			i += 2
		case !asciiAlnum(c) && !strings.ContainsRune("-._~:/?#[]@!$&'()*+,;=", rune(c)):
			return checkedURI{}, false
		}
	}

	main, fragment, _ := strings.Cut(value, "#")
	hier, query, _ := strings.Cut(main, "?")
	if strings.ContainsAny(fragment, "#[]") || strings.ContainsAny(query, "[]") {
		return checkedURI{}, false
	}
	scheme, tail, found := strings.Cut(hier, ":")
	if !found || strings.Contains(scheme, "/") {
		scheme, tail = "", hier
	} else {
		if scheme == "" || !asciiLetter(scheme[0]) {
			return checkedURI{}, false
		}
		for i := 1; i < len(scheme); i++ {
			if !asciiAlnum(scheme[i]) && !strings.ContainsRune("+.-", rune(scheme[i])) {
				return checkedURI{}, false
			}
		}
		scheme = asciiLower(scheme)
		if !p.schemes.has(scheme) {
			return checkedURI{}, false
		}
	}

	if rest, ok := strings.CutPrefix(tail, "//"); ok {
		end := strings.IndexByte(rest, '/')
		if end < 0 {
			end = len(rest)
		}
		authority, path := rest[:end], rest[end:]
		if !validAuthority(authority) || strings.ContainsAny(path, "[]") {
			return checkedURI{}, false
		}
		return checkedURI{value, path, true, scheme == "" || scheme == "http" || scheme == "https"}, true
	}
	if scheme == "http" || scheme == "https" || scheme == "ftp" || strings.ContainsAny(tail, "[]") {
		return checkedURI{}, false
	}
	return checkedURI{value: value, path: tail, external: scheme != ""}, true
}

func validAuthority(authority string) bool {
	var port string
	if literal, ok := strings.CutPrefix(authority, "["); ok {
		host, rest, ok := strings.Cut(literal, "]")
		if !ok {
			return false
		}
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() || addr.Zone() != "" {
			return false
		}
		if rest == "" {
			return true
		}
		port, ok = strings.CutPrefix(rest, ":")
		if !ok {
			return false
		}
	} else {
		host, rest, hasPort := strings.Cut(authority, ":")
		if host == "" {
			return false
		}
		for i := 0; i < len(host); i++ {
			c := host[i]
			if !asciiAlnum(c) && c != '.' && c != '-' {
				return false
			}
		}
		if !hasPort {
			return true
		}
		port = rest
	}
	_, err := strconv.ParseUint(port, 10, 16)
	return err == nil
}

func iframeURI(input string, p *Policy) (string, bool) {
	if p.iframePattern == nil || len(input) > 4096 {
		return "", false
	}
	uri, ok := validateURI(input, p)
	if !ok || !uri.webAuthority {
		return "", false
	}
	path := asciiLower(uri.path)
	for segment := range strings.SplitSeq(path, "/") {
		if segment == "." || segment == ".." {
			return "", false
		}
	}
	for _, disallowed := range []string{"%2e", "%2f", "%5c", "%25"} {
		if strings.Contains(path, disallowed) {
			return "", false
		}
	}
	match := p.iframePattern.FindStringIndex(uri.value)
	return uri.value, match != nil && match[0] == 0 && match[1] > 0
}

func hexDigit(c byte) bool {
	return asciiDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
