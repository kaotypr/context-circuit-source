package cli

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// InstalledCLI is the binary of an installed version, or "" when it is not on
// this machine: in the store this process runs from, else in the installers'
// default one. The caller has checked the version's form.
func InstalledCLI(version, running string) string {
	store, _ := findStore(running)
	if store == "" {
		store = filepath.Join(defaultBinDir(runtime.GOOS), versionStore)
	}
	target := filepath.Join(store, version+"-"+runtime.GOOS+"-"+runtime.GOARCH, binaryName(runtime.GOOS))
	if info, err := os.Lstat(target); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return target
}

// HandOff runs another installed CLI with these arguments in place of this
// one. On Unix it does not return when it succeeds.
func HandOff(target string, args []string, running string, out, errOut io.Writer) (int, error) {
	return handOff(target, args, switchedEnv(running), out, errOut)
}

// HandedOff reports that this process was started by a hand-off.
func HandedOff() bool { return os.Getenv(switchedFrom) != "" }
