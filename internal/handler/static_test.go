package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

// embed配信では、トップページ(「/」)にもindex.htmlのETagが付き、If-None-Matchが合えば304を返すことを確かめる。
func TestStaticHandlerETag(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html": {Data: []byte("<!DOCTYPE html>")},
		"app.js":     {Data: []byte("console.log(1)")},
	}
	etags, err := StaticETags(fsys)
	if err != nil {
		t.Fatal(err)
	}
	h := staticHandler(fsys, etags)

	for _, tc := range []struct{ path, file string }{
		{"/", "index.html"},
		{"/app.js", "app.js"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", tc.path, rec.Code)
		}
		etag := rec.Header().Get("ETag")
		if etag == "" || etag != etags[tc.file] {
			t.Fatalf("%s: ETag %q, want %q", tc.path, etag, etags[tc.file])
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("%s: Cache-Control %q", tc.path, got)
		}

		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("If-None-Match", etag)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotModified {
			t.Fatalf("%s: If-None-Match status %d, want 304", tc.path, rec.Code)
		}
	}
}

// 画面のURLではindex.htmlをETag付きで返し、それ以外の無いパスでは404を返すことを確かめる。
func TestRouterScreenPaths(t *testing.T) {
	const index = "<!DOCTYPE html>"
	fsys := fstest.MapFS{"index.html": {Data: []byte(index)}}
	etags, err := StaticETags(fsys)
	if err != nil {
		t.Fatal(err)
	}
	h := NewRouter(fsys, etags, nil)

	for _, p := range []string{"/", "/items/new", "/items/1", "/items/1/edit", "/items/abc", "/items/index.html"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != index {
			t.Errorf("%s: status %d, body %q", p, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("ETag"); got != etags["index.html"] {
			t.Errorf("%s: ETag %q", p, got)
		}
	}
	for _, p := range []string{"/none", "/items", "/items/1/none", "/none.js"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", p, rec.Code)
		}
	}
}
