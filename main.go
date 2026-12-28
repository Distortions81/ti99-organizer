// Command ti99-organizer identifies, deduplicates and organizes TI-99/4A software.
package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type options struct {
	dry, extract, ea5, cleanup, csv bool
	preset, tape                    string
	limit                           int
}

func main() {
	var opt options
	build := flag.Bool("build-catalog", false, "build a new metadata TSV from an organized library directory or ZIP")
	flag.BoolVar(&opt.dry, "dry-run", false, "scan and check the destination without writing")
	flag.BoolVar(&opt.extract, "extract", true, "also extract short BASIC programs from disks")
	flag.BoolVar(&opt.ea5, "ea5", true, "include likely standalone Editor/Assembler 5 programs")
	flag.BoolVar(&opt.cleanup, "cleanup", false, "omit low-risk redundant disk images from output and include a CSV report")
	flag.BoolVar(&opt.csv, "csv", true, "write Catalog.csv with output and source paths")
	flag.StringVar(&opt.preset, "preset", "encore", "folder size preset: encore (500) or general (12000)")
	flag.IntVar(&opt.limit, "limit", 0, "override the preset folder size (at least 4)")
	flag.StringVar(&opt.tape, "tapedeck", "", "optional TapeDeck99 library.json to help classify unknown titles")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: ti99-organizer [options] SOURCE [DESTINATION]\n       ti99-organizer -build-catalog LIBRARY NEW_TSV\nSource is a folder, ZIP, TI file, or direct download URL. Destination defaults to the current directory.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() < 1 || flag.NArg() > 2 || *build && (flag.NArg() != 2 || flag.NFlag() != 1) {
		flag.Usage()
		os.Exit(2)
	}
	if *build {
		if err := buildCatalog(flag.Arg(0), flag.Arg(1)); err != nil {
			fmt.Fprintln(os.Stderr, "ti99-organizer:", err)
			os.Exit(1)
		}
		return
	}
	dst := flag.Arg(1)
	if dst == "" {
		dst = "."
	}
	if err := run(flag.Arg(0), dst, opt); err != nil {
		fmt.Fprintln(os.Stderr, "ti99-organizer:", err)
		os.Exit(1)
	}
}

var roots = []string{"BASIC", "XBASIC", "CARTS", "DISKS", "EA5"}

// Resolve symlinks even when the destination's last components are new.
func resolve(name string) (string, error) {
	p, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	var tail []string
	for {
		_, err = os.Lstat(p)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(p) == p {
			return "", err
		}
		tail = append(tail, filepath.Base(p))
		p = filepath.Dir(p)
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	for i := len(tail) - 1; i >= 0; i-- {
		p = filepath.Join(p, tail[i])
	}
	return p, nil
}

func run(source, dest string, opt options) error {
	dst, err := resolve(dest)
	if err != nil {
		return err
	}
	if err = checkDest(dst); err != nil {
		return err
	}
	if err = opt.defaults(); err != nil {
		return err
	}
	lib := newCollection()
	lib.opt = opt
	if opt.tape != "" {
		lib.tape, err = loadTape(opt.tape)
		if err != nil {
			return err
		}
	}
	defer lib.close()
	if err = scanSource(lib, source, dst, opt.extract); err != nil {
		return err
	}
	layout, err := lib.layout()
	if err != nil {
		return err
	}
	if opt.csv || opt.cleanup {
		if err = checkReport(dst); err != nil {
			return err
		}
		layout["Catalog.csv"] = memory(lib.report())
	}
	if err = checkDest(dst); err != nil {
		return err
	}
	counts := map[string]int{}
	for p := range layout {
		counts[path.Ext(p)]++
	}
	fmt.Printf("%d BASIC, %d XBASIC, %d disks, %d cartridge files, %d extracted programs included, %d skipped\n", counts[".BAS"], counts[".XB"], counts[".DSK"], counts[".C"]+counts[".G"], lib.extracted, lib.skipped)
	fmt.Printf("%d catalog matches, %d duplicates omitted\n", lib.matched, lib.duplicates)
	fmt.Printf("%d E/A 5 programs (%d parts), %d disk images omitted by cleanup\n", lib.eaCount, counts[".TFI"], len(lib.omitted))
	if opt.dry {
		fmt.Printf("Dry run. Would write %d files to %s\n", len(layout), dst)
		return nil
	}
	if err = writeLibrary(dst, layout); err != nil {
		return err
	}
	fmt.Printf("Verified %d files in %s\n", len(layout), dst)
	return nil
}

// A clean tree avoids mixing categories or cartridge pairs from different runs.
func checkDest(dst string) error {
	entries, err := os.ReadDir(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, d := range entries {
		n := strings.ToUpper(strings.TrimRight(d.Name(), " ."))
		if slices.Contains(roots, n) {
			if d.Name() == n && d.IsDir() {
				children, e := os.ReadDir(filepath.Join(dst, n))
				if e != nil {
					return e
				}
				if len(children) == 0 {
					continue
				}
			}
			return fmt.Errorf("%s already exists in %s. Use a fresh destination", d.Name(), dst)
		}
	}
	return nil
}

func readBounded(tree fs.FS, p string, limit int) ([]byte, error) {
	f, err := tree.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err == nil && len(b) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", p, limit)
	}
	return b, err
}

// Reopen disk images on demand instead of retaining gigabytes in RAM.
type blob struct {
	data []byte
	tree fs.FS
	name string
	hash [32]byte
}

func memory(b []byte) blob { return blob{data: b} }
func (b blob) read() ([]byte, error) {
	if b.tree == nil {
		return b.data, nil
	}
	data, err := readBounded(b.tree, b.name, 360*1024)
	if err == nil && sha256.Sum256(data) != b.hash {
		return nil, fmt.Errorf("source changed during scan: %s", b.name)
	}
	return data, err
}

type outputFiles map[string]blob

func writeLibrary(dst string, files outputFiles) (err error) {
	if err = os.MkdirAll(dst, 0755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer root.Close()
	var created []string
	defer func() {
		if err != nil {
			for i := len(created) - 1; i >= 0; i-- {
				if e := root.Remove(created[i]); e != nil {
					err = errors.Join(err, e)
				}
			}
		}
	}()
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	dirs := map[string]bool{".": true}
	for _, p := range paths {
		name := filepath.FromSlash(p)
		dir := filepath.Dir(name)
		if !dirs[dir] {
			var chain []string
			for d := dir; !dirs[d]; d = filepath.Dir(d) {
				chain = append(chain, d)
			}
			for i := len(chain) - 1; i >= 0; i-- {
				d := chain[i]
				if e := root.Mkdir(d, 0755); e == nil {
					created = append(created, d)
				} else if info, se := root.Lstat(d); !errors.Is(e, fs.ErrExist) || se != nil || !info.IsDir() {
					return e
				}
				dirs[d] = true
			}
		}
		data, e := files[p].read()
		if e != nil {
			return e
		}
		f, e := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if e != nil {
			return e
		}
		created = append(created, name)
		_, e = f.Write(data)
		if e = errors.Join(e, f.Close()); e != nil {
			return e
		}
		verify, e := root.ReadFile(name)
		if e != nil {
			return e
		}
		if !bytes.Equal(verify, data) {
			return fmt.Errorf("verification failed: %s", name)
		}
	}
	return nil
}
