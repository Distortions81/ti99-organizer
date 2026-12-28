package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
)

type title struct{ top, category, group, name, subject string }
type item struct {
	title
	parts  map[string]blob
	source string
}
type cartridge struct {
	cpu, grom []byte
	name      string
	bad       bool
	sources   []string
}
type collection struct {
	opt                                     options
	tape                                    map[string]tapeHint
	origins                                 map[string][]origin
	disks                                   map[string]diskInfo
	loose                                   map[string][]tiFile
	omitted                                 map[string]string
	entries                                 []reportRow
	eaCount                                 int
	software                                map[string]item
	carts                                   map[string]*cartridge
	skipped, extracted, matched, duplicates int
	archives                                []io.Closer
	total                                   int64
}

func newCollection() *collection {
	return &collection{
		origins:  map[string][]origin{},
		disks:    map[string]diskInfo{},
		loose:    map[string][]tiFile{},
		omitted:  map[string]string{},
		software: map[string]item{},
		carts:    map[string]*cartridge{},
	}
}
func (c *collection) close() {
	for _, z := range slices.Backward(c.archives) {
		z.Close()
	}
}
func (c *collection) skip(p, reason string) {
	c.skipped++
	if c.skipped <= 12 {
		fmt.Fprintf(os.Stderr, "Skipping %q (%s)\n", p, reason)
	}
}
func (c *collection) add(key string, x item) {
	if _, ok := c.software[key]; ok {
		c.duplicates++
		return
	}
	if t, ok := catalog[key]; ok && (t.top == x.top || isProgram(t.top) && isProgram(x.top)) {
		if isProgram(t.top) {
			for _, b := range x.parts {
				x.parts = map[string]blob{programExt(t.top): b}
			}
		}
		x.title = t
		c.matched++
	}
	if x.category == "" {
		x.category = category(x.name)
	}
	c.software[key] = x
}
func isProgram(s string) bool { return s == "BASIC" || s == "XBASIC" }
func programExt(top string) string {
	if top == "XBASIC" {
		return ".XB"
	}
	return ".BAS"
}
func (c *collection) program(p program, name, src string, extended bool, fromDisk bool) {
	if old, ok := c.software[p.key]; ok {
		if fromDisk || !strings.HasSuffix(old.source, "#disk") {
			c.duplicates++
			return
		}
		delete(c.software, p.key)
		c.extracted--
		c.duplicates++
		if _, known := catalog[p.key]; known {
			c.matched--
		}
	}
	if fromDisk {
		src += "#disk"
		c.extracted++
	}
	top := "BASIC"
	if extended {
		top = "XBASIC"
	}
	if _, ok := catalog[p.key]; ok {
		c.add(p.key, item{title{top: top}, map[string]blob{programExt(top): memory(p.raw)}, src})
		return
	}
	name = programName(name, p.hints)
	cat := c.topic(name)
	if cat == "Other" {
		cat = category(strings.Join(p.hints[:min(12, len(p.hints))], " "))
		if cat == "Other" && len(p.hints) > 12 {
			cat = category(strings.Join(p.hints[12:], " "))
		}
		if cat == "Other" || cat == "Utilities" {
			switch {
			case p.joystick || p.sprite && p.collision:
				cat = "Arcade"
			case p.sound >= 8 && p.sound*100 >= 45*p.calls:
				cat = "Music & Sound"
			case p.chars >= 7 && len(p.hints) < 6:
				cat = "Graphics & Demos"
			}
		}
		if cat == "Other" {
			cat = folderCategory(src)
		}
	}
	c.add(p.key, item{title{top: top, category: cat, name: name, subject: c.subject(cat, name, strings.Join(p.hints, " "))}, map[string]blob{programExt(top): memory(p.raw)}, src})
}

func (c *collection) scan(tree fs.FS, extract bool) error {
	if e := c.walk(tree, "", extract); e != nil {
		return e
	}
	keys := make([]string, 0, len(c.carts))
	for k := range c.carts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, key := range keys {
		c.cart(key, *c.carts[key])
	}
	for _, dir := range slices.Sorted(maps.Keys(c.loose)) {
		c.assembly(c.loose[dir], "")
	}
	if len(c.software) == 0 {
		return errors.New("no supported TI-99 software found")
	}
	return nil
}

func (c *collection) walk(tree fs.FS, prefix string, extract bool) error {
	return fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Name() == "__MACOSX" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		full := prefix + p
		ext := strings.ToUpper(path.Ext(p))
		base := strings.TrimSuffix(p, path.Ext(p))
		name := path.Base(base)
		if ext == ".ZIP" {
			// Walk downloaded ZIPs one level deep. Retain a handle for disk readback.
			if prefix != "" {
				c.skip(full, "nested ZIP")
				return nil
			}
			f, e := tree.Open(p)
			if e != nil {
				return e
			}
			at, ok := f.(io.ReaderAt)
			if !ok {
				f.Close()
				c.skip(full, "nested ZIP")
				return nil
			}
			info, e := f.Stat()
			if e != nil {
				f.Close()
				return e
			}
			z, e := zip.NewReader(at, info.Size())
			if e != nil {
				f.Close()
				c.skip(full, e.Error())
				return nil
			}
			c.archives = append(c.archives, f)
			return c.walk(z, full+"!/", extract)
		}
		max := 65536
		switch ext {
		case ".DSK":
			max = 360 * 1024
		case ".RPK":
			max = 1024 * 1024
		case ".C", ".BIN", ".ROM":
			max = maxCart
		case ".G", ".GRM", ".BAS", ".XB", ".TFI", ".TIFILES", ".B99", ".X99":
		default:
			// TI archives also contain extensionless TIFILES and raw PROGRAMs.
			if ext != "" {
				return nil
			}
			max = 16384
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if info.Size() > int64(max) || info.Size() <= 0 {
			if ext != "" {
				c.skip(full, "unexpected size")
			}
			return nil
		}
		c.total += info.Size()
		if c.total > 16<<30 {
			return errors.New("scan exceeds 16 GiB of uncompressed candidate files")
		}
		b, e := readBounded(tree, p, max)
		if e != nil {
			return fmt.Errorf("reading %s: %w", full, e)
		}
		switch ext {
		case ".DSK":
			if !validDisk(b) {
				c.skip(full, "unsupported sector image")
				return nil
			}
			c.readDisk(tree, p, full, name, b, extract)
		case ".RPK":
			desc, a, g, e := rpk(b)
			if e != nil {
				c.skip(full, e.Error())
				return nil
			}
			if desc != "" {
				name = desc
			}
			c.cart(full, cartridge{cpu: a, grom: g, name: name})
		case ".C", ".G", ".GRM", ".ROM", ".BIN":
			// Common dump names are NAMEC.BIN and NAMEG.BIN. Only strip the
			// final letter when its mate exists, the size requires GROM or the
			// GROM-only payload is already identified.
			gromBin := false
			if ext == ".BIN" && len(name) > 1 {
				code := strings.ToUpper(name[len(name)-1:])
				if code == "C" || code == "G" {
					stem := base[:len(base)-1]
					other := "G"
					if code == "G" {
						other = "C"
					}
					matched := false
					for _, suffix := range []string{other, strings.ToLower(other)} {
						if _, e := fs.Stat(tree, stem+suffix+path.Ext(p)); e == nil {
							matched = true
							break
						}
					}
					_, known := catalog[cartKey(nil, b)]
					if matched || code == "G" && len(b) <= 40960 && (len(b) > 16384 || len(b)%8192 == 6144 || known) {
						gromBin = code == "G"
						name = name[:len(name)-1]
					}
				}
			}
			id := prefix + path.Dir(p) + "/" + strings.ToUpper(name)
			pair := c.carts[id]
			if pair == nil {
				pair = &cartridge{name: name}
				c.carts[id] = pair
			}
			slot := &pair.cpu
			if ext == ".G" || ext == ".GRM" || gromBin {
				slot = &pair.grom
			}
			if *slot != nil && !bytes.Equal(*slot, b) {
				pair.bad = true
			}
			*slot = b
			pair.sources = append(pair.sources, full)
		default:
			if bytes.HasPrefix(b, []byte("\x07TIFILES")) {
				if len(b) < 128 || b[10]&0x83 != 1 {
					c.skip(full, "not a TIFILES PROGRAM")
					return nil
				}
				if c.opt.ea5 && c.loosePart(b, full) {
					return nil
				}
				b = b[128:]
			}
			pr, ok := parseProgram(b)
			if !ok && (ext == ".BAS" || ext == ".XB" || ext == ".B99" || ext == ".X99") && !bytes.ContainsAny(b, "\x00") {
				text := strings.TrimPrefix(string(b), "\ufeff")
				data, err := Program(strings.ReplaceAll(text, "\r", "\n"))
				if err != nil {
					c.skip(full, err.Error())
					return nil
				}
				pr, ok = parseProgram(data)
			}
			if !ok {
				if ext != "" {
					c.skip(full, "not a tokenized short PROGRAM")
				}
				return nil
			}
			c.program(pr, name, full, ext == ".XB" || ext == ".X99" || pr.xb, false)
			c.origin(pr.key, origin{source: full})
		}
		return nil
	})
}

const maxCart = 4 << 20

func validCPU(b []byte) bool {
	if len(b) <= 16384 {
		return len(b)%8192 == 0
	}
	// Larger images must look like a banked TI cartridge. Avoid treating
	// arbitrary large .BIN downloads as console software.
	return len(b) <= maxCart && len(b)&(len(b)-1) == 0 && b[0] == 0xaa
}
func (c *collection) cart(src string, p cartridge) {
	a, g := p.cpu, p.grom
	if p.bad {
		c.skip(src, "ambiguous cartridge pair")
		return
	}
	if len(g)%8192 == 6144 {
		n := len(g)
		for i := 0; i < 2048; i++ {
			g = append(g, g[n-4096+i]|g[n-2048+i])
		}
	}
	if len(a)+len(g) == 0 || !validCPU(a) || len(g)%8192 != 0 || len(g) > 40960 {
		c.skip(src, "unsupported cartridge geometry")
		return
	}
	parts := map[string]blob{}
	if len(a) > 0 {
		parts[".C"] = memory(a)
	}
	if len(g) > 0 {
		parts[".G"] = memory(g)
	}
	// Include the CPU bank count so equal bytes with different wiring stay distinct.
	key := cartKey(a, g)
	name := pretty(p.name)
	if vague(name) {
		for _, b := range [][]byte{a, g} {
			if len(b) < 8 || b[0] != 0xaa {
				continue
			}
			offset := word(b, 6) - 0x6000
			if offset >= 0 && offset+5 < len(b) {
				n := int(b[offset+4])
				if n > 0 && n <= 32 && offset+5+n <= len(b) {
					name = pretty(string(b[offset+5 : offset+5+n]))
					break
				}
			}
		}
	}
	cat := c.topic(name)
	t := title{top: "CARTS", name: name, category: cat, subject: c.subject(cat, name, "")}
	if len(p.sources) == 0 {
		p.sources = []string{src}
	}
	for _, source := range p.sources {
		c.origin(key, origin{source: source})
	}
	c.add(key, item{t, parts, src})
}
