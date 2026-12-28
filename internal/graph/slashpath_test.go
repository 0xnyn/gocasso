package graph

import "testing"

// The paths of Windows are ordinary texts here, so this runs on every system.
func TestSlashPath(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`C:\repo\live`: "C:/repo/live", `c:/repo\live`: "c:/repo/live", `\\server\share\live`: "//server/share/live",
		`/home/a\b`: `/home/a\b`, `live\x`: `live\x`, "C:": "C:", "git::https://h/r": "git::https://h/r", "": "",
	} {
		if got := SlashPath(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if got := NormPath(SlashPath(`C:\repo\live`) + "/../mod"); got != "C:/repo/mod" {
		t.Errorf("a module next to the folder: %s", got)
	}
}
