package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
)

func word(b []byte, i int) int { return int(binary.BigEndian.Uint16(b[i:])) }

type program struct {
	key                         string
	raw                         []byte
	xb                          bool
	hints                       []string
	calls, sound, chars         int
	joystick, sprite, collision bool
}

// Validate the same single-image PROGRAM format as shelf/xbasic.py. Rebase a
// separate copy to >3FFF only for matching different saves of the same code.
func parseProgram(b []byte) (program, bool) {
	var p program
	if len(b) < 8 {
		return p, false
	}
	check, last, first, top := word(b, 0), word(b, 2), word(b, 4), word(b, 6)
	table, size := last-first+1, top-first+1
	if (check != last^first && check != (-(last^first)&65535)) || table <= 0 || table%4 != 0 || table >= size || size > 0x4000-0x9c0 || top > 0x3fff || len(b) < 8+size {
		return p, false
	}
	p.raw = b[:8+size]
	norm := make([]byte, 4+size)
	delta := 0x3fff - top
	binary.BigEndian.PutUint16(norm, uint16(first+delta))
	binary.BigEndian.PutUint16(norm[2:], uint16(last+delta))
	body := norm[4:]
	copy(body, b[8:])
	prev := 0
	for i := table - 4; i >= 0; i -= 4 {
		line, ptr := word(body, i), word(body, i+2)
		if line <= prev || line >= 32768 || ptr <= last+1 || ptr > top {
			return program{}, false
		}
		prev = line
		pos := ptr - first - 1
		n := int(body[pos])
		if n == 0 || pos+n >= size || body[pos+n] != 0 {
			return program{}, false
		}
		binary.BigEndian.PutUint16(body[i+2:], uint16(ptr+delta))
		p.tokens(body[pos+1 : pos+n])
	}
	p.key = fmt.Sprintf("%x", sha256.Sum256(norm))
	return p, true
}

// Avoid treating token bytes inside quoted strings or REM text as XB instructions.
func (p *program) tokens(line []byte) {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case 0x83, 0x9a:
			if line[i] == 0x83 {
				p.xb = true
			}
			if len(p.hints) < 36 {
				p.hints = append(p.hints, string(line[i+1:]))
			}
			return
		case 0xc7, 0xc8:
			if i+1 >= len(line) {
				return
			}
			end := i + 2 + int(line[i+1])
			if end > len(line) {
				return
			}
			v := string(line[i+2 : end])
			if line[i] == 0xc7 && len(p.hints) < 36 {
				p.hints = append(p.hints, v)
			}
			if i > 0 && line[i-1] == 0x9d {
				p.calls++
				switch strings.ToUpper(v) {
				case "JOYST":
					p.joystick = true
				case "SOUND":
					p.sound++
				case "CHAR":
					p.chars++
				case "SPRITE":
					p.sprite = true
				case "COINC":
					p.collision = true
				}
				switch strings.ToUpper(v) {
				case "SPRITE", "DELSPRITE", "MOTION", "POSITION", "LOCATE", "MAGNIFY", "COINC", "DISTANCE", "PATTERN", "CHARPAT", "INIT", "LOAD", "LINK", "PEEK":
					p.xb = true
				}
			}
			i = end - 1
		case 0xc9:
			i += 2
		case 0x82, 0xa3, 0xa4, 0xa7, 0xa8, 0xaa, 0xeb, 0xed, 0xee, 0xef, 0xf0:
			p.xb = true
		case 0xa1:
			if i == 0 || line[i-1] != 0x85 {
				p.xb = true
			}
		case 0x81, 0xb0:
			if i+1 < len(line) && line[i+1] != 0xc9 {
				p.xb = true
			}
		}
	}
}

func validDisk(img []byte) bool {
	switch len(img) {
	case 90 * 1024, 180 * 1024, 360 * 1024:
	default:
		return false
	}
	return string(img[13:16]) == "DSK" && word(img, 10) == len(img)/256
}

// Each TI file extent stores a 12-bit start sector and cumulative last
// file sector. Reject loops and links into the directory or descriptors.
func extractPrograms(img []byte, add func(string, program)) {
	if !validDisk(img) {
		return
	}
	count := len(img) / 256
	used := make([]bool, count)
	var ids []int
	for i := 256; i < 512; i += 2 {
		s := word(img, i)
		if s == 0 {
			break
		}
		if s < 2 || s >= count || used[s] {
			return
		}
		used[s] = true
		ids = append(ids, s)
	}
	for _, s := range ids {
		f := img[s*256 : (s+1)*256]
		n := word(f, 14)
		if f[12]&0x83 != 1 || n == 0 || n > 64 {
			continue
		}
		var sectors []int
		good := true
		for j := 28; j+2 < len(f) && len(sectors) < n && good; j += 3 {
			start := int(f[j]) + 256*int(f[j+1]&15)
			end := 1 + int(f[j+1]>>4) + 16*int(f[j+2])
			if start < 2 || end <= len(sectors) || end > n || start+end-len(sectors) > count {
				break
			}
			for len(sectors) < end {
				if used[start] {
					good = false
					break
				}
				sectors = append(sectors, start)
				used[start] = true
				start++
			}
		}
		if !good || len(sectors) != n {
			for _, z := range sectors {
				used[z] = false
			}
			continue
		}
		data := make([]byte, 0, n*256)
		for _, z := range sectors {
			data = append(data, img[z*256:(z+1)*256]...)
		}
		if f[16] != 0 {
			data = data[:(n-1)*256+int(f[16])]
		}
		if p, ok := parseProgram(data); ok {
			add(strings.Trim(string(f[:10]), " \x00"), p)
		}
	}
}
