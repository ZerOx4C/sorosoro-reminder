package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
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
	values := url.Values{}
	for k, v := range fields {
		values.Set(k, v)
	}
	return newMultipartRequestValues(t, method, path, values, file)
}

// newMultipartRequestValues は newMultipartRequestTo の、同じ名前のフィールドを繰り返せる版。
func newMultipartRequestValues(t *testing.T, method, path string, fields url.Values, file *formFile) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, vs := range fields {
		for _, v := range vs {
			if err := mw.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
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
		{"希望の曜日が範囲の外", newMultipartRequest(t, with("preferred_weekdays", "7"), nil), http.StatusBadRequest},
		{"希望の曜日が負", newMultipartRequest(t, with("preferred_weekdays", "-1"), nil), http.StatusBadRequest},
		{"希望の曜日が数でない", newMultipartRequest(t, with("preferred_weekdays", "mon"), nil), http.StatusBadRequest},
		{"希望の曜日が空", newMultipartRequest(t, with("preferred_weekdays", ""), nil), http.StatusBadRequest},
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

// 希望の曜日を複数選んで登録でき、更新で置き換わり、送らなければ選択なしになることと、推奨実施日が内容に合わせて変わることを確かめる。
func TestPreferredWeekdays(t *testing.T) {
	now := time.Now()
	h := newTestRouterAt(t, func() time.Time { return now })
	form := func(days ...string) url.Values {
		return url.Values{"title": {"フィルター"}, "interval_days": {"10"}, "preferred_weekdays": days}
	}
	want := func(it itemResponse, recommendedOn string, days ...time.Weekday) {
		t.Helper()
		if !slices.Equal(it.PreferredWeekdays, days) || it.RecommendedOn != recommendedOn {
			t.Fatalf("item = %+v, want weekdays %v, recommended %s", it, days, recommendedOn)
		}
	}

	created := decodeItem(t, serve(h, newMultipartRequestValues(t, http.MethodPost, "/api/items", form("6", "0", "6"), nil)), http.StatusCreated)
	want(created, created.RecommendedOn, time.Sunday, time.Saturday)
	path := "/api/items/" + strconv.FormatInt(created.ID, 10)

	// 登録日は実際の時計で決まるので、決まった日付で確かめられるように、それより後の2100年3月1日(月曜)に実施した記録を足す。
	now = time.Date(2100, 3, 1, 0, 0, 0, 0, time.UTC)
	rec := serve(h, httptest.NewRequest(http.MethodPost, path+"/completions", nil))
	var c completionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("record: status %d, err %v", rec.Code, err)
	}
	want(c.Item, "2100-03-07", time.Sunday, time.Saturday) // 予定日は3月11日(木曜)

	update := func(days ...string) itemResponse {
		t.Helper()
		return decodeItem(t, serve(h, newMultipartRequestValues(t, http.MethodPut, path, form(days...), nil)), http.StatusOK)
	}
	want(update("2", "3"), "2100-03-10", time.Tuesday, time.Wednesday)
	if rec := serve(h, newMultipartRequestValues(t, http.MethodPut, path, form("1", "7"), nil)); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid weekday: status %d, want 400", rec.Code)
	}
	want(decodeItem(t, serve(h, httptest.NewRequest(http.MethodGet, path, nil)), http.StatusOK), "2100-03-10", time.Tuesday, time.Wednesday)

	// 取り消すと未実施に戻り、推奨実施日は、とうに過ぎていても登録日から数えた日になる。
	update("0", "6")
	want(decodeItem(t, serve(h, httptest.NewRequest(http.MethodDelete, path+"/completions/"+strconv.FormatInt(c.ID, 10), nil)), http.StatusOK),
		created.RecommendedOn, time.Sunday, time.Saturday)

	// 送らなければ選択なしになり、JSONではnullではなく空の配列になる。
	createdAt, err := time.Parse(time.RFC3339, created.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	due := store.DateOf(createdAt).AddDate(0, 0, 10).Format(time.DateOnly)
	want(update(), due)
	rec = serve(h, httptest.NewRequest(http.MethodGet, "/api/items", nil))
	if !strings.Contains(rec.Body.String(), `"preferred_weekdays":[]`) || !strings.Contains(rec.Body.String(), `"recommended_on":"`+due+`"`) {
		t.Fatalf("list body %s", rec.Body.String())
	}
}

// 項目を消すと取得できなくなること、無いidは404、不正なidは400になることを確かめる。
func TestDeleteItemAPI(t *testing.T) {
	h := newTestRouter(t)
	created := decodeItem(t, serve(h, newMultipartRequest(t,
		map[string]string{"title": "フィルター", "interval_days": "30"}, &formFile{"a.png", pngData})), http.StatusCreated)
	path := "/api/items/" + strconv.FormatInt(created.ID, 10)
	if rec := serve(h, httptest.NewRequest(http.MethodPost, path+"/completions", nil)); rec.Code != http.StatusCreated {
		t.Fatalf("record: status %d, body %s", rec.Code, rec.Body.String())
	}

	rec := serve(h, httptest.NewRequest(http.MethodDelete, path, nil))
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("delete: status %d, body %q, want 204 with no body", rec.Code, rec.Body.String())
	}

	for _, v := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, path, http.StatusNotFound},
		{http.MethodGet, path + "/icon", http.StatusNotFound},
		{http.MethodDelete, path, http.StatusNotFound},
		{http.MethodDelete, "/api/items/9999", http.StatusNotFound},
		{http.MethodDelete, "/api/items/abc", http.StatusBadRequest},
		{http.MethodDelete, "/api/items/0", http.StatusBadRequest},
		{http.MethodDelete, "/api/items/-1", http.StatusBadRequest},
		{http.MethodDelete, "/api/items/9223372036854775808", http.StatusBadRequest},
	} {
		if rec := serve(h, httptest.NewRequest(v.method, v.path, nil)); rec.Code != v.status {
			t.Errorf("%s %s: status %d, want %d", v.method, v.path, rec.Code, v.status)
		}
	}
}

// 更新で last_done_on を送ると前回実施日が変わり、不正な値は400で何も変えないことを確かめる。
func TestUpdateLastDoneOn(t *testing.T) {
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC) // 日本時間では12月10日の0時
	h := newTestRouterAt(t, func() time.Time { return now })

	created := decodeItem(t, serve(h, newMultipartRequest(t,
		map[string]string{"title": "フィルター", "interval_days": "30"}, nil)), http.StatusCreated)
	path := "/api/items/" + strconv.FormatInt(created.ID, 10)
	put := func(title, lastDoneOn string) *httptest.ResponseRecorder {
		fields := map[string]string{"title": title, "interval_days": "30", "last_done_on": lastDoneOn}
		return serve(h, newMultipartRequestTo(t, http.MethodPut, path, fields, nil))
	}
	check := func(it itemResponse, date string, days int, recommended string) {
		t.Helper()
		if it.LastDoneOn == nil || *it.LastDoneOn != date || *it.DaysSinceDone != days || it.RecommendedOn != recommended {
			body, _ := json.Marshal(it)
			t.Fatalf("item = %s, want last_done_on %s", body, date)
		}
	}

	// 一度もやっていない項目は、空なら変えず、日付を送れば記録ができる。
	if it := decodeItem(t, put("フィルター", ""), http.StatusOK); it.LastDoneOn != nil {
		t.Fatalf("last_done_on = %v, want nil", *it.LastDoneOn)
	}
	check(decodeItem(t, put("フィルター", "2026-12-01"), http.StatusOK), "2026-12-01", 9, "2026-12-31")
	// 日本時間の今日は指定でき、空を送っても変わらない。
	check(decodeItem(t, put("フィルター", "2026-12-10"), http.StatusOK), "2026-12-10", 0, "2027-01-09")
	check(decodeItem(t, put("フィルター", ""), http.StatusOK), "2026-12-10", 0, "2027-01-09")

	// 推奨実施日までの日数は、当日が0で、過ぎると負の数になる。
	for _, v := range []struct {
		now  time.Time
		want int
	}{
		{time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC), 30},
		{time.Date(2027, 1, 9, 14, 59, 0, 0, time.UTC), 0},
		{time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC), -1},
	} {
		now = v.now
		it := decodeItem(t, serve(h, httptest.NewRequest(http.MethodGet, path, nil)), http.StatusOK)
		if it.DaysUntilRecommended != v.want || it.RecommendedOn != "2027-01-09" {
			t.Errorf("at %s: days_until_recommended = %d, recommended_on = %s, want %d", v.now, it.DaysUntilRecommended, it.RecommendedOn, v.want)
		}
	}
	now = time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)

	// 今日の記録を足すと、12月10日の記録が2件になり、2番目より前の日にはできない。
	rec := serve(h, httptest.NewRequest(http.MethodPost, path+"/completions", nil))
	if rec.Code != http.StatusCreated {
		t.Fatalf("add completion: status %d", rec.Code)
	}
	for _, v := range []string{"2026-12-09", "2026-12-11", "2026-02-30", "2026/12/01", "0001-01-01", "invalid"} {
		if rec := put("変更後", v); rec.Code != http.StatusBadRequest {
			t.Errorf("last_done_on %q: status %d, body %s", v, rec.Code, rec.Body.String())
		}
	}
	it := decodeItem(t, serve(h, httptest.NewRequest(http.MethodGet, path, nil)), http.StatusOK)
	check(it, "2026-12-10", 0, "2027-01-09")
	if it.Title != "フィルター" {
		t.Fatalf("title = %q, want unchanged", it.Title)
	}
}
