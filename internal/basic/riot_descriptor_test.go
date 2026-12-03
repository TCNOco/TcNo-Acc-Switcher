package basic

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	"TcNo-Acc-Switcher/internal/platform"
)

func fakeJWT(t *testing.T, payload string) string {
	t.Helper()
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(`{"alg":"RS256"}`)) + "." + enc.EncodeToString([]byte(payload)) + ".sig"
}

const riotTestClaims = `{"sub":"1a2b3c-puuid","acct":{"game_name":"Lumi","tag_line":"EUW"},"lol":[{"cpid":"EUW1"}]}`

func writeRiotPrivateSettings(t *testing.T, dir, name, token string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	body := "psl:\n  authorization:\n    riot-client:\n      id_token: \"" + token + "\"\n      refresh_token: \"r\"\nriot-login:\n  persist:\n    region: \"EUW\"\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestJWTClaim(t *testing.T) {
	tok := fakeJWT(t, riotTestClaims)
	cases := map[string]string{
		"sub":                              "1a2b3c-puuid",
		"acct.game_name":                   "Lumi",
		"{acct.game_name}#{acct.tag_line}": "Lumi#EUW",
		"{acct.game_name}#{acct.missing}":  "",
		"acct":                             "",
		"lol.0.cpid":                       "EUW1",
	}
	for spec, want := range cases {
		if got := jwtClaim(tok, spec); got != want {
			t.Errorf("jwtClaim(%q) = %q, want %q", spec, got, want)
		}
	}
	if got := jwtClaim("not-a-jwt", "sub"); got != "" {
		t.Errorf("jwtClaim(garbage) = %q, want empty", got)
	}
}

func TestJWTClaimTransformPipeline(t *testing.T) {
	tok := fakeJWT(t, riotTestClaims)
	if got := applyVariableTransformPipeline(tok + "|jwtClaim('{acct.game_name}#{acct.tag_line}')"); got != "Lumi#EUW" {
		t.Fatalf("pipeline = %q", got)
	}
}

func TestYAMLSelectPicksNewestGlobMatch(t *testing.T) {
	dir := t.TempDir()
	old := writeRiotPrivateSettings(t, dir, "RiotClientPrivateSettings.yaml", fakeJWT(t, `{"sub":"old-puuid"}`))
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	writeRiotPrivateSettings(t, dir, "RiotGamesPrivateSettings.yaml", fakeJWT(t, riotTestClaims))

	raw := "YAML_SELECT::" + filepath.Join(dir, "Riot*PrivateSettings.yaml") + "::psl.authorization.riot-client.id_token|jwtClaim(sub)"
	q, err := parseYAMLSelect(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := selectYAMLValue(q, q.filePath)
	if err != nil {
		t.Fatal(err)
	}
	if got != "1a2b3c-puuid" {
		t.Fatalf("got %q", got)
	}
}

func TestUniqueIDFromYAMLSelect(t *testing.T) {
	dir := t.TempDir()
	d := platform.Descriptor{
		UniqueIdMethod: "YAML_SELECT",
		UniqueIdFile:   "YAML_SELECT::" + filepath.Join(dir, "Riot*PrivateSettings.yaml") + "::psl.authorization.riot-client.id_token|jwtClaim(sub)",
	}
	if _, err := ReadUniqueID("Riot Games", d, ""); err == nil {
		t.Fatal("expected an error with no signed-in session")
	}
	writeRiotPrivateSettings(t, dir, "RiotGamesPrivateSettings.yaml", fakeJWT(t, riotTestClaims))
	id, err := ReadUniqueID("Riot Games", d, "")
	if err != nil {
		t.Fatal(err)
	}
	if id != "1a2b3c-puuid" {
		t.Fatalf("id = %q", id)
	}
}

func TestSignedOutRiotSessionHasNoUniqueID(t *testing.T) {
	dir := t.TempDir()
	// "Stay signed in" unchecked: the settings file exists without tokens.
	if err := os.WriteFile(filepath.Join(dir, "RiotGamesPrivateSettings.yaml"), []byte("riot-login:\n  persist:\n    region: \"EUW\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := platform.Descriptor{
		UniqueIdMethod: "YAML_SELECT",
		UniqueIdFile:   "YAML_SELECT::" + filepath.Join(dir, "Riot*PrivateSettings.yaml") + "::psl.authorization.riot-client.id_token|jwtClaim(sub)",
	}
	if id, err := ReadUniqueID("Riot Games", d, ""); err == nil {
		t.Fatalf("expected error, got id %q", id)
	}
}

func TestDescriptorSuggestedNameFromYAML(t *testing.T) {
	dir := t.TempDir()
	writeRiotPrivateSettings(t, dir, "RiotGamesPrivateSettings.yaml", fakeJWT(t, riotTestClaims))
	d := platform.Descriptor{}
	raw := "YAML_SELECT::" + filepath.Join(dir, "Riot*PrivateSettings.yaml") + "::psl.authorization.riot-client.id_token|jwtClaim('{acct.game_name}#{acct.tag_line}')"
	if got := resolveDescriptorValue(d, raw, "", platform.PathTokenContext{}, nil, "", false); got != "Lumi#EUW" {
		t.Fatalf("got %q", got)
	}
}

func TestProfileSourceSkipsEmptyVariable(t *testing.T) {
	d := platform.Descriptor{}
	d.Extras.BuiltInProfileImageFile = "https://example.invalid/icons/%riotprofileicon%.jpg"
	if src := descriptorBuiltInProfileSource(d, "", platform.PathTokenContext{}, map[string]string{"riotprofileicon": ""}, "", false); src.RemoteURL != "" || src.LocalPath != "" {
		t.Fatalf("expected no source, got %+v", src)
	}
	src := descriptorBuiltInProfileSource(d, "", platform.PathTokenContext{}, map[string]string{"riotprofileicon": "29"}, "", false)
	if src.RemoteURL != "https://example.invalid/icons/29.jpg" {
		t.Fatalf("got %+v", src)
	}
}

func TestRiotPlatformDescriptorUsesYAMLSelect(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "Platforms.json"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := platform.ParseDescriptor(raw, "Riot Games")
	if err != nil {
		t.Fatal(err)
	}
	if d.UniqueIdMethod != "YAML_SELECT" || !isYAMLSelect(d.UniqueIdFile) {
		t.Fatalf("Riot unique id = %q / %q", d.UniqueIdMethod, d.UniqueIdFile)
	}
	if _, err := parseYAMLSelect(d.UniqueIdFile); err != nil {
		t.Fatal(err)
	}
	if _, err := parseYAMLSelect(d.Extras.BuiltInUsernameFile); err != nil {
		t.Fatal(err)
	}
	if !isRiotClientAPI(d.Extras.Variables["riotprofileicon"]) {
		t.Fatalf("riotprofileicon variable = %q", d.Extras.Variables["riotprofileicon"])
	}
}
