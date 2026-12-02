package enhance

import (
	"strings"
	"unicode"
)

// repairSplitWords fixes a common cleaning artifact: the model splits one
// original word into two ("fenomenici" -> "fenomeni ci"). It rejoins only
// when the concatenation matches a word that existed in the original chunk,
// so legitimate two-word sequences are left alone.
func repairSplitWords(original, cleaned string) string {
	known := originalWords(original)
	if len(known) == 0 {
		return cleaned
	}
	tokens := strings.Fields(cleaned)
	if len(tokens) < 2 {
		return cleaned
	}
	out := make([]string, 0, len(tokens))
	for i := 0; i < len(tokens); i++ {
		if i+1 < len(tokens) {
			a, b := tokens[i], tokens[i+1]
			ca, cb := wordCore(a), wordCore(b)
			if ca != "" && cb != "" && !endsWithPunctuation(a) {
				joined := strings.ToLower(ca + cb)
				if len(joined) >= 6 {
					if repl, ok := known[joined]; ok {
						if startsUpper(a) && startsLower(repl) {
							repl = upperFirst(repl)
						}
						out = append(out, repl+trailingPunctuation(b))
						i++
						continue
					}
				}
			}
		}
		out = append(out, tokens[i])
	}
	return strings.Join(out, " ")
}

func originalWords(s string) map[string]string {
	set := make(map[string]string)
	for _, t := range strings.Fields(s) {
		core := wordCore(t)
		if len(core) >= 6 {
			set[strings.ToLower(core)] = core
		}
	}
	return set
}

// wordCore keeps letters and digits, dropping leading/trailing punctuation.
func wordCore(s string) string {
	r := []rune(s)
	start, end := 0, len(r)
	for start < end && !unicode.IsLetter(r[start]) && !unicode.IsDigit(r[start]) {
		start++
	}
	for end > start && !unicode.IsLetter(r[end-1]) && !unicode.IsDigit(r[end-1]) {
		end--
	}
	return string(r[start:end])
}

func endsWithPunctuation(s string) bool {
	r := []rune(s)
	if len(r) == 0 {
		return false
	}
	return strings.ContainsRune(".,;:!?»)", r[len(r)-1])
}

func trailingPunctuation(s string) string {
	r := []rune(s)
	i := len(r)
	for i > 0 && !unicode.IsLetter(r[i-1]) && !unicode.IsDigit(r[i-1]) {
		i--
	}
	return string(r[i:])
}

func startsUpper(s string) bool {
	r := []rune(s)
	return len(r) > 0 && unicode.IsUpper(r[0])
}

func startsLower(s string) bool {
	r := []rune(s)
	return len(r) > 0 && unicode.IsLower(r[0])
}

func upperFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
