package extension

import "embed"

//go:embed *.js manifest.json icon*.png
var Files embed.FS
