package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// TI Editor/Assembler option 5. A header declares the byte count including
// the header itself. The next part increments only the last filename byte.
func (f tiFile) segment() []byte {
	b := f.data
	if !f.program() || len(b) < 7 || len(b) > 8192 {
		return nil
	}
	next, n, a := word(b, 0), word(b, 2), word(b, 4)
	if next != 0 && next != 65535 || n < 7 || n > len(b) || a < 0xa000 || a&1 != 0 || a+n-6 > 65536 {
		return nil
	}
	return b[:n]
}
func nextPart(name string) string {
	if name == "" || name[len(name)-1] >= 126 {
		return ""
	}
	return name[:len(name)-1] + string(name[len(name)-1]+1)
}
func parseLoose(img []byte, src string) (tiFile, bool) {
	if len(img) < 128 || !bytes.HasPrefix(img, []byte("\x07TIFILES")) || img[10]&0x83 != 1 {
		return tiFile{}, false
	}
	n := word(img, 8) * 256
	if n == 0 || n > 8192 || len(img) < 128+n {
		return tiFile{}, false
	}
	if img[12] != 0 {
		n -= 256 - int(img[12])
	}
	f := tiFile{name: strings.TrimRight(string(img[16:26]), " \x00"), data: img[128 : 128+n], source: src}
	return f, f.name != "" && f.segment() != nil
}
func (c *collection) loosePart(img []byte, src string) bool {
	f, ok := parseLoose(img, src)
	if !ok {
		return false
	}
	c.loose[path.Dir(src)] = append(c.loose[path.Dir(src)], f)
	return true
}

func (f tiFile) tifiles() []byte {
	// Preserve the internal TI filename even if the host path needs sanitizing.
	out := make([]byte, 128+(len(f.data)+255)/256*256)
	copy(out, "\x07TIFILES")
	out[9] = byte((len(out) - 128) / 256)
	out[10] = 1
	out[12] = byte(len(f.data))
	copy(out[16:26], fmt.Sprintf("%-10s", f.name))
	out[28], out[29] = 255, 255
	if f.fdr != nil {
		out[10] = f.fdr[12]
		copy(out[30:38], f.fdr[20:28])
	}
	copy(out[40:128], strings.Repeat(" ", 88))
	copy(out[128:], f.data)
	return out
}
func eaKey(parts []tiFile) string {
	h := sha256.New()
	for _, f := range parts {
		sum := sha256.Sum256(f.segment())
		h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Conventional disk, utility and loader names are poor standalone candidates.
var eaControl = regexp.MustCompile("MODEM|FWB|BOOT|^(?:[GWD]?LOAD|MENU|DSK|D?COPY|DUMP|UTIL[0-9]|DISK|DM9|DSR|FOG|INFOLOAD|CATALOG|FWLOAD|XBLOAD|SETUP|RUNEA|ADVENTUR|ARCIII|DRIVE|IDETEST|DIALER|XTCOM|EXECUTE|GAMEPROSAV|#?X?GPLASS|C/OBJECT|EPSON|EDIT2|PROSAVE|MD$|DB$|XB$|SHNGLOAD|RUNA$|ENTR$|TI/SETUP|AMSTEST)")
var moduleDisk = regexp.MustCompile("(?i)\\b(?:MODULES[1-3]?|GPL 10)\\b")

func likelyStandalone(parts []tiFile) bool {
	if len(parts[0].name) < 2 || eaControl.MatchString(strings.ToUpper(parts[0].name)) {
		return false
	}
	first := parts[0].segment()
	if len(first) < 8 || word(first, 4) >= 0xc000 {
		return false
	}
	// Filter cartridge fragments, arbitrary data and common loader stubs.
	switch first[6] {
	case 0x10, 0x02, 0x03, 0x04, 0x06, 0xc8, 0xd8:
	default:
		return false
	}
	switch word(first, 6) {
	case 0x02ac, 0x0670, 0x0688:
		return false
	case 0x02e0: // LWPI must point to a writable workspace
		if len(first) < 10 {
			return false
		}
		wp := word(first, 8)
		if wp%2 != 0 || !(wp >= 0x2000 && wp <= 0x3fe0 || wp >= 0x8300 && wp <= 0x83e0 || wp >= 0xa000 && wp <= 0xffe0) {
			return false
		}
	}
	entryOK := word(first, 6) != 0x0460
	if !entryOK && len(first) < 10 {
		return false
	}
	var code []byte
	for i, f := range parts {
		s := f.segment()
		a := word(s, 4)
		end := a + len(s) - 6
		if len(s) < 9 {
			return false
		}
		for _, prev := range parts[:i] {
			p := prev.segment()
			b := word(p, 4)
			if a < b+len(p)-6 && b < end {
				return false
			}
		}
		if !entryOK {
			target := word(first, 8)
			entryOK = target%2 == 0 && target >= a && target < end
		}
		code = append(code, s[6:]...)
	}
	if !entryOK {
		return false
	}
	for _, s := range []string{"\x04\x20\x00\x08", "\x06\xa0\x07\x00", "\x04\x20\x40\x00", "\x02\x0c\x11\x00", "\x02\x0c\x0f\x00", "\x02\x0c\x1f\x00"} {
		if bytes.Contains(code, []byte(s)) {
			return false
		}
	}
	// Look for a CRU select adjacent to a DSR scan.
	for i := 0; i+6 <= len(code); i++ {
		if code[i] != 2 || code[i+1] > 15 {
			continue
		}
		v := word(code, i+2)
		if v >= 0xf00 && v <= 0x1f00 && v%256 == 0 && word(code, i+4) == 0x1d00 {
			return false
		}
		if v == 0x4008 && bytes.Contains(code[i+4:min(i+12, len(code))], []byte{0x1d, 0}) {
			return false
		}
	}
	upperASCII(code)
	for _, s := range []string{"DSK", "DISK", "FLOPPY", "DSRLNK", "LOAD FILE", "SAVE FILE", "DIRECTORY", "FILENAME", "DRIVE ", "DRIVE#", "SECTOR ", "FILE NAME", "DEVICE NAME"} {
		if bytes.Contains(code, []byte(s)) {
			return false
		}
	}
	return true
}

// Suppress orphan tails even when an earlier part targets unsupported RAM.
func chains(files []tiFile, visit func([]tiFile)) {
	byName := map[string]tiFile{}
	tail := map[string]bool{}
	for _, f := range files {
		if len(f.name) < 1 || len(f.name) > 10 || strings.IndexFunc(f.name, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
			continue
		}
		if f.program() && len(f.data) >= 6 && word(f.data, 0) == 65535 {
			tail[nextPart(f.name)] = true
		}
		if f.segment() == nil {
			continue
		}
		if _, exists := byName[f.name]; exists {
			byName[f.name] = tiFile{}
			continue
		}
		byName[f.name] = f
	}
	for _, f := range files {
		if tail[f.name] || f.segment() == nil || byName[f.name].name == "" {
			continue
		}
		var parts []tiFile
		for cur := f; cur.name != ""; cur = byName[nextPart(cur.name)] {
			parts = append(parts, cur)
			if word(cur.data, 0) == 0 {
				visit(parts)
				break
			}
		}
	}
}
func (c *collection) assembly(files []tiFile, disk string) {
	chains(files, func(parts []tiFile) {
		key := eaKey(parts)
		t, known := catalog[key]
		if !known {
			if moduleDisk.MatchString(path.Base(disk)) || !likelyStandalone(parts) {
				return
			}
			label := pretty(parts[0].name)
			t = title{top: "EA5", name: label, category: c.topic(label)}
		}
		if t.top != "EA5" {
			return
		}
		var names, sources []string
		for _, part := range parts {
			names = append(names, part.name)
			if part.source != "" {
				sources = append(sources, part.source)
			}
		}
		src := disk
		if src == "" {
			src = strings.Join(sources, " | ")
		}
		c.origin(key, origin{source: src, disk: disk, internal: strings.Join(names, " | ")})
		if _, dup := c.software[key]; dup {
			c.duplicates++
			return
		}
		files := map[string]blob{}
		for i, part := range parts {
			host := clean(part.name) + ".TFI"
			if len(parts) > 1 {
				host = fmt.Sprintf("%02d %s", i+1, host)
			}
			files[host] = memory(part.tifiles())
		}
		c.add(key, item{t, files, src})
		c.eaCount++
	})
}

func upperASCII(b []byte) {
	for i, v := range b {
		if v >= 'a' && v <= 'z' {
			b[i] = v - 32
		}
	}
}
