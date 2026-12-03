package basic

import (
	"context"
	"fmt"
	"strings"

	basicplatforms "TcNo-Acc-Switcher/internal/basic/platforms"
	"TcNo-Acc-Switcher/internal/platform"
)

// RIOT_CLIENT_API::<lockfile>::<endpoint>::<gjson path>[|transform(...)]
//
// Reads a value from the running Riot Client's local API. When the value is
// being resolved for a known account (ctx.UniqueID, the PUUID), the client must
// be signed in as that account or the value resolves empty.
const riotClientAPIPrefix = "RIOT_CLIENT_API::"

func isRiotClientAPI(v string) bool {
	return strings.HasPrefix(strings.TrimSpace(v), riotClientAPIPrefix)
}

func resolveRiotClientAPIValue(v, folder string, ctx platform.PathTokenContext) (string, error) {
	v = strings.TrimSpace(v)
	ps := splitTransformPipeline(v)
	transforms := ""
	if ps.hasTransforms {
		transforms = strings.TrimSpace(v[len(ps.base):])
	}
	parts := strings.SplitN(strings.TrimPrefix(ps.base, riotClientAPIPrefix), "::", 3)
	if len(parts) != 3 {
		return "", fmt.Errorf("invalid RIOT_CLIENT_API reference")
	}
	lockfile := expandPlatformPath(strings.TrimSpace(parts[0]), folder, ctx)
	endpoint, jsonPath := strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	if lockfile == "" || endpoint == "" || jsonPath == "" {
		return "", fmt.Errorf("invalid RIOT_CLIENT_API reference")
	}
	value, err := basicplatforms.RiotClientAPIValue(context.Background(), lockfile, endpoint, jsonPath, ctx.UniqueID)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(applyVariableTransformPipeline(value + transforms)), nil
}
