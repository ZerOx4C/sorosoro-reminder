package handler

import (
	"io/fs"
	"net/http"

	"sorosoro-reminder/internal/store"
)

// NewRouter はルーティングを登録したhttp.Handlerを返す。
// 「/」はhttp.FileServerがindex.htmlを返すので、トップページ用のルートは登録しない。
func NewRouter(staticFS fs.FS, staticETags map[string]string, st *store.Store) http.Handler {
	mux := http.NewServeMux()

	items := &itemHandler{store: st}
	mux.HandleFunc("GET /api/items", items.list)
	mux.HandleFunc("POST /api/items", items.create)
	mux.HandleFunc("GET /api/items/{id}", items.get)
	mux.HandleFunc("PUT /api/items/{id}", items.update)
	mux.HandleFunc("GET /api/items/{id}/icon", items.icon)

	mux.Handle("GET /", staticHandler(staticFS, staticETags))

	return mux
}
