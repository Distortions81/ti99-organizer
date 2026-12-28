package main

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

var diskPart = regexp.MustCompile("(?i)^(.{3,}?) *(?:disk|disc|side|part|vol(?:ume)?) *([0-9]{1,9}|[AB])(?: of [0-9]{1,9})?$|^(.{3,}?) +([0-9]{1,9}) *of *[0-9]{1,9}$")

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
		if len(set) < 2 {
			continue
		}
		parts := map[string]bool{}
		for _, m := range set {
			parts[strings.ToUpper(m.part)] = true
		}
		if len(parts) != len(set) {
			continue
		}
		group := short(pretty(path.Base(key)), maxStem)
		for _, m := range set {
			x := &items[m.index]
			x.group = group
			x.subject = ""
			x.category = category(group)
			x.name = short(group, maxStem-1-len(m.part)) + " " + strings.ToUpper(m.part)
		}
	}
}

// Leave space for the extension on filesystems with 255-byte components.
const maxStem = 240

func short(s string, n int) string {
	s = clean(s)
	if len(s) > n {
		s = strings.TrimRight(s[:n], " .,-")
	}
	return s
}

func unique(name string, used map[string]bool) string {
	stem := short(name, maxStem)
	for i := 2; used[strings.ToUpper(stem)]; i++ {
		suffix := fmt.Sprintf(" (%d)", i)
		stem = short(name, maxStem-len(suffix)) + suffix
	}
	used[strings.ToUpper(stem)] = true
	return stem
}

// A cart pair costs two directory slots. Each E/A 5 program is a directory.
func weight(x item) int {
	if x.top == "EA5" {
		return 1
	}
	return len(x.parts)
}
func (c *collection) layout() (outputFiles, error) {
	if err := c.opt.defaults(); err != nil {
		return nil, err
	}
	c.entries = nil
	c.omitted = map[string]string{}
	keys := slices.Sorted(maps.Keys(c.software))
	items := make([]item, len(keys))
	for i, k := range keys {
		items[i] = c.software[k]
	}
	groupDisks(items)
	if c.opt.cleanup {
		c.cleanupDisks(items)
	}
	categories := map[string]int{}
	for _, x := range items {
		if x.group == "" && (x.top != "DISKS" || c.omitted[x.source] == "") {
			categories[path.Join(x.top, x.category)] += weight(x)
		}
	}
	buckets := map[string][]int{}
	for i := range items {
		x := &items[i]
		if why := c.omitted[x.source]; why != "" && x.top == "DISKS" {
			c.record(*x, keys[i], "", "Omitted: "+why)
			continue
		}
		root := path.Join(x.top, x.category)
		dir := path.Join(root, x.group)
		if x.group == "" {
			n := categories[root]
			if n <= min(40, c.opt.limit) {
				x.subject = ""
			}
			if x.subject == "" && n > c.opt.limit {
				x.subject = "Other " + x.category
				if x.category == "Other" {
					x.subject = "General"
				}
			}
			dir = path.Join(root, x.subject)
		}
		buckets[dir] = append(buckets[dir], i)
	}
	files := outputFiles{}
	matched := map[string]string{}
	for _, d := range slices.Sorted(maps.Keys(buckets)) {
		list := buckets[d]
		slices.SortStableFunc(list, func(a, b int) int {
			if v := strings.Compare(strings.ToUpper(items[a].name), strings.ToUpper(items[b].name)); v != 0 {
				return v
			}
			return strings.Compare(items[a].source, items[b].source)
		})
		total := 0
		for _, i := range list {
			total += weight(items[i])
		}
		// Only spill a subject that still exceeds the browser limit. Never split
		// a disk set, a multipart program or a cartridge pair.
		split := total > c.opt.limit && items[list[0]].group == ""
		page, count := 1, 0
		used := map[string]bool{}
		for _, i := range list {
			x := items[i]
			dir := d
			if split {
				if count+weight(x) > c.opt.limit {
					page++
					count = 0
				}
				dir = path.Join(d, fmt.Sprintf("Collection %d", page))
				count += weight(x)
			}
			stem := unique(x.name, used)
			var paths []string
			for ext, b := range x.parts {
				p := dir + "/" + stem + ext
				if x.top == "EA5" {
					p = path.Join(dir, stem, ext)
				}
				if _, exists := files[p]; exists {
					return nil, fmt.Errorf("duplicate output %q", p)
				}
				paths = append(paths, p)
				files[p] = b
			}
			slices.Sort(paths)
			note := "Included"
			if x.top == "DISKS" {
				if x.group != "" {
					note = "Keep: named disk set"
				} else if info, ok := c.disks[x.source]; ok {
					note = info.reason
					if info.contents != "" {
						if first, found := matched[info.contents]; found {
							note += ". Same named files as " + first
						} else {
							matched[info.contents] = paths[0]
						}
					}
				}
			}
			if x.top == "EA5" {
				note = "E/A 5 candidate, untested"
			}
			c.record(x, keys[i], strings.Join(paths, " | "), note)
		}
	}
	seen := map[string]string{}
	for p := range files {
		for q := p; q != "."; q = path.Dir(q) {
			k := strings.ToUpper(q)
			if old := seen[k]; old != "" {
				if old != q {
					return nil, fmt.Errorf("case-insensitive path collision between %s and %s", old, q)
				}
				break
			}
			seen[k] = q
		}
	}
	return files, nil
}
