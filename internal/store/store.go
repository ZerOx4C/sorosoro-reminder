// Package store はSQLiteへの項目の保存と読み出しを受け持つ。
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	_ "modernc.org/sqlite"
)

// dbFileName はデータ用フォルダの中に置くSQLiteのファイル名。
const dbFileName = "sorosoro-reminder.db"

// ErrNotFound は、指定したものが見つからないときに返す。
var ErrNotFound = errors.New("not found")

// ErrDoneOnTooOld は、最も新しい実施の記録を、2番目に新しい記録より前の日付に書き換えようとしたときに返す。
var ErrDoneOnTooOld = errors.New("done on is before the second latest completion")

// Store はSQLiteのDBを包む。
type Store struct {
	db *sql.DB
}

// Item は項目1件。
type Item struct {
	ID                int64
	Title             string
	Description       string // 任意。無ければ空
	IntervalDays      int
	PreferredWeekdays Weekdays // 希望の曜日
	HasIcon           bool
	CreatedAt         time.Time
	LastDoneOn        time.Time // 前回実施日(DateOf と同じ形の日付)。一度もやっていなければゼロ値
}

// Weekdays は曜日の集まり。曜日dを含むとき、下からd番目(time.Weekday の値。日曜が0)のビットが1になる。0は選択なし。
type Weekdays uint8

// With は曜日dを足した集まりを返す。
func (w Weekdays) With(d time.Weekday) Weekdays {
	return w | 1<<d
}

// Has は曜日dを含むかどうかを返す。
func (w Weekdays) Has(d time.Weekday) bool {
	return w&(1<<d) != 0
}

// baseOn は周期を数え始める日を返す。前回実施日か、一度もやっていなければ登録日とする。
func (it Item) baseOn() time.Time {
	if it.LastDoneOn.IsZero() {
		return DateOf(it.CreatedAt)
	}
	return it.LastDoneOn
}

// nextDueOn は次の実施予定日を返す。前回実施日(一度もやっていなければ登録日)に周期の日数を足した日とする。
func (it Item) nextDueOn() time.Time {
	return it.baseOn().AddDate(0, 0, it.IntervalDays)
}

// RecommendedOn は推奨実施日を返す。today は DateOf の返す今日の日付。
// 前回実施日(一度もやっていなければ登録日)より後で次の実施予定日以前の、最も遅い希望曜日の日とし、無ければ予定日とする。
// その日が今日より前なら、予定日を越えても、今日以降で最も近い希望曜日の日とする。希望の曜日が無ければ、どの曜日でもよいとみなす。
func (it Item) RecommendedOn(today time.Time) time.Time {
	matches := func(d time.Time) bool {
		return it.PreferredWeekdays == 0 || it.PreferredWeekdays.Has(d.Weekday())
	}
	base, due := it.baseOn(), it.nextDueOn()
	recommended := due
	// どの曜日も7日のうちに1度は来るので、調べるのは7日分で足りる。
	for i := range 7 {
		if d := due.AddDate(0, 0, -i); d.After(base) && matches(d) {
			recommended = d
			break
		}
	}
	if !recommended.Before(today) {
		return recommended
	}
	for i := range 7 {
		if d := today.AddDate(0, 0, i); matches(d) {
			return d
		}
	}
	return today
}

// jst は日付を決める基準の日本時間。実行するイメージにはタイムゾーンの情報が無いので、time.LoadLocation を使わず固定の時差で作る。
var jst = time.FixedZone("JST", 9*60*60)

// DateOf は時刻tの日本時間での日付を、その日のUTCの0時で表して返す。日付どうしの差が、必ず24時間の倍数になる。
func DateOf(t time.Time) time.Time {
	y, m, d := t.In(jst).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ItemInput は項目の登録と更新で受け取る値。Icon がnilのときの扱いは CreateItem と UpdateItem で異なる。
type ItemInput struct {
	Title             string
	Description       string
	IntervalDays      int
	PreferredWeekdays Weekdays
	Icon              *Icon
	LastDoneOn        time.Time // 前回実施日にする日(DateOf と同じ形の日付)。ゼロ値なら実施の記録を変えない。UpdateItem だけが使う
}

// Icon はアイコン画像。ContentType は画像の中身から判定したMIMEタイプ。
type Icon struct {
	ContentType string
	Data        []byte
}

// Open はデータ用フォルダ dataDir の中のSQLiteファイルを開き、表を最新の版にする。フォルダが無ければ作る。
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	// _pragma はプールが新しい接続を作るたびに適用されるので、DSNに書く。
	// foreign_keys は ON DELETE CASCADE を効かせるために有効にする。
	path := filepath.Join(dataDir, dbFileName)
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	// 書き込みを1本の接続に直列化し、SQLITE_BUSYを避ける。個人利用で1プロセスだけが開くので、これで足りる。
	db.SetMaxOpenConns(1)

	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate db: %w", err)
	}
	return &Store{db: db}, nil
}

// Close はDBを閉じる。
func (s *Store) Close() error {
	return s.db.Close()
}

// CreateItem は項目を登録し、登録した項目を返す。in.Icon がnilならアイコン無しで登録する。
func (s *Store) CreateItem(ctx context.Context, in ItemInput) (Item, error) {
	createdAt := time.Now().UTC().Truncate(time.Second)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Item{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		"INSERT INTO items (title, description, interval_days, preferred_weekdays, created_at) VALUES (?, ?, ?, ?, ?)",
		in.Title, in.Description, in.IntervalDays, in.PreferredWeekdays, createdAt.Format(time.RFC3339),
	)
	if err != nil {
		return Item{}, fmt.Errorf("insert item: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Item{}, fmt.Errorf("last insert id: %w", err)
	}
	if in.Icon != nil {
		if err := putIcon(ctx, tx, id, in.Icon); err != nil {
			return Item{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Item{}, fmt.Errorf("commit: %w", err)
	}

	return Item{
		ID:                id,
		Title:             in.Title,
		Description:       in.Description,
		IntervalDays:      in.IntervalDays,
		PreferredWeekdays: in.PreferredWeekdays,
		HasIcon:           in.Icon != nil,
		CreatedAt:         createdAt,
	}, nil
}

// UpdateItem は項目のタイトル・説明・周期・希望の曜日を in の値に置き換え、更新した項目を返す。
// in.Icon がnilなら今のアイコンを残す。項目が無ければ ErrNotFound を返す。
// in.LastDoneOn がゼロ値でなければ、setLastDoneOn で前回実施日をその日にする。
// その日にできないときは ErrDoneOnTooOld を返し、項目も変えない。
func (s *Store) UpdateItem(ctx context.Context, id int64, in ItemInput) (Item, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Item{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		"UPDATE items SET title = ?, description = ?, interval_days = ?, preferred_weekdays = ? WHERE id = ?",
		in.Title, in.Description, in.IntervalDays, in.PreferredWeekdays, id,
	)
	if err != nil {
		return Item{}, fmt.Errorf("update item: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Item{}, fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return Item{}, ErrNotFound
	}
	if in.Icon != nil {
		if err := putIcon(ctx, tx, id, in.Icon); err != nil {
			return Item{}, err
		}
	}
	if !in.LastDoneOn.IsZero() {
		if err := setLastDoneOn(ctx, tx, id, in.LastDoneOn); err != nil {
			return Item{}, err
		}
	}
	it, err := scanItem(tx.QueryRowContext(ctx, selectItems+" WHERE i.id = ?", id))
	if err != nil {
		return Item{}, err
	}
	if err := tx.Commit(); err != nil {
		return Item{}, fmt.Errorf("commit: %w", err)
	}
	return it, nil
}

// DeleteItem は項目を1件消す。アイコンと実施の記録も、外部キーの ON DELETE CASCADE で一緒に消える。
// 項目が無ければ ErrNotFound を返す。
func (s *Store) DeleteItem(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM items WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete item: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// putIcon は項目のアイコンを保存する。すでにあれば置き換える。
func putIcon(ctx context.Context, tx *sql.Tx, itemID int64, icon *Icon) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO item_icons (item_id, content_type, data) VALUES (?, ?, ?)
		ON CONFLICT (item_id) DO UPDATE SET content_type = excluded.content_type, data = excluded.data`,
		itemID, icon.ContentType, icon.Data,
	); err != nil {
		return fmt.Errorf("put icon: %w", err)
	}
	return nil
}

// setLastDoneOn は項目の前回実施日を doneOn にする。最も新しい記録(日付が最大、同じ日ならidが最大)の日付を書き換え、
// 記録が無ければ1件足す。2番目に新しい記録より前の日は、書き換えても前回実施日にならないので ErrDoneOnTooOld を返す。
func setLastDoneOn(ctx context.Context, tx *sql.Tx, itemID int64, doneOn time.Time) error {
	rows, err := tx.QueryContext(ctx,
		"SELECT id, done_on FROM item_completions WHERE item_id = ? ORDER BY done_on DESC, id DESC LIMIT 2", itemID)
	if err != nil {
		return fmt.Errorf("query latest completions: %w", err)
	}
	defer rows.Close()

	var ids []int64
	var dates []string
	for rows.Next() {
		var id int64
		var date string
		if err := rows.Scan(&id, &date); err != nil {
			return fmt.Errorf("scan completion: %w", err)
		}
		ids, dates = append(ids, id), append(dates, date)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate completions: %w", err)
	}

	// 日付は YYYY-MM-DD の文字列なので、文字列の大小が日付の前後になる。
	date := doneOn.Format(time.DateOnly)
	switch {
	case len(ids) == 0:
		_, err = tx.ExecContext(ctx, "INSERT INTO item_completions (item_id, done_on) VALUES (?, ?)", itemID, date)
	case date == dates[0]:
		return nil
	case len(dates) > 1 && date < dates[1]:
		return ErrDoneOnTooOld
	default:
		_, err = tx.ExecContext(ctx, "UPDATE item_completions SET done_on = ? WHERE id = ?", date, ids[0])
	}
	if err != nil {
		return fmt.Errorf("set last done on: %w", err)
	}
	return nil
}

// selectItems は項目を読み出す問い合わせの共通部分。列の並びは scanItem と合わせる。
const selectItems = `
	SELECT i.id, i.title, i.description, i.interval_days, i.preferred_weekdays, i.created_at,
	       EXISTS (SELECT 1 FROM item_icons c WHERE c.item_id = i.id),
	       (SELECT MAX(d.done_on) FROM item_completions d WHERE d.item_id = i.id)
	FROM items i`

// scanItem は selectItems の結果の1行を読む。row は *sql.Row か *sql.Rows。
func scanItem(row interface{ Scan(...any) error }) (Item, error) {
	var it Item
	var createdAt string
	var lastDoneOn sql.NullString
	err := row.Scan(&it.ID, &it.Title, &it.Description, &it.IntervalDays, &it.PreferredWeekdays, &createdAt, &it.HasIcon, &lastDoneOn)
	if err != nil {
		return Item{}, fmt.Errorf("scan item: %w", err)
	}
	it.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return Item{}, fmt.Errorf("parse created_at of item %d: %w", it.ID, err)
	}
	if lastDoneOn.Valid {
		it.LastDoneOn, err = time.Parse(time.DateOnly, lastDoneOn.String)
		if err != nil {
			return Item{}, fmt.Errorf("parse done_on of item %d: %w", it.ID, err)
		}
	}
	return it, nil
}

// GetItem は項目を1件返す。無ければ ErrNotFound を返す。
func (s *Store) GetItem(ctx context.Context, id int64) (Item, error) {
	it, err := scanItem(s.db.QueryRowContext(ctx, selectItems+" WHERE i.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	return it, err
}

// ListItems は項目をすべて、次の実施時期が早い順(同じ日なら登録した順)に返す。1件も無ければ空のスライスを返す。
func (s *Store) ListItems(ctx context.Context) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, selectItems+" ORDER BY i.id")
	if err != nil {
		return nil, fmt.Errorf("query items: %w", err)
	}
	defer rows.Close()

	items := []Item{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate items: %w", err)
	}
	// 問い合わせが登録した順なので、安定な並べ替えで、同じ日の項目は登録した順のまま残る。
	slices.SortStableFunc(items, func(a, b Item) int {
		return a.nextDueOn().Compare(b.nextDueOn())
	})
	return items, nil
}

// AddCompletion は、項目を doneOn(DateOf の返す日付)に実施した記録を足し、記録のidと、記録した後の項目を返す。
// 同じ日の記録がすでにあっても、別の記録として足す。項目が無ければ ErrNotFound を返す。
func (s *Store) AddCompletion(ctx context.Context, itemID int64, doneOn time.Time) (int64, Item, error) {
	var id int64
	it, err := s.changeCompletions(ctx, itemID, func(tx *sql.Tx) (sql.Result, error) {
		res, err := tx.ExecContext(ctx,
			"INSERT INTO item_completions (item_id, done_on) SELECT id, ? FROM items WHERE id = ?",
			doneOn.Format(time.DateOnly), itemID,
		)
		if err != nil {
			return nil, err
		}
		id, err = res.LastInsertId()
		return res, err
	})
	if err != nil {
		return 0, Item{}, err
	}
	return id, it, nil
}

// DeleteCompletion は項目の実施の記録を1件だけ消し、消した後の項目を返す。その項目に記録が無ければ ErrNotFound を返す。
func (s *Store) DeleteCompletion(ctx context.Context, itemID, completionID int64) (Item, error) {
	return s.changeCompletions(ctx, itemID, func(tx *sql.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx,
			"DELETE FROM item_completions WHERE id = ? AND item_id = ?", completionID, itemID)
	})
}

// changeCompletions は実施の記録を変えるchangeと、変えた後の項目の読み出しを、1つのトランザクションで行う。
// changeが1行も変えなければ ErrNotFound を返す。
func (s *Store) changeCompletions(ctx context.Context, itemID int64, change func(*sql.Tx) (sql.Result, error)) (Item, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Item{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	res, err := change(tx)
	if err != nil {
		return Item{}, fmt.Errorf("change completions: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Item{}, fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return Item{}, ErrNotFound
	}
	it, err := scanItem(tx.QueryRowContext(ctx, selectItems+" WHERE i.id = ?", itemID))
	if err != nil {
		return Item{}, err
	}
	if err := tx.Commit(); err != nil {
		return Item{}, fmt.Errorf("commit: %w", err)
	}
	return it, nil
}

// GetIcon は項目のアイコン画像を返す。項目が無いか、アイコンが無ければ ErrNotFound を返す。
func (s *Store) GetIcon(ctx context.Context, itemID int64) (Icon, error) {
	var icon Icon
	err := s.db.QueryRowContext(ctx,
		"SELECT content_type, data FROM item_icons WHERE item_id = ?", itemID,
	).Scan(&icon.ContentType, &icon.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return Icon{}, ErrNotFound
	}
	if err != nil {
		return Icon{}, fmt.Errorf("query icon: %w", err)
	}
	return icon, nil
}
