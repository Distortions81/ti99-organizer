package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Fetch a user-specified direct download only. Never follow links in an
// HTML page or use the server's filename as a filesystem path.
func download(link string) (string, func(), error) {
	client := http.Client{Timeout: 15 * time.Minute}
	r, err := client.Get(link)
	if err != nil {
		return "", nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("download: %s", r.Status)
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
		return "", nil, errors.New("expected a direct download link, received HTML")
	}
	const limit = 4 << 30
	if r.ContentLength > limit {
		return "", nil, errors.New("download exceeds 4 GiB")
	}
	tmp, err := os.MkdirTemp("", "ti99-organizer-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	name := short(strings.TrimSuffix(path.Base(r.Request.URL.Path), path.Ext(r.Request.URL.Path)), 80)
	ext := strings.ToUpper(path.Ext(r.Request.URL.Path))
	switch ext {
	case ".DSK", ".RPK", ".C", ".G", ".BIN", ".ROM", ".GRM", ".BAS", ".XB", ".TFI", ".TIFILES", ".B99", ".X99":
	default:
		ext = ".ZIP"
	}
	target := filepath.Join(tmp, name+ext)
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		cleanup()
		return "", nil, err
	}
	n, e := io.Copy(f, io.LimitReader(r.Body, limit+1))
	err = errors.Join(e, f.Close())
	if n > limit {
		err = errors.New("download exceeds 4 GiB")
	}
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return target, cleanup, nil
}

func scanSource(lib *collection, source, dst string, extract bool) error {
	if link, e := url.Parse(source); e == nil && (link.Scheme == "https" || link.Scheme == "http") {
		file, cleanup, e := download(source)
		if e != nil {
			return e
		}
		lib.archives = append(lib.archives, cleanupFunc(cleanup))
		source = file
	}
	src, e := resolve(source)
	if e != nil {
		return e
	}
	info, e := os.Stat(src)
	if e != nil {
		return e
	}
	if info.IsDir() {
		rel, e := filepath.Rel(src, dst)
		if e == nil && filepath.IsLocal(rel) {
			return errors.New("choose an output directory outside the source tree")
		}
		dir, e := os.OpenRoot(src)
		if e != nil {
			return e
		}
		lib.archives = append(lib.archives, dir)
		return lib.scan(dir.FS(), extract)
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a directory, ZIP or TI file")
	}
	if strings.EqualFold(filepath.Ext(src), ".zip") {
		z, e := zip.OpenReader(src)
		if e != nil {
			return fmt.Errorf("opening ZIP: %w", e)
		}
		lib.archives = append(lib.archives, z)
		return lib.scan(&z.Reader, extract)
	}
	return lib.scan(singleFile{os.DirFS(filepath.Dir(src)), filepath.Base(src)}, extract)
}

type cleanupFunc func()

func (f cleanupFunc) Close() error { f(); return nil }

type singleFile struct {
	fs.FS
	name string
}

func (s singleFile) ReadDir(dir string) ([]fs.DirEntry, error) {
	i, e := fs.Stat(s.FS, s.name)
	if e != nil {
		return nil, e
	}
	return []fs.DirEntry{fs.FileInfoToDirEntry(i)}, nil
}
