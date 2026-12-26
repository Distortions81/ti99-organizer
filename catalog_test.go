package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/fstest"
)

func TestCleanCatalog(t *testing.T) {
	data := listing(t, "100 PRINT \"CATALOG TEST\"")
	img := disk(t, data)
	cpu, grom := bytes.Repeat([]byte{1}, 8192), bytes.Repeat([]byte{2}, 8192)
	tree := fstest.MapFS{
		"BASIC/Space/R - Z/Ship (2).BAS":          {Data: data},
		"BASIC/Space/R - Z/Ship.BAS":              {Data: data},
		"DISKS/Other/0 - C/001.DSK":               {Data: img},
		"DISKS/Programming/TI Forth/Source A.DSK": {Data: img},
		"CARTS/Arcade/Space Ball.C":               {Data: cpu},
		"CARTS/Arcade/Space Ball.G":               {Data: grom},
		"CARTS/FAVS.TXT":                          {Data: favorites},
		"BASIC/TIBASIC.SYS":                       {Data: loader(tiStub)},
		"DUMPS/Unknown.C":                         {Data: cpu},
	}
	db, err := indexCleanTree(tree, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(db) != 3 {
		t.Fatal(len(db))
	}
	p, _ := parseProgram(data)
	if got := db[p.key]; got != (title{"BASIC", "Space", "", "Ship"}) {
		t.Fatal(got)
	}
	if got := db[cartKey(cpu, grom)]; got != (title{"CARTS", "Arcade", "", "Space Ball"}) {
		t.Fatal(got)
	}
	orig := catalog
	catalog = db
	defer func() { catalog = orig }()
	c := newCollection()
	files := fstest.MapFS{
		"random0001.dsk":    {Data: img},
		"generic/unnamed.C": {Data: cpu},
		"generic/unnamed.G": {Data: grom},
	}
	if err := c.scan(files, true); err != nil {
		t.Fatal(err)
	}
	card, err := c.layout()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"BASIC/Space/Ship.BAS", "DISKS/Programming/TI Forth/Source A.DSK", "CARTS/Arcade/Space Ball.C", "CARTS/Arcade/Space Ball.G"} {
		if _, ok := card[path]; !ok {
			t.Error(path)
		}
	}
	if c.matched != 3 {
		t.Fatal(c.matched)
	}
	tree["XBASIC/Space/Ship.XB"] = &fstest.MapFile{Data: data}
	if _, err = indexCleanTree(tree, io.Discard); err == nil {
		t.Fatal("conflicting BASIC dialects must be reviewed")
	}
}

func TestBundledDatabase(t *testing.T) {
	var out bytes.Buffer
	if err := writeIndex(&out, catalog); err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(titles, "\r\n", "\n") != out.String() {
		t.Fatal("embedded records are not sorted and unique")
	}
	for k, v := range catalog {
		if len(k) != 64 || strings.Trim(k, "0123456789abcdef") != "" || v.name == "" || v.category == "" {
			t.Fatalf("bad fingerprint %s", k)
		}
	}
	for name, want := range map[string]string{"EXTENDED BASIC": "CARTS", "EDITOR-ASSEMBLER": "CARTS"} {
		found := false
		for _, v := range catalog {
			if v.name == name && v.top == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s", name)
		}
	}
}

func TestRangeFolders(t *testing.T) {
	for _, f := range []string{"A", "0-9", "0 - A", "0-9 - O", "0-9 (2)", "0-9 - B (3)", "MA - ME", "PLATO (1)"} {
		if !rangeFolder.MatchString(f) {
			t.Errorf("%q parsed as disk group", f)
		}
	}
	for _, f := range []string{"TI Forth", "Tunnels of Doom", "Nuts and Bolts", "Af"} {
		if rangeFolder.MatchString(f) {
			t.Errorf("%q parsed as alphabetical folder", f)
		}
	}
}
