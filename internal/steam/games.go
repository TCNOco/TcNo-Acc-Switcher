package steam

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"TcNo-Acc-Switcher/internal/appclient"
	"TcNo-Acc-Switcher/internal/crashlog"
	"TcNo-Acc-Switcher/internal/fsutil"
	"TcNo-Acc-Switcher/internal/paths"
	"TcNo-Acc-Switcher/internal/steam/ownedgames"
)

// InstalledGameInfo is one installed Steam app from libraryfolders / appmanifest scan.
type InstalledGameInfo struct {
	AppID string `json:"appId"`
	Name  string `json:"name"`
}

var reAppManifest = regexp.MustCompile(`(?i)^appmanifest_(\d+)\.acf$`)
var reQuotedPath = regexp.MustCompile(`"(?i)path"\s+"([^"]+)"`)
var reManifestName = regexp.MustCompile(`(?i)"name"\s+"([^"]*)"`)

// manifestNameMaxBytes bounds the read for one app's name. An appmanifest is a few
// KiB and the name sits near the top, so this is generous; the cap is here because
// the file is on disk Steam owns, not ours.
const manifestNameMaxBytes = 64 << 10

func steamAppsDirs(steamRoot string) []string {
	steamRoot = filepath.Clean(steamRoot)
	out := []string{filepath.Join(steamRoot, "steamapps")}
	b, err := os.ReadFile(filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf"))
	if err == nil {
		for _, m := range reQuotedPath.FindAllStringSubmatch(string(b), -1) {
			if len(m) < 2 {
				continue
			}
			p := filepath.Clean(platformExpandPath(m[1]))
			if p == "" {
				continue
			}
			out = append(out, filepath.Join(p, "steamapps"))
		}
	}
	seen := map[string]struct{}{}
	var uniq []string
	for _, d := range out {
		d = filepath.Clean(d)
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		uniq = append(uniq, d)
	}
	return uniq
}

func platformExpandPath(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, `\\`, `\`)
	return os.ExpandEnv(s)
}

// installedAppIDs maps each installed app id to the name Steam wrote in its
// appmanifest, or "" when the file has none.
//
// The manifest is written by the client that installed the app, so it is the only
// name source covering apps the store will not talk about - tools, redistributables,
// dedicated servers, hard-delisted games. The catalogue map never lists those, so
// without the manifest they render as "App <id>".
func installedAppIDs(steamRoot string) map[string]string {
	dirs := steamAppsDirs(steamRoot)
	ids := map[string]string{}
	for _, dir := range dirs {
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			m := reAppManifest.FindStringSubmatch(e.Name())
			if len(m) < 2 {
				continue
			}
			// A second library folder listing the same app must not blank a name
			// already read from the first.
			name := manifestName(filepath.Join(dir, e.Name()))
			if existing, seen := ids[m[1]]; seen && name == "" {
				name = existing
			}
			ids[m[1]] = name
		}
	}
	return ids
}

// manifestName reads the "name" field out of one appmanifest. An unreadable or
// nameless manifest is not an error: the caller falls back to the catalogue map.
func manifestName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, manifestNameMaxBytes))
	if err != nil {
		return ""
	}
	m := reManifestName.FindSubmatch(raw)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(string(m[1]))
}

func loginCacheSteamDir() (string, error) {
	return paths.LoginCacheDir("Steam")
}

func appIdsUserPath() (string, error) {
	base, err := loginCacheSteamDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "AppIdsUser.json"), nil
}

func saveAppNameMapToDisk(c *appNameCatalog) error {
	p, err := appIdsUserPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p, appendAppNameCatalogJSON(nil, c), 0o644)
}

const (
	steamAppArrayCompactURL = "https://api.tcno.co/sw/SteamAppArrayCompact"
	steamAppArrayMirrorURL  = "https://api.tcno.co/sw/SteamAppArray"

	steamAppNameMapCacheTTL     = 24 * time.Hour
	steamAppNameMapFetchTimeout = 10 * time.Minute

	// Wire limits. The live array is ~5.7 MB as JSON and ~3.7 MB compact, in
	// ~2.1 MB gzip; every cap is well clear of that but bounded.
	steamAppNameMapMaxJSONBytes    = 32 << 20
	steamAppNameMapMaxCompactBytes = 16 << 20
	steamAppNameMapMaxGzipBytes    = 8 << 20
)

// steamAppNameMapOnDemandTimeout bounds a blocking download, which stands
// between the user and the games list, so the whole walk down the source list
// gets one deadline. appclient's timeout is per request, which bounds a rung and
// not the wait. Shortened by tests.
var steamAppNameMapOnDemandTimeout = 60 * time.Second

type steamAppNameMapCodec string

const (
	appNameMapCodecPlain steamAppNameMapCodec = "none"
	appNameMapCodecGzip  steamAppNameMapCodec = "gzip"
)

// steamAppNameMapFormat is the payload the codec unwraps to.
type steamAppNameMapFormat struct {
	name     string
	maxBytes int
	parse    func([]byte) (*appNameCatalog, error)
}

var (
	appNameMapFormatJSON    = steamAppNameMapFormat{"json", steamAppNameMapMaxJSONBytes, parseAppNameMapJSON}
	appNameMapFormatCompact = steamAppNameMapFormat{"compact", steamAppNameMapMaxCompactBytes, parseAppNameMapCompact}
)

type steamAppNameMapSource struct {
	url    string
	codec  steamAppNameMapCodec
	format steamAppNameMapFormat
}

// steamAppNameMapSources is tried in order, cheapest to decode first, falling
// through on any failure - including a 404 from a server that has not deployed
// the newer formats yet.
var steamAppNameMapSources = []steamAppNameMapSource{
	{url: steamAppArrayCompactURL, codec: appNameMapCodecGzip, format: appNameMapFormatCompact},
	{url: steamAppArrayMirrorURL, codec: appNameMapCodecPlain, format: appNameMapFormatJSON},
}

func (c steamAppNameMapCodec) maxCompressedBytes() int {
	switch c {
	case appNameMapCodecGzip:
		return steamAppNameMapMaxGzipBytes
	default:
		return steamAppNameMapMaxJSONBytes
	}
}

func (c steamAppNameMapCodec) accept() string {
	switch c {
	case appNameMapCodecGzip:
		return "application/gzip"
	default:
		return "application/json"
	}
}

var (
	steamAppNameMapRefreshMu  sync.Mutex
	steamAppNameMapRefreshing bool

	steamAppNameMapPreloading atomic.Bool

	steamAppNameMapReleaseMu    sync.Mutex
	steamAppNameMapReleaseTimer *time.Timer
)

// steamAppNameLookup remembers the names already read out of AppIdsUser.json,
// for as long as the file on disk is the same one. Every id ever asked about is
// a key, with "" for one the catalogue has no name for, so opening a games
// screen again reads nothing, and a new game - a fresh install, a library
// refresh - costs one pass over the file for just the new ids.
//
// The whole catalogue is never held: ~300k names to show a few thousand was
// ~8 MB of live heap, and Go lets the heap grow to twice what is live before
// collecting.
var steamAppNameLookup struct {
	mu      sync.Mutex
	modTime time.Time
	size    int64
	known   map[uint32]string
}

// steamAppNameMapIdleRelease is how long the names read for the Steam screens
// stay in memory after the Steam switcher closes. Shortened by tests.
var steamAppNameMapIdleRelease = 60 * time.Second

func parseAppNameMapJSON(raw []byte) (*appNameCatalog, error) {
	return checkedAppNameCatalog(decodeAppNameCatalogJSON(bytes.NewReader(raw), len(raw)))
}

func checkedAppNameCatalog(c *appNameCatalog, err error) (*appNameCatalog, error) {
	if err != nil {
		return nil, err
	}
	if !c.looksValid() {
		return nil, fmt.Errorf("steam app name map invalid")
	}
	return c, nil
}

func steamAppNameMapCacheModTime() (time.Time, bool) {
	cachePath, err := appIdsUserPath()
	if err != nil {
		return time.Time{}, false
	}
	st, err := os.Stat(cachePath)
	if err != nil || st.IsDir() {
		return time.Time{}, false
	}
	return st.ModTime(), true
}

func steamAppNameMapCacheExpired() bool {
	mt, ok := steamAppNameMapCacheModTime()
	if !ok {
		return true
	}
	return time.Since(mt) >= steamAppNameMapCacheTTL
}

func steamAppNameMapCacheAge() (time.Duration, bool) {
	mt, ok := steamAppNameMapCacheModTime()
	if !ok {
		return 0, false
	}
	return time.Since(mt), true
}

// resetSteamAppNameLookup forgets every name read so far.
func resetSteamAppNameLookup() {
	steamAppNameLookup.mu.Lock()
	steamAppNameLookup.known = nil
	steamAppNameLookup.modTime, steamAppNameLookup.size = time.Time{}, 0
	steamAppNameLookup.mu.Unlock()
}

// steamAppNamesKnown reports how many ids the lookup currently remembers.
func steamAppNamesKnown() int {
	steamAppNameLookup.mu.Lock()
	defer steamAppNameLookup.mu.Unlock()
	return len(steamAppNameLookup.known)
}

// parseWantedAppIDs turns app ids into catalogue keys, dropping duplicates and
// anything that is not a Steam app id: no lookup could reach those.
func parseWantedAppIDs(appIDs []string) []uint32 {
	out := make([]uint32, 0, len(appIDs))
	seen := make(map[uint32]struct{}, len(appIDs))
	for _, s := range appIDs {
		id, ok := parseCatalogAppID(s)
		if !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// lookupCachedAppNames returns the cache file's names for want, reading the file
// only for ids it has not been asked about since it last changed. One caller at
// a time reads, so a preload and the Steam page's own request share one pass.
func lookupCachedAppNames(want []uint32) (*appNameCatalog, error) {
	p, err := appIdsUserPath()
	if err != nil {
		return nil, err
	}
	l := &steamAppNameLookup
	l.mu.Lock()
	defer l.mu.Unlock()

	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if l.known == nil || !st.ModTime().Equal(l.modTime) || st.Size() != l.size {
		l.known, l.modTime, l.size = map[uint32]string{}, st.ModTime(), st.Size()
	}
	missing := make(map[uint32]struct{})
	for _, id := range want {
		if _, ok := l.known[id]; !ok {
			missing[id] = struct{}{}
		}
	}
	if len(missing) > 0 {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		found, named, err := lookupAppNamesJSON(f, missing)
		f.Close()
		if err != nil {
			return nil, err
		}
		if !named {
			return nil, fmt.Errorf("steam app name map cache invalid")
		}
		for id := range missing {
			l.known[id] = found[id]
		}
	}

	b := newAppNameCatalogBuilder(len(want), 0)
	for _, id := range want {
		if nm := l.known[id]; nm != "" {
			_ = b.add(id, []byte(nm))
		}
	}
	return b.build(), nil
}

// PreloadSteamAppNames reads, in the background, the names the Steam screens
// will ask for first - the installed games without a manifest name and every
// game in the stored libraries - downloading the catalogue if it is missing, so
// the games list is ready by the time a Steam screen opens. The home page calls
// it when the Steam tile is hovered or focused and the Steam page when it
// mounts; nothing does at startup, since many users never open Steam at all. It
// returns at once and does nothing if a preload is already running.
func (s *SteamService) PreloadSteamAppNames() {
	preloadSteamAppNames()
}

// ReleaseSteamAppNames is called when the Steam switcher closes. The names read
// for it are dropped once Steam has gone unused for steamAppNameMapIdleRelease;
// a preload before then keeps them.
func (s *SteamService) ReleaseSteamAppNames() {
	scheduleSteamAppNameMapRelease()
}

func scheduleSteamAppNameMapRelease() {
	steamAppNameMapReleaseMu.Lock()
	defer steamAppNameMapReleaseMu.Unlock()
	if steamAppNameMapReleaseTimer != nil {
		steamAppNameMapReleaseTimer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(steamAppNameMapIdleRelease, func() {
		steamAppNameMapReleaseMu.Lock()
		defer steamAppNameMapReleaseMu.Unlock()
		if steamAppNameMapReleaseTimer != timer {
			return // cancelled or rescheduled after this one fired
		}
		steamAppNameMapReleaseTimer = nil
		resetSteamAppNameLookup()
		steamLog().Info("steam app names released from memory: Steam unused")
	})
	steamAppNameMapReleaseTimer = timer
}

func cancelSteamAppNameMapRelease() {
	steamAppNameMapReleaseMu.Lock()
	defer steamAppNameMapReleaseMu.Unlock()
	if steamAppNameMapReleaseTimer != nil {
		steamAppNameMapReleaseTimer.Stop()
		steamAppNameMapReleaseTimer = nil
	}
}

// steamPreloadAppIDsFn lists the ids a preload reads names for. A var so tests
// keep the machine's own Steam install out of it.
var steamPreloadAppIDsFn = steamPreloadAppIDs

func steamPreloadAppIDs() []string {
	var ids []string
	if root, err := installRoot(); err == nil && strings.TrimSpace(root) != "" {
		ids = unnamedInstalledAppIDs(installedAppIDs(root))
	}
	if entries, err := ownedgames.Load(); err == nil {
		for _, entry := range entries {
			for _, appID := range entry.AppIDs {
				ids = append(ids, strconv.FormatUint(uint64(appID), 10))
			}
		}
	}
	return ids
}

func preloadSteamAppNames() {
	cancelSteamAppNameMapRelease()
	if !steamAppNameMapPreloading.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer crashlog.Capture()
		defer steamAppNameMapPreloading.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), steamAppNameMapOnDemandTimeout)
		defer cancel()
		if _, err := steamAppNamesFor(ctx, steamPreloadAppIDsFn()); err != nil {
			steamLog().Info("steam app names preload failed", slog.Any("err", err))
		}
	}()
}

func downloadAndStoreAppNameMap(ctx context.Context, reason string) error {
	cachePath, err := appIdsUserPath()
	if err != nil {
		return err
	}

	steamLog().Info("steam app name map download started",
		slog.String("reason", reason),
		slog.String("cachePath", cachePath),
	)

	var lastErr error
	for _, source := range steamAppNameMapSources {
		if ctx.Err() != nil {
			break
		}
		steamLog().Info("steam app name map fetching",
			slog.String("url", source.url),
			slog.String("reason", reason),
			slog.String("codec", string(source.codec)),
			slog.String("format", source.format.name),
		)
		raw, compressedBytes, err := fetchSteamAppNameMapPayload(ctx, source)
		if err != nil {
			lastErr = err
			steamLog().Warn("steam app name map fetch failed",
				slog.String("url", source.url),
				slog.String("codec", string(source.codec)),
				slog.Any("err", err),
			)
			continue
		}
		names, err := source.format.parse(raw)
		if err != nil {
			lastErr = fmt.Errorf("invalid app name map payload from %s: %w", source.url, err)
			steamLog().Warn("steam app name map fetch invalid payload",
				slog.String("url", source.url),
				slog.String("codec", string(source.codec)),
				slog.String("format", source.format.name),
				slog.Int("compressedBytes", compressedBytes),
				slog.Int("payloadBytes", len(raw)),
				slog.Any("err", err),
			)
			continue
		}
		if err := saveAppNameMapToDisk(names); err != nil {
			return err
		}
		// Names already read came from the old file. The new catalogue itself
		// is not kept: the screens read back only the names they show.
		resetSteamAppNameLookup()
		logArgs := []any{
			slog.String("reason", reason),
			slog.String("source", source.url),
			slog.String("format", source.format.name),
			slog.Int("entries", names.len()),
			slog.Int("payloadBytes", len(raw)),
			slog.String("cachePath", cachePath),
		}
		if source.codec != appNameMapCodecPlain {
			logArgs = append(logArgs, slog.String("codec", string(source.codec)), slog.Int("compressedBytes", compressedBytes))
		}
		steamLog().Info("steam app name map refreshed", logArgs...)
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fmt.Errorf("steam app name map: empty")
}

func tryStartAppNameMapRefresh(reason string) {
	if appclient.IsOfflineMode() {
		steamLog().Info("steam app name map refresh skipped: offline mode", slog.String("reason", reason))
		return
	}
	steamAppNameMapRefreshMu.Lock()
	if steamAppNameMapRefreshing {
		steamAppNameMapRefreshMu.Unlock()
		steamLog().Debug("steam app name map refresh coalesced: already running", slog.String("reason", reason))
		return
	}
	steamAppNameMapRefreshing = true
	steamAppNameMapRefreshMu.Unlock()

	steamLog().Info("steam app name map background refresh queued", slog.String("reason", reason))

	go func() {
		defer crashlog.Capture()
		defer func() {
			steamAppNameMapRefreshMu.Lock()
			steamAppNameMapRefreshing = false
			steamAppNameMapRefreshMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), steamAppNameMapFetchTimeout)
		defer cancel()
		if err := downloadAndStoreAppNameMap(ctx, reason); err != nil {
			steamLog().Warn("steam app name map background refresh failed", slog.String("reason", reason), slog.Any("err", err))
		}
	}()
}

// StartSteamAppListMonitor refreshes AppIdsUser.json immediately when it is older
// than 24 hours, and keeps refreshing it every 24 hours. It reads no names: see
// PreloadSteamAppNames.
func StartSteamAppListMonitor() {
	go runSteamAppNameMapMonitor()
}

func runSteamAppNameMapMonitor() {
	defer crashlog.Capture()
	cachePath, pathErr := appIdsUserPath()
	var cacheErr error
	if _, ok := steamAppNameMapCacheModTime(); !ok {
		cacheErr = os.ErrNotExist
	}

	logArgs := []any{
		slog.Duration("ttl", steamAppNameMapCacheTTL),
	}
	if pathErr == nil {
		logArgs = append(logArgs, slog.String("cachePath", cachePath))
	} else {
		logArgs = append(logArgs, slog.Any("cachePathErr", pathErr))
	}
	if cacheErr != nil {
		logArgs = append(logArgs, slog.String("cacheStatus", "missing"), slog.Any("cacheErr", cacheErr))
	} else if age, ok := steamAppNameMapCacheAge(); ok {
		logArgs = append(logArgs,
			slog.String("cacheStatus", "present"),
			slog.Duration("cacheAge", age),
			slog.Bool("cacheExpired", steamAppNameMapCacheExpired()),
		)
	} else {
		logArgs = append(logArgs, slog.String("cacheStatus", "missing"))
	}
	steamLog().Info("steam app name map monitor started", logArgs...)

	refreshIfStale := func() {
		if appclient.IsOfflineMode() {
			steamLog().Info("steam app name map refresh skipped: offline mode", slog.String("reason", "startup"))
			return
		}
		if steamAppNameMapCacheExpired() {
			tryStartAppNameMapRefresh("startup-stale")
			return
		}
		if age, ok := steamAppNameMapCacheAge(); ok {
			steamLog().Info("steam app name map refresh skipped: cache fresh",
				slog.String("reason", "startup"),
				slog.Duration("cacheAge", age),
			)
		}
	}
	refreshIfStale()

	ticker := time.NewTicker(steamAppNameMapCacheTTL)
	defer ticker.Stop()
	for range ticker.C {
		if appclient.IsOfflineMode() {
			steamLog().Info("steam app name map refresh skipped: offline mode", slog.String("reason", "scheduled"))
			continue
		}
		tryStartAppNameMapRefresh("scheduled")
	}
}

func fetchSteamAppNameMapPayload(ctx context.Context, source steamAppNameMapSource) ([]byte, int, error) {
	compressed, err := fetchSteamAppNameMapRaw(ctx, source)
	if err != nil {
		return nil, 0, err
	}
	raw, err := decompressSteamAppNameMap(compressed, source)
	if err != nil {
		return nil, len(compressed), err
	}
	return raw, len(compressed), nil
}

// decompressSteamAppNameMap unwraps the transport codec. The compact endpoint
// serves a pre-compressed file as its own content type, so that one cannot be
// left to the transport's automatic Content-Encoding handling; the plain JSON
// mirror can, and arrives already inflated.
func decompressSteamAppNameMap(compressed []byte, source steamAppNameMapSource) ([]byte, error) {
	var r io.Reader
	switch source.codec {
	case appNameMapCodecGzip:
		gr, err := gzip.NewReader(bytes.NewReader(compressed))
		if err != nil {
			return nil, fmt.Errorf("gzip reader: %w", err)
		}
		defer gr.Close()
		r = gr
	default:
		if len(compressed) > source.format.maxBytes {
			return nil, fmt.Errorf("%s payload %d bytes over %d limit", source.format.name, len(compressed), source.format.maxBytes)
		}
		return compressed, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r, int64(source.format.maxBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("%s decompress: %w", source.codec, err)
	}
	if len(raw) > source.format.maxBytes {
		return nil, fmt.Errorf("%s payload over %d limit", source.format.name, source.format.maxBytes)
	}
	return raw, nil
}

func fetchSteamAppNameMapRaw(ctx context.Context, source steamAppNameMapSource) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", source.codec.accept())
	req.Header.Set("User-Agent", "TcNo-Acc-Switcher/3 (Steam app names; +https://github.com/TcNo-Acc-Switcher)")
	resp, err := appclient.Shared.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s: HTTP %d", source.url, resp.StatusCode)
	}
	limit := source.codec.maxCompressedBytes()
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	// Truncating at the cap would hand the decoder a short body rather than no
	// body, so an oversized payload has to fail the rung here instead of
	// reaching the decoder in pieces.
	if len(body) > limit {
		return nil, fmt.Errorf("GET %s: body over %d limit", source.url, limit)
	}
	return body, nil
}

// steamAppNamesFor returns the catalogue's names for appIDs, downloading the
// catalogue first if there is no usable cache file. With nothing to look up it
// touches neither disk nor network.
func steamAppNamesFor(ctx context.Context, appIDs []string) (*appNameCatalog, error) {
	want := parseWantedAppIDs(appIDs)
	if len(want) == 0 {
		return nil, nil
	}
	if names, err := lookupCachedAppNames(want); err == nil {
		if !appclient.IsOfflineMode() && steamAppNameMapCacheExpired() {
			tryStartAppNameMapRefresh("on-demand-stale")
		}
		return names, nil
	}

	if appclient.IsOfflineMode() {
		steamLog().Info("steam app name map download skipped: offline mode", slog.String("reason", "on-demand-missing"))
		return nil, fmt.Errorf("steam app name map: %w", appclient.ErrOfflineMode)
	}
	steamLog().Info("steam app name map cache missing; blocking download",
		slog.String("reason", "on-demand-missing"),
		slog.Duration("timeout", steamAppNameMapOnDemandTimeout),
	)
	ctx, cancel := context.WithTimeout(ctx, steamAppNameMapOnDemandTimeout)
	defer cancel()
	if err := downloadAndStoreAppNameMap(ctx, "on-demand-missing"); err != nil {
		return nil, fmt.Errorf("steam app name map: %w", err)
	}
	return lookupCachedAppNames(want)
}

// resolveAppName is the shared fallback chain for an app with no manifest name:
// catalogue map, then the Steam client's appinfo cache, then the bare id.
func resolveAppName(names *appNameCatalog, local map[string]string, appID string) string {
	if nm := strings.TrimSpace(names.name(appID)); nm != "" {
		return nm
	}
	if nm := strings.TrimSpace(local[appID]); nm != "" {
		return nm
	}
	return "App " + appID
}

// BuildInstalledGamesList resolves names for installed ids. The appmanifest names
// most of them; AppIdsUser.json is read only for the rest.
func BuildInstalledGamesList(ctx context.Context, steamRoot string) []InstalledGameInfo {
	installed := installedAppIDs(steamRoot)

	names, err := steamAppNamesFor(ctx, unnamedInstalledAppIDs(installed))
	if err != nil {
		names = nil
	}
	return namedInstalledGames(installed, names, appInfoNamesFn())
}

// unnamedInstalledAppIDs lists the installed apps whose appmanifest carries no
// name, the only ones the catalogue has to be read for.
func unnamedInstalledAppIDs(installed map[string]string) []string {
	var ids []string
	for id, manifestName := range installed {
		if strings.TrimSpace(manifestName) == "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// namedInstalledGames resolves each installed app's display name.
//
// The appmanifest wins because it is the record Steam wrote for this exact install,
// so it is right even for an app the store has never listed. The catalogue map comes
// next, then the client's appinfo cache as the straggler net, and only then the id.
// ownedGameName applies the same order minus the manifest, which exists only for an
// app that is installed, so both halves of the games list read alike.
func namedInstalledGames(installed map[string]string, names *appNameCatalog, local map[string]string) []InstalledGameInfo {
	var list []InstalledGameInfo
	for id, manifestName := range installed {
		nm := strings.TrimSpace(manifestName)
		if nm == "" {
			nm = resolveAppName(names, local, id)
		}
		list = append(list, InstalledGameInfo{AppID: id, Name: nm})
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}
