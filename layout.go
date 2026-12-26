package main

import (
	"fmt"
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

func initial(s string) string {
	n := strings.ToUpper(clean(s))
	if n[0] < 'A' || n[0] > 'Z' {
		return "0-9"
	}
	return n[:1]
}

func (c *collection) layout() (outputFiles, error) {
	files := outputFiles{}
	var items []item
	for _, x := range c.software {
		items = append(items, x)
	}
	groupDisks(items)
	buckets := map[string][]item{}
	for _, x := range items {
		dir := path.Join(x.top, x.category, x.group)
		buckets[dir] = append(buckets[dir], x)
	}
	var dirs []string
	for d := range buckets {
		dirs = append(dirs, d)
	}
	slices.Sort(dirs)
	used := map[string]map[string]bool{}
	for _, d := range dirs {
		list := buckets[d]
		slices.SortFunc(list, func(a, b item) int {
			if v := strings.Compare(strings.ToUpper(a.name), strings.ToUpper(b.name)); v != 0 {
				return v
			}
			return strings.Compare(a.source, b.source)
		})
		// Split large categories by initial, keeping named disk sets together.
		for _, x := range list {
			dir := d
			if len(list) > 500 && x.group == "" {
				dir = path.Join(d, initial(x.name))
			}
			if used[dir] == nil {
				used[dir] = map[string]bool{}
			}
			stem := unique(x.name, used[dir])
			for ext, b := range x.parts {
				files[dir+"/"+stem+ext] = b
			}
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
