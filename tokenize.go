// Adapted from TapeDeck99 tape/basic.go and the byte escape reader in tape/listing.go.
package main

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// TI BASIC and Extended BASIC share this token space.
var keywords = func() map[string]byte {
	m := map[string]byte{}
	for base, row := range map[byte]string{
		0x81: "ELSE :: ! IF GO GOTO GOSUB RETURN DEF DIM END FOR LET BREAK UNBREAK",
		0x90: "TRACE UNTRACE INPUT DATA RESTORE RANDOMIZE NEXT READ STOP DELETE REM ON PRINT CALL OPTION OPEN",
		0xa0: "CLOSE SUB DISPLAY IMAGE ACCEPT ERROR WARNING SUBEXIT SUBEND RUN LINPUT",
		0xb0: "THEN TO STEP , ; : ) ( & _ OR AND XOR NOT = <",
		0xc0: "> + - * / ^",
		0xca: "EOF ABS ATN COS EXP INT",
		0xd0: "LOG SGN SIN SQR TAN LEN CHR$ RND SEG$ POS VAL STR$ ASC PI REC MAX",
		0xe0: "MIN RPT$",
		0xe8: "NUMERIC DIGIT UALPHA SIZE ALL USING BEEP ERASE",
		0xf0: "AT BASE _ VARIABLE RELATIVE INTERNAL SEQUENTIAL OUTPUT UPDATE APPEND FIXED PERMANENT TAB # VALIDATE",
	} {
		for i, w := range strings.Fields(row) {
			if w != "_" {
				m[w] = base + byte(i)
			}
		}
	}
	return m
}()

const (
	quoted    = 0xc7
	literal   = 0xc8
	reference = 0xc9
)

var lexeme = regexp.MustCompile(`(?i)^(?:"(?:""|[^"])*"|::|(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:E[+-]?[0-9]+)?|[A-Z@\[\]\\_][A-Z@\[\]\\_0-9]*\$?|.)`)
var numbered = regexp.MustCompile(`^([0-9]+)[ \t]*(.*)$`)

func field(dst []byte, kind byte, value string) []byte {
	return append(append(dst, kind, byte(len(value))), value...)
}
func lineNumber(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 32767 {
		return 0, fmt.Errorf("expected a line number from 1 to 32767, got %q", s)
	}
	return n, nil
}

func tokenize(s string, escaped bool) ([]byte, error) {
	decodeText := func(text string) string {
		if escaped {
			return unescapeBasicText(text)
		}
		return text
	}
	var out []byte
	var target, name, data, image, goPrefix, validate bool
	var afterValue bool
	for {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			break
		}
		if image && s[0] != '"' {
			out = field(out, literal, decodeText(s))
			break
		}
		if data && s[0] != '"' && s[0] != ',' {
			v, _, _ := strings.Cut(s, ",")
			out = field(out, literal, decodeText(strings.TrimSpace(v)))
			s = s[len(v):]
			continue
		}
		raw := lexeme.FindString(s)
		s = s[len(raw):]
		w := strings.ToUpper(raw)
		switch {
		case raw[0] == '"':
			if len(raw) < 2 {
				return nil, fmt.Errorf("missing closing quote")
			}
			out = field(out, quoted, decodeText(strings.ReplaceAll(raw[1:len(raw)-1], `""`, `"`)))
			target = false
			afterValue = true
		case name:
			out = field(out, literal, w)
			name = false
		case w[0] >= '0' && w[0] <= '9' || w[0] == '.':
			if target {
				n, err := lineNumber(w)
				if err != nil {
					return nil, err
				}
				out = append(out, reference, byte(n>>8), byte(n))
			} else {
				out = field(out, literal, w)
			}
			afterValue = !target
		default:
			if w == "?" {
				w = "PRINT"
			}
			code, ok := keywords[w]
			// DIGIT is a TI BASIC variable outside XB's VALIDATE(...) clause.
			if w == "DIGIT" && !validate {
				ok = false
			}
			// XB's binary logical operators require a left operand. In
			// operand position they can be TI BASIC names (e.g. OR=DR).
			if !afterValue && (w == "OR" || w == "AND" || w == "XOR") {
				ok = false
			}
			if !ok {
				if len(w) == 1 && !strings.Contains("ABCDEFGHIJKLMNOPQRSTUVWXYZ@[]\\_", w) {
					return nil, fmt.Errorf("unexpected character %q", raw)
				}
				out = append(out, w...)
				target = false
				afterValue = true
				continue
			}
			out = append(out, code)
			afterValue = w == ")" || w == "RND"
			if w == "REM" || w == "!" {
				out = append(out, decodeText(s)...)
				s = ""
				continue
			}
			if w == "," {
				continue
			}
			target = false
			switch w {
			case "VALIDATE":
				validate = true
			case ")":
				validate = false
			case "THEN", "ELSE", "GOTO", "GOSUB", "RETURN", "RESTORE", "BREAK", "UNBREAK", "ERROR", "USING", "RUN":
				target = true
			case "TO", "SUB":
				target = goPrefix
				name = w == "SUB" && !goPrefix
			case "CALL":
				name = true
			case "DATA":
				data = true
			case "IMAGE":
				image = true
			}
			goPrefix = w == "GO"
		}
	}
	if name || goPrefix {
		return nil, fmt.Errorf("incomplete statement")
	}
	if len(out) == 0 || len(out) > 254 {
		return nil, fmt.Errorf("expected 1–254 token bytes, got %d", len(out))
	}
	return out, nil
}

// Program builds a short-format PROGRAM image in descending line order.
func Program(source string) ([]byte, error) {
	lines := map[int][]byte{}
	var order []int
	header, _, _ := strings.Cut(source, "\n")
	escaped := strings.TrimSpace(header) == byteEscapeHeader
	for i, row := range strings.Split(source, "\n") {
		row = strings.TrimSpace(row)
		if row == "" || i == 0 && strings.HasPrefix(row, "#!") {
			continue
		}
		m := numbered.FindStringSubmatch(row)
		if m == nil {
			return nil, fmt.Errorf("row %d needs a BASIC line number", i+1)
		}
		n, err := lineNumber(m[1])
		if err != nil {
			return nil, err
		}
		if _, exists := lines[n]; exists {
			return nil, fmt.Errorf("duplicate line %d", n)
		}
		b, err := tokenize(m[2], escaped)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		lines[n] = b
		order = append(order, n)
	}
	if len(order) == 0 {
		return nil, fmt.Errorf("enter a numbered BASIC program")
	}
	sort.Sort(sort.Reverse(sort.IntSlice(order)))
	const end = 0x37d8
	start := end
	for _, b := range lines {
		start -= len(b) + 2
	}
	table := start - len(lines)*4
	if table < 0x600 {
		return nil, fmt.Errorf("program too large for short-format BASIC")
	}
	buf := make([]byte, 8+4*len(lines), 8+end-table)
	word := func(i, n int) { binary.BigEndian.PutUint16(buf[i:], uint16(n)) }
	word(0, (start-1)^table)
	word(2, start-1)
	word(4, table)
	word(6, end-1)
	for i, n := range order {
		word(8+4*i, n)
		word(10+4*i, start+1)
		b := lines[n]
		buf = append(buf, byte(len(b)+1))
		buf = append(buf, b...)
		buf = append(buf, 0)
		start += len(b) + 2
	}
	return buf, nil
}

const byteEscapeHeader = "#! tapedeck99-escaped"

func unescapeBasicText(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		if i+4 <= len(text) && text[i:i+2] == `\x` {
			if v, err := strconv.ParseUint(text[i+2:i+4], 16, 8); err == nil {
				out.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		out.WriteByte(text[i])
	}
	return out.String()
}
