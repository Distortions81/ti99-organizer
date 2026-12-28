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
		"DISKS/Puzzle & Strategy/Chess.DSK": image,
		"BASIC/Puzzle & Strategy/Chess.BAS": b,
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
		if !d.IsDir() {
			n++
		}
		return nil
	}); e != nil || n != 2 {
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
	if _, _, ok := directory(img); ok {
		t.Fatal("overlapping allocation")
	}
}
func TestLayout(t *testing.T) {
	c := newCollection()
	for i := 0; i < 552; i++ {
		key := fmt.Sprint(i)
		c.software[key] = item{title{top: "CARTS", category: "Arcade", name: "A Very Long Cartridge Game Name Testing " + key}, map[string]blob{".C": {}, ".G": {}}, key}
	}
	files, e := c.layout()
	if e != nil {
		t.Fatal(e)
	}
	pairs := 0
	for name := range files {
		if !strings.HasPrefix(name, "CARTS/Arcade/Other Arcade/Collection ") {
			t.Fatal(name)
		}
		if strings.HasSuffix(name, ".C") {
			if _, ok := files[strings.TrimSuffix(name, ".C")+".G"]; !ok {
				t.Fatal(name)
			}
			pairs++
		}
	}
	if pairs != 552 || len(files) != 1104 {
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
	put(t, out+"/basic", []byte("keep"))
	if e := run(src, out, options{}); e == nil {
		t.Fatal("case collision")
	}
	if string(read(t, out+"/basic")) != "keep" {
		t.Fatal("overwritten")
	}
	e := writeLibrary(out, outputFiles{"BASIC/new": memory([]byte("temporary")), "basic": memory([]byte("reject"))})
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
	for i := 1; i <= 12; i++ {
		p := fmt.Sprintf("Tunnels of Doom Disk %d", i)
		l.software[p] = item{title{top: "DISKS", category: "Other", name: p}, map[string]blob{".DSK": {}}, p}
	}
	tree, e := l.layout()
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := tree["DISKS/Adventure & RPG/Tunnels of Doom/Tunnels of Doom 12.DSK"]; !ok {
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
	if _, err := os.Stat(out + "/BASIC"); !os.IsNotExist(err) {
		t.Fatalf("unexpected BASIC directory or error: %v", err)
	}
}

func TestSoftwareOnly(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	put(t, out+"/README.TXT", []byte("keep"))
	put(t, src+"/other.sys", []byte("ignored"))
	put(t, src+"/test.xb", []byte("100 CALL CLEAR :: PRINT 1"))
	if err := run(src, out, options{}); err != nil {
		t.Fatal(err)
	}
	if string(read(t, out+"/README.TXT")) != "keep" {
		t.Fatal("existing file changed")
	}
	files, err := filepath.Glob(filepath.Join(out, "XBASIC", "*", "*.XB"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && p != files[0] && d.Name() != "README.TXT" {
			t.Errorf("unexpected output %s", p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
