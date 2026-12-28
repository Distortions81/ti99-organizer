package main

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"
)

func TestPresetsAndSubjects(t *testing.T) {
	for preset, want := range map[string]int{"general": 12000, "encore": 500} {
		o := options{preset: preset}
		if err := o.defaults(); err != nil || o.limit != want {
			t.Fatal(o, err)
		}
	}
	for _, o := range []options{{preset: "bogus"}, {limit: 1}} {
		if o.defaults() == nil {
			t.Fatal(o)
		}
	}
	c := newCollection()
	c.opt.limit = 4
	for i := range 13 {
		n := fmt.Sprintf("Maze %d", i)
		sub := c.subject("Arcade", n, "")
		if sub != "Maze & Chase" {
			t.Fatal(sub)
		}
		c.software[n] = item{title{top: "BASIC", category: "Arcade", name: n, subject: sub}, map[string]blob{".BAS": {}}, n}
	}
	out, err := c.layout()
	if err != nil || len(out) != 13 {
		t.Fatal(err, len(out))
	}
	counts := map[string]int{}
	for p := range out {
		if !strings.HasPrefix(p, "BASIC/Arcade/Maze & Chase/Collection ") {
			t.Fatal(p)
		}
		counts[path.Dir(p)]++
		if counts[path.Dir(p)] > 4 {
			t.Fatal(counts)
		}
	}
	if len(counts) != 4 {
		t.Fatal(counts)
	}
}

func TestTapeHints(t *testing.T) {
	file := filepath.Join(t.TempDir(), "library.json")
	put(t, file, []byte(`{"lib":[{"title":"Zzyyxx","category":"arcade","description":"Escape the maze"},{"title":"Zzyyqq","category":"music"},{"title":"Zzyyqq","category":"education"}]}`))
	c := newCollection()
	var err error
	c.tape, err = loadTape(file)
	if err != nil {
		t.Fatal(err)
	}
	if c.topic("Zzyyxx") != "Arcade" || c.subject("Arcade", "Zzyyxx", "") != "Maze & Chase" || c.topic("Zzyyqq") != "Other" {
		t.Fatal(c.tape)
	}
	if c.subject("Utilities", "Untitled", "LABELS AND ENVELOPES") == "" {
		t.Fatal("missing prompt hint")
	}
}

func allocatedDisk(t *testing.T, b []byte) []byte {
	img := disk(t, b)
	img[56] = 15
	return img
}
func TestDiskDecisions(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		omit      bool
	}{
		{"plain", "100 PRINT \"OPEN #1\"\n110 REM CALL LOAD", true},
		{"disk", "100 OPEN #1:\"DSK1.DATA\",INPUT", false},
		{"external", "100 CALL LINK(\"TEST\")", false},
		{"chain", "100 RUN \"MORE\"", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			img := allocatedDisk(t, listing(t, tt.src))
			for _, enable := range []bool{true, false} {
				c := newCollection()
				c.opt = options{cleanup: enable, csv: true}
				if err := c.scan(fstest.MapFS{"demo.dsk": {Data: img}}, true); err != nil {
					t.Fatal(err)
				}
				out, err := c.layout()
				if err != nil {
					t.Fatal(err)
				}
				if (len(c.omitted) == 1) != (tt.omit && enable) || len(out)+len(c.omitted) != 2 {
					t.Fatal(tt, enable, len(out), string(c.report()))
				}
			}
		})
	}
}
func TestAllocatedSectorDuplicates(t *testing.T) {
	b := allocatedDisk(t, listing(t, "100 END"))
	for _, variant := range []string{"free", "allocated", "label", "raw", "bitmap", "set"} {
		t.Run(variant, func(t *testing.T) {
			a, z := bytes.Clone(b), bytes.Clone(b)
			z[2048] = 17
			names := []string{"one.dsk", "two.dsk"}
			switch variant {
			case "allocated":
				z[1023] = 1
			case "label":
				z[0] = 'X'
			case "raw":
				copy(a[910:], "SECTOR")
				copy(z[910:], "SECTOR")
			case "bitmap":
				a[56] = 31
				z[56] = 31
			case "set":
				names = []string{"Demo Disk 1.dsk", "Demo Disk 2.dsk"}
			}
			c := newCollection()
			c.opt.cleanup = true
			if err := c.scan(fstest.MapFS{names[0]: {Data: a}, names[1]: {Data: z}}, false); err != nil {
				t.Fatal(err)
			}
			out, err := c.layout()
			if err != nil || (len(out) == 1) != (variant == "free") {
				t.Fatal(variant, err, len(out), string(c.report()))
			}
		})
	}
}

func segment(t *testing.T, name string, addr int, next bool, body ...byte) tiFile {
	t.Helper()
	b := append(make([]byte, 6), body...)
	if next {
		b[0] = 255
		b[1] = 255
	}
	binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
	binary.BigEndian.PutUint16(b[4:], uint16(addr))
	return tiFile{name: name, data: b}
}
func TestEA5Chains(t *testing.T) {
	a := segment(t, "PART1", 0xa000, true, 4, 0x60, 0xb0, 0)
	z := segment(t, "PART2", 0xb000, false, 3, 0, 0, 0)
	img := allocatedDisk(t, a.data)
	copy(img[512:522], "PART1     ")
	img[259] = 4
	img[56] = 63
	f := img[1024:1280]
	copy(f, "PART2     ")
	f[12] = 1
	f[15] = 1
	f[16] = byte(len(z.data))
	f[28] = 5
	copy(img[1280:], z.data)
	tree := fstest.MapFS{"game.dsk": {Data: img}, "other/one.tfi": {Data: a.tifiles()}, "other/two.tfi": {Data: z.tifiles()}}
	c := newCollection()
	c.opt = options{ea5: true, cleanup: true}
	if err := c.scan(tree, true); err != nil {
		t.Fatal(err)
	}
	out, err := c.layout()
	if err != nil || len(out) != 3 || c.eaCount != 1 || len(c.omitted) != 0 {
		t.Fatal(err, c.eaCount, len(out))
	}
	clean := fstest.MapFS{}
	for p, f := range out {
		if path.Ext(p) != ".TFI" {
			continue
		}
		clean[p] = &fstest.MapFile{Data: f.data}
		b, ok := parseLoose(f.data, p)
		if !ok || !(bytes.Equal(a.data, b.data) || bytes.Equal(z.data, b.data)) {
			t.Fatal(p)
		}
	}
	db, err := indexCleanTree(clean, io.Discard)
	if err != nil || db[eaKey([]tiFile{a, z})].top != "EA5" {
		t.Fatal(err, db)
	}
	lower := segment(t, "PART1", 0x2000, true, 0, 0, 0, 0)
	dep := segment(t, "X", 0xa000, false, 3, 0, 0, 0, 'D', 'S', 'K')
	for _, parts := range [][]tiFile{{a}, {lower, z}, {a, z, z}, {dep}, {a, segment(t, "PART2", 0xa002, false, 3, 0, 0, 0)}} {
		c := newCollection()
		c.assembly(parts, "test.dsk")
		if c.eaCount != 0 {
			t.Fatal(parts)
		}
	}
}

func TestCSVAndDryRun(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "new")
	img := allocatedDisk(t, listing(t, "100 PRINT \"MAZE\""))
	img[512] = 255
	put(t, filepath.Join(src, "=file.dsk"), img)
	opt := options{csv: true, extract: true, dry: true}
	if err := run(src, dst, opt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	opt.dry = false
	if err := run(src, dst, opt); err != nil {
		t.Fatal(err)
	}
	b := read(t, filepath.Join(dst, "Catalog.csv"))
	rows, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil || !utf8.Valid(b) || len(rows) != 3 {
		t.Fatal(err, string(b))
	}
	for _, r := range rows[1:] {
		if r[6] != "'=file.dsk" {
			t.Fatal(r)
		}
	}
	if !bytes.Equal(read(t, filepath.Join(src, "=file.dsk")), img) {
		t.Fatal("source modified")
	}
}

func TestBankedAndCategoryLimit(t *testing.T) {
	b := make([]byte, 2<<20)
	b[0] = 0xaa
	if !validCPU(b) || validCPU(b[:24576]) || validCPU(make([]byte, 65536)) {
		t.Fatal("bank geometry")
	}
	c := newCollection()
	if err := c.scan(fstest.MapFS{"Something.bin": {Data: b}}, true); err != nil {
		t.Fatal(err)
	}
	files, err := c.layout()
	if err != nil || len(files) != 1 {
		t.Fatal(err, len(files))
	}
	for p, f := range files {
		if !strings.HasSuffix(p, ".C") || !bytes.Equal(f.data, b) {
			t.Fatal(p)
		}
	}
}
func TestRawCodeInFreeSpace(t *testing.T) {
	a := allocatedDisk(t, listing(t, "100 END"))
	z := bytes.Clone(a)
	copy(z[1100:], []byte{0x06, 0xa0, 0x20, 0x00, 0, 10})
	c := newCollection()
	c.opt.cleanup = true
	if err := c.scan(fstest.MapFS{"one.dsk": {Data: a}, "two.dsk": {Data: z}}, false); err != nil {
		t.Fatal(err)
	}
	if out, err := c.layout(); err != nil || len(out) != 2 {
		t.Fatal(err, string(c.report()))
	}
}
