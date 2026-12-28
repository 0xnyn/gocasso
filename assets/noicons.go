//go:build noicons

package assets

import "embed"

// Icons returns an empty file system: this build has no icons.
func Icons() embed.FS { return embed.FS{} }

// HasIcons reports whether this build has icons.
func HasIcons() bool { return false }
