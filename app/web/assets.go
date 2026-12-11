package webassets

import (
	"embed"
	"io/fs"
)

//go:embed dist/server dist/client
var builtAssets embed.FS

var Server = bundled("dist/server")
var Client = bundled("dist/client")

func bundled(path string) fs.FS {
	assets, err := fs.Sub(builtAssets, path)
	if err != nil {
		panic(err)
	}
	return assets
}
