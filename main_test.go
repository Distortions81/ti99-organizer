package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func listing(t *testing.T, src string) []byte {
	t.Helper()
	b, e := Program(src)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func disk(t *testing.T, data []byte) []byte {
	t.Helper()
	if len(data) > 256 {
		t.Fatal("test fixture too long")
	}
	b := make([]byte, 92160)
	copy(b, "PUZZLE    ")
	binary.BigEndian.PutUint16(b[10:], 360)
	copy(b[13:], "DSK")
	b[257] = 2
	f := b[512:768]
	copy(f, "CHESS     ")
	f[12] = 1
	f[15] = 1
	f[16] = byte(len(data))
	f[28] = 3
	copy(b[768:], data)
	return b
}
func zipped(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range files {
		f, e := w.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write(data); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func put(t *testing.T, p string, b []byte) {
	t.Helper()
	if e := os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
}
func read(t *testing.T, p string) []byte {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestDownloadAndDisk(t *testing.T) {
	b := listing(t, "100 PRINT \"CHESS\"\n110 GOTO 100")
	image := disk(t, b)
	z := zipped(t, map[string][]byte{"001.dsk": image, "old/misc.dsk": image, "readme.doc": []byte("ignore")})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(z) }))
	defer srv.Close()
	out := filepath.Join(t.TempDir(), "out")
	if e := run(srv.URL+"/stuff.zip", out, options{extract: true}); e != nil {
		t.Fatal(e)
	}
	for name, data := range map[string][]byte{
		"DISKS/Puzzle & Strategy/Chess.DSK":   image,
		"BASIC/Puzzle & Strategy/Chess.BAS":   b,
		"BASIC/Puzzle & Strategy/TIBASIC.SYS": loader(tiStub),
		"DUMPS/FAVS.TXT":                      favorites,
	} {
		if !bytes.Equal(data, read(t, filepath.Join(out, name))) {
			t.Fatal(name)
		}
	}
	n := 0
	if e := filepath.WalkDir(out, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() && len(read(t, filepath.Join(p, "FAVS.TXT"))) != 512 {
			t.Fatal(p)
		}
		if strings.HasSuffix(p, ".DSK") {
			n++
		}
		if strings.HasSuffix(p, ".doc") {
			t.Fatal(p)
		}
		return nil
	}); e != nil || n != 1 {
		t.Fatal(e, n)
	}
}
func TestCartsAndListings(t *testing.T) {
	a, g := bytes.Repeat([]byte{17}, 8192), bytes.Repeat([]byte{21}, 6144)
	r := zipped(t, map[string][]byte{
		"layout.xml":   []byte("<romset><resources><rom id='r' file='a.bin'/></resources><configuration><pcb type='standard'><socket id='rom_socket' uses='r'/></pcb></configuration></romset>"),
		"meta-inf.xml": []byte("<romset><name>Car Wars</name></romset>"), "A.BIN": a})
	src := t.TempDir()
	out := t.TempDir()
	put(t, src+"/unknown.zip", zipped(t, map[string][]byte{
		"weird/parsecC.bin": a, "weird/parsecG.bin": g, "old/aaa.rpk": r,
		"abc.BAS":  []byte("100 CALL CLEAR :: PRINT \"HI\"\n110 END"),
		"123.BAS":  []byte("100 PRINT \"SPACE PATROL\"\r\n110 END"),
		"game.BAS": []byte("not tokenized"), "ignored.jpg": []byte("nothing"),
	}))
	t.Chdir(out)
	if e := run(src, ".", options{dry: true}); e != nil {
		t.Fatal(e)
	}
	if items, _ := os.ReadDir(out); len(items) != 0 {
		t.Fatal(items)
	}
	if e := run(src, ".", options{}); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"CARTS/Space/Parsec.C", "CARTS/Space/Parsec.G", "CARTS/Arcade/Car Wars.C", "XBASIC/Other/ABC.XB", "BASIC/Space/Space Patrol.BAS"} {
		b := read(t, p)
		if strings.HasPrefix(p, "CARTS") && len(b) != 8192 {
			t.Fatal(p)
		}
	}
	if e := run(src, out, options{}); e == nil {
		t.Fatal("overwrite")
	}
}
func TestProgramIdentity(t *testing.T) {
	b := listing(t, "100 REM ::\n110 PRINT \"SPRITE\"")
	p, ok := parseProgram(b)
	if !ok || p.xb {
		t.Fatal("misclassified")
	}
	a := bytes.Clone(b)
	for _, i := range []int{2, 4, 6, 10, 14} {
		binary.BigEndian.PutUint16(a[i:], uint16(word(a, i)+64))
	}
	binary.BigEndian.PutUint16(a, uint16(word(a, 2)^word(a, 4)))
	q, ok := parseProgram(a)
	if !ok || p.key != q.key {
		t.Fatal("rebase")
	}
	for i := range b {
		if _, ok := parseProgram(b[:i]); ok {
			t.Fatal(i)
		}
	}
	a[10] = 255
	if _, ok := parseProgram(a); ok {
		t.Fatal("bad pointer")
	}
	img := disk(t, b)
	img[512+28] = 2
	extractPrograms(img, func(string, program) { t.Fatal("overlapping allocation") })
}
func TestLayout(t *testing.T) {
	c := newCollection()
	for i := 0; i < 552; i++ {
		key := fmt.Sprint(i)
		c.software[key] = item{title{"CARTS", "Arcade", "", "A Very Long Cartridge Game Name Testing " + key}, map[string]blob{".C": {}, ".G": {}}, key}
	}
	files, e := c.layout()
	if e != nil {
		t.Fatal(e)
	}
	pairs := 0
	for name := range files {
		if len(filepath.Base(name)) > 32 {
			t.Fatal(name)
		}
		if strings.HasSuffix(name, ".C") {
			if _, ok := files[strings.TrimSuffix(name, ".C")+".G"]; !ok {
				t.Fatal(name)
			}
			pairs++
		}
	}
	if pairs != 552 {
		t.Fatal(pairs)
	}
}
func TestDestinationAndRollback(t *testing.T) {
	src := t.TempDir()
	out := t.TempDir()
	put(t, src+"/test.bas", []byte("100 END"))
	if e := run(src, src+"/sub", options{}); e == nil {
		t.Fatal("overlapping destination")
	}
	put(t, out+"/favs.txt", []byte("keep"))
	if e := run(src, out, options{}); e == nil {
		t.Fatal("case collision")
	}
	if string(read(t, out+"/favs.txt")) != "keep" {
		t.Fatal("overwritten")
	}
	e := writeCard(out, card{"BASIC/new": memory([]byte("temporary")), "favs.txt": memory([]byte("reject"))})
	if e == nil {
		t.Fatal("overwrite")
	}
	if entries, _ := os.ReadDir(out); len(entries) != 1 {
		t.Fatal(entries)
	}
}

func TestGroupAndTitles(t *testing.T) {
	for in, want := range map[string]string{"007-CHESS": "Chess - 007", "MC123 - MUSIC": "Music - MC123", "STOCK_MARKET (1983) [!]": "Stock Market", "CON": "TI Con"} {
		if got := diskName(in, ""); got != want {
			t.Errorf("%s => %s, want %s", in, got, want)
		}
	}
	l := newCollection()
	for i := 1; i <= 3; i++ {
		p := fmt.Sprintf("Tunnels of Doom Disk %d", i)
		l.software[p] = item{title{"DISKS", "Other", "", p}, map[string]blob{".DSK": {}}, p}
	}
	tree, e := l.layout()
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := tree["DISKS/Adventure & RPG/Tunnels of Doom/Tunnels of Doom 2.DSK"]; !ok {
		t.Fatal("not grouped")
	}
}
func TestNoExtraction(t *testing.T) {
	src := t.TempDir() + "/file.dsk"
	put(t, src, disk(t, listing(t, "100 END")))
	out := t.TempDir()
	if err := run(src, out, options{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadDir(out + "/BASIC"); len(b) != 1 || b[0].Name() != "FAVS.TXT" {
		t.Fatal(b)
	}
}
