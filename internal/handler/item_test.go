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
	"time"

	"sorosoro-reminder/internal/store"
)

// pngData は http.DetectContentType が image/png と判定する最小限のバイト列。
var pngData = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

// newTestRouter は一時フォルダのDBを使うルーターを返す。
func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	return newTestRouterAt(t, time.Now)
}

// newTestRouterAt は newTestRouter の、今の時刻を選べる版。
func newTestRouterAt(t *testing.T, now func() time.Time) http.Handler {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return newRouter(fstest.MapFS{"index.html": {Data: []byte("<!DOCTYPE html>")}}, nil, st, now)
}

// formFile はmultipartで送るファイル1つ。
type formFile struct {
	name string
	data []byte
}

// newMultipartRequest は fields と file(nilなら付けない)をmultipart/form-dataにした POST /api/items を作る。
func newMultipartRequest(t *testing.T, fields map[string]string, file *formFile) *http.Request {
	t.Helper()
	return newMultipartRequestTo(t, http.MethodPost, "/api/items", fields, file)
}

// newMultipartRequestTo は newMultipartRequest の、メソッドとパスを選べる版。
func newMultipartRequestTo(t *testing.T, method, path string, fields map[string]string, file *formFile) *http.Request {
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
	req := httptest.NewRequest(method, path, &body)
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
		{"説明が長すぎる", newMultipartRequest(t, with("description", strings.Repeat("あ", maxDescriptionLength+1)), nil), http.StatusBadRequest},
		{"説明の文字が不正", newMultipartRequest(t, with("description", "a\xffb"), nil), http.StatusBadRequest},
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

// decodeItem は応答のステータスを確かめ、項目のJSONを読む。
func decodeItem(t *testing.T, rec *httptest.ResponseRecorder, status int) itemResponse {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	var it itemResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &it); err != nil {
		t.Fatal(err)
	}
	return it
}

// 説明付きで登録した項目を取得・更新でき、アイコンを送らない更新では今のアイコンが残ることを確かめる。
func TestGetAndUpdateItem(t *testing.T) {
	h := newTestRouter(t)
	created := decodeItem(t, serve(h, newMultipartRequest(t,
		map[string]string{"title": "フィルター", "description": " 型番: A-1\r\n2枚入り\r\n", "interval_days": "30"},
		&formFile{"icon.png", pngData})), http.StatusCreated)
	if created.Description != "型番: A-1\n2枚入り" {
		t.Fatalf("created.Description = %q", created.Description)
	}
	other := decodeItem(t, serve(h, newMultipartRequest(t,
		map[string]string{"title": "浄水器", "interval_days": "90"}, nil)), http.StatusCreated)

	path := "/api/items/" + strconv.FormatInt(created.ID, 10)
	get := func(p string) itemResponse {
		t.Helper()
		return decodeItem(t, serve(h, httptest.NewRequest(http.MethodGet, p, nil)), http.StatusOK)
	}
	same := func(a, b itemResponse) bool {
		return a.ID == b.ID && a.Title == b.Title && a.Description == b.Description &&
			a.IntervalDays == b.IntervalDays && a.CreatedAt == b.CreatedAt && (a.IconURL == nil) == (b.IconURL == nil)
	}
	wantIcon := func(data []byte, contentType string) {
		t.Helper()
		rec := serve(h, httptest.NewRequest(http.MethodGet, path+"/icon", nil))
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) || rec.Header().Get("Content-Type") != contentType {
			t.Fatalf("icon: status %d, type %q, body %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes())
		}
	}
	if got := get(path); !same(got, created) {
		t.Fatalf("get = %+v, want %+v", got, created)
	}

	// アイコンを送らない更新。
	updated := decodeItem(t, serve(h, newMultipartRequestTo(t, http.MethodPut, path,
		map[string]string{"title": "新しいフィルター", "description": "洗って使う", "interval_days": "60"}, nil)), http.StatusOK)
	want := created
	want.Title, want.Description, want.IntervalDays = "新しいフィルター", "洗って使う", 60
	if !same(updated, want) || !same(get(path), want) {
		t.Fatalf("updated = %+v, want %+v", updated, want)
	}
	wantIcon(pngData, "image/png")

	// アイコンを差し替える更新。説明を送らなければ空になる。
	gif := []byte("GIF89a-dummy")
	updated = decodeItem(t, serve(h, newMultipartRequestTo(t, http.MethodPut, path,
		map[string]string{"title": "新しいフィルター", "interval_days": "60"}, &formFile{"a.gif", gif})), http.StatusOK)
	if updated.Description != "" {
		t.Fatalf("updated.Description = %q, want empty", updated.Description)
	}
	wantIcon(gif, "image/gif")

	// 入力が不正な更新は400で、項目は変わらない。
	rec := serve(h, newMultipartRequestTo(t, http.MethodPut, path,
		map[string]string{"title": "", "interval_days": "1"}, nil))
	if rec.Code != http.StatusBadRequest || !same(get(path), updated) {
		t.Fatalf("invalid update: status %d, item %+v", rec.Code, get(path))
	}

	// アイコンの無い項目にも足せる。ここまでの更新は、ほかの項目を変えていない。
	otherPath := "/api/items/" + strconv.FormatInt(other.ID, 10)
	if got := get(otherPath); !same(got, other) {
		t.Fatalf("other = %+v, want %+v", got, other)
	}
	if got := decodeItem(t, serve(h, newMultipartRequestTo(t, http.MethodPut, otherPath,
		map[string]string{"title": "浄水器", "interval_days": "90"}, &formFile{"a.png", pngData})), http.StatusOK); got.IconURL == nil {
		t.Fatal("icon_url is null after adding icon")
	}

	// 無い項目と、数でないidは404。
	for _, p := range []string{"/api/items/9999", "/api/items/abc", "/api/items/0"} {
		for _, req := range []*http.Request{
			httptest.NewRequest(http.MethodGet, p, nil),
			newMultipartRequestTo(t, http.MethodPut, p, map[string]string{"title": "a", "interval_days": "1"}, &formFile{"a.png", pngData}),
		} {
			if rec := serve(h, req); rec.Code != http.StatusNotFound {
				t.Fatalf("%s %s: status %d, want 404", req.Method, p, rec.Code)
			}
		}
	}
}

// 上限ちょうどの説明とアイコンを同時に送っても、リクエスト全体の上限に収まることを確かめる。
// 改行はCRLFで送られても1文字と数える。
func TestCreateItemAtLimits(t *testing.T) {
	h := newTestRouter(t)
	half := strings.Repeat("😀", maxDescriptionLength/2-1)
	icon := append(append([]byte{}, pngData...), make([]byte, maxIconSize-len(pngData))...)
	got := decodeItem(t, serve(h, newMultipartRequest(t, map[string]string{
		"title":         strings.Repeat("😀", maxTitleLength),
		"description":   half + "\r\n\r\n" + half,
		"interval_days": "36500",
	}, &formFile{"a.png", icon})), http.StatusCreated)
	if got.Description != half+"\n\n"+half {
		t.Fatalf("description length = %d", len(got.Description))
	}
}

// 実施を日本時間の今日の日付で記録して取り消せること、「N日前」の日数も日本時間の日付で数えることを確かめる。
func TestCompletionAPI(t *testing.T) {
	now := time.Date(2026, 3, 1, 15, 30, 0, 0, time.UTC) // 日本時間の3月2日0時30分
	h := newTestRouterAt(t, func() time.Time { return now })
	created := decodeItem(t, serve(h, newMultipartRequest(t,
		map[string]string{"title": "フィルター", "interval_days": "30"}, nil)), http.StatusCreated)
	path := "/api/items/" + strconv.FormatInt(created.ID, 10)

	// wantLast は前回実施日と日数を確かめる。dateが空なら、どちらもnullであることを確かめる。
	wantLast := func(it itemResponse, date string, days int) {
		t.Helper()
		if date == "" {
			if it.LastDoneOn != nil || it.DaysSinceDone != nil {
				t.Fatalf("item = %+v, want no last done", it)
			}
			return
		}
		if it.LastDoneOn == nil || *it.LastDoneOn != date || it.DaysSinceDone == nil || *it.DaysSinceDone != days {
			t.Fatalf("item = %+v, want last done %s (%d days)", it, date, days)
		}
	}
	record := func() completionResponse {
		t.Helper()
		rec := serve(h, httptest.NewRequest(http.MethodPost, path+"/completions", nil))
		if rec.Code != http.StatusCreated {
			t.Fatalf("record: status %d, body %s", rec.Code, rec.Body.String())
		}
		var c completionResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	undo := func(id int64) *httptest.ResponseRecorder {
		return serve(h, httptest.NewRequest(http.MethodDelete, path+"/completions/"+strconv.FormatInt(id, 10), nil))
	}
	get := func() itemResponse {
		t.Helper()
		return decodeItem(t, serve(h, httptest.NewRequest(http.MethodGet, path, nil)), http.StatusOK)
	}

	wantLast(created, "", 0)
	first := record()
	wantLast(first.Item, "2026-03-02", 0)

	now = time.Date(2026, 3, 2, 14, 59, 0, 0, time.UTC) // 日本時間の3月2日23時59分
	wantLast(get(), "2026-03-02", 0)
	now = time.Date(2026, 3, 2, 15, 0, 0, 0, time.UTC) // 日本時間の3月3日0時
	wantLast(get(), "2026-03-02", 1)

	second, third := record(), record()
	wantLast(third.Item, "2026-03-03", 0)
	// 同じ日の以前の記録と、前の日の記録は、取り消しても残る。
	wantLast(decodeItem(t, undo(third.ID), http.StatusOK), "2026-03-03", 0)
	wantLast(decodeItem(t, undo(second.ID), http.StatusOK), "2026-03-02", 1)
	if rec := undo(second.ID); rec.Code != http.StatusNotFound {
		t.Fatalf("undo twice: status %d, want 404", rec.Code)
	}
	wantLast(decodeItem(t, undo(first.ID), http.StatusOK), "", 0)

	// 無い項目と、数でないidは404。
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/api/items/9999/completions", nil),
		httptest.NewRequest(http.MethodPost, "/api/items/abc/completions", nil),
		httptest.NewRequest(http.MethodDelete, path+"/completions/abc", nil),
	} {
		if rec := serve(h, req); rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s: status %d, want 404", req.Method, req.URL.Path, rec.Code)
		}
	}
}
