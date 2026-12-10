package platforms

import (
	"bytes"
	"testing"
)

func TestParseRockstarAvatarURL(t *testing.T) {
	const selected = "https://prod-avatars.akamaized.net/stock-avatars/n/RDR2/selected.png"
	for name, tc := range map[string]struct {
		data, want string
	}{
		"account avatar beats an earlier one": {
			"https://prod-avatars.akamaized.net/stock-avatars/n/GTAV/other.png ... <RockstarAccount><RockstarId>1</RockstarId><AvatarUrl>" + selected + "</AvatarUrl><Nickname>Player</Nickname></RockstarAccount>",
			selected,
		},
		"bare host before the url": {
			"\x00a1252.d.akamai.net\x00prod-avatars.akamaized.net\x00\x00 " + selected + "\x00",
			selected,
		},
		"other host only": {"<AvatarUrl>https://example.com/a.png</AvatarUrl>", ""},
		"nothing":         {"no avatar here", ""},
	} {
		if got := parseRockstarAvatarURL([]byte(tc.data)); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestParseRockstarNickname(t *testing.T) {
	interleaved := bytes.Join(bytes.Split([]byte("<RockstarAccount><Nickname>TechNobo</Nickname></RockstarAccount>"), nil), []byte{0})
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"account record":      {[]byte("<nickname>Stray</nickname><RockstarAccount><Age>1</Age><Nickname>Player_1</Nickname></RockstarAccount>"), "Player_1"},
		"interleaved NULs":    {interleaved, "TechNobo"},
		"outside a record":    {[]byte("<Nickname>Loose</Nickname>"), "Loose"},
		"skips invalid names": {[]byte("<RockstarAccount><Nickname>{bad}</Nickname></RockstarAccount><Nickname>Good</Nickname>"), "Good"},
		"nothing":             {[]byte("none"), ""},
	} {
		if got := parseRockstarNickname(tc.data); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
