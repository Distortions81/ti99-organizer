package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed subjects.tsv
var subtopics string

var subjectRules = map[string][]rule{}
var subjects = map[string]map[string]bool{}

func rememberSubject(cat, sub string) {
	if sub == "" {
		return
	}
	if subjects[cat] == nil {
		subjects[cat] = map[string]bool{}
	}
	subjects[cat][sub] = true
}
func init() {
	for row := range strings.Lines(subtopics) {
		f := strings.Split(strings.TrimSpace(row), "\t")
		subjectRules[f[0]] = append(subjectRules[f[0]], rule{f[1], regexp.MustCompile("\\b(?:" + f[2] + ")\\b")})
		rememberSubject(f[0], f[1])
	}
}

type tapeHint struct{ category, description string }

// Ignore short and ambiguous names. TapeDeck metadata is a classification
// clue only. Never use a title to identify, merge or discard a program.
func loadTape(filename string) (map[string]tapeHint, error) {
	b, e := readBounded(os.DirFS(filepath.Dir(filename)), filepath.Base(filename), 64<<20)
	if e != nil {
		return nil, e
	}
	var db map[string][]struct{ Title, DisplayTitle, EnglishTitle, Category, Description string }
	if e = json.Unmarshal(b, &db); e != nil {
		return nil, fmt.Errorf("TapeDeck99 library: %w", e)
	}
	topics := map[string]string{"arcade": "Arcade", "puzzle": "Puzzle & Strategy", "utilities": "Utilities", "graphics": "Graphics & Demos", "music": "Music & Sound", "education": "Education", "space": "Space", "adventure": "Adventure & RPG", "programming": "Programming", "business": "Business & Finance"}
	out := make(map[string]tapeHint)
	for _, list := range db {
		for _, r := range list {
			hint := tapeHint{topics[strings.ToLower(r.Category)], r.Description + " " + r.EnglishTitle}
			for _, v := range []string{r.Title, r.DisplayTitle, r.EnglishTitle} {
				k := compact(v)
				if len(k) < 5 {
					continue
				}
				if prev, ok := out[k]; ok && prev != hint {
					out[k] = tapeHint{}
				} else {
					out[k] = hint
				}
			}
		}
	}
	return out, nil
}
func (c *collection) topic(name string) string {
	if t := category(name); t != "Other" {
		return t
	}
	hint := c.tape[compact(name)]
	if hint.category != "" {
		return hint.category
	}
	return category(hint.description)
}
func (c *collection) subject(cat, name, content string) string {
	hint := c.tape[compact(name)]
	if hint.category != "" && hint.category != cat {
		hint = tapeHint{}
	}
	for _, text := range []string{name, hint.description, content} {
		if text == "" {
			continue
		}
		text = compactRE.ReplaceAllString(strings.ToUpper(text), " ")
		best, at := "", len(text)
		for _, r := range subjectRules[cat] {
			if m := r.re.FindStringIndex(text); m != nil && m[0] < at {
				at = m[0]
				best = r.name
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}
func (o *options) defaults() error {
	n := 500
	switch o.preset {
	case "", "encore":
	case "general":
		n = 12000
	default:
		return fmt.Errorf("unknown preset %q", o.preset)
	}
	if o.limit == 0 {
		o.limit = n
	}
	if o.limit < 4 {
		return fmt.Errorf("folder limit must be at least 4")
	}
	return nil
}
