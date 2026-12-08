// Package appdirs finds the standard per-user directories of the platform.
package appdirs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// DataDir returns the directory for the application's persistent data, following the platform convention:
//
//	Linux, BSD  $XDG_DATA_HOME/app, or ~/.local/share/app
//	macOS       ~/Library/Application Support/app
//	Windows     %LocalAppData%\app
//
// The directory is not created.
func DataDir(app string) (string, error) {
	home, _ := os.UserHomeDir()
	return dataDir(runtime.GOOS, os.Getenv, home, app)
}

func dataDir(goos string, getenv func(string) string, home, app string) (string, error) {
	switch goos {
	case "windows":
		if d := getenv("LocalAppData"); d != "" {
			return filepath.Join(d, app), nil
		}
		if home != "" {
			return filepath.Join(home, "AppData", "Local", app), nil
		}
	case "darwin", "ios":
		if home != "" {
			return filepath.Join(home, "Library", "Application Support", app), nil
		}
	default:
		// the XDG Base Directory spec says relative paths in XDG_* variables must be ignored
		if d := getenv("XDG_DATA_HOME"); d != "" && filepath.IsAbs(d) {
			return filepath.Join(d, app), nil
		}
		if home != "" {
			return filepath.Join(home, ".local", "share", app), nil
		}
	}
	return "", errors.New("cannot determine the user data directory: no home directory")
}
