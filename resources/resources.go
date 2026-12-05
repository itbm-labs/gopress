package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var viewFiles embed.FS

//go:embed fallback
var fallbackFiles embed.FS

var Views, _ = fs.Sub(viewFiles, "views")
var ThemeFallbacks fs.FS = fallbackFiles
