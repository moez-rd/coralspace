package launcher

import (
	"bytes"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

const masked = "***"

type masker struct {
	// The longest first, so that one that begins with another is replaced whole.
	secrets []string
}

func newMasker(secrets []string) masker {
	var m masker
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		quoted := string(encode(secret))
		// Tools also write a secret as a part of a URL or of JSON, such as the address of a database in an error.
		m.secrets = append(m.secrets, secret, url.QueryEscape(secret), url.PathEscape(secret), quoted[1:len(quoted)-1])
	}
	slices.SortFunc(m.secrets, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	m.secrets = slices.Compact(m.secrets)
	return m
}

func (m masker) mask(text string) string {
	clean, _ := m.maskStream(text, true)
	return clean
}

// Unless the text is the last, its end is given back as rest if a secret or a character may have begun there.
func (m masker) maskStream(text string, last bool) (clean, rest string) {
	var out strings.Builder
	out.Grow(len(text))
next:
	for i := 0; i < len(text); {
		left := text[i:]
		if !last {
			if !utf8.FullRuneInString(left) {
				return out.String(), left
			}
			for _, secret := range m.secrets {
				if len(left) < len(secret) && strings.HasPrefix(secret, left) {
					return out.String(), left
				}
			}
		}
		for _, secret := range m.secrets {
			if strings.HasPrefix(left, secret) {
				out.WriteString(masked)
				i += len(secret)
				continue next
			}
		}
		out.WriteByte(text[i])
		i++
	}
	return out.String(), ""
}

// Masks the values and keys of a JSON text one by one, since a tool may write any character of a secret as an escape.
func (m masker) maskJSON(text []byte) []byte {
	out := make([]byte, 0, len(text))
	for len(text) > 0 {
		size := tokenSize(text)
		token := text[:size]
		text = text[size:]
		value := string(token)
		if token[0] == '"' {
			_ = json.Unmarshal(token, &value)
		}
		if clean := m.mask(value); clean != value && !isStructure(token[0]) {
			token = encode(clean)
		}
		out = append(out, token...)
	}
	return out
}

func tokenSize(text []byte) int {
	if text[0] == '"' {
		for i := 1; i < len(text); i++ {
			switch text[i] {
			case '\\':
				i++
			case '"':
				return i + 1
			}
		}
		return len(text)
	}
	size := 1
	for !isStructure(text[0]) && size < len(text) && !isStructure(text[size]) && text[size] != '"' {
		size++
	}
	return size
}

func isStructure(char byte) bool { return strings.IndexByte("{}[]:, \t\r\n", char) >= 0 }

// Without the escapes for HTML of json.Marshal, which make a text up to six times as long.
func encode(value any) []byte {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}
