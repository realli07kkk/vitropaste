package ui

import (
	"embed"
	"net/http"

	"github.com/a-h/templ"
	"github.com/realli07kkk/vitropaste/internal/ui/pages"
)

//go:generate go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate

//go:embed assets/*.css assets/*.js
var files embed.FS

type Router struct{ mux *http.ServeMux }

func NewRouter() *Router {
	m := http.NewServeMux()
	m.Handle("GET /{$}", templ.Handler(pages.Demo(false)))
	m.Handle("GET /preview", templ.Handler(pages.Demo(true)))
	m.Handle("GET /fragments/preview", templ.Handler(pages.PreviewContent()))
	for _, name := range []string{"glass.css", "app.js", "htmx.min.js"} {
		path := "assets/" + name
		m.HandleFunc("GET /"+path, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, path) })
	}
	return &Router{m}
}
func (r *Router) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-src 'none'; form-action 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	r.mux.ServeHTTP(w, q)
}
