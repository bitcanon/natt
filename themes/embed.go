// Package themes provides the built-in theme files used to seed flash.
package themes

import "embed"

// Files contains the .txt and .theme palettes bundled with the executable.
//
//go:embed *.t*
var Files embed.FS
