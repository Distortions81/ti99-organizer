package main

import (
	"archive/zip"
	"bufio"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Ignore both the old "0 - A" and current "0-9 - A" alphabetical buckets.
// Named subfolders carry disk set membership across reorganizations.
var rangeFolder = regexp.MustCompile("^(?:[A-Z0-9]|0-9|(?:0-9|[0-9A-Z]+) - [0-9A-Z]+|[A-Z0-9]+ [(][0-9]+[)])(?: [(][0-9]+[)])?$")

func cartKey(cpu, grom []byte) string {
	h := sha256.New()
	h.Write([]byte{byte(len(cpu) / 8192)})
	h.Write(cpu)
	h.Write(grom)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Keep the set context for duplicate disks. Otherwise prefer the simple
// name, e.g. "Road Runner" over "Road Runner (2)". Resolve ties stably.
func preferred(a, b title) bool {
	if (a.group != "") != (b.group != "") {
		return a.group != ""
	}
	if (a.category == "Other") != (b.category == "Other") {
		return a.category != "Other"
	}
	if len(a.name) != len(b.name) {
		return len(a.name) < len(b.name)
	}
	return a.row() < b.row()
}

func (t title) row() string { return strings.Join([]string{t.top, t.category, t.group, t.name}, "\t") }

func indexCleanTree(tree fs.FS, log io.Writer) (map[string]title, error) {
	records := make(map[string]title)
	type pair struct {
		info      title
		cpu, grom []byte
	}
	pairs := make(map[string]*pair)
	add := func(key string, t title) error {
		if old, ok := records[key]; ok {
			if old.top != t.top {
				return fmt.Errorf("conflicting types for %s and %s", old.name, t.name)
			}
			if preferred(old, t) {
				old, t = t, old
			}
			fmt.Fprintf(log, "Duplicate %s: keeping %q over %q\n", key[:12], t.row(), old.row())
		}
		records[key] = t
		return nil
	}
	var total int64
	err := fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Name() == "__MACOSX" || p == "DUMPS" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToUpper(path.Ext(p))
		var top string
		switch ext {
		case ".BAS":
			top = "BASIC"
		case ".XB":
			top = "XBASIC"
		case ".DSK":
			top = "DISKS"
		case ".C", ".G":
			top = "CARTS"
		default:
			return nil
		}
		fields := strings.Split(p, "/")
		if len(fields) < 2 || len(fields) > 4 || fields[0] != top {
			return fmt.Errorf("unexpected cleaned path %q", p)
		}
		name := strings.TrimSuffix(d.Name(), path.Ext(p))
		t := title{top: top, name: name}
		if len(fields) == 2 {
			if top != "CARTS" || (name != "EXTENDED BASIC" && name != "EDITOR-ASSEMBLER") {
				return fmt.Errorf("missing category in %q", p)
			}
			t.category = "Programming"
		} else {
			t.category = fields[1]
			if top == "DISKS" && len(fields) == 4 && !rangeFolder.MatchString(fields[2]) {
				t.group = fields[2]
			}
		}
		if name == "" {
			return fmt.Errorf("missing name in %q", p)
		}
		for _, s := range []string{t.category, t.group, t.name} {
			if s != "" && (len(s) > 28 || clean(s) != s) {
				return fmt.Errorf("invalid card label %q in %q", s, p)
			}
		}
		b, e := readBounded(tree, p, 360*1024)
		if e != nil {
			return e
		}
		total += int64(len(b))
		if total > 16<<30 {
			return fmt.Errorf("catalog input exceeds 16 GiB")
		}
		switch top {
		case "DISKS":
			if !validDisk(b) {
				return fmt.Errorf("invalid disk %q", p)
			}
			return add(fmt.Sprintf("%x", sha256.Sum256(b)), t)
		case "CARTS":
			stem := strings.TrimSuffix(p, path.Ext(p))
			x := pairs[stem]
			if x == nil {
				x = &pair{info: t}
				pairs[stem] = x
			}
			dst, limit := &x.cpu, 16384
			if ext == ".G" {
				dst, limit = &x.grom, 40960
			}
			if len(b) == 0 || len(b) > limit || len(b)%8192 != 0 || *dst != nil {
				return fmt.Errorf("invalid cartridge component %q", p)
			}
			*dst = b
			return nil
		default:
			prog, ok := parseProgram(b)
			if !ok {
				return fmt.Errorf("invalid short program %q", p)
			}
			return add(prog.key, t)
		}
	})
	if err != nil {
		return nil, err
	}
	for stem, x := range pairs {
		if path.Dir(stem) == "CARTS" {
			sum := fmt.Sprintf("%x", sha256.Sum256(append(x.cpu, x.grom...)))
			if !(x.info.name == "EXTENDED BASIC" && len(x.cpu) == 16384 && sum == xbHash || x.info.name == "EDITOR-ASSEMBLER" && len(x.cpu) == 0 && sum == eaHash) {
				return nil, fmt.Errorf("unrecognized launcher %q", stem)
			}
		}
		if err := add(cartKey(x.cpu, x.grom), x.info); err != nil {
			return nil, err
		}
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("no software in cleaned card tree")
	}
	return records, nil
}

func writeIndex(out io.Writer, records map[string]title) error {
	keys := make([]string, 0, len(records))
	for k := range records {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	w := bufio.NewWriter(out)
	for _, k := range keys {
		if _, e := fmt.Fprintf(w, "%s\t%s\n", k, records[k].row()); e != nil {
			return e
		}
	}
	return w.Flush()
}

func buildCatalog(source, dest string) error {
	info, e := os.Stat(source)
	if e != nil {
		return e
	}
	var tree fs.FS
	if info.IsDir() {
		root, e := os.OpenRoot(source)
		if e != nil {
			return e
		}
		defer root.Close()
		tree = root.FS()
	} else {
		archive, e := zip.OpenReader(source)
		if e != nil {
			return e
		}
		defer archive.Close()
		tree = &archive.Reader
	}
	records, e := indexCleanTree(tree, os.Stderr)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if e != nil {
		return e
	}
	e = writeIndex(f, records)
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(dest)
		return e
	}
	fmt.Printf("Wrote %d fingerprints to %s\n", len(records), dest)
	return nil
}
