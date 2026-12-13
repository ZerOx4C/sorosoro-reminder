package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"sorosoro-reminder/internal/store"
)

// pngData は http.DetectContentType が image/png と判定する最小限のバイト列。
var pngData = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

// newTestRouter は一時フォルダのDBを使うルーターを返す。
func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewRouter(fstest.MapFS{"index.html": {Data: []byte("<!DOCTYPE html>")}}, nil, st)
}

// formFile はmultipartで送るファイル1つ。
type formFile struct {
	name string
	data []byte
}

// newMultipartRequest は fields と file(nilなら付けない)をmultipart/form-dataにした POST /api/items を作る。
func newMultipartRequest(t *testing.T, fields map[string]string, file *formFile) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if file != nil {
		fw, err := mw.CreateFormFile("icon", file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(file.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/items", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// アイコンあり・なしで登録でき、一覧に登録順で出て、アイコンを取得できることを確かめる。
func TestCreateAndListItems(t *testing.T) {
	h := newTestRouter(t)

	// 1件も無いときは空の配列を返す。
	rec := serve(h, httptest.NewRequest(http.MethodGet, "/api/items", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty list: status %d, body %q", rec.Code, rec.Body.String())
	}

	rec = serve(h, newMultipartRequest(t,
		map[string]string{"title": "  エアコンのフィルター ", "interval_days": "30"},
		&formFile{"icon.png", pngData}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with icon: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created itemResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Title != "エアコンのフィルター" || created.IntervalDays != 30 || created.IconURL == nil || created.CreatedAt == "" {
		t.Fatalf("created = %+v", created)
	}

	rec = serve(h, newMultipartRequest(t,
		map[string]string{"title": "浄水器のカートリッジ", "interval_days": "90"}, nil))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create without icon: status %d, body %s", rec.Code, rec.Body.String())
	}

	rec = serve(h, httptest.NewRequest(http.MethodGet, "/api/items", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: status %d", rec.Code)
	}
	var list []itemResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("len(list) = %d, want 2", len(list))
	}
	if list[0].Title != "エアコンのフィルター" || list[0].IconURL == nil || *list[0].IconURL != *created.IconURL {
		t.Fatalf("list[0] = %+v", list[0])
	}
	if list[1].Title != "浄水器のカートリッジ" || list[1].IntervalDays != 90 || list[1].IconURL != nil {
		t.Fatalf("list[1] = %+v", list[1])
	}

	// アイコンを取得でき、ETagが合えば304を返す。
	rec = serve(h, httptest.NewRequest(http.MethodGet, *list[0].IconURL, nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pngData) {
		t.Fatalf("icon: status %d, body %q", rec.Code, rec.Body.Bytes())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("icon Content-Type %q", got)
	}
	req := httptest.NewRequest(http.MethodGet, *list[0].IconURL, nil)
	req.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	if rec := serve(h, req); rec.Code != http.StatusNotModified {
		t.Fatalf("icon If-None-Match: status %d, want 304", rec.Code)
	}

	// アイコンの無い項目・無い項目・数でないidは404。
	for _, p := range []string{
		"/api/items/" + strconv.FormatInt(list[1].ID, 10) + "/icon",
		"/api/items/9999/icon",
		"/api/items/abc/icon",
	} {
		if rec := serve(h, httptest.NewRequest(http.MethodGet, p, nil)); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", p, rec.Code)
		}
	}
}

// 入力が不正なときは4xxを返し、何も登録しないことを確かめる。
func TestCreateItemValidation(t *testing.T) {
	h := newTestRouter(t)
	valid := map[string]string{"title": "フィルター", "interval_days": "30"}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for kk, vv := range valid {
			m[kk] = vv
		}
		m[k] = v
		return m
	}
	without := func(k string) map[string]string {
		m := with(k, "")
		delete(m, k)
		return m
	}

	cases := []struct {
		name   string
		req    *http.Request
		status int
	}{
		{"タイトルなし", newMultipartRequest(t, without("title"), nil), http.StatusBadRequest},
		{"タイトルが空白だけ", newMultipartRequest(t, with("title", "  \t"), nil), http.StatusBadRequest},
		{"タイトルが長すぎる", newMultipartRequest(t, with("title", strings.Repeat("あ", maxTitleLength+1)), nil), http.StatusBadRequest},
		{"周期なし", newMultipartRequest(t, without("interval_days"), nil), http.StatusBadRequest},
		{"周期が0", newMultipartRequest(t, with("interval_days", "0"), nil), http.StatusBadRequest},
		{"周期が負", newMultipartRequest(t, with("interval_days", "-1"), nil), http.StatusBadRequest},
		{"周期が小数", newMultipartRequest(t, with("interval_days", "1.5"), nil), http.StatusBadRequest},
		{"周期が数でない", newMultipartRequest(t, with("interval_days", "abc"), nil), http.StatusBadRequest},
		{"周期が大きすぎる", newMultipartRequest(t, with("interval_days", "36501"), nil), http.StatusBadRequest},
		{"アイコンが画像でない", newMultipartRequest(t, valid, &formFile{"a.txt", []byte("hello")}), http.StatusBadRequest},
		{"アイコンがSVG", newMultipartRequest(t, valid, &formFile{"a.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)}), http.StatusBadRequest},
		{"アイコンが空", newMultipartRequest(t, valid, &formFile{"a.png", nil}), http.StatusBadRequest},
		{"アイコンが上限を少し超える", newMultipartRequest(t, valid, &formFile{"a.png", append(append([]byte{}, pngData...), make([]byte, maxIconSize)...)}), http.StatusRequestEntityTooLarge},
		{"リクエストが上限を大きく超える", newMultipartRequest(t, valid, &formFile{"a.png", append(append([]byte{}, pngData...), make([]byte, 2*maxIconSize)...)}), http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(h, tc.req)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d (body %s)", rec.Code, tc.status, rec.Body.String())
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] == "" {
				t.Fatalf("error body %q", rec.Body.String())
			}
		})
	}

	t.Run("multipartでない", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/items", strings.NewReader(`{"title":"a","interval_days":1}`))
		req.Header.Set("Content-Type", "application/json")
		if rec := serve(h, req); rec.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400", rec.Code)
		}
	})

	// 上限ちょうどのアイコンは受け付ける。
	t.Run("アイコンが上限ちょうど", func(t *testing.T) {
		data := append(append([]byte{}, pngData...), make([]byte, maxIconSize-len(pngData))...)
		if rec := serve(h, newMultipartRequest(t, valid, &formFile{"a.png", data})); rec.Code != http.StatusCreated {
			t.Fatalf("status %d, want 201 (body %s)", rec.Code, rec.Body.String())
		}
	})

	rec := serve(h, httptest.NewRequest(http.MethodGet, "/api/items", nil))
	var list []itemResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("len(list) = %d, want 1 (only the valid upload)", len(list))
	}
}
