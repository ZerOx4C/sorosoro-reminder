package handler

import (
	"io/fs"
	"net/http"
	"time"

	"sorosoro-reminder/internal/store"
)

// NewRouter はルーティングを登録したhttp.Handlerを返す。
// 「/」はhttp.FileServerがindex.htmlを返すので、トップページ用のルートは登録しない。
func NewRouter(staticFS fs.FS, staticETags map[string]string, st *store.Store) http.Handler {
	return newRouter(staticFS, staticETags, st, time.Now)
}

// newRouter は NewRouter の、今の時刻の決め方を選べる版。テストで時刻を固定するために分ける。
func newRouter(staticFS fs.FS, staticETags map[string]string, st *store.Store, now func() time.Time) http.Handler {
	mux := http.NewServeMux()

	items := &itemHandler{store: st, now: now}
	mux.HandleFunc("GET /api/items", items.list)
	mux.HandleFunc("POST /api/items", items.create)
	mux.HandleFunc("GET /api/items/{id}", items.get)
	mux.HandleFunc("PUT /api/items/{id}", items.update)
	mux.HandleFunc("DELETE /api/items/{id}", items.delete)
	mux.HandleFunc("GET /api/items/{id}/icon", items.icon)
	mux.HandleFunc("POST /api/items/{id}/completions", items.addCompletion)
	mux.HandleFunc("DELETE /api/items/{id}/completions/{completionID}", items.deleteCompletion)

	static := staticHandler(staticFS, staticETags)
	mux.Handle("GET /", static)
	// 登録(/items/new)・詳細・編集の画面のURL。どの画面を出すかと、項目の有無はapp.jsが決める。
	mux.Handle("GET /items/{id}", indexHandler(static))
	mux.Handle("GET /items/{id}/edit", indexHandler(static))

	return mux
}
