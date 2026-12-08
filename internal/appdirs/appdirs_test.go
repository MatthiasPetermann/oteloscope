package appdirs

import (
	"path/filepath"
	"testing"
)

func TestDataDir(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, c := range []struct {
		name, goos, home string
		env              map[string]string
		want             string
		fail             bool
	}{
		{"linux default", "linux", "/home/u", nil, "/home/u/.local/share/app", false},
		{"linux XDG", "linux", "/home/u", map[string]string{"XDG_DATA_HOME": "/data"}, "/data/app", false},
		{"linux relative XDG ignored", "linux", "/home/u", map[string]string{"XDG_DATA_HOME": "rel"}, "/home/u/.local/share/app", false},
		{"freebsd follows XDG", "freebsd", "/home/u", nil, "/home/u/.local/share/app", false},
		{"mac", "darwin", "/Users/u", nil, "/Users/u/Library/Application Support/app", false},
		{"windows LocalAppData", "windows", `C:\Users\u`, map[string]string{"LocalAppData": `C:\L`}, filepath.Join(`C:\L`, "app"), false},
		{"windows fallback", "windows", `C:\Users\u`, nil, filepath.Join(`C:\Users\u`, "AppData", "Local", "app"), false},
		{"no home", "linux", "", nil, "", true},
	} {
		got, err := dataDir(c.goos, env(c.env), c.home, "app")
		if (err != nil) != c.fail || got != filepath.FromSlash(c.want) && !c.fail && got != c.want {
			t.Errorf("%s: got %q, %v; want %q (fail=%v)", c.name, got, err, c.want, c.fail)
		}
	}
}
