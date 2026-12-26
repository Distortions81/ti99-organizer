package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

//go:embed tibasic.hex
var tiStub string

//go:embed xbasic.hex
var xbStub string

func loader(s string) []byte {
	b, e := hex.DecodeString(strings.TrimSpace(s))
	if e != nil || len(b) > 8192 {
		panic("invalid embedded loader")
	}
	return append(b, make([]byte, 8192-len(b))...)
}

type title struct{ top, category, group, name string }
type item struct {
	title
	parts  map[string]blob
	source string
}
type cartridge struct {
	cpu, grom []byte
	name      string
	bad       bool
	dump      bool
}
type collection struct {
	software                                map[string]item
	carts                                   map[string]*cartridge
	xb                                      []byte
	skipped, extracted, matched, duplicates int
	archives                                []io.Closer
	total                                   int64
}

func newCollection() *collection {
	return &collection{software: map[string]item{}, carts: map[string]*cartridge{}}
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
	cat := category(name)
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
	c.add(p.key, item{title{top, cat, "", name}, map[string]blob{programExt(top): memory(p.raw)}, src})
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
		case ".C", ".G", ".GRM", ".BIN", ".ROM", ".BAS", ".XB", ".TFI", ".TIFILES", ".B99", ".X99":
		case ".SYS":
			if !strings.EqualFold(d.Name(), "XBASIC.SYS") {
				return nil
			}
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
		case ".SYS":
			if len(b) != 57344 || !validXB(b) {
				c.skip(full, "unrecognized XBASIC.SYS")
			} else if c.xb == nil {
				c.xb = append(b[:49152:49152], loader(xbStub)...)
			}
		case ".DSK":
			if !validDisk(b) {
				c.skip(full, "unsupported sector image")
				return nil
			}
			h := sha256.Sum256(b)
			key := fmt.Sprintf("%x", h)
			if _, ok := c.software[key]; ok {
				c.duplicates++
				return nil
			}
			vol := strings.Trim(string(b[:10]), " \x00")
			label := diskName(name, vol)
			var programs []title
			if extract {
				extractPrograms(b, func(n string, pr program) {
					if vague(n) {
						n = label + " " + n
					}
					c.program(pr, n, full, pr.xb, true)
					programs = append(programs, c.software[pr.key].title)
				})
			}
			// A matched disk still contributes its extracted programs. Only
			// unknown images need a title and category inferred from them.
			if t, ok := catalog[key]; ok && t.top == "DISKS" {
				c.add(key, item{t, map[string]blob{".DSK": {tree: tree, name: p, hash: h}}, full})
				return nil
			}
			if len(programs) == 1 && vague(name) && !vague(programs[0].name) {
				label = programs[0].name
			}
			cat := diskCategory(label, vol, full, b, programs)
			c.add(key, item{title{"DISKS", cat, "", label}, map[string]blob{".DSK": {tree: tree, name: p, hash: h}}, full})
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
					if matched || code == "G" && (len(b) > 16384 || len(b)%8192 == 6144 || known) {
						gromBin = code == "G"
						name = name[:len(name)-1]
					}
				}
			}
			id := prefix + path.Dir(p) + "/" + strings.ToUpper(name)
			pair := c.carts[id]
			if pair == nil {
				pair = &cartridge{name: name, dump: strings.EqualFold(strings.Split(p, "/")[0], "DUMPS")}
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
		default:
			if bytes.HasPrefix(b, []byte("\x07TIFILES")) {
				if len(b) < 128 || b[10]&0x83 != 1 {
					c.skip(full, "not a TIFILES PROGRAM")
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
		}
		return nil
	})
}

const xbHash = "86c678ba4a58f4d7b4ca5afa42e44954da0d0f48f1916ed26227d7f07a2afbac"
const eaHash = "e945e2b4c0ce1834910342e246c79c0ff473a44927cd97726502ef0e8fb29d8e"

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
	if len(a)+len(g) == 0 || len(a)%8192 != 0 || len(a) > 16384 || len(g)%8192 != 0 || len(g) > 40960 {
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
	image := bytes.Join([][]byte{a, g}, nil)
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
	t := title{top: "CARTS", name: name}
	hash := fmt.Sprintf("%x", sha256.Sum256(image))
	if p.dump {
		t.top = "DUMPS"
		key = "dump:" + key
	} else if len(a) == 16384 && hash == xbHash {
		t.name = "EXTENDED BASIC"
		copy(image[16384+0x3c8:], []byte{0x05, 0xe0, 0x10})
		if c.xb == nil {
			c.xb = append(image, loader(xbStub)...)
		}
	} else if len(a) == 0 && hash == eaHash {
		t.name = "EDITOR-ASSEMBLER"
	}
	c.add(key, item{t, parts, src})
}

// Check the interpreter independently of the version of the appended loader.
func validXB(b []byte) bool {
	if len(b) != 57344 {
		return false
	}
	return fmt.Sprintf("%x", sha256.Sum256(b[:49152])) == "5a4765b23613c4b809a8d988e39b8044d967a166110b1e2cbf7a236d374628d1"
}
