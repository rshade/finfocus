package webui

import (
	"embed"
	"io/fs"
	"net/http"

	zerologviewer "github.com/rshade/finfocus/packages/zerolog-viewer"
)

// staticAssets holds the embedded no-build SPA served by the web UI.
//
//go:embed static
var staticAssets embed.FS

// filesOnlyFS hides directories from [http.FileServerFS], which would list one
// or, for a directory holding index.html, serve that file in its place. A
// directory then gets the same plain 404 as a missing file.
type filesOnlyFS struct{ fs.FS }

func (f filesOnlyFS) Open(name string) (fs.File, error) {
	file, err := f.FS.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if info.IsDir() {
		_ = file.Close()
		return nil, fs.ErrNotExist
	}
	return file, nil
}

// staticHandler serves files from fsys and answers a directory or a missing
// file with the standard 404.
func staticHandler(fsys fs.FS) http.Handler {
	return http.FileServerFS(filesOnlyFS{fsys})
}

// staticFiles returns the embedded SPA assets rooted at the static directory,
// so "/static/app.js" maps to "app.js" after prefix stripping.
func staticFiles() fs.FS {
	sub, err := fs.Sub(staticAssets, "static")
	if err != nil {
		// The path is a compile-time constant inside the embedded FS; this
		// cannot fail.
		panic(err)
	}
	return sub
}

// viewerFiles returns the zerolog viewer's embedded sources rooted at src, so
// "/static/zerolog-viewer/index.js" maps to "index.js" after prefix stripping.
func viewerFiles() fs.FS {
	sub, err := fs.Sub(zerologviewer.FS, "src")
	if err != nil {
		panic(err)
	}
	return sub
}
