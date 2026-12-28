package tfexec

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The rules for Windows are functions of texts, so that these tests run on every
// system. What only Windows itself can show is tested there by the same package.

func TestWindowsPrograms(t *testing.T) {
	t.Parallel()
	for pathext, want := range map[string]string{
		"":                              "tofu.com tofu.exe tofu.bat tofu.cmd",
		".COM;.EXE;.BAT;.CMD;.VBS;.JS;": "tofu.com tofu.exe tofu.bat tofu.cmd",
		".CMD; .Exe":                    "tofu.cmd tofu.exe",
		".PY":                           "",
	} {
		if got := strings.Join(windowsPrograms("tofu", pathext), " "); got != want {
			t.Errorf("PATHEXT=%q: %q, want %q", pathext, got, want)
		}
	}
}

func TestLookIn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(path string) {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("shims/terraform.cmd")
	write("shims/readme.txt")
	write("real/terraform.exe")
	write("both/terraform.cmd")
	write("both/terraform.exe")
	if err := os.MkdirAll(filepath.Join(dir, "folder", "terraform.exe"), 0o750); err != nil {
		t.Fatal(err)
	}
	names := windowsPrograms("terraform", "")
	for path, want := range map[string]string{
		"shims real": "shims/terraform.cmd", "real shims": "real/terraform.exe", "both": "both/terraform.exe", "folder": "", "none": "", "": "",
	} {
		var dirs []string
		for _, d := range strings.Fields(path) {
			dirs = append(dirs, filepath.Join(dir, d))
		}
		if want != "" {
			want = filepath.Join(dir, want)
		}
		if got := lookIn(dirs, names, true); got != want {
			t.Errorf("%s: found %q, want %q", path, got, want)
		}
	}
	if got := lookIn([]string{".", "shims"}, []string{"terraform.cmd"}, true); got != "" {
		t.Errorf("a relative entry was searched: %s", got)
	}
}

func TestNamesOfVariables(t *testing.T) {
	t.Parallel()
	if foldOn("windows", "Path") != foldOn("windows", "PATH") || foldOn("linux", "Path") == foldOn("linux", "PATH") {
		t.Error("the case of a name counts on Unix only")
	}
	env := newEnvironment([]string{`=C:=C:\work`, `A=x=y`, "EMPTY="})
	if env.get("A") != "x=y" || !env.has("EMPTY") || env.get("=C:") != `C:\work` {
		t.Errorf("variables %q", env.list())
	}
}

func TestWithin(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		system, path, dir string
		want              bool
	}{
		{"windows", `C:\Repo\live`, `c:\repo`, true},
		{"windows", `C:\repo`, `C:\Repo`, true},
		{"windows", `C:\repo2`, `C:\repo`, false},
		{"windows", `D:\repo\x`, `C:\repo`, false},
		{"windows", `C:\x`, `C:\`, true},
		{"windows", `\\Server\share\x`, `\\server\share`, true},
		{"linux", "/Repo/live", "/repo", false},
		{"linux", "/repo/live", "/repo", true},
		{"linux", "/repo2", "/repo", false},
		{"linux", "/x", "/", true},
	} {
		if got := withinOn(c.system, c.path, c.dir); got != c.want {
			t.Errorf("%s: %s within %s: %v", c.system, c.path, c.dir, got)
		}
	}
}

// Two drives must not share a folder of the copy.
func TestDriveFolder(t *testing.T) {
	t.Parallel()
	var got []string
	for _, drive := range []string{"C:", "c:", "D:", `\\Server\share`, `\\?\E:`} {
		got = append(got, driveFolder(drive, "C:"))
	}
	if want := []string{"", "", "drive-d", "drive-server-share", "drive-e"}; !slices.Equal(got, want) {
		t.Errorf("folders %q, want %q", got, want)
	}
	if driveFolder("", "") != "" {
		t.Error("a system without drives has a folder for one")
	}
}
