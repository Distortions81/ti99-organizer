package main

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

const rootReadme = "Encore-4A | https://m45software.com/Encore-4A/setup/\r\n\r\n" +
	"CARTS   Cartridge ROMs (.C) and GROMs (.G)\r\nDUMPS   Saved cartridge pairs\r\n" +
	"DISKS   TI sector images (.DSK)\r\nBASIC   Tokenized programs with TIBASIC.SYS\r\n" +
	"XBASIC  Tokenized programs with XBASIC.SYS\r\n\r\n" +
	"Programs that need disk files may require mounting the original disk.\r\n" +
	"Eject before removing. Insert with Encore off. Power Encore first, then the TI.\r\n"

var favorites = []byte(fmt.Sprintf("%-30s\r\n", "ENCORE4A-FAV1") + strings.Repeat(strings.Repeat(" ", 30)+"\r\n", 15))
var diskPart = regexp.MustCompile("(?i)^(.{3,}?) *(?:disk|disc|side|part|vol(?:ume)?) *([1-8AB])(?: of [2-8])?$|^(.{3,}?) +([1-8]) *of *[2-8]$")

func groupDisks(items []item) {
	type member struct {
		index int
		part  string
	}
	sets := map[string][]member{}
	for i, x := range items {
		if x.top != "DISKS" || x.group != "" {
			continue
		}
		if m := diskPart.FindStringSubmatch(x.name); m != nil {
			if _, known := catalog[fmt.Sprintf("%x", x.parts[".DSK"].hash)]; known {
				continue
			}
			key := path.Dir(x.source) + "/" + strings.ToUpper(m[1]+m[3])
			sets[key] = append(sets[key], member{i, m[2] + m[4]})
		}
	}
	for key, set := range sets {
		if len(set) < 2 || len(set) > 8 {
			continue
		}
		parts := map[string]bool{}
		for _, m := range set {
			parts[strings.ToUpper(m.part)] = true
		}
		if len(parts) != len(set) {
			continue
		}
		group := pretty(path.Base(key))
		for _, m := range set {
			x := &items[m.index]
			x.group = group
			x.category = category(group)
			x.name = short(group, 24) + " " + strings.ToUpper(m.part)
		}
	}
}

func short(s string, n int) string {
	s = clean(s)
	if len(s) > n {
		s = strings.TrimRight(s[:n], " .,-")
	}
	return s
}
func unique(name string, used map[string]bool) string {
	stem := short(name, 28)
	for i := 2; used[strings.ToUpper(stem)]; i++ {
		suffix := fmt.Sprintf(" (%d)", i)
		stem = short(name, 28-len(suffix)) + suffix
	}
	used[strings.ToUpper(stem)] = true
	return stem
}

// Greedily pack whole initials, splitting a very large initial only when necessary.
// Count both halves of each pair, keeping room for the launcher and favorites.
const capacity = 470

func initial(s string) string {
	n := strings.ToUpper(clean(s))
	if n[0] < 'A' || n[0] > 'Z' {
		return "0-9"
	}
	return n[:1]
}
func chunks(items []item) [][]item {
	var out [][]item
	for len(items) > 0 {
		start, count, i := 0, 0, 0
		for ; i < len(items); i++ {
			if i > 0 && initial(items[i].name) != initial(items[i-1].name) {
				start = i
			}
			if count+len(items[i].parts) > capacity {
				if start > 0 {
					i = start
				}
				break
			}
			count += len(items[i].parts)
		}
		out = append(out, items[:i])
		items = items[i:]
	}
	return out
}
func (c *collection) layout() (card, error) {
	files := card{"README.TXT": memory([]byte(rootReadme)), "FAVS.TXT": memory(favorites)}
	for _, top := range roots {
		files[top+"/FAVS.TXT"] = memory(favorites)
	}
	var items []item
	for _, x := range c.software {
		items = append(items, x)
	}
	groupDisks(items)
	buckets := map[string][]item{}
	for _, x := range items {
		dir := x.top
		if x.top != "DUMPS" && !(x.top == "CARTS" && (x.name == "EXTENDED BASIC" || x.name == "EDITOR-ASSEMBLER")) {
			dir = path.Join(dir, x.category, x.group)
		}
		buckets[dir] = append(buckets[dir], x)
	}
	var dirs []string
	for d := range buckets {
		dirs = append(dirs, d)
	}
	slices.Sort(dirs)
	ti := loader(tiStub)
	needsXB := false
	for _, d := range dirs {
		list := buckets[d]
		slices.SortFunc(list, func(a, b item) int {
			if v := strings.Compare(strings.ToUpper(a.name), strings.ToUpper(b.name)); v != 0 {
				return v
			}
			return strings.Compare(a.source, b.source)
		})
		batches := chunks(list)
		usedDirs := map[string]bool{}
		for _, batch := range batches {
			dir := d
			if len(batches) > 1 {
				first, last := initial(batch[0].name), initial(batch[len(batch)-1].name)
				if first != last {
					first += " - " + last
				}
				dir = path.Join(d, unique(first, usedDirs))
			}
			for parent := dir; parent != "."; parent = path.Dir(parent) {
				files[parent+"/FAVS.TXT"] = memory(favorites)
			}
			used := map[string]bool{}
			for _, x := range batch {
				stem := unique(x.name, used)
				for ext, b := range x.parts {
					dest := dir + "/" + stem + ext
					if _, ok := files[dest]; ok {
						return nil, fmt.Errorf("destination collision: %s", dest)
					}
					files[dest] = b
				}
				switch x.top {
				case "BASIC":
					files[dir+"/TIBASIC.SYS"] = memory(ti)
					files["BASIC/TIBASIC.SYS"] = memory(ti)
				case "XBASIC":
					if c.xb == nil {
						needsXB = true
						continue
					}
					files[dir+"/XBASIC.SYS"] = memory(c.xb)
					files["XBASIC/XBASIC.SYS"] = memory(c.xb)
				}
			}
		}
	}
	if needsXB {
		fmt.Fprintln(os.Stderr, "Warning: XB programs will be hidden until XBASIC.SYS is supplied. Include the supported Extended BASIC pair or use -loaders.")
	}
	entries := map[string]int{}
	seen := map[string]string{}
	for p := range files {
		for q := p; q != "."; q = path.Dir(q) {
			k := strings.ToUpper(q)
			if old := seen[k]; old != "" {
				if old != q {
					return nil, fmt.Errorf("FAT collision between %s and %s", old, q)
				}
				break
			}
			seen[k] = q
			d := path.Dir(q)
			entries[d]++
			if entries[d] > 500 {
				return nil, fmt.Errorf("too many entries in %s", d)
			}
		}
	}
	return files, nil
}
