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

// Store はSQLiteのDBを包む。
type Store struct {
	db *sql.DB
}

// Item は項目1件。
type Item struct {
	ID           int64
	Title        string
	Description  string // 任意。無ければ空
	IntervalDays int
	HasIcon      bool
	CreatedAt    time.Time
}

// ItemInput は項目の登録と更新で受け取る値。Icon がnilのときの扱いは CreateItem と UpdateItem で異なる。
type ItemInput struct {
	Title        string
	Description  string
	IntervalDays int
	Icon         *Icon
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
		"INSERT INTO items (title, description, interval_days, created_at) VALUES (?, ?, ?, ?)",
		in.Title, in.Description, in.IntervalDays, createdAt.Format(time.RFC3339),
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
		ID:           id,
		Title:        in.Title,
		Description:  in.Description,
		IntervalDays: in.IntervalDays,
		HasIcon:      in.Icon != nil,
		CreatedAt:    createdAt,
	}, nil
}

// UpdateItem は項目のタイトル・説明・周期を in の値に置き換え、更新した項目を返す。
// in.Icon がnilなら今のアイコンを残す。項目が無ければ ErrNotFound を返す。
func (s *Store) UpdateItem(ctx context.Context, id int64, in ItemInput) (Item, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Item{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		"UPDATE items SET title = ?, description = ?, interval_days = ? WHERE id = ?",
		in.Title, in.Description, in.IntervalDays, id,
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
	it, err := scanItem(tx.QueryRowContext(ctx, selectItems+" WHERE i.id = ?", id))
	if err != nil {
		return Item{}, err
	}
	if err := tx.Commit(); err != nil {
		return Item{}, fmt.Errorf("commit: %w", err)
	}
	return it, nil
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

// selectItems は項目を読み出す問い合わせの共通部分。列の並びは scanItem と合わせる。
const selectItems = `
	SELECT i.id, i.title, i.description, i.interval_days, i.created_at,
	       EXISTS (SELECT 1 FROM item_icons c WHERE c.item_id = i.id)
	FROM items i`

// scanItem は selectItems の結果の1行を読む。row は *sql.Row か *sql.Rows。
func scanItem(row interface{ Scan(...any) error }) (Item, error) {
	var it Item
	var createdAt string
	err := row.Scan(&it.ID, &it.Title, &it.Description, &it.IntervalDays, &createdAt, &it.HasIcon)
	if err != nil {
		return Item{}, fmt.Errorf("scan item: %w", err)
	}
	it.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return Item{}, fmt.Errorf("parse created_at of item %d: %w", it.ID, err)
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

// ListItems は項目をすべて、登録した順(idの昇順)に返す。1件も無ければ空のスライスを返す。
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
