//go:build !noicons

package assets

import "embed"

//go:embed icons/aws icons/azure icons/gcp icons/generic icons/onprem icons/terravision
var iconFiles embed.FS

// Icons returns the embedded files, with the icons in the directory icons.
// They are as assets/icons/manifest.json lists them.
func Icons() embed.FS { return iconFiles }

// HasIcons reports whether this build has icons.
func HasIcons() bool { return true }
