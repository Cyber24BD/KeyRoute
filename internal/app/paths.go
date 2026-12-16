package app

import (
	"os"
	"path/filepath"
	"runtime"
)

// Paths holds all filesystem locations KeyRoute uses at runtime.
type Paths struct {
	DataDir  string
	Database string
	LogDir   string
	LogFile  string
	Fallback string
}

// ResolvePaths determines the OS-appropriate data directory for KeyRoute.
// An explicit override wins; otherwise it follows platform conventions:
//   - Windows: %APPDATA%\KeyRoute
//   - Linux:   $XDG_DATA_HOME/keyroute or ~/.local/share/keyroute
//   - macOS:   ~/Library/Application Support/KeyRoute
func ResolvePaths(override string) (Paths, error) {
	base := override
	if base == "" {
		base = os.Getenv("KEYROUTE_DATA_DIR")
	}
	if base == "" {
		var err error
		base, err = defaultDataDir()
		if err != nil {
			return Paths{}, err
		}
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return Paths{}, err
	}
	p := Paths{
		DataDir:  abs,
		Database: filepath.Join(abs, "keyroute.db"),
		LogDir:   filepath.Join(abs, "logs"),
		LogFile:  filepath.Join(abs, "logs", "keyroute.log"),
		Fallback: filepath.Join(abs, "secrets.fallback"),
	}
	for _, dir := range []string{p.DataDir, p.LogDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Paths{}, err
		}
	}
	return p, nil
}

func defaultDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, "KeyRoute"), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "AppData", "Roaming", "KeyRoute"), nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", "KeyRoute"), nil
	default:
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return filepath.Join(xdg, "keyroute"), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "share", "keyroute"), nil
	}
}
