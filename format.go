package json5

import (
	"bytes"
	"os"
	"strings"
)

// FormatOptions controls the layout produced by Format.
type FormatOptions struct {
	// IndentWidth is the number of IndentChar runes per nesting level.
	// A value greater than zero pretty-prints; a value of zero or less
	// compacts the document. A nil FormatOptions uses two spaces.
	IndentWidth int
	// IndentChar is the indentation rune. Zero is treated as a space.
	IndentChar rune
}

// Format reformats JSON5 source while preserving comments, quoting style,
// number literals and unquoted keys. It only rewrites insignificant
// whitespace and drops trailing commas.
func Format(src []byte, opts *FormatOptions) ([]byte, error) {
	src = stripUTF8BOM(src)
	tokens, err := scanFormatTokens(src)
	if err != nil {
		return nil, err
	}
	if err := validateFormatTokens(tokens); err != nil {
		return nil, err
	}
	return writeFormatTokens(tokens, opts), nil
}

// FormatFile reads path and returns its formatted contents.
func FormatFile(path string, opts *FormatOptions) ([]byte, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Format(src, opts)
}

// FormatFileInPlace rewrites path with its formatted contents, keeping the
// file's permission bits.
func FormatFileInPlace(path string, opts *FormatOptions) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := Format(src, opts)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, info.Mode().Perm())
}

func stripUTF8BOM(src []byte) []byte {
	bom := []byte{0xEF, 0xBB, 0xBF}
	if bytes.HasPrefix(src, bom) {
		return src[len(bom):]
	}
	return src
}

type formatFrame struct {
	object bool
	state  uint8
}

const (
	stObjKeyOrEnd uint8 = iota
	stObjColon
	stObjValue
	stObjCommaOrEnd
	stArrValueOrEnd
	stArrCommaOrEnd
)

func validateFormatTokens(tokens []formatToken) error {
	var stack []formatFrame
	topDone := false

	done := func() {
		f := &stack[len(stack)-1]
		if f.object {
			f.state = stObjCommaOrEnd
		} else {
			f.state = stArrCommaOrEnd
		}
	}
	pop := func() {
		stack = stack[:len(stack)-1]
		if len(stack) == 0 {
			topDone = true
			return
		}
		f := &stack[len(stack)-1]
		if f.object {
			f.state = stObjCommaOrEnd
		} else {
			f.state = stArrCommaOrEnd
		}
	}

	for _, tok := range tokens {
		if tok.kind == tokLineComment || tok.kind == tokBlockComment {
			continue
		}
		if len(stack) == 0 {
			if topDone {
				return formatSyntaxError(tok.offset, "unexpected value after top-level value")
			}
			switch tok.kind {
			case tokAtom:
				if !isFormatAtomValue(tok.text) {
					return formatSyntaxError(tok.offset, "invalid value "+tok.text)
				}
				topDone = true
			case tokString, tokRawString:
				topDone = true
			case tokLBrace:
				stack = append(stack, formatFrame{object: true, state: stObjKeyOrEnd})
			case tokLBracket:
				stack = append(stack, formatFrame{object: false, state: stArrValueOrEnd})
			default:
				return formatSyntaxError(tok.offset, "unexpected token")
			}
			continue
		}

		top := &stack[len(stack)-1]
		if top.object {
			switch top.state {
			case stObjKeyOrEnd:
				switch tok.kind {
				case tokRBrace:
					pop()
				case tokString:
					top.state = stObjColon
				case tokAtom:
					if !isValidIdentifierName(tok.text) {
						return formatSyntaxError(tok.offset, "invalid object key "+tok.text)
					}
					top.state = stObjColon
				default:
					return formatSyntaxError(tok.offset, "expected object key or }")
				}
			case stObjColon:
				if tok.kind != tokColon {
					return formatSyntaxError(tok.offset, "expected :")
				}
				top.state = stObjValue
			case stObjValue:
				switch tok.kind {
				case tokAtom:
					if !isFormatAtomValue(tok.text) {
						return formatSyntaxError(tok.offset, "invalid value "+tok.text)
					}
					done()
				case tokString, tokRawString:
					done()
				case tokLBrace:
					stack = append(stack, formatFrame{object: true, state: stObjKeyOrEnd})
				case tokLBracket:
					stack = append(stack, formatFrame{object: false, state: stArrValueOrEnd})
				default:
					return formatSyntaxError(tok.offset, "expected value")
				}
			case stObjCommaOrEnd:
				switch tok.kind {
				case tokRBrace:
					pop()
				case tokComma:
					top.state = stObjKeyOrEnd
				default:
					return formatSyntaxError(tok.offset, "expected , or }")
				}
			}
			continue
		}

		switch top.state {
		case stArrValueOrEnd:
			switch tok.kind {
			case tokRBracket:
				pop()
			case tokAtom:
				if !isFormatAtomValue(tok.text) {
					return formatSyntaxError(tok.offset, "invalid value "+tok.text)
				}
				done()
			case tokString, tokRawString:
				done()
			case tokLBrace:
				stack = append(stack, formatFrame{object: true, state: stObjKeyOrEnd})
			case tokLBracket:
				stack = append(stack, formatFrame{object: false, state: stArrValueOrEnd})
			default:
				return formatSyntaxError(tok.offset, "expected value or ]")
			}
		case stArrCommaOrEnd:
			switch tok.kind {
			case tokRBracket:
				pop()
			case tokComma:
				top.state = stArrValueOrEnd
			default:
				return formatSyntaxError(tok.offset, "expected , or ]")
			}
		}
	}

	if len(stack) > 0 || !topDone {
		return &SyntaxError{msg: "unexpected end of input"}
	}
	return nil
}

func isFormatAtomValue(text string) bool {
	return isValidNumber(text) || text == "true" || text == "false" || text == "null"
}

type formatWriter struct {
	out            []byte
	pretty         bool
	indentUnit     string
	depth          int
	atLineStart    bool
	needSpace      bool
	pendingNewline bool
}

func writeFormatTokens(tokens []formatToken, opts *FormatOptions) []byte {
	width := 2
	indentChar := ' '
	if opts != nil {
		width = opts.IndentWidth
		if opts.IndentChar != 0 {
			indentChar = opts.IndentChar
		}
	}
	w := &formatWriter{pretty: width > 0}
	if w.pretty {
		w.indentUnit = strings.Repeat(string(indentChar), width)
	}
	w.atLineStart = true

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok.kind {
		case tokLBrace:
			w.writeText("{")
			if i+1 < len(tokens) && tokens[i+1].kind == tokRBrace {
				continue
			}
			if w.pretty {
				w.depth++
				w.newline()
			}
		case tokLBracket:
			w.writeText("[")
			if i+1 < len(tokens) && tokens[i+1].kind == tokRBracket {
				continue
			}
			if w.pretty {
				w.depth++
				w.newline()
			}
		case tokRBrace:
			if i > 0 && tokens[i-1].kind == tokLBrace {
				w.needSpace = false
				w.writeText("}")
				continue
			}
			w.closeContainer("}")
		case tokRBracket:
			if i > 0 && tokens[i-1].kind == tokLBracket {
				w.needSpace = false
				w.writeText("]")
				continue
			}
			w.closeContainer("]")
		case tokComma:
			if isTrailingComma(tokens, i) {
				continue
			}
			w.needSpace = false
			w.writeText(",")
			if w.pretty {
				w.pendingNewline = true
			}
		case tokColon:
			w.needSpace = false
			w.writeText(":")
			if w.pretty {
				w.needSpace = true
			}
		case tokString, tokRawString, tokAtom:
			w.flushPending()
			w.writeText(tok.text)
		case tokLineComment:
			w.writeLineComment(tok.text)
		case tokBlockComment:
			w.writeBlockComment(tok.text)
		}
	}

	return w.out
}

func isTrailingComma(tokens []formatToken, i int) bool {
	for j := i + 1; j < len(tokens); j++ {
		switch tokens[j].kind {
		case tokLineComment, tokBlockComment:
			continue
		case tokRBrace, tokRBracket:
			return true
		default:
			return false
		}
	}
	return false
}

func (w *formatWriter) closeContainer(close string) {
	if w.pretty {
		w.depth--
		w.pendingNewline = false
		if !w.atLineStart {
			w.newline()
		}
	}
	w.needSpace = false
	w.writeText(close)
}

func (w *formatWriter) writeText(text string) {
	if w.atLineStart {
		w.writeIndent()
		w.atLineStart = false
	} else if w.needSpace {
		w.out = append(w.out, ' ')
	}
	w.out = append(w.out, text...)
	w.needSpace = false
}

func (w *formatWriter) writeLineComment(text string) {
	if w.atLineStart {
		w.writeIndent()
		w.atLineStart = false
	} else {
		w.out = append(w.out, ' ')
	}
	w.out = append(w.out, text...)
	w.needSpace = false
	w.pendingNewline = false
	w.newline()
}

func (w *formatWriter) writeBlockComment(text string) {
	if w.atLineStart {
		w.writeIndent()
		w.atLineStart = false
	} else {
		w.out = append(w.out, ' ')
	}
	w.out = append(w.out, text...)
	w.needSpace = true
}

func (w *formatWriter) flushPending() {
	if w.pendingNewline {
		w.newline()
		w.pendingNewline = false
	}
}

func (w *formatWriter) newline() {
	w.out = append(w.out, '\n')
	w.atLineStart = true
	w.needSpace = false
}

func (w *formatWriter) writeIndent() {
	if !w.pretty {
		return
	}
	for i := 0; i < w.depth; i++ {
		w.out = append(w.out, w.indentUnit...)
	}
}
