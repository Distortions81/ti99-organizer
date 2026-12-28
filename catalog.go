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
var collectionPage = regexp.MustCompile("^Collection [0-9]+$")
var rangeFolder = regexp.MustCompile("^(?:[A-Z0-9]|0-9|(?:0-9|[0-9A-Z]+) - [0-9A-Z]+|[A-Z0-9]+ [(][0-9]+[)])(?: [(][0-9]+[)])?$")

func cartKey(cpu, grom []byte) string {
	h := sha256.New()
	banks := len(cpu) / 8192
	if banks >= 256 {
		h.Write([]byte{0xff, byte(banks >> 8)})
	}
	h.Write([]byte{byte(banks)})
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

func (t title) row() string {
	row := strings.Join([]string{t.top, t.category, t.group, t.name}, "\t")
	if t.subject != "" {
		row += "\t" + t.subject
	}
	return row
}

func indexCleanTree(tree fs.FS, log io.Writer) (map[string]title, error) {
	records := make(map[string]title)
	type pair struct {
		info      title
		cpu, grom []byte
	}
	pairs := make(map[string]*pair)
	ea := map[string][]tiFile{}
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
		if d.IsDir() && !strings.Contains(p, "/") && !slices.Contains(roots, p) {
			return fs.SkipDir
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
		ext := strings.ToUpper(path.Ext(p))
		var top string
		switch ext {
		case ".TFI", ".TIFILES":
			if !strings.HasPrefix(p, "EA5/") {
				return nil
			}
			top = "EA5"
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
		if top == "EA5" {
			if len(fields) < 4 || len(fields) > 6 {
				return fmt.Errorf("unexpected EA5 path %q", p)
			}
			img, e := readBounded(tree, p, 8192+128)
			if e != nil {
				return e
			}
			total += int64(len(img))
			if total > 16<<30 {
				return fmt.Errorf("catalog input exceeds 16 GiB")
			}
			part, ok := parseLoose(img, p)
			if !ok {
				return fmt.Errorf("invalid EA5 part %q", p)
			}
			ea[path.Dir(p)] = append(ea[path.Dir(p)], part)
			return nil
		}
		if len(fields) == 5 && collectionPage.MatchString(fields[3]) {
			fields = append(fields[:3], fields[4])
		}
		if len(fields) < 2 || len(fields) > 4 || fields[0] != top {
			return fmt.Errorf("unexpected cleaned path %q", p)
		}
		name := strings.TrimSuffix(d.Name(), path.Ext(p))
		t := title{top: top, name: name}
		if len(fields) == 2 {
			t.category = category(name)
		} else {
			t.category = fields[1]
			if len(fields) == 4 && !rangeFolder.MatchString(fields[2]) {
				label := fields[2]
				if top == "DISKS" && !subjects[t.category][label] {
					t.group = label
				} else {
					t.subject = label
				}
			}
		}
		if name == "" {
			return fmt.Errorf("missing name in %q", p)
		}
		for _, s := range []string{t.category, t.group, t.name, t.subject} {
			if s != "" && (len(s) > maxStem || clean(s) != s) {
				return fmt.Errorf("invalid library label %q in %q", s, p)
			}
		}
		bound := 360 * 1024
		if ext == ".C" {
			bound = maxCart
		}
		b, e := readBounded(tree, p, bound)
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
			dst, limit := &x.cpu, maxCart
			if ext == ".G" {
				dst, limit = &x.grom, 40960
			}
			if len(b) == 0 || (ext == ".C" && !validCPU(b)) || len(b) > limit || len(b)%8192 != 0 || *dst != nil {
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
	for dir, files := range ea {
		var found []tiFile
		chains(files, func(parts []tiFile) { found = parts })
		if len(found) != len(files) {
			return nil, fmt.Errorf("incomplete or ambiguous EA5 program %q", dir)
		}
		fields := strings.Split(dir, "/")
		t := title{top: "EA5", category: fields[1], name: path.Base(dir)}
		if len(fields) > 3 {
			t.subject = fields[2]
		}
		if err := add(eaKey(found), t); err != nil {
			return nil, err
		}
	}
	for _, x := range pairs {
		if err := add(cartKey(x.cpu, x.grom), x.info); err != nil {
			return nil, err
		}
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("no software in organized library")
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
