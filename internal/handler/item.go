package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"sorosoro-reminder/internal/store"
)

const (
	// maxIconSize はアイコン画像の上限(2MiB)。
	maxIconSize = 2 << 20
	// maxFormOverhead は、登録・更新のリクエスト全体の上限を決めるときにアイコン画像の上限へ足す分。タイトル・説明・周期・希望の曜日、multipartの区切りに使う。
	// 説明は上限の2000文字でも、UTF-8で最大8KB(1文字4バイト)なので収まる。
	maxFormOverhead = 64 << 10
	// maxTitleLength はタイトルの文字数の上限。
	maxTitleLength = 100
	// maxDescriptionLength は説明の文字数の上限。改行も1文字と数える。
	maxDescriptionLength = 2000
	// maxIntervalDays は周期の日数の上限(およそ100年)。
	maxIntervalDays = 36500
)

// allowedIconTypes は、アイコン画像として受け付けるMIMEタイプ。http.DetectContentTypeで中身から判定した値と比べる。
// SVGはスクリプトを含められるので受け付けない。
var allowedIconTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
}

// itemResponse は項目のJSON。icon_url はアイコンが無ければnull。
// last_done_on(前回実施日)と days_since_done(前回実施日から今日までの日数)は、一度もやっていなければnull。
// preferred_weekdays は希望の曜日(日曜が0、土曜が6)を小さい順に並べた配列で、選択なしなら空。
// recommended_on は推奨実施日、days_until_recommended は今日から推奨実施日までの日数で、過ぎていれば負の数。
type itemResponse struct {
	ID                   int64          `json:"id"`
	Title                string         `json:"title"`
	Description          string         `json:"description"`
	IntervalDays         int            `json:"interval_days"`
	PreferredWeekdays    []time.Weekday `json:"preferred_weekdays"`
	IconURL              *string        `json:"icon_url"`
	CreatedAt            string         `json:"created_at"`
	LastDoneOn           *string        `json:"last_done_on"`
	DaysSinceDone        *int           `json:"days_since_done"`
	RecommendedOn        string         `json:"recommended_on"`
	DaysUntilRecommended int            `json:"days_until_recommended"`
}

// completionResponse は実施を記録したときのJSON。id は取り消しに使う記録のid、item は記録した後の項目。
type completionResponse struct {
	ID   int64        `json:"id"`
	Item itemResponse `json:"item"`
}

// toItemResponse は項目をJSONの形にする。today は store.DateOf の返す今日の日付。
func toItemResponse(it store.Item, today time.Time) itemResponse {
	recommendedOn := it.RecommendedOn()
	res := itemResponse{
		ID:                   it.ID,
		Title:                it.Title,
		Description:          it.Description,
		IntervalDays:         it.IntervalDays,
		PreferredWeekdays:    []time.Weekday{},
		CreatedAt:            it.CreatedAt.Format(time.RFC3339),
		RecommendedOn:        recommendedOn.Format(time.DateOnly),
		DaysUntilRecommended: int(recommendedOn.Sub(today) / (24 * time.Hour)),
	}
	for d := time.Sunday; d <= time.Saturday; d++ {
		if it.PreferredWeekdays.Has(d) {
			res.PreferredWeekdays = append(res.PreferredWeekdays, d)
		}
	}
	if it.HasIcon {
		u := fmt.Sprintf("/api/items/%d/icon", it.ID)
		res.IconURL = &u
	}
	if !it.LastDoneOn.IsZero() {
		date := it.LastDoneOn.Format(time.DateOnly)
		days := int(today.Sub(it.LastDoneOn) / (24 * time.Hour))
		res.LastDoneOn, res.DaysSinceDone = &date, &days
	}
	return res
}

// itemHandler は項目のAPIを受け持つ。
type itemHandler struct {
	store *store.Store
	now   func() time.Time // 今の時刻。テストで差し替える
}

// today は日本時間での今日の日付を返す。
func (h *itemHandler) today() time.Time {
	return store.DateOf(h.now())
}

// list は項目の一覧をJSONの配列で返す。1件も無ければ空の配列を返す。
func (h *itemHandler) list(w http.ResponseWriter, r *http.Request) {
	items, err := h.store.ListItems(r.Context())
	if err != nil {
		log.Printf("list items: %v", err)
		writeError(w, http.StatusInternalServerError, "一覧を読み込めませんでした")
		return
	}
	today := h.today()
	res := make([]itemResponse, 0, len(items))
	for _, it := range items {
		res = append(res, toItemResponse(it, today))
	}
	writeJSON(w, http.StatusOK, res)
}

// create はmultipart/form-dataで項目を登録し、201で登録した項目を返す。
func (h *itemHandler) create(w http.ResponseWriter, r *http.Request) {
	in, ok := readItemForm(w, r)
	if !ok {
		return
	}
	it, err := h.store.CreateItem(r.Context(), in)
	if err != nil {
		log.Printf("create item: %v", err)
		writeError(w, http.StatusInternalServerError, "登録できませんでした")
		return
	}
	writeJSON(w, http.StatusCreated, toItemResponse(it, h.today()))
}

// get は項目を1件返す。無ければ404を返す。
func (h *itemHandler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := readItemID(w, r)
	if !ok {
		return
	}
	it, err := h.store.GetItem(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "項目が見つかりません")
		return
	}
	if err != nil {
		log.Printf("get item %d: %v", id, err)
		writeError(w, http.StatusInternalServerError, "項目を読み込めませんでした")
		return
	}
	writeJSON(w, http.StatusOK, toItemResponse(it, h.today()))
}

// update は登録と同じ形のフォームで項目を更新し、更新した項目を返す。無ければ404を返す。
// タイトル・説明・周期・希望の曜日は送られた値に置き換え(説明が無ければ空、希望の曜日が無ければ選択なしにする)、アイコンは送られたときだけ差し替える。
// last_done_on(任意、YYYY-MM-DD)が送られて空でなければ、前回実施日をその日にする。
func (h *itemHandler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := readItemID(w, r)
	if !ok {
		return
	}
	in, ok := readItemForm(w, r)
	if !ok {
		return
	}
	if v := r.PostFormValue("last_done_on"); v != "" {
		d, err := time.Parse(time.DateOnly, v)
		// 0001-01-01はゼロ値になり「変えない」と区別できないので、不正とする。
		if err != nil || d.IsZero() {
			writeError(w, http.StatusBadRequest, "最後にやった日が日付として不正です")
			return
		}
		if d.After(h.today()) {
			writeError(w, http.StatusBadRequest, "最後にやった日は今日までの日付にしてください")
			return
		}
		in.LastDoneOn = d
	}
	it, err := h.store.UpdateItem(r.Context(), id, in)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "項目が見つかりません")
		return
	}
	if errors.Is(err, store.ErrDoneOnTooOld) {
		writeError(w, http.StatusBadRequest, "最後にやった日は、1つ前に実施した記録の日付より前にできません")
		return
	}
	if err != nil {
		log.Printf("update item %d: %v", id, err)
		writeError(w, http.StatusInternalServerError, "更新できませんでした")
		return
	}
	writeJSON(w, http.StatusOK, toItemResponse(it, h.today()))
}

// delete は項目を、アイコンと実施の記録も含めて消し、204を返す。idが正の整数でなければ400、項目が無ければ404を返す。
func (h *itemHandler) delete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "項目のidが不正です")
		return
	}
	err = h.store.DeleteItem(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "項目が見つかりません")
		return
	}
	if err != nil {
		log.Printf("delete item %d: %v", id, err)
		writeError(w, http.StatusInternalServerError, "削除できませんでした")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addCompletion は項目を今日実施したと記録し、201で記録のidと記録した後の項目を返す。項目が無ければ404を返す。
func (h *itemHandler) addCompletion(w http.ResponseWriter, r *http.Request) {
	id, ok := readItemID(w, r)
	if !ok {
		return
	}
	today := h.today()
	completionID, it, err := h.store.AddCompletion(r.Context(), id, today)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "項目が見つかりません")
		return
	}
	if err != nil {
		log.Printf("add completion of item %d: %v", id, err)
		writeError(w, http.StatusInternalServerError, "記録できませんでした")
		return
	}
	writeJSON(w, http.StatusCreated, completionResponse{ID: completionID, Item: toItemResponse(it, today)})
}

// deleteCompletion は実施の記録を1件取り消し、取り消した後の項目を返す。その項目に記録が無ければ404を返す。
func (h *itemHandler) deleteCompletion(w http.ResponseWriter, r *http.Request) {
	id, ok := readItemID(w, r)
	if !ok {
		return
	}
	completionID, err := strconv.ParseInt(r.PathValue("completionID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "記録が見つかりません")
		return
	}
	it, err := h.store.DeleteCompletion(r.Context(), id, completionID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "記録が見つかりません")
		return
	}
	if err != nil {
		log.Printf("delete completion %d of item %d: %v", completionID, id, err)
		writeError(w, http.StatusInternalServerError, "記録を取り消せませんでした")
		return
	}
	writeJSON(w, http.StatusOK, toItemResponse(it, h.today()))
}

// readItemID はパスの項目のidを読む。正の整数でなければ404を書き出してfalseを返す。
func readItemID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "項目が見つかりません")
		return 0, false
	}
	return id, true
}

// readItemForm は登録と更新で共通のmultipart/form-dataを読み、入力を確かめる。不正なときはエラーを書き出してfalseを返す。
// フィールドは title(必須)、description(任意、改行可)、interval_days(必須、1以上の整数)、
// preferred_weekdays(任意、0から6の整数で日曜が0。複数選ぶときは同じ名前で繰り返す)、icon(任意、画像ファイル)。
func readItemForm(w http.ResponseWriter, r *http.Request) (store.ItemInput, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxIconSize+maxFormOverhead)
	// メモリに置く上限をリクエスト全体の上限と同じにし、一時ファイルを作らない。
	if err := r.ParseMultipartForm(maxIconSize + maxFormOverhead); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("送る内容が大きすぎます(アイコン画像は2MB、説明は%d文字まで)", maxDescriptionLength))
			return store.ItemInput{}, false
		}
		writeError(w, http.StatusBadRequest, "multipart/form-dataで送ってください")
		return store.ItemInput{}, false
	}
	defer r.MultipartForm.RemoveAll()

	title := strings.TrimSpace(r.PostFormValue("title"))
	switch {
	case title == "":
		writeError(w, http.StatusBadRequest, "タイトルを入力してください")
		return store.ItemInput{}, false
	case !utf8.ValidString(title):
		writeError(w, http.StatusBadRequest, "タイトルの文字が不正です")
		return store.ItemInput{}, false
	case utf8.RuneCountInString(title) > maxTitleLength:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("タイトルは%d文字までです", maxTitleLength))
		return store.ItemInput{}, false
	}

	// ブラウザはフォームの改行をCRLFにして送るので、文字数を数える前にLFへそろえる。
	description := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("description"), "\r\n", "\n"))
	switch {
	case !utf8.ValidString(description):
		writeError(w, http.StatusBadRequest, "説明の文字が不正です")
		return store.ItemInput{}, false
	case utf8.RuneCountInString(description) > maxDescriptionLength:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("説明は%d文字までです", maxDescriptionLength))
		return store.ItemInput{}, false
	}

	intervalDays, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("interval_days")))
	if err != nil || intervalDays < 1 || intervalDays > maxIntervalDays {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("周期の日数は1から%dまでの整数で入力してください", maxIntervalDays))
		return store.ItemInput{}, false
	}

	var weekdays store.Weekdays
	for _, v := range r.PostForm["preferred_weekdays"] {
		d, err := strconv.Atoi(v)
		if err != nil || d < int(time.Sunday) || d > int(time.Saturday) {
			writeError(w, http.StatusBadRequest, "希望の曜日の値が不正です")
			return store.ItemInput{}, false
		}
		weekdays = weekdays.With(time.Weekday(d))
	}

	icon, status, msg := readIcon(r)
	if status != 0 {
		writeError(w, status, msg)
		return store.ItemInput{}, false
	}

	return store.ItemInput{
		Title:             title,
		Description:       description,
		IntervalDays:      intervalDays,
		PreferredWeekdays: weekdays,
		Icon:              icon,
	}, true
}

// readIcon はフォームの icon を読み、画像の種類とサイズを確かめる。
// 送られていなければ(ファイルを選ばずに送ったフォームを含む)nilを返す。不正なときは返すべきステータスとメッセージを返す。
func readIcon(r *http.Request) (*store.Icon, int, string) {
	f, _, err := r.FormFile("icon")
	if errors.Is(err, http.ErrMissingFile) {
		return nil, 0, ""
	}
	if err != nil {
		return nil, http.StatusBadRequest, "アイコン画像を読み込めませんでした"
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxIconSize+1))
	if err != nil {
		return nil, http.StatusBadRequest, "アイコン画像を読み込めませんでした"
	}
	if len(data) > maxIconSize {
		return nil, http.StatusRequestEntityTooLarge, "アイコン画像が大きすぎます(2MBまで)"
	}
	contentType := http.DetectContentType(data)
	if len(data) == 0 || !allowedIconTypes[contentType] {
		return nil, http.StatusBadRequest, "アイコン画像はPNG・JPEG・GIF・WebPのどれかにしてください"
	}
	return &store.Icon{ContentType: contentType, Data: data}, 0, ""
}

// icon は項目のアイコン画像を返す。項目かアイコンが無ければ404を返す。
// Cache-Control: no-cacheで毎回確かめさせ、中身から作ったETagが合えば304を返す(比べるのはhttp.ServeContent)。
func (h *itemHandler) icon(w http.ResponseWriter, r *http.Request) {
	id, ok := readItemID(w, r)
	if !ok {
		return
	}
	icon, err := h.store.GetIcon(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "アイコン画像が見つかりません")
		return
	}
	if err != nil {
		log.Printf("get icon %d: %v", id, err)
		writeError(w, http.StatusInternalServerError, "アイコン画像を読み込めませんでした")
		return
	}

	sum := sha256.Sum256(icon.Data)
	w.Header().Set("Content-Type", icon.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(icon.Data))
}
