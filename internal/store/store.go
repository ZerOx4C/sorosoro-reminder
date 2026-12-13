// Package store はSQLiteへの項目の保存と読み出しを受け持つ。
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// dbFileName はデータ用フォルダの中に置くSQLiteのファイル名。
const dbFileName = "sorosoro-reminder.db"

// ErrNotFound は、指定したものが見つからないときに返す。
var ErrNotFound = errors.New("not found")

// schema は起動時に流す表の定義。何度流しても同じ結果になるよう IF NOT EXISTS を付ける。
// アイコン画像は items とは別の表に置き、一覧の問い合わせで画像の中身を読まないようにする。
const schema = `
CREATE TABLE IF NOT EXISTS items (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	title         TEXT    NOT NULL,
	interval_days INTEGER NOT NULL,
	created_at    TEXT    NOT NULL
);
CREATE TABLE IF NOT EXISTS item_icons (
	item_id      INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
	content_type TEXT    NOT NULL,
	data         BLOB    NOT NULL
);
`

// Store はSQLiteのDBを包む。
type Store struct {
	db *sql.DB
}

// Item は項目1件。
type Item struct {
	ID           int64
	Title        string
	IntervalDays int
	HasIcon      bool
	CreatedAt    time.Time
}

// Icon はアイコン画像。ContentType は画像の中身から判定したMIMEタイプ。
type Icon struct {
	ContentType string
	Data        []byte
}

// Open はデータ用フォルダ dataDir の中のSQLiteファイルを開き、表が無ければ作る。フォルダが無ければ作る。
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

	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create tables: %w", err)
	}
	return &Store{db: db}, nil
}

// Close はDBを閉じる。
func (s *Store) Close() error {
	return s.db.Close()
}

// CreateItem は項目を登録し、登録した項目を返す。icon がnilならアイコン無しで登録する。
func (s *Store) CreateItem(ctx context.Context, title string, intervalDays int, icon *Icon) (Item, error) {
	createdAt := time.Now().UTC().Truncate(time.Second)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Item{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		"INSERT INTO items (title, interval_days, created_at) VALUES (?, ?, ?)",
		title, intervalDays, createdAt.Format(time.RFC3339),
	)
	if err != nil {
		return Item{}, fmt.Errorf("insert item: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Item{}, fmt.Errorf("last insert id: %w", err)
	}
	if icon != nil {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO item_icons (item_id, content_type, data) VALUES (?, ?, ?)",
			id, icon.ContentType, icon.Data,
		); err != nil {
			return Item{}, fmt.Errorf("insert icon: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Item{}, fmt.Errorf("commit: %w", err)
	}

	return Item{
		ID:           id,
		Title:        title,
		IntervalDays: intervalDays,
		HasIcon:      icon != nil,
		CreatedAt:    createdAt,
	}, nil
}

// ListItems は項目をすべて、登録した順(idの昇順)に返す。1件も無ければ空のスライスを返す。
func (s *Store) ListItems(ctx context.Context) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.title, i.interval_days, i.created_at,
		       EXISTS (SELECT 1 FROM item_icons c WHERE c.item_id = i.id)
		FROM items i
		ORDER BY i.id
	`)
	if err != nil {
		return nil, fmt.Errorf("query items: %w", err)
	}
	defer rows.Close()

	items := []Item{}
	for rows.Next() {
		var it Item
		var createdAt string
		if err := rows.Scan(&it.ID, &it.Title, &it.IntervalDays, &createdAt, &it.HasIcon); err != nil {
			return nil, fmt.Errorf("scan item: %w", err)
		}
		it.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse created_at of item %d: %w", it.ID, err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate items: %w", err)
	}
	return items, nil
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
