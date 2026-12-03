package basic

import (
	"encoding/base64"
	"strings"

	"github.com/tidwall/gjson"
)

// jwtClaim reads a claim from an (unverified) JWT payload. spec is either a
// gjson path ("sub", "acct.game_name") or a template whose {path} placeholders
// are each replaced by a claim ("{acct.game_name}#{acct.tag_line}"). Any
// missing or empty claim yields "", so callers never get half-built names.
//
// The token is only read, never trusted: it identifies which locally stored
// session is active, the same thing the launcher itself already knows.
func jwtClaim(token, spec string) string {
	payload := jwtPayload(token)
	if payload == nil {
		return ""
	}
	defer clear(payload)
	spec = strings.TrimSpace(spec)
	if !strings.Contains(spec, "{") {
		return jwtClaimString(payload, spec)
	}
	var out strings.Builder
	for {
		open := strings.IndexByte(spec, '{')
		if open < 0 {
			out.WriteString(spec)
			return out.String()
		}
		end := strings.IndexByte(spec[open:], '}')
		if end < 0 {
			return ""
		}
		value := jwtClaimString(payload, spec[open+1:open+end])
		if value == "" {
			return ""
		}
		out.WriteString(spec[:open])
		out.WriteString(value)
		spec = spec[open+end+1:]
	}
}

func jwtClaimString(payload []byte, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	res := gjson.GetBytes(payload, path)
	if !res.Exists() || res.Type == gjson.Null || res.IsObject() || res.IsArray() {
		return ""
	}
	return strings.TrimSpace(res.String())
}

func jwtPayload(token string) []byte {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 || parts[1] == "" {
		return nil
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	if !gjson.ValidBytes(data) {
		clear(data)
		return nil
	}
	return data
}
