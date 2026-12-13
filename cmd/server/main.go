package main

import (
	"io/fs"
	"log"
	"net/http"
	"os"

	"sorosoro-reminder/internal/config"
	"sorosoro-reminder/internal/handler"
	"sorosoro-reminder/internal/store"
	"sorosoro-reminder/web"
)

func main() {
	cfg := config.Load()

	var staticFS fs.FS
	var staticETags map[string]string // embed配信のときだけ作る。ディスク配信はLast-Modifiedに任せる
	if cfg.DevMode {
		staticFS = os.DirFS("web/static")
	} else {
		var err error
		staticFS, err = web.StaticFS()
		if err != nil {
			log.Fatalf("static files: %v", err)
		}
		staticETags, err = handler.StaticETags(staticFS)
		if err != nil {
			log.Fatalf("static etags: %v", err)
		}
	}

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()

	router := handler.NewRouter(staticFS, staticETags, st)

	log.Printf("listening on %s (dev mode: %v, data dir: %s)", cfg.Addr, cfg.DevMode, cfg.DataDir)
	if err := http.ListenAndServe(cfg.Addr, router); err != nil {
		log.Fatalf("server: %v", err)
	}
}
