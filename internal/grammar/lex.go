package grammar

import (
	"fmt"
	"strings"
)

// Pos is a position in source text.
type Pos struct {
	Offset int // byte offset
	Line   int // 1-based
	Col    int // 1-based, in bytes
}

func (p Pos) String() string { return fmt.Sprintf("%d:%d", p.Line, p.Col) }

func posAt(src string, offset int) Pos {
	if offset > len(src) {
		offset = len(src)
	}
	line := 1 + strings.Count(src[:offset], "\n")
	col := offset + 1
	if i := strings.LastIndexByte(src[:offset], '\n'); i >= 0 {
		col = offset - i
	}
	return Pos{Offset: offset, Line: line, Col: col}
}

// Error is a positioned parse, type or evaluation error.
type Error struct {
	Pos Pos
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

func errAt(src string, offset int, format string, args ...any) *Error {
	return &Error{Pos: posAt(src, offset), Msg: fmt.Sprintf(format, args...)}
}

type tokKind int

const (
	tEOF tokKind = iota
	tIdent
	tInt
	tQuantity
	tString
	tOp // == != < <= > >=
	tLParen
	tRParen
	tLBrack
	tRBrack
	tComma
	tDot
)

type token struct {
	kind tokKind
	text string // identifier, operator, raw number, unit-bearing literal; decoded string for tString
	pos  int    // byte offset
}

var keywords = map[string]bool{
	"and": true, "or": true, "not": true, "implies": true, "is": true, "null": true,
	"in": true, "contains": true, "starts_with": true, "ends_with": true, "matches": true,
	"true": true, "false": true,
}

// IsKeyword reports whether name is reserved by the expression grammar.
func IsKeyword(name string) bool { return keywords[name] }

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isIdentByte(c byte) bool {
	return isLetter(c) || isDigit(c) || c == '_'
}

// lex tokenizes an expression (or a placeholder reference).
func lex(src string) ([]token, error) {
	var toks []token
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case isLetter(c) || c == '_':
			j := i + 1
			for j < len(src) && isIdentByte(src[j]) {
				j++
			}
			toks = append(toks, token{tIdent, src[i:j], i})
			i = j
		case isDigit(c) || c == '-' && i+1 < len(src) && isDigit(src[i+1]):
			j := i + 1
			for j < len(src) && isDigit(src[j]) {
				j++
			}
			if j < len(src) && isLetter(src[j]) {
				k := j
				for k < len(src) && isLetter(src[k]) {
					k++
				}
				if _, ok := unitScale[src[j:k]]; !ok {
					return nil, errAt(src, j, "unknown unit %q", src[j:k])
				}
				toks = append(toks, token{tQuantity, src[i:k], i})
				i = k
				continue
			}
			toks = append(toks, token{tInt, src[i:j], i})
			i = j
		case c == '"':
			var b strings.Builder
			j := i + 1
			for {
				if j >= len(src) {
					return nil, errAt(src, i, "unterminated string")
				}
				if src[j] == '"' {
					break
				}
				if src[j] == '\\' {
					if j+1 >= len(src) {
						return nil, errAt(src, j, "unterminated escape")
					}
					switch src[j+1] {
					case '"':
						b.WriteByte('"')
					case '\\':
						b.WriteByte('\\')
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					default:
						return nil, errAt(src, j, "unknown escape \\%c", src[j+1])
					}
					j += 2
					continue
				}
				b.WriteByte(src[j])
				j++
			}
			toks = append(toks, token{tString, b.String(), i})
			i = j + 1
		case c == '=' || c == '!' || c == '<' || c == '>':
			if i+1 < len(src) && src[i+1] == '=' {
				toks = append(toks, token{tOp, src[i : i+2], i})
				i += 2
				continue
			}
			if c == '=' || c == '!' {
				return nil, errAt(src, i, "unexpected %q (did you mean %q?)", string(c), string(c)+"=")
			}
			toks = append(toks, token{tOp, string(c), i})
			i++
		case c == '(':
			toks = append(toks, token{tLParen, "(", i})
			i++
		case c == ')':
			toks = append(toks, token{tRParen, ")", i})
			i++
		case c == '[':
			toks = append(toks, token{tLBrack, "[", i})
			i++
		case c == ']':
			toks = append(toks, token{tRBrack, "]", i})
			i++
		case c == ',':
			toks = append(toks, token{tComma, ",", i})
			i++
		case c == '.':
			toks = append(toks, token{tDot, ".", i})
			i++
		default:
			return nil, errAt(src, i, "unexpected character %q", string(c))
		}
	}
	toks = append(toks, token{tEOF, "", len(src)})
	return toks, nil
}
