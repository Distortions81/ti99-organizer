package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"slices"
	"strings"
)

// A file can be a fragmented PROGRAM, a data file, or a loose TIFILES part.
type tiFile struct {
	name      string
	data, fdr []byte
	source    string
}

func (f tiFile) program() bool { return len(f.fdr) == 0 || f.fdr[12]&0x83 == 1 }

type diskInfo struct {
	allocated, contents string
	programs            []string
	reason              string
}

// Validate the complete directory, including data files and their allocation.
// Missing or stale allocation bits prohibit cleanup but do not prevent reading.
func directory(b []byte) (files []tiFile, used []bool, ok bool) {
	if !validDisk(b) {
		return nil, nil, false
	}
	used = make([]bool, len(b)/256)
	used[0], used[1] = true, true
	var ids []int
	seen := map[string]bool{}
	end := false
	for i := 256; i < 512; i += 2 {
		sector := word(b, i)
		if sector == 0 {
			end = true
			continue
		}
		if end || sector >= len(used) || used[sector] {
			return nil, nil, false
		}
		ids = append(ids, sector)
		used[sector] = true
	}
	for _, s := range ids {
		f := b[s*256 : (s+1)*256]
		name := strings.TrimRight(string(f[:10]), " \x00")
		if name == "" || seen[name] {
			return nil, nil, false
		}
		seen[name] = true
		n := word(f, 14)
		if n > len(used) {
			return nil, nil, false
		}
		data := make([]byte, 0, n*256)
		for j := 28; j+2 < len(f) && len(data) < n*256; j += 3 {
			start := int(f[j]) + int(f[j+1]&15)*256
			end := 1 + int(f[j+1]>>4) + 16*int(f[j+2])
			count := end - len(data)/256
			if count <= 0 || end > n || start+count > len(used) {
				return nil, nil, false
			}
			for sec := start; sec < start+count; sec++ {
				if used[sec] {
					return nil, nil, false
				}
				used[sec] = true
				data = append(data, b[sec*256:(sec+1)*256]...)
			}
		}
		if len(data) != n*256 {
			return nil, nil, false
		}
		if f[12]&1 != 0 && f[16] != 0 {
			if n == 0 {
				return nil, nil, false
			}
			data = data[:len(data)-256+int(f[16])]
		}
		files = append(files, tiFile{name, data, f, ""})
	}
	return files, used, true
}

func allocatedKey(b []byte, used []bool) string {
	h := sha256.New()
	for i, v := range used {
		if (b[56+i/8]&(1<<(i%8)) != 0) != v {
			return ""
		}
		if v {
			h.Write(b[i*256 : (i+1)*256])
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
func rawAccess(b []byte) bool {
	for _, s := range []string{"SECTOR", "GPL SYSTEM", "DISK BACKUP", "DISKASSEMBLER", "FORTH", "PASCAL", "UCSD", "DISK MANAGER", "DISK EDITOR", "DISK COPY", "INFOCOM", "READ BLOCK", "WRITE BLOCK", "BLOCK NUMBER", "BLOCK NO.", "DISK COPIER", "DISK REPAIR", "DISK ACCESS", "COPY & BACKUP", "DISK MANAGEMENT", "PLATO", "\x02\x0c\x11\x00\x1d\x00", "\x83\x4c\x83\x4e"} {
		if bytes.Contains(b, []byte(s)) {
			return true
		}
	}
	for i := 0; i+6 <= len(b); i++ {
		if b[i] == 2 && word(b, i+2) == 0x1100 && word(b, i+4) == 0x1d00 {
			return true
		}
		if (b[i] == 4 && b[i+1] == 32 || b[i] == 6 && b[i+1] == 160) && word(b, i+4) == 10 {
			return true
		}
	}
	return false
}

func (c *collection) readDisk(tree fs.FS, path, src, base string, b []byte, extract bool) {
	hash := sha256.Sum256(b)
	key := hex.EncodeToString(hash[:])
	c.origin(key, origin{source: src})
	if _, ok := c.software[key]; ok {
		c.duplicates++
		return
	}
	vol := strings.Trim(string(b[:10]), " \x00")
	label := diskName(base, vol)
	files, used, valid := directory(b)
	info := diskInfo{}
	var names, programKeys []string
	var programs []title
	risk := false
	for _, f := range files {
		names = append(names, f.name)
		if !extract || !f.program() {
			continue
		}
		pr, ok := parseProgram(f.data)
		if !ok {
			continue
		}
		n := f.name
		if vague(n) {
			n = label + " " + n
		}
		c.program(pr, n, src, pr.xb, true)
		c.origin(pr.key, origin{source: src, disk: src, internal: f.name})
		programs = append(programs, c.software[pr.key].title)
		programKeys = append(programKeys, pr.key)
		if pr.dependent || !bytes.Equal(pr.raw, f.data) || bytes.Contains(bytes.ToUpper(f.data), []byte("DSK")) {
			risk = true
		}
	}
	if extract && c.opt.ea5 {
		c.assembly(files, src)
	}
	if len(programs) == 1 && vague(base) && !vague(programs[0].name) {
		label = programs[0].name
	}
	t, known := catalog[key]
	if !known {
		cat := diskCategory(label, vol, src, b, programs)
		if cat == "Other" {
			cat = c.topic(label)
		}
		t = title{top: "DISKS", category: cat, name: label, subject: c.subject(cat, label, vol+" "+strings.Join(names, " "))}
	}
	if valid && len(files) > 0 {
		info.allocated = allocatedKey(b, used)
		info.contents = contentKey(files)
	}
	switch {
	case !valid:
		info.reason = "Keep: invalid or unsupported directory"
	case len(files) == 0:
		info.reason = "Keep: empty directory"
	case info.allocated == "":
		info.reason = "Keep: allocation mismatch"
	case rawImage(b) || rawAccess([]byte(strings.ToUpper(t.name+" "+label+" "+vol+" "+src))):
		info.reason = "Keep: possible raw sector use"
		info.allocated = ""
	case !extract:
		info.reason = "Keep: extraction off"
	case len(programs) != len(files):
		info.reason = "Keep: data or other program files"
	case risk:
		info.reason = "Keep: possible external dependency"
	default:
		info.programs = programKeys
		info.reason = "Candidate: BASIC/XBASIC only, no recognized disk dependency"
	}
	c.disks[src] = info
	c.add(key, item{t, map[string]blob{".DSK": {tree: tree, name: path, hash: hash}}, src})
}

// Run only after grouping and choosing which version of each program to emit.
// Keep named sets, and never discard a disk solely on the basis of a title.
func (c *collection) cleanupDisks(items []item) {
	seen := map[string]string{}
	for _, x := range items {
		if x.top != "DISKS" || x.group != "" {
			continue
		}
		info := c.disks[x.source]
		if info.allocated == "" {
			continue
		}
		if first, ok := seen[info.allocated]; ok {
			c.omitted[x.source] = "Same allocated sectors as " + first
			continue
		}
		if len(info.programs) > 0 {
			b, err := x.parts[".DSK"].read()
			if err != nil {
				continue
			} // writeLibrary will surface a changed source
			files, _, ok := directory(b)
			if !ok || len(files) != len(info.programs) {
				continue
			}
			equal := true
			for i, key := range info.programs {
				program, ok := c.software[key]
				if !ok || !isProgram(program.top) || !slices.Equal(files[i].data, program.parts[programExt(program.top)].data) {
					equal = false
					break
				}
			}
			if !equal {
				info.reason = "Keep: standalone save differs from disk copy"
				c.disks[x.source] = info
			}
			if equal {
				c.omitted[x.source] = "All files match standalone BASIC/XBASIC"
				continue
			}
		}
		seen[info.allocated] = x.source
	}
}

// Direct sector readers can store executable code outside allocated space.
func rawImage(b []byte) bool {
	data := bytes.Clone(b)
	upperASCII(data)
	return rawAccess(data)
}

// This secondary comparison is for the report only. It deliberately ignores
// volume labels, layout and free space, which may still matter to software.
func contentKey(files []tiFile) string {
	h := sha256.New()
	sorted := slices.Clone(files)
	slices.SortFunc(sorted, func(a, b tiFile) int { return strings.Compare(a.name, b.name) })
	for _, f := range sorted {
		h.Write(f.fdr[:10])
		h.Write(f.fdr[12:20])
		sum := sha256.Sum256(f.data)
		h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}
