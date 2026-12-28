package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type origin struct{ source, disk, internal string }
type reportRow struct {
	title
	output, decision string
	from             origin
}

func (c *collection) origin(key string, from origin) { c.origins[key] = append(c.origins[key], from) }
func checkReport(dst string) error {
	entries, e := os.ReadDir(dst)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	for _, d := range entries {
		if strings.EqualFold(strings.TrimRight(d.Name(), " ."), "Catalog.csv") {
			return fmt.Errorf("Catalog.csv already exists in %s", dst)
		}
	}
	return nil
}
func (c *collection) record(x item, key, output, decision string) {
	if !c.opt.csv && !c.opt.cleanup {
		return
	}
	src := c.origins[key]
	if len(src) == 0 {
		src = []origin{{source: x.source}}
	}
	for _, from := range src {
		c.entries = append(c.entries, reportRow{x.title, output, decision, from})
	}
}

func (c *collection) report() []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write([]string{"Title", "Format", "Category", "Subject", "Set", "Output", "Original file", "Source disk", "TI files", "Decision"})
	slices.SortStableFunc(c.entries, func(a, b reportRow) int {
		if k := strings.Compare(a.output, b.output); k != 0 {
			return k
		}
		return strings.Compare(a.from.source, b.from.source)
	})
	for _, r := range c.entries {
		fields := []string{r.name, r.top, r.category, r.subject, r.group, r.output, r.from.source, r.from.disk, r.from.internal, r.decision}
		for i, s := range fields {
			// Downloaded filenames must not become spreadsheet formulas.
			if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
				fields[i] = strconv.QuoteToASCII(s)
				continue
			}
			if v := strings.TrimSpace(s); v != "" && strings.ContainsAny(v[:1], "=+-@") {
				fields[i] = "'" + s
			}
		}
		w.Write(fields)
	}
	w.Flush()
	return buf.Bytes()
}
