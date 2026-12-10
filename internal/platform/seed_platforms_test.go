package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func catalogJSON(t *testing.T, entries map[string]map[string]any) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"Platforms": entries})
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	return raw
}

func existingExe(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("exe"), 0o644); err != nil {
		t.Fatalf("write fake exe: %v", err)
	}
	return path
}

func TestSeedDisabledPlatformsForFirstLaunch_disabledByDefaultStaysOff(t *testing.T) {
	setTestAppData(t)
	installed := existingExe(t, "tcnotestdetected.exe")
	optOutInstalled := existingExe(t, "tcnotestoptout.exe")

	raw := catalogJSON(t, map[string]map[string]any{
		"Detected":  {"ExeLocationDefault": installed},
		"OptOut":    {"ExeLocationDefault": optOutInstalled, "DisabledByDefault": true},
		"NotInFile": {"ExeLocationDefault": filepath.Join(t.TempDir(), "tcnotestmissing.exe")},
	})
	names := []string{"Detected", "NotInFile", "OptOut"}

	settings := defaultSettings()
	(&PlatformService{}).seedDisabledPlatformsForFirstLaunch(&settings, raw, names)

	if slices.Contains(settings.DisabledPlatforms, "Detected") {
		t.Fatalf("installed platform was disabled: %v", settings.DisabledPlatforms)
	}
	if !slices.Contains(settings.DisabledPlatforms, "OptOut") {
		t.Fatalf("DisabledByDefault platform was auto-enabled: %v", settings.DisabledPlatforms)
	}
	if !slices.Contains(settings.DisabledPlatforms, "NotInFile") {
		t.Fatalf("uninstalled platform was enabled: %v", settings.DisabledPlatforms)
	}
}

// An opt-out platform is not evidence that detection worked, so a machine with
// only those installed still falls back to Steam instead of an empty home screen.
func TestSeedDisabledPlatformsForFirstLaunch_optOutDoesNotSuppressSteamFallback(t *testing.T) {
	setTestAppData(t)
	optOutInstalled := existingExe(t, "tcnotestoptout.exe")

	raw := catalogJSON(t, map[string]map[string]any{
		"Steam":  {"ExeLocationDefault": filepath.Join(t.TempDir(), "tcnoteststeam.exe")},
		"OptOut": {"ExeLocationDefault": optOutInstalled, "DisabledByDefault": true},
	})
	names := []string{"OptOut", "Steam"}

	settings := defaultSettings()
	(&PlatformService{}).seedDisabledPlatformsForFirstLaunch(&settings, raw, names)

	if slices.Contains(settings.DisabledPlatforms, "Steam") {
		t.Fatalf("Steam fallback did not fire: %v", settings.DisabledPlatforms)
	}
	if !slices.Contains(settings.DisabledPlatforms, "OptOut") {
		t.Fatalf("DisabledByDefault platform survived the fallback: %v", settings.DisabledPlatforms)
	}
}

func TestAdoptNewPlatforms_newCatalogEntriesGetTheirDefault(t *testing.T) {
	setTestAppData(t)
	raw := catalogJSON(t, map[string]map[string]any{
		"Chosen":    {"ExeLocationDefault": filepath.Join(t.TempDir(), "tcnotestchosen.exe")},
		"Installed": {"ExeLocationDefault": existingExe(t, "tcnotestinstalled.exe")},
		"OptOut":    {"ExeLocationDefault": existingExe(t, "tcnotestoptout2.exe"), "DisabledByDefault": true},
		"Missing":   {"ExeLocationDefault": filepath.Join(t.TempDir(), "tcnotestmissing2.exe")},
	})
	settings := defaultSettings()
	settings.KnownPlatforms = []string{"Chosen"} // enabled by the user although not installed

	if !(&PlatformService{}).adoptNewPlatforms(&settings, raw, []string{"Chosen", "Installed", "Missing", "OptOut"}) {
		t.Fatal("new platforms were not adopted")
	}
	if want := []string{"Missing", "OptOut"}; !slices.Equal(settings.DisabledPlatforms, want) {
		t.Fatalf("disabled = %v, want %v", settings.DisabledPlatforms, want)
	}
	if want := []string{"Chosen", "Installed", "Missing", "OptOut"}; !slices.Equal(settings.KnownPlatforms, want) {
		t.Fatalf("known = %v, want %v", settings.KnownPlatforms, want)
	}
	if (&PlatformService{}).adoptNewPlatforms(&settings, raw, []string{"Chosen", "Installed", "Missing", "OptOut"}) {
		t.Fatal("a second pass with nothing new changed settings")
	}
}

// Settings written before KnownPlatforms record choices only through the
// disabled list and the saved order; anything else was enabled by omission.
func TestAdoptNewPlatforms_upgradesSettingsWithoutKnownList(t *testing.T) {
	setTestAppData(t)
	raw := catalogJSON(t, map[string]map[string]any{
		"Off":     {"ExeLocationDefault": existingExe(t, "tcnotestoff.exe")},
		"Ordered": {"ExeLocationDefault": filepath.Join(t.TempDir(), "tcnotestordered.exe"), "DisabledByDefault": true},
		"Added":   {"ExeLocationDefault": existingExe(t, "tcnotestadded.exe"), "DisabledByDefault": true},
	})
	settings := defaultSettings()
	settings.DisabledPlatforms = []string{"Off"}
	settings.PlatformOrder = []string{"Ordered"}

	if !(&PlatformService{}).adoptNewPlatforms(&settings, raw, []string{"Added", "Off", "Ordered"}) {
		t.Fatal("settings without a known list were not upgraded")
	}
	if want := []string{"Added", "Off"}; !slices.Equal(settings.DisabledPlatforms, want) {
		t.Fatalf("disabled = %v, want %v (the user's own choices must stand)", settings.DisabledPlatforms, want)
	}
	if want := []string{"Added", "Off", "Ordered"}; !slices.Equal(settings.KnownPlatforms, want) {
		t.Fatalf("known = %v, want %v", settings.KnownPlatforms, want)
	}
}

func TestSeedDisabledPlatformsForFirstLaunch_recordsKnownPlatforms(t *testing.T) {
	setTestAppData(t)
	raw := catalogJSON(t, map[string]map[string]any{"Steam": {}, "Other": {}})
	settings := defaultSettings()
	(&PlatformService{}).seedDisabledPlatformsForFirstLaunch(&settings, raw, []string{"Other", "Steam"})
	if want := []string{"Other", "Steam"}; !slices.Equal(settings.KnownPlatforms, want) {
		t.Fatalf("known = %v, want %v", settings.KnownPlatforms, want)
	}
}
