package platforms

import (
	"bytes"
	"regexp"
	"strings"
	"unicode"
)

func RockstarImageSource(dataPattern string, fallbackPatterns ...string) (ProfileImageSource, error) {
	url, err := firstCacheValue(dataPattern, fallbackPatterns, parseRockstarAvatarURL)
	return ProfileImageSource{RemoteURL: url}, err
}

func RockstarSuggestedName(dataPattern string, fallbackPatterns ...string) (string, error) {
	return firstCacheValue(dataPattern, fallbackPatterns, parseRockstarNickname)
}

// rockstarAccountBlock matches the signed-in account record the launcher caches
// from Social Club, e.g. <RockstarAccount>...<Nickname>...</RockstarAccount>.
var rockstarAccountBlock = regexp.MustCompile(`(?is)<RockstarAccount>.*?</RockstarAccount>`)

// rockstarField returns every value of tag, those inside an account record first.
// Cache blobs can interleave NUL bytes, so they are removed before matching.
func rockstarField(data []byte, tag string) []string {
	text := string(bytes.ReplaceAll(data, []byte{0}, nil))
	field := regexp.MustCompile(`(?is)<` + tag + `>([^<]{1,512})</` + tag + `>`)
	var values []string
	for _, block := range rockstarAccountBlock.FindAllString(text, -1) {
		for _, m := range field.FindAllStringSubmatch(block, -1) {
			values = append(values, m[1])
		}
	}
	for _, m := range field.FindAllStringSubmatch(text, -1) {
		values = append(values, m[1])
	}
	return values
}

const rockstarAvatarHost = "prod-avatars.akamaized.net"

// parseRockstarAvatarURL prefers the account's own AvatarUrl, which is the
// picture the player selected, over any avatar URL elsewhere in the cache.
func parseRockstarAvatarURL(data []byte) string {
	for _, v := range rockstarField(data, "AvatarUrl") {
		if u := rockstarAvatarURL(v); u != "" {
			return u
		}
	}
	for rest := data; ; {
		i := bytes.Index(rest, []byte(rockstarAvatarHost))
		if i < 0 {
			return ""
		}
		start := i
		for start > 0 && !isURLBoundary(rest[start-1]) {
			start--
		}
		end := i
		for end < len(rest) && !isURLBoundary(rest[end]) {
			end++
		}
		if u := rockstarAvatarURL(string(rest[start:end])); u != "" {
			return u
		}
		rest = rest[end:]
	}
}

func isURLBoundary(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '"' || c == '\'' || c == '<' || c == '>' || c == 0
}

// rockstarAvatarURL returns s trimmed to its http(s) URL if it points at the avatar host.
func rockstarAvatarURL(s string) string {
	lower := strings.ToLower(s)
	k := strings.Index(lower, "https://")
	if k < 0 {
		k = strings.Index(lower, "http://")
	}
	if k < 0 {
		return ""
	}
	u := strings.TrimSuffix(strings.TrimSpace(s[k:]), ".")
	if !strings.Contains(strings.ToLower(u), rockstarAvatarHost) {
		return ""
	}
	return u
}

func parseRockstarNickname(data []byte) string {
	for _, v := range rockstarField(data, "Nickname") {
		if v := cleanCandidateName(v); isLikelyNickname(v) {
			return v
		}
	}
	return ""
}

func cleanCandidateName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if r == 0 {
			return -1
		}
		// Drop non-newline control chars often present in cache blobs.
		if r < 32 && r != '\t' && r != '\n' && r != '\r' {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func isLikelyNickname(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return false
	}
	hasLetterOrDigit := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			hasLetterOrDigit = true
		case r == ' ' || r == '_' || r == '-' || r == '.':
			// allowed separators
		default:
			return false
		}
	}
	return hasLetterOrDigit
}
