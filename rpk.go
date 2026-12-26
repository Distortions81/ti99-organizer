package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

type resource struct {
	ID   string "xml:\"id,attr\""
	File string "xml:\"file,attr\""
	Uses string "xml:\"uses,attr\""
}
type pcb struct {
	Type    string     "xml:\"type,attr\""
	Sockets []resource "xml:\"socket\""
}
type manifest struct {
	Resources []resource "xml:\"resources>rom\""
	Boards    []pcb      "xml:\"configuration>pcb\""
}

// Only standard and paged boards without extra hardware are supported.
func rpk(b []byte) (string, []byte, []byte, error) {
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		return "", nil, nil, e
	}
	names := map[string]string{}
	for _, f := range z.File {
		n := strings.ToLower(f.Name)
		if f.FileInfo().IsDir() {
			continue
		}
		if !fs.ValidPath(f.Name) || names[n] != "" {
			return "", nil, nil, errors.New("invalid or duplicate RPK member")
		}
		names[n] = f.Name
	}
	get := func(n string) ([]byte, error) { return readBounded(z, names[strings.ToLower(n)], 65536) }
	layout, e := get("layout.xml")
	if e != nil {
		return "", nil, nil, e
	}
	var m manifest
	if e = xml.Unmarshal(layout, &m); e != nil {
		return "", nil, nil, e
	}
	if len(m.Boards) != 1 {
		return "", nil, nil, errors.New("expected one PCB")
	}
	board := m.Boards[0]
	if board.Type != "standard" && board.Type != "paged" {
		return "", nil, nil, fmt.Errorf("unsupported PCB %q", board.Type)
	}
	files := map[string]string{}
	for _, r := range m.Resources {
		if r.ID == "" || r.File == "" || files[r.ID] != "" {
			return "", nil, nil, errors.New("ambiguous ROM definition")
		}
		files[r.ID] = r.File
	}
	images := map[string][]byte{}
	for _, s := range board.Sockets {
		if s.ID != "rom_socket" && s.ID != "grom_socket" && !(s.ID == "rom2_socket" && board.Type == "paged") {
			return "", nil, nil, errors.New("extra hardware")
		}
		if _, exists := images[s.ID]; exists {
			return "", nil, nil, errors.New("duplicate socket")
		}
		data, e := get(files[s.Uses])
		if e != nil {
			return "", nil, nil, e
		}
		if len(data) == 0 {
			return "", nil, nil, errors.New("empty ROM")
		}
		images[s.ID] = data
	}
	cpu := images["rom_socket"]
	if board.Type == "paged" {
		cpu = nil
		for _, id := range []string{"rom_socket", "rom2_socket"} {
			data := images[id]
			if len(data) < 8192 || len(bytes.Trim(data[8192:], "\x00")) > 0 {
				return "", nil, nil, errors.New("invalid paged ROM")
			}
			cpu = append(cpu, data[:8192]...)
		}
	} else if len(cpu) > 8192 {
		return "", nil, nil, errors.New("oversized standard ROM")
	}
	var meta struct {
		Name string "xml:\"name\""
	}
	if data, e := get("meta-inf.xml"); e == nil {
		_ = xml.Unmarshal(data, &meta)
	}
	return meta.Name, cpu, images["grom_socket"], nil
}
