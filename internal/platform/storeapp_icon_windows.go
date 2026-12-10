//go:build windows

package platform

import (
	"os"
	"sort"

	"golang.org/x/sys/windows/registry"
)

const storeAppRepositoryKey = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`

// storeAppPackageRoot finds the install folder of the current user's package
// in familyName. The package repository lists each installed package under its
// full name with a PackageRootFolder value. An update can leave a stale entry
// behind, so only a folder that still exists counts.
func storeAppPackageRoot(familyName string) (string, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, storeAppRepositoryKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return "", false
	}
	defer k.Close()
	names, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return "", false
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, name := range names {
		if !storeAppPackageMatchesFamily(name, familyName) {
			continue
		}
		pk, err := registry.OpenKey(k, name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		root, _, err := pk.GetStringValue("PackageRootFolder")
		pk.Close()
		if err != nil || root == "" {
			continue
		}
		if st, err := os.Stat(root); err == nil && st.IsDir() {
			return root, true
		}
	}
	return "", false
}
