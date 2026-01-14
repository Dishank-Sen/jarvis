package match

import (
	"path/filepath"
	"strings"
	"unicode"
)

var stopWords = map[string]struct{}{
	"i": {}, "want": {}, "to": {}, "work": {}, "on": {}, "in": {}, "at": {},
	"open": {}, "start": {}, "resume": {}, "continue": {}, "begin": {},
	"folder": {}, "project": {}, "repo": {}, "code": {}, "pls": {}, "please": {},
	"for": {}, "with": {}, "and": {}, "the": {}, "a": {}, "an": {},
}

func FindBestDirMatch(task string, dirs []string) (string, bool) {
	rawTokens := tokenize(task)
	tokens := make([]string, 0, len(rawTokens))

	// remove stopwords + normalize tokens
	for _, t := range rawTokens {
		t = normalizeToken(t)
		if t == "" {
			continue
		}
		if _, isStop := stopWords[t]; isStop {
			continue
		}
		tokens = append(tokens, t)
	}

	// If no tokens left, fallback to normalized full task
	taskNorm := normalizeName(task)

	best := ""
	bestScore := 0

	for _, d := range dirs {
		dirName := strings.TrimSpace(d)
		if dirName == "" {
			continue
		}

		base := filepath.Base(dirName)
		dirNorm := normalizeName(base)

		score := scoreDir(tokens, taskNorm, dirNorm)
		if score > bestScore {
			bestScore = score
			best = dirName
		}
	}

	// threshold: tuned so "biojourney" matches "biojourneyai"
	return best, bestScore >= 5
}

func scoreDir(tokens []string, taskNorm, dirNorm string) int {
	if dirNorm == "" {
		return 0
	}

	score := 0

	// Exact match
	if taskNorm == dirNorm {
		return 100
	}

	// Token matching (DOMINANT)
	hits := 0
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		if strings.Contains(dirNorm, tok) {
			hits++
			score += 20 // increased weight
		}
		if strings.HasPrefix(dirNorm, tok) {
			score += 10
		}
	}

	// ✅ CRITICAL: If user provided meaningful tokens, require at least one hit.
	if len(tokens) > 0 && hits == 0 {
		return 0
	}

	// Bonus if all tokens hit
	if len(tokens) > 0 && hits == len(tokens) {
		score += 30
	}

	// Mild extra signals
	if strings.Contains(taskNorm, dirNorm) {
		score += 10
	}
	if strings.Contains(dirNorm, taskNorm) && len(taskNorm) >= 3 {
		score += 10
	}

	return score
}

// tokenize splits by whitespace/punctuation but keeps words
func tokenize(s string) []string {
	var words []string
	var b strings.Builder

	flush := func() {
		if b.Len() > 0 {
			words = append(words, b.String())
			b.Reset()
		}
	}

	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return words
}

// normalizeToken -> lower + keep alnum only
func normalizeToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// normalizeName makes "bioJourney.ai" -> "biojourneyai"
func normalizeName(s string) string {
	return normalizeToken(s)
}

func commonPrefixScore(a, b string) int {
	n := min(len(a), len(b))
	cnt := 0
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			break
		}
		cnt++
	}
	if cnt > 12 {
		cnt = 12
	}
	return cnt // smaller weight, tokens dominate
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
