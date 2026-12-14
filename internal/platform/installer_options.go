package platform

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
)

// installerOptionsFileName is written beside the exe by WriteInstallerOptions in
// build/windows/nsis/project.nsi.
const installerOptionsFileName = "installer-options.json"

// installerOptions holds only choices that differ from the app's defaults. A box
// left as it was reads as false and changes nothing.
type installerOptions struct {
	// ID is unique to one run of the installer.
	ID           string `json:"id"`
	DisableStats bool   `json:"disableStats"`
	OfflineMode  bool   `json:"offlineMode"`
}

// applyInstallerOptions applies the installer's options page to settings the
// first time this user launches the app after that install, and reports whether
// settings need saving.
//
// The file is left in place: it belongs to an elevated installer, so the app
// often cannot delete it, and other users of the machine have yet to apply it.
// A file that cannot be used is logged and ignored rather than blocking startup.
func applyInstallerOptions(exeDir string, settings *AppSettings) bool {
	data, err := os.ReadFile(filepath.Join(exeDir, installerOptionsFileName))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("installer options: %v", err)
		}
		return false
	}
	var options installerOptions
	if err := json.Unmarshal(data, &options); err != nil {
		log.Printf("installer options: %v", err)
		return false
	}
	// Without an ID there is no way to tell it has been applied, and it would
	// override the user on every launch.
	if options.ID == "" || options.ID == settings.InstallerOptionsID {
		return false
	}
	if options.DisableStats {
		settings.StatsEnabled = false
		settings.StatsShare = false
	}
	if options.OfflineMode {
		settings.OfflineMode = true
	}
	settings.InstallerOptionsID = options.ID
	return true
}
