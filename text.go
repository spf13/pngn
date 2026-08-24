package pngn

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/gen2brain/pngn/flate"
)

const maxKeyword = 79

func splitKeyword(p []byte) (string, []byte, bool) {
	i := bytes.IndexByte(p, 0)
	if i < 0 || !validKeyword(p[:i]) {
		return "", nil, false
	}

	return latin1(p[:i]), p[i+1:], true
}

// validKeyword applies the specification's rules for a keyword: 1 to 79
// printable Latin-1 characters, no leading, trailing or repeated space.
func validKeyword(p []byte) bool {
	if len(p) < 1 || len(p) > maxKeyword || p[0] == ' ' || p[len(p)-1] == ' ' {
		return false
	}

	for i, b := range p {
		if b < 32 || (b > 126 && b < 161) {
			return false
		}

		if b == ' ' && i > 0 && p[i-1] == ' ' {
			return false
		}
	}

	return true
}

func latin1(p []byte) string {
	ascii := true

	for _, b := range p {
		if b >= utf8.RuneSelf {
			ascii = false

			break
		}
	}

	if ascii {
		return string(p)
	}

	var sb strings.Builder

	sb.Grow(len(p) + 8)

	for _, b := range p {
		sb.WriteRune(rune(b))
	}

	return sb.String()
}

func toLatin1(s string) ([]byte, bool) {
	p := make([]byte, 0, len(s))

	for _, r := range s {
		if r > 0xff {
			return nil, false
		}

		p = append(p, byte(r))
	}

	return p, true
}

func parseText(typ uint32, p []byte) *Text {
	keyword, rest, ok := splitKeyword(p)
	if !ok {
		return nil
	}

	switch typ {
	case chunktEXt:
		return &Text{Keyword: keyword, Value: latin1(rest)}

	case chunkzTXt:
		if len(rest) < 1 || rest[0] != 0 {
			return nil
		}

		out, err := flate.DecompressZlib(nil, rest[1:], maxProfile)
		if err != nil {
			return nil
		}

		return &Text{Keyword: keyword, Value: latin1(out), Compressed: true}
	}

	if len(rest) < 2 {
		return nil
	}

	flag, method := rest[0], rest[1]
	if flag > 1 || (flag == 1 && method != 0) {
		return nil
	}

	rest = rest[2:]

	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil
	}

	language := string(rest[:i])
	rest = rest[i+1:]

	i = bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil
	}

	translated := string(rest[:i])
	value := rest[i+1:]

	if flag == 1 {
		out, err := flate.DecompressZlib(nil, value, maxProfile)
		if err != nil {
			return nil
		}

		value = out
	}

	if !utf8.Valid(value) {
		return nil
	}

	return &Text{
		Keyword:       keyword,
		Value:         string(value),
		Language:      language,
		Translated:    translated,
		Compressed:    flag == 1,
		International: true,
	}
}

func (t *Text) encode(level int) (uint32, []byte, error) {
	keyword, ok := toLatin1(t.Keyword)
	if !ok || !validKeyword(keyword) {
		return 0, nil, invalid("text keyword %q", t.Keyword)
	}

	value, fits := toLatin1(t.Value)
	international := t.International || !fits || t.Language != "" || t.Translated != ""

	if !international {
		p := make([]byte, 0, len(keyword)+2+len(value))
		p = append(p, keyword...)
		p = append(p, 0)

		if !t.Compressed {
			return chunktEXt, append(p, value...), nil
		}

		p = append(p, 0)

		out, err := flate.CompressZlib(p, value, level)
		if err != nil {
			return 0, nil, err
		}

		return chunkzTXt, out, nil
	}

	p := make([]byte, 0, len(keyword)+16+len(t.Value))
	p = append(p, keyword...)
	p = append(p, 0)

	if t.Compressed {
		p = append(p, 1, 0)
	} else {
		p = append(p, 0, 0)
	}

	p = append(p, t.Language...)
	p = append(p, 0)
	p = append(p, t.Translated...)
	p = append(p, 0)

	if !t.Compressed {
		return chunkiTXt, append(p, t.Value...), nil
	}

	out, err := flate.CompressZlib(p, []byte(t.Value), level)
	if err != nil {
		return 0, nil, err
	}

	return chunkiTXt, out, nil
}
