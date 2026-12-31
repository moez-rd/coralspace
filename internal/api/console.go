package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

func serveConsole(console fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		asset := strings.HasPrefix(name, "assets/")
		switch {
		case isFile(console, name):
		case asset:
			// A page from before an upgrade asks for files that are gone. HTML in their place would hide that.
			http.NotFound(w, r)
			return
		case isFile(console, "index.html"):
			// The console's pages are routes inside the browser, not files.
			name = "index.html"
		default:
			http.Error(w, "this build holds no console: run `just console build`, then build again",
				http.StatusNotFound)
			return
		}

		if asset {
			// The build puts a hash of the content in these names.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.ServeFileFS(w, r, console, name)
	}
}

func isFile(files fs.FS, name string) bool {
	info, err := fs.Stat(files, name)
	return err == nil && info.Mode().IsRegular()
}
