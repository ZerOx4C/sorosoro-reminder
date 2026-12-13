package handler

import (
	"io/fs"
	"net/http"
)

// NewRouter はルーティングを登録したhttp.Handlerを返す。
// 「/」はhttp.FileServerがindex.htmlを返すので、トップページ用のルートは登録しない。
func NewRouter(staticFS fs.FS, staticETags map[string]string) http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /", staticHandler(staticFS, staticETags))

	return mux
}
