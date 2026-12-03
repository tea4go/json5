package json5

import (
	"unicode"
	"unicode/utf8"
)

type formatTokenKind uint8

const (
	tokLBrace formatTokenKind = iota
	tokRBrace
	tokLBracket
	tokRBracket
	tokComma
	tokColon
	tokString
	tokRawString
	tokAtom
	tokLineComment
	tokBlockComment
)

type formatToken struct {
	kind   formatTokenKind
	text   string
	offset int
}

func scanFormatTokens(src []byte) ([]formatToken, error) {
	s := formatScanner{src: src}
	return s.scan()
}

type formatScanner struct {
	src []byte
	pos int
}

func (s *formatScanner) scan() ([]formatToken, error) {
	tokens := make([]formatToken, 0, 16)
	for {
		s.skipWhitespace()
		if s.pos >= len(s.src) {
			return tokens, nil
		}
		start := s.pos
		switch c := s.src[s.pos]; c {
		case '{':
			s.pos++
			tokens = append(tokens, formatToken{kind: tokLBrace, text: "{", offset: start})
		case '}':
			s.pos++
			tokens = append(tokens, formatToken{kind: tokRBrace, text: "}", offset: start})
		case '[':
			s.pos++
			tokens = append(tokens, formatToken{kind: tokLBracket, text: "[", offset: start})
		case ']':
			s.pos++
			tokens = append(tokens, formatToken{kind: tokRBracket, text: "]", offset: start})
		case ',':
			s.pos++
			tokens = append(tokens, formatToken{kind: tokComma, text: ",", offset: start})
		case ':':
			s.pos++
			tokens = append(tokens, formatToken{kind: tokColon, text: ":", offset: start})
		case '\'', '"':
			if err := s.scanString(c); err != nil {
				return nil, err
			}
			tokens = append(tokens, formatToken{kind: tokString, text: string(s.src[start:s.pos]), offset: start})
		case '`':
			if err := s.scanRawString(); err != nil {
				return nil, err
			}
			tokens = append(tokens, formatToken{kind: tokRawString, text: string(s.src[start:s.pos]), offset: start})
		case '/':
			if s.pos+1 < len(s.src) && s.src[s.pos+1] == '/' {
				s.scanLineComment()
				tokens = append(tokens, formatToken{kind: tokLineComment, text: string(s.src[start:s.pos]), offset: start})
			} else if s.pos+1 < len(s.src) && s.src[s.pos+1] == '*' {
				if err := s.scanBlockComment(); err != nil {
					return nil, err
				}
				tokens = append(tokens, formatToken{kind: tokBlockComment, text: string(s.src[start:s.pos]), offset: start})
			} else {
				s.scanAtom()
				tokens = append(tokens, formatToken{kind: tokAtom, text: string(s.src[start:s.pos]), offset: start})
			}
		default:
			s.scanAtom()
			tokens = append(tokens, formatToken{kind: tokAtom, text: string(s.src[start:s.pos]), offset: start})
		}
	}
}

func (s *formatScanner) skipWhitespace() {
	for s.pos < len(s.src) {
		r, size := utf8.DecodeRune(s.src[s.pos:])
		if !isJSON5Whitespace(r) {
			return
		}
		s.pos += size
	}
}

func isJSON5Whitespace(r rune) bool {
	switch r {
	case ' ', '\t', '\v', '\f', '\r', '\n', 0x00A0, 0x2028, 0x2029, 0xFEFF:
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

func (s *formatScanner) scanAtom() {
	for s.pos < len(s.src) {
		switch s.src[s.pos] {
		case '{', '}', '[', ']', ',', ':', '\'', '"', '`':
			return
		case '/':
			if s.pos+1 < len(s.src) && (s.src[s.pos+1] == '/' || s.src[s.pos+1] == '*') {
				return
			}
		}
		r, size := utf8.DecodeRune(s.src[s.pos:])
		if isJSON5Whitespace(r) {
			return
		}
		s.pos += size
	}
}

func (s *formatScanner) scanString(quote byte) error {
	start := s.pos
	s.pos++
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		switch c {
		case quote:
			s.pos++
			return nil
		case '\\':
			s.pos++
			if s.pos >= len(s.src) {
				return formatSyntaxError(start, "unterminated string")
			}
			switch s.src[s.pos] {
			case 'x':
				if s.pos+2 >= len(s.src) || !isHexByte(s.src[s.pos+1]) || !isHexByte(s.src[s.pos+2]) {
					return formatSyntaxError(s.pos, "invalid \\x escape")
				}
				s.pos += 3
			case 'u':
				if s.pos+4 >= len(s.src) || !isHexByte(s.src[s.pos+1]) || !isHexByte(s.src[s.pos+2]) ||
					!isHexByte(s.src[s.pos+3]) || !isHexByte(s.src[s.pos+4]) {
					return formatSyntaxError(s.pos, "invalid \\u escape")
				}
				s.pos += 5
			case '\r':
				s.pos++
				if s.pos < len(s.src) && s.src[s.pos] == '\n' {
					s.pos++
				}
			case '\n':
				s.pos++
			default:
				r, size := utf8.DecodeRune(s.src[s.pos:])
				if r == 0x2028 || r == 0x2029 {
					s.pos += size
					continue
				}
				s.pos += size
			}
		case '\n', '\r':
			return formatSyntaxError(start, "unterminated string")
		default:
			r, size := utf8.DecodeRune(s.src[s.pos:])
			if r == 0x2028 || r == 0x2029 {
				return formatSyntaxError(start, "unterminated string")
			}
			s.pos += size
		}
	}
	return formatSyntaxError(start, "unterminated string")
}

func (s *formatScanner) scanRawString() error {
	start := s.pos
	s.pos++
	for s.pos < len(s.src) {
		if s.src[s.pos] == '`' {
			s.pos++
			return nil
		}
		s.pos++
	}
	return formatSyntaxError(start, "unterminated raw string")
}

func (s *formatScanner) scanLineComment() {
	for s.pos < len(s.src) {
		if s.src[s.pos] == '\n' || s.src[s.pos] == '\r' {
			return
		}
		s.pos++
	}
}

func (s *formatScanner) scanBlockComment() error {
	start := s.pos
	s.pos += 2
	for s.pos+1 < len(s.src) {
		if s.src[s.pos] == '*' && s.src[s.pos+1] == '/' {
			s.pos += 2
			return nil
		}
		s.pos++
	}
	s.pos = len(s.src)
	return formatSyntaxError(start, "unterminated block comment")
}

func isHexByte(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func formatSyntaxError(offset int, msg string) error {
	return &SyntaxError{msg: msg, Offset: int64(offset + 1)}
}
