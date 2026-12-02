package dbconvert

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	reSpaces        = regexp.MustCompile(`[ \t]+`)
	reNewlines      = regexp.MustCompile(`\n{3,}`)
	reLineBreaks    = regexp.MustCompile(`\s*\n\s*`)
	reMultiSpace    = regexp.MustCompile(`\s+`)
	reApostropheCap = regexp.MustCompile(`([A-Za-z])'([a-z])`)
	reMcCap         = regexp.MustCompile(`\bMc([a-z])`)
	rePagePunct     = regexp.MustCompile(`([.!?])\s*\d{1,3}\s*([A-ZÀ-Ù])`)
	rePageLine      = regexp.MustCompile(`(?m)^\s*\d{1,3}\s*$`)
	rePageMid       = regexp.MustCompile(`\s\d{1,3}\s+([A-ZÀ-Ù])`)
	reQuoteBefore   = regexp.MustCompile(`([a-zà-ÿ])«`)
	reQuoteAfter    = regexp.MustCompile(`»([A-Za-zÀ-ÿ])`)
	reQuoteOpen     = regexp.MustCompile(`«\s+`)
	reQuoteClose    = regexp.MustCompile(`\s+»`)
	reHyphenNewline = regexp.MustCompile(`([A-Za-zÀ-ÿ])-\s*\n\s*([A-Za-zÀ-ÿ])`)
	reHyphenSpace   = regexp.MustCompile(`([A-Za-zÀ-ÿ])-\s+([a-zà-ÿ])`)
	rePunctUpper    = regexp.MustCompile(`([.!?])([A-ZÀ-Ù])`)
	reLowerUpper    = regexp.MustCompile(`([a-zà-ÿ])([A-ZÀ-Ù]{2,})`)
	reUpperLower    = regexp.MustCompile(`([A-ZÀ-Ù]{3,})([a-zà-ÿ])`)
	reCommaUpper    = regexp.MustCompile(`([,;:])([A-ZÀ-Ù])`)
	reParenBefore   = regexp.MustCompile(`([a-zà-ÿ])\(`)
	reParenAfter    = regexp.MustCompile(`\)([A-Za-zÀ-ÿ])`)
	reSpacePunct    = regexp.MustCompile(`\s+([.,;:!?])`)
	reSentenceBreak = regexp.MustCompile(`([.!?])\s+([A-ZÀ-Ù«"])`)
	reBylineJunk    = regexp.MustCompile(`^[\s._:;»"'—–-]*_?i[\s_]+`)
	reStrayY        = regexp.MustCompile(`(^|[\s(])y([A-ZÀ-Ù])`)
	reDoubleNewline = regexp.MustCompile(`\n\s*\n`)
)

// smartDecode decodes text that mixes UTF-8 and CP1252, as found in the
// original 2010 database. Invalid UTF-8 bytes are decoded as CP1252.
func smartDecode(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	var out strings.Builder
	for len(b) > 0 {
		if utf8.Valid(b) {
			out.Write(b)
			break
		}
		r, size := utf8.DecodeRune(b)
		if r == utf8.RuneError && size == 1 {
			out.WriteRune(cp1252(b[0]))
			b = b[1:]
			continue
		}
		out.Write(b[:size])
		b = b[size:]
	}
	return out.String()
}

func cp1252(b byte) rune {
	if b < 0x80 || b >= 0xa0 {
		return rune(b)
	}
	table := map[byte]rune{
		0x80: '€', 0x82: '‚', 0x83: 'ƒ', 0x84: '„', 0x85: '…', 0x86: '†',
		0x87: '‡', 0x88: 'ˆ', 0x89: '‰', 0x8a: 'Š', 0x8b: '‹', 0x8c: 'Œ',
		0x8e: 'Ž', 0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•',
		0x96: '–', 0x97: '—', 0x98: '˜', 0x99: '™', 0x9a: 'š', 0x9b: '›',
		0x9c: 'œ', 0x9e: 'ž', 0x9f: 'Ÿ',
	}
	if r, ok := table[b]; ok {
		return r
	}
	return rune(b)
}

func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\x0c", "\n\n")
	s = strings.ReplaceAll(s, "\ufffd", "")
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || r >= 32 {
			b.WriteRune(r)
		}
	}
	s = b.String()
	s = reSpaces.ReplaceAllString(s, " ")
	s = reNewlines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func cleanLine(s string) string {
	s = cleanText(s)
	s = reLineBreaks.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func prettyTitle(s string) string {
	s = cleanLine(s)
	if strings.HasPrefix(s, "ll ") {
		s = "Il " + s[3:]
	}
	if strings.HasPrefix(s, "E' ") {
		s = "È " + s[3:]
	}
	return s
}

func prettyCategory(s string) string {
	s = cleanLine(s)
	s = strings.ReplaceAll(s, "civilta'", "civiltà")
	s = strings.ReplaceAll(s, "piu'", "più")
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func titleWord(word string) string {
	if word == "" {
		return word
	}
	letters := []rune{}
	for _, r := range word {
		if unicode.IsLetter(r) {
			letters = append(letters, r)
		}
	}
	if len(letters) >= 2 {
		upper := 0
		for _, r := range letters {
			if unicode.IsUpper(r) {
				upper++
			}
		}
		if upper >= max(2, len(letters)-1) {
			return word
		}
	}
	if utf8.RuneCountInString(word) <= 2 && len(letters) == int(utf8.RuneCountInString(word)) {
		return strings.ToUpper(word)
	}
	low := strings.ToLower(word)
	switch low {
	case "di", "de", "da", "del", "della", "van", "von", "der", "la", "le", "los", "las", "el":
		return low
	}
	r := []rune(word)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func titleName(s string) string {
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = strings.Trim(s, " '’\"")
	parts := strings.Split(s, " ")
	for i, chunk := range parts {
		if strings.Contains(chunk, "-") {
			sub := strings.Split(chunk, "-")
			for j, p := range sub {
				sub[j] = titleWord(p)
			}
			parts[i] = strings.Join(sub, "-")
		} else {
			parts[i] = titleWord(chunk)
		}
	}
	out := strings.Join(parts, " ")
	out = reApostropheCap.ReplaceAllStringFunc(out, func(m string) string {
		r := []rune(m)
		r[2] = unicode.ToUpper(r[2])
		return string(r)
	})
	out = reMcCap.ReplaceAllStringFunc(out, func(m string) string {
		r := []rune(m)
		r[2] = unicode.ToUpper(r[2])
		return string(r)
	})
	return strings.TrimSpace(out)
}

func prettyAuthor(display, given, surname string) string {
	raw := cleanLine(display)
	given = cleanLine(given)
	surname = cleanLine(surname)
	if raw == "" {
		return "Anonimo"
	}
	low := strings.ToLower(raw)
	if strings.HasPrefix(low, "progetto clever") {
		return "A cura dei membri del Progetto Clever"
	}
	if strings.HasPrefix(low, "a cura di") || strings.HasPrefix(low, "a cura dei") {
		return titleName(raw)
	}
	if given != "" && surname != "" && strings.HasPrefix(low, strings.ToLower(surname)) {
		return titleName(given + " " + surname)
	}
	return titleName(raw)
}

var seqRe = regexp.MustCompile(`(?i)_([0-9]+|M)\.pdf$`)

func parseSeq(filename string) int {
	m := seqRe.FindStringSubmatch(filename)
	if m == nil {
		return 9999
	}
	if strings.EqualFold(m[1], "m") {
		return 1000
	}
	n := 0
	fmt.Sscanf(m[1], "%d", &n)
	return n
}

func monthName(s string) string {
	s = cleanLine(s)
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	for i := 1; i < len(r); i++ {
		r[i] = unicode.ToLower(r[i])
	}
	return string(r)
}

// ---------------------------------------------------------------------------
// OCR normalisation, conservative port of clone/textnorm.py (without the
// hunspell-based glue splitter).
// ---------------------------------------------------------------------------

var apostropheKeep = map[string]bool{
	"po": true, "va": true, "fa": true, "sta": true, "da": true, "di": true,
	"su": true, "to": true, "be": true, "mo": true, "l": true, "un": true,
	"dell": true, "nell": true, "all": true, "sull": true, "dall": true,
	"coll": true, "quest": true, "quell": true, "nessun": true, "ciascun": true,
	"d": true, "t": true, "s": true, "v": true, "n": true, "m": true, "c": true,
}

var eche = map[string]bool{
	"perche": true, "poiche": true, "benche": true, "finche": true,
	"giacche": true, "affinche": true, "sicche": true, "dacche": true,
}

var accents = map[rune]rune{'a': 'à', 'e': 'è', 'i': 'ì', 'o': 'ò', 'u': 'ù'}
var accentsUpper = map[rune]rune{'a': 'À', 'e': 'È', 'i': 'Ì', 'o': 'Ò', 'u': 'Ù'}

var wordApostrophe = regexp.MustCompile(`([A-Za-zÀ-ÿ]+)'`)

func fixAccents(s string) string {
	s = strings.ReplaceAll(s, "’", "'")
	s = strings.ReplaceAll(s, "‘", "'")
	matches := wordApostrophe.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return s
	}
	var out strings.Builder
	last := 0
	for _, m := range matches {
		start, end := m[0], m[1]
		if start > 0 {
			prev, _ := utf8.DecodeLastRuneInString(s[:start])
			if unicode.IsLetter(prev) {
				continue
			}
		}
		word := s[m[2]:m[3]]
		next := byte(0)
		if end < len(s) {
			next = s[end]
		}
		if next != 0 && !isWordEnd(next) {
			continue
		}
		repl := accentWord(word)
		out.WriteString(s[last:start])
		out.WriteString(repl)
		last = end
	}
	out.WriteString(s[last:])
	return out.String()
}

func isWordEnd(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '.', ',', ';', ':', '!', '?', '»', '"', '\'', ')', ']':
		return true
	}
	return false
}

func accentWord(word string) string {
	low := strings.ToLower(word)
	if apostropheKeep[low] {
		return word + "'"
	}
	if eche[low] || strings.HasSuffix(low, "che") {
		r := []rune(word)
		last := r[len(r)-1]
		if unicode.IsUpper(last) {
			r[len(r)-1] = 'É'
		} else {
			r[len(r)-1] = 'é'
		}
		return string(r)
	}
	if low == "e" {
		r := []rune(word)
		if unicode.IsUpper(r[len(r)-1]) {
			r[len(r)-1] = 'È'
		} else {
			r[len(r)-1] = 'è'
		}
		return string(r)
	}
	if low == "ne" || low == "se" {
		r := []rune(word)
		if unicode.IsUpper(r[len(r)-1]) {
			r[len(r)-1] = 'É'
		} else {
			r[len(r)-1] = 'é'
		}
		return string(r)
	}
	r := []rune(word)
	last := unicode.ToLower(r[len(r)-1])
	table := accents
	if unicode.IsUpper(r[len(r)-1]) {
		table = accentsUpper
	}
	if a, ok := table[last]; ok {
		r[len(r)-1] = a
		return string(r)
	}
	return word + "'"
}

var quoteRe = regexp.MustCompile(`(?m)(^|[^0-9A-Za-zÀ-ÿ])y([a-zà-ÿ][^.!?\n]{0,120}?)y([^0-9A-Za-zÀ-ÿ]|$)`)

func fixQuotes(s string) string {
	s = quoteRe.ReplaceAllString(s, "${1}«${2}»${3}")
	s = reQuoteBefore.ReplaceAllString(s, "$1 «")
	s = reQuoteAfter.ReplaceAllString(s, "» $1")
	s = reQuoteOpen.ReplaceAllString(s, "«")
	s = reQuoteClose.ReplaceAllString(s, "»")
	return s
}

var furniture = []*regexp.Regexp{
	regexp.MustCompile(`(?i)www\.lescienze\.it`),
	regexp.MustCompile(`(?i)\b\d{1,3}\s*LE SCIENZE\s+\d{1,3}\s*/\s*[a-zà-ÿ]+\s+\d{4}`),
	regexp.MustCompile(`(?i)(^|[^A-Za-zÀ-ÿ])LE SCIENZE\s+\d{1,3}\s*/\s*[a-zà-ÿ]+\s+\d{4}`),
	regexp.MustCompile(`(?i)\b\d{1,3}\s+LE SCIENZE\b`),
	regexp.MustCompile(`(?i)(^|[^A-Za-zÀ-ÿ])LE SCIENZE\s+\d{1,3}`),
}

func stripFurniture(s string) string {
	for i := 0; i < 3; i++ {
		before := s
		for _, rx := range furniture {
			s = rx.ReplaceAllString(s, " ")
		}
		if s == before {
			break
		}
	}
	s = rePagePunct.ReplaceAllString(s, "$1 $2")
	s = strings.ReplaceAll(s, "•", " ")
	s = rePageLine.ReplaceAllString(s, "")
	s = rePageMid.ReplaceAllString(s, " $1")
	return s
}

var ilWords = []string{
	"primo", "secondo", "terzo", "quarto", "quinto", "nostro", "nostra",
	"suo", "sua", "loro", "questo", "questa", "quello", "quella", "stesso",
	"proprio", "vero", "falso", "unico", "ultimo", "prossimo", "grande",
	"piccolo", "nuovo", "vecchio", "migliore", "peggiore", "tutto", "ogni",
	"altro", "problema", "sistema", "numero", "risultato", "processo",
	"programma", "gruppo", "modello", "tempo", "valore", "campo", "progetto",
	"principio", "modo", "mondo", "lavoro", "libro", "peso", "corpo",
	"cervello", "sole", "cielo", "mare", "fuoco", "gas", "computer", "genoma",
	"metodo", "punto", "caso", "tipo", "settore", "governo", "paese",
	"presidente", "professore", "dottore", "signore", "uomo", "dna",
}

var ilRe = func() *regexp.Regexp {
	sort.Slice(ilWords, func(i, j int) bool { return len(ilWords[i]) > len(ilWords[j]) })
	return regexp.MustCompile(`(?i)(^|[.!?]\s+|\n|«|"|”)(11)\s+(` + strings.Join(ilWords, "|") + `)\b`)
}()

func fixIl(s string) string {
	return ilRe.ReplaceAllString(s, "${1}Il ${3}")
}

func normalizeSpace(s string) string {
	s = reLineBreaks.ReplaceAllString(s, " ")
	s = reSpaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func joinHyphenated(s string) string {
	s = reHyphenNewline.ReplaceAllString(s, "$1$2")
	s = reHyphenSpace.ReplaceAllString(s, "$1$2")
	return s
}

func fixSpacing(s string) string {
	s = rePunctUpper.ReplaceAllString(s, "$1 $2")
	s = reLowerUpper.ReplaceAllString(s, "$1 $2")
	s = reUpperLower.ReplaceAllString(s, "$1 $2")
	s = reCommaUpper.ReplaceAllString(s, "$1 $2")
	s = reParenBefore.ReplaceAllString(s, "$1 (")
	s = reParenAfter.ReplaceAllString(s, ") $1")
	s = reSpacePunct.ReplaceAllString(s, "$1")
	s = reSpaces.ReplaceAllString(s, " ")
	return s
}

func ocrFixes(s string) string {
	s = reStrayY.ReplaceAllString(s, "$1$2")
	s = strings.ReplaceAll(s, "BIelle", "Belle")
	s = strings.ReplaceAll(s, "addrittura", "addirittura")
	s = strings.ReplaceAll(s, "SCIMMIE1TA", "SCIMMIETTA")
	s = strings.ReplaceAll(s, "Ira i primati", "Tra i primati")
	s = strings.ReplaceAll(s, "inprossimità", "in prossimità")
	return s
}

func stripByline(s, authorsText string) string {
	if authorsText == "" || !strings.HasPrefix(strings.ToLower(s), "di ") {
		return s
	}
	fields := strings.FieldsFunc(authorsText, func(r rune) bool {
		return unicode.IsSpace(r) || r == ','
	})
	if len(fields) == 0 {
		return s
	}
	last := fields[len(fields)-1]
	if len(last) < 3 {
		return s
	}
	limit := 240
	if len(s) < limit {
		limit = len(s)
	}
	idx := strings.Index(strings.ToLower(s[:limit]), strings.ToLower(last))
	if idx < 0 {
		return s
	}
	rest := s[idx+len(last):]
	rest = reBylineJunk.ReplaceAllString(rest, "")
	return strings.TrimLeft(rest, " ._—–-:;»\"'\n\t")
}

func paragraphize(s string) string {
	s = normalizeSpace(s)
	var blocks []string
	if strings.Contains(s, "\n\n") {
		for _, b := range reDoubleNewline.Split(s, -1) {
			b = normalizeSpace(b)
			if b != "" {
				blocks = append(blocks, b)
			}
		}
	} else {
		flat := normalizeSpace(s)
		flat = reSentenceBreak.ReplaceAllString(flat, "$1\n$2")
		var buf []string
		size := 0
		flush := func() {
			if len(buf) > 0 {
				blocks = append(blocks, strings.Join(buf, " "))
				buf, size = nil, 0
			}
		}
		for _, sent := range strings.Split(flat, "\n") {
			sent = strings.TrimSpace(sent)
			if sent == "" {
				continue
			}
			buf = append(buf, sent)
			size += len(sent) + 1
			if size >= 780 {
				flush()
			}
		}
		flush()
	}
	var merged []string
	for _, b := range blocks {
		if len(merged) > 0 && len(b) < 120 {
			merged[len(merged)-1] += " " + b
		} else {
			merged = append(merged, b)
		}
	}
	return strings.Join(merged, "\n\n")
}

func normalizeInline(s string) string {
	s = normalizeSpace(s)
	s = joinHyphenated(s)
	s = fixQuotes(s)
	s = fixAccents(s)
	s = ocrFixes(s)
	s = fixSpacing(s)
	return strings.TrimSpace(s)
}

func normalizeBody(s, rawTitle, rawAbstract, authorsText string) string {
	s = normalizeSpace(s)
	if rawTitle != "" && len(s) >= len(rawTitle) && strings.EqualFold(s[:len(rawTitle)], rawTitle) {
		s = strings.TrimLeft(s[len(rawTitle):], " .:—–-·\n\t")
	}
	s = stripByline(s, authorsText)
	s = joinHyphenated(s)
	s = stripFurniture(s)
	s = fixQuotes(s)
	s = fixAccents(s)
	s = fixIl(s)
	s = ocrFixes(s)

	if rawAbstract != "" {
		ab := fixQuotes(fixAccents(ocrFixes(normalizeSpace(rawAbstract))))
		probe := ab
		if len(probe) > 40 {
			probe = probe[:40]
		}
		if len(probe) >= 20 {
			idx := strings.Index(strings.ToLower(s), strings.ToLower(probe))
			if idx >= 0 && idx <= 300 {
				s = s[idx:]
			}
		}
		if len(s) >= len(ab) && strings.EqualFold(s[:len(ab)], ab) {
			s = strings.TrimLeft(s[len(ab):], " .:—–-·»\"'\n\t")
		} else if len(ab) > 0 {
			tail := ab
			if len(tail) > 20 {
				tail = tail[len(tail)-20:]
			}
			ti := strings.Index(strings.ToLower(s), strings.ToLower(tail))
			if ti >= 0 && ti <= len(ab)+80 {
				s = s[ti+len(tail):]
				s = strings.TrimLeft(s, " .:—–-·»\"'\n\t")
			}
		}
	}
	s = stripByline(s, authorsText)
	s = ocrFixes(s)
	s = fixSpacing(s)
	s = paragraphize(s)
	return strings.TrimSpace(s)
}
