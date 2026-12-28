package main

import (
	_ "embed"
	"path"
	"regexp"
	"strings"
)

//go:embed titles.tsv
var titles string

//go:embed topics.tsv
var topics string

var catalog = map[string]title{}

type rule struct {
	name string
	re   *regexp.Regexp
}

var rules []rule

func init() {
	for row := range strings.Lines(titles) {
		f := strings.Split(strings.TrimSpace(row), "\t")
		t := title{top: f[1], category: f[2], group: f[3], name: f[4]}
		if len(f) > 5 {
			t.subject = f[5]
			rememberSubject(f[2], f[5])
		}
		catalog[f[0]] = t
	}
	for row := range strings.Lines(topics) {
		name, expr, _ := strings.Cut(strings.TrimSpace(row), "\t")
		rules = append(rules, rule{name, regexp.MustCompile("\\b(?:" + expr + ")\\b")})
	}
}

var (
	banned      = regexp.MustCompile("[^A-Za-z0-9 .,#'!&()+=$%_-]+")
	reserved    = regexp.MustCompile("(?i)^(CON|PRN|AUX|NUL|LPT[0-9]|COM[0-9])([.]|$)")
	tags        = regexp.MustCompile("(?i)(\\s*\\[(?:!|[abho][0-9]*|us|usa|e|uk|de|en|good dump)\\]|\\s*\\((?:19[0-9x]{2}|20[0-9]{2}|tm|usa|us|europe|en|ti|texas instruments)\\))+$")
	generic     = regexp.MustCompile("(?i)^(?:LOAD|MENU|MAIN|HELLO|START|AUTO|BOOT|LOADER|UNTITLED|NONAME|CAT|DISK|GAME|ROM|DSK|FILE|VOL|TI99)?[ ._-]*[0-9]*$|^[a-f0-9]{10,}$")
	wordPattern = regexp.MustCompile("[A-Za-z0-9']+")
	compactRE   = regexp.MustCompile("[^A-Z0-9]+")
	sigla       = regexp.MustCompile("^(?:TI|TI99|4A|XB|XBII|EA|II|III|IV|VI|VII|VIII|IX|DOS|VDP|RAM|ROM|PC|TV|UFO|RPG|QR|USA|UK|ABC|LCD|OS|SAMS|3D|2D|BASIC|BBS|DSK|DSR|RS232|GPL|GROM|CPU|IBM|RXB|CAD|F18A|UCSD|ASCII|IUG|RGB|PAL|NTSC|FX|PHM|C99|[A-Z]{1,3}[0-9]{2,}[A-Z]?)$")
	small       = regexp.MustCompile("^(?:A|THE|OF|AND|TO|IN|FOR|ON|WITH|AT|BY|OR|AN|FROM)$")
	accents     = strings.NewReplacer("’", "'", "–", "-", "—", "-", "ß", "ss", "é", "e", "à", "a", "ü", "u", "ö", "o", "ä", "a", "ñ", "n", "ó", "o", "_", " ")
)

func clean(n string) string {
	n = banned.ReplaceAllString(accents.Replace(n), " ")
	n = strings.Trim(strings.Join(strings.Fields(n), " "), " .,-")
	if n == "" {
		n = "Untitled"
	}
	if reserved.MatchString(n) {
		n = "TI " + n
	}
	return n
}
func pretty(name string) string {
	n := clean(tags.ReplaceAllString(strings.TrimSpace(name), ""))
	if strings.HasSuffix(strings.ToUpper(n), ", THE") {
		n = "The " + n[:len(n)-5]
	}
	first := true
	return wordPattern.ReplaceAllStringFunc(n, func(v string) string {
		u := strings.ToUpper(v)
		lower := strings.ToLower(v)
		start := first
		first = false
		if sigla.MatchString(u) {
			return u
		}
		if !start && small.MatchString(u) {
			return lower
		}
		if v != lower && v != u {
			return v
		}
		return u[:1] + lower[1:]
	})
}
func vague(n string) bool     { return generic.MatchString(n) }
func compact(n string) string { return compactRE.ReplaceAllString(strings.ToUpper(n), "") }

var instructions = regexp.MustCompile("(?i)^(?:press|enter|this|choose|hit|type|select|what|how|please|written|copyright|by|dsk[0-9]|you|do you|welcome|score|insert|loading)")

func programName(name string, hints []string) string {
	key := compact(name)
	for _, h := range hints {
		h = strings.Trim(h, " .*-#!~:><+_$'()")
		if len(h) < 4 || len(h) > 38 || banned.MatchString(h) {
			continue
		}
		if i := strings.Index(strings.ToUpper(h), " BY "); i > 0 {
			h = h[:i]
		}
		full := compact(h)
		if vague(name) && len(full) >= 5 && len(full) <= 28 && !instructions.MatchString(h) && category(h) != "Other" {
			return pretty(h)
		}
		if len(key) >= 4 && strings.HasPrefix(full, key) && len(full) <= len(key)*2 {
			return pretty(h)
		}
	}
	return pretty(name)
}
func category(n string) string {
	v := strings.Join(strings.Fields(compactRE.ReplaceAllString(strings.ToUpper(n), " ")), " ")
	switch v {
	case "MOON MINE", "MOONMINE", "TI INVADERS", "PARSEC", "LUNAR LANDER":
		return "Space"
	case "CAR WARS", "ROCK RUNNER":
		return "Arcade"
	case "TUNNELS OF DOOM":
		return "Adventure & RPG"
	case "STOCK MARKET", "STOCKMARKET":
		return "Business & Finance"
	}
	best, score := "Other", 0
	for _, r := range rules {
		if s := len(r.re.FindAllStringIndex(v, 6)); s > score {
			best, score = r.name, s
		}
	}
	return best
}

var serialPrefix = regexp.MustCompile("(?i)^([A-Z]{0,5}[0-9]{2,}[A-Z]?|TIGERCUB [0-9]+) *(?:[-_]+| +) *([A-Z][A-Z].*)$")
var diskWord = regexp.MustCompile("(?i)\\b(?:disk|dsk)\\s*[0-9]*\\b")
var folderClue = regexp.MustCompile("(?i)\\b(?:TI99|DISKS?|BASIC|XBASIC|FROM|COLLECTION|DSK|ROM|CARTS?|TAPES?)\\b")

func diskName(name, vol string) string {
	label := pretty(name)
	if m := serialPrefix.FindStringSubmatch(label); m != nil {
		return pretty(m[2] + " - " + m[1])
	}
	if vague(label) && !vague(vol) && len(compact(vol)) >= 3 {
		return pretty(vol + " - " + label)
	}
	return label
}

// Prefer the volume and its software over weak hints from the download's path.
// Require agreement on mixed disks so one game won't label a whole compilation.
func diskCategory(label, vol, source string, b []byte, programs []title) string {
	if strings.Contains(strings.ToUpper(source), "PLATO") {
		return "Education"
	}
	if cat := category(diskWord.ReplaceAllString(label+" "+vol, " ")); cat != "Other" {
		return cat
	}
	votes := map[string]int{}
	best, total := "Other", 0
	for _, t := range programs {
		if t.category == "Other" {
			continue
		}
		total++
		votes[t.category]++
		if votes[t.category] > votes[best] {
			best = t.category
		}
	}
	if total > 0 && votes[best]*2 >= total {
		return best
	}
	var names []string
	for i := 256; i < 512 && len(names) < 32; i += 2 {
		s := word(b, i)
		if s < 2 || s >= len(b)/256 {
			break
		}
		names = append(names, string(b[s*256:s*256+10]))
	}
	if cat := category(diskWord.ReplaceAllString(strings.Join(names, " "), " ")); cat != "Other" {
		return cat
	}
	return folderCategory(source)
}
func folderCategory(source string) string {
	folder := folderClue.ReplaceAllString(path.Dir(source), " ")
	if strings.Contains(strings.ToUpper(folder), "GAME") {
		return "Arcade"
	}
	return category(folder)
}
