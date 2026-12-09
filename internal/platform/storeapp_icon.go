package platform

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Microsoft Store apps are launched through explorer.exe with a
// shell:AppsFolder\<PackageFamilyName>!<AppId> argument, so the launch exe's
// icon is Explorer's. The app's real icon is the logo its package manifest
// names, shipped as PNGs inside the package's install folder.

var storeAppsFolderArg = regexp.MustCompile(`(?i)shell:AppsFolder\\([^!\s"]+)!([^\s"]+)`)

// storeAppAUMID extracts the package family name and application ID from an
// ExeExtraArgs value that launches a Store app.
func storeAppAUMID(exeExtraArgs string) (familyName, appID string, ok bool) {
	m := storeAppsFolderArg.FindStringSubmatch(exeExtraArgs)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// storeAppFamilyParts splits a package family name ("Name_PublisherId") into
// the two parts a package full name ("Name_Version_Arch_ResourceId_PublisherId")
// starts and ends with.
func storeAppFamilyParts(familyName string) (name, publisherID string, ok bool) {
	i := strings.LastIndex(familyName, "_")
	if i <= 0 || i == len(familyName)-1 {
		return "", "", false
	}
	return familyName[:i], familyName[i+1:], true
}

// storeAppPackageMatchesFamily reports whether a package full name belongs to
// the given package family.
func storeAppPackageMatchesFamily(fullName, familyName string) bool {
	name, publisherID, ok := storeAppFamilyParts(familyName)
	if !ok {
		return false
	}
	low := strings.ToLower(fullName)
	return strings.HasPrefix(low, strings.ToLower(name)+"_") && strings.HasSuffix(low, "_"+strings.ToLower(publisherID))
}

type appxManifest struct {
	Properties struct {
		Logo string `xml:"Logo"`
	} `xml:"Properties"`
	Applications []struct {
		ID             string `xml:"Id,attr"`
		VisualElements []struct {
			Square44x44Logo   string `xml:"Square44x44Logo,attr"`
			Square150x150Logo string `xml:"Square150x150Logo,attr"`
		} `xml:"VisualElements"`
	} `xml:"Applications>Application"`
}

// storeAppManifestLogo returns the package-relative logo path the manifest
// gives for appID: its app-list logo first, then its tile, then the package
// logo.
func storeAppManifestLogo(manifest []byte, appID string) (string, bool) {
	var m appxManifest
	if err := xml.Unmarshal(manifest, &m); err != nil {
		return "", false
	}
	for _, app := range m.Applications {
		if !strings.EqualFold(app.ID, appID) {
			continue
		}
		for _, ve := range app.VisualElements {
			for _, logo := range []string{ve.Square44x44Logo, ve.Square150x150Logo} {
				if s := strings.TrimSpace(logo); s != "" {
					return s, true
				}
			}
		}
	}
	if s := strings.TrimSpace(m.Properties.Logo); s != "" {
		return s, true
	}
	return "", false
}

var storeLogoQualifier = regexp.MustCompile(`(?i)^\.(targetsize|scale)-(\d+)(_altform-(unplated|lightunplated))?(_.*)?$`)

// storeAppLogoFile picks the PNG to show for a manifest logo such as
// "Assets\AppList.png". Packages ship that name only as qualified variants
// ("AppList.targetsize-256_altform-unplated.png", "AppList.scale-200.png"),
// so the largest size wins, preferring the unplated form, which is drawn
// without the tile background.
func storeAppLogoFile(packageRoot, logoRel string) (string, bool) {
	logoRel = filepath.FromSlash(strings.ReplaceAll(logoRel, `\`, "/"))
	dir := filepath.Join(packageRoot, filepath.Dir(logoRel))
	ext := filepath.Ext(logoRel)
	stem := strings.TrimSuffix(filepath.Base(logoRel), ext)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	best, bestScore := "", -1
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.EqualFold(filepath.Ext(name), ext) {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if len(base) < len(stem) || !strings.EqualFold(base[:len(stem)], stem) {
			continue
		}
		rest := base[len(stem):]
		score := -1
		switch {
		case rest == "":
			score = 0
		default:
			q := storeLogoQualifier.FindStringSubmatch(rest)
			if q == nil || q[5] != "" {
				continue
			}
			size, _ := strconv.Atoi(q[2])
			if strings.EqualFold(q[1], "scale") {
				// scale-200 of a 44px logo is 88px; rank it against targetsizes.
				size = size * 44 / 100
			}
			score = size * 4
			switch strings.ToLower(q[4]) {
			case "unplated":
				score += 2
			case "lightunplated":
				score++
			}
		}
		if score > bestScore {
			best, bestScore = filepath.Join(dir, name), score
		}
	}
	return best, best != ""
}

// storeAppLogoForArgs resolves the icon PNG for a platform whose ExeExtraArgs
// launches a Store app, using packageRoot to find where its package lives.
func storeAppLogoForArgs(exeExtraArgs string, packageRoot func(familyName string) (string, bool)) (string, bool) {
	familyName, appID, ok := storeAppAUMID(exeExtraArgs)
	if !ok {
		return "", false
	}
	root, ok := packageRoot(familyName)
	if !ok {
		return "", false
	}
	manifest, err := os.ReadFile(filepath.Join(root, "AppxManifest.xml"))
	if err != nil {
		return "", false
	}
	logo, ok := storeAppManifestLogo(manifest, appID)
	if !ok {
		return "", false
	}
	return storeAppLogoFile(root, logo)
}
