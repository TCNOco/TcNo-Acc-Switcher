package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreAppAUMID(t *testing.T) {
	for _, tc := range []struct {
		args, family, app string
		ok                bool
	}{
		{`shell:AppsFolder\5319275A.WhatsAppDesktop_cv1g1gvanyjgm!App`, "5319275A.WhatsAppDesktop_cv1g1gvanyjgm", "App", true},
		{`SHELL:appsfolder\SpotifyAB.SpotifyMusic_zpdnekdrzrea0!Spotify`, "SpotifyAB.SpotifyMusic_zpdnekdrzrea0", "Spotify", true},
		{`--processStart Discord.exe`, "", "", false},
		{``, "", "", false},
	} {
		family, app, ok := storeAppAUMID(tc.args)
		if family != tc.family || app != tc.app || ok != tc.ok {
			t.Errorf("storeAppAUMID(%q) = %q, %q, %v; want %q, %q, %v", tc.args, family, app, ok, tc.family, tc.app, tc.ok)
		}
	}
}

func TestStoreAppPackageMatchesFamily(t *testing.T) {
	const family = "5319275A.WhatsAppDesktop_cv1g1gvanyjgm"
	for name, want := range map[string]bool{
		"5319275A.WhatsAppDesktop_2.2647.101.0_x64__cv1g1gvanyjgm":     true,
		"5319275a.whatsappdesktop_2.2647.101.0_x64__CV1G1GVANYJGM":     true,
		"5319275A.WhatsAppDesktopBeta_2.2647.101.0_x64__cv1g1gvanyjgm": false,
		"5319275A.WhatsAppDesktop_2.2647.101.0_x64__otherpublisher":    false,
	} {
		if got := storeAppPackageMatchesFamily(name, family); got != want {
			t.Errorf("storeAppPackageMatchesFamily(%q) = %v, want %v", name, got, want)
		}
	}
}

const testAppxManifest = `<?xml version="1.0" encoding="utf-8"?>
<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10">
  <Properties><Logo>Assets\StoreLogo.png</Logo></Properties>
  <Applications>
    <Application Id="Other" Executable="Other.exe">
      <uap:VisualElements Square44x44Logo="Assets\Other.png" Square150x150Logo="Assets\OtherTile.png"/>
    </Application>
    <Application Id="App" Executable="WhatsApp.Root.exe">
      <uap:VisualElements DisplayName="WhatsApp" Square150x150Logo="Assets\MedTile.png" Square44x44Logo="Assets\AppList.png"/>
    </Application>
  </Applications>
</Package>`

func TestStoreAppManifestLogo(t *testing.T) {
	if got, ok := storeAppManifestLogo([]byte(testAppxManifest), "app"); !ok || got != `Assets\AppList.png` {
		t.Errorf("logo for App = %q, %v", got, ok)
	}
	if got, ok := storeAppManifestLogo([]byte(testAppxManifest), "Missing"); !ok || got != `Assets\StoreLogo.png` {
		t.Errorf("logo for missing app = %q, %v; want package logo", got, ok)
	}
	if _, ok := storeAppManifestLogo([]byte("not xml"), "App"); ok {
		t.Error("garbage manifest produced a logo")
	}
}

func writeStoreAssets(t *testing.T, root string, names ...string) {
	t.Helper()
	dir := filepath.Join(root, "Assets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStoreAppLogoFilePrefersLargestUnplated(t *testing.T) {
	root := t.TempDir()
	writeStoreAssets(t, root,
		"AppList.scale-200.png",
		"AppList.scale-200_altform-colorful_theme-light.png",
		"AppList.targetsize-16_altform-unplated.png",
		"AppList.targetsize-256.png",
		"AppList.targetsize-256_altform-lightunplated.png",
		"AppList.targetsize-256_altform-unplated.png",
		"AppList.targetsize-256_contrast-black.png",
		"AppListOther.targetsize-512.png",
		"MedTile.scale-400.png",
	)
	got, ok := storeAppLogoFile(root, `Assets\AppList.png`)
	if want := filepath.Join(root, "Assets", "AppList.targetsize-256_altform-unplated.png"); !ok || got != want {
		t.Errorf("logo = %q, %v; want %q", got, ok, want)
	}
}

func TestStoreAppLogoFileFallsBackToScaleAndPlainName(t *testing.T) {
	root := t.TempDir()
	writeStoreAssets(t, root, "Logo.scale-100.png", "Logo.scale-400.png")
	if got, ok := storeAppLogoFile(root, `Assets\Logo.png`); !ok || filepath.Base(got) != "Logo.scale-400.png" {
		t.Errorf("logo = %q, %v; want the scale-400 file", got, ok)
	}

	plain := t.TempDir()
	writeStoreAssets(t, plain, "Logo.png")
	if got, ok := storeAppLogoFile(plain, `Assets\Logo.png`); !ok || filepath.Base(got) != "Logo.png" {
		t.Errorf("logo = %q, %v; want the unqualified file", got, ok)
	}

	if _, ok := storeAppLogoFile(t.TempDir(), `Assets\Logo.png`); ok {
		t.Error("found a logo in a package without assets")
	}
}

func TestStoreAppLogoForArgs(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "AppxManifest.xml"), []byte(testAppxManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	writeStoreAssets(t, root, "AppList.targetsize-48.png", "AppList.targetsize-256_altform-unplated.png")
	lookup := func(family string) (string, bool) {
		return root, family == "5319275A.WhatsAppDesktop_cv1g1gvanyjgm"
	}

	got, ok := storeAppLogoForArgs(`shell:AppsFolder\5319275A.WhatsAppDesktop_cv1g1gvanyjgm!App`, lookup)
	if want := filepath.Join(root, "Assets", "AppList.targetsize-256_altform-unplated.png"); !ok || got != want {
		t.Errorf("logo = %q, %v; want %q", got, ok, want)
	}
	if _, ok := storeAppLogoForArgs(`shell:AppsFolder\Not.Installed_abc!App`, lookup); ok {
		t.Error("found a logo for a package that is not installed")
	}
	if _, ok := storeAppLogoForArgs(`--processStart Discord.exe`, lookup); ok {
		t.Error("found a Store logo for a normal exe")
	}
}
