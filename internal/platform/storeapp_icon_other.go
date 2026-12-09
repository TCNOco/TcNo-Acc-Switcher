//go:build !windows

package platform

// storeAppPackageRoot has nothing to find off Windows: Store apps only exist there.
func storeAppPackageRoot(string) (string, bool) {
	return "", false
}
