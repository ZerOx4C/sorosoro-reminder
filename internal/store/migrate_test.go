package store

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// unversionedSchema は、版を記録する前のプログラムが作っていた表の定義。migrations から作らず、当時のまま残す。
const unversionedSchema = `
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

// execRaw は Open を通さずにDBファイルを直接開き、SQLを流す。
func execRaw(t *testing.T, dir, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, dbFileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func dbVersion(t *testing.T, s *Store) int {
	t.Helper()
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// 版を記録する前のDBを開くと、項目とアイコンが残って説明が空、希望の曜日が選択なしになり、開き直しても変わらないことを確かめる。
func TestOpenMigratesUnversionedDB(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	iconData := []byte("\x89PNG\r\n\x1a\ndummy")
	execRaw(t, dir, unversionedSchema)
	execRaw(t, dir, `INSERT INTO items (id, title, interval_days, created_at) VALUES
		(3, 'エアコンのフィルター', 30, '2026-01-02T03:04:05Z'), (7, '浄水器', 90, '2026-02-03T04:05:06Z')`)
	execRaw(t, dir, "INSERT INTO item_icons (item_id, content_type, data) VALUES (3, 'image/png', ?)", iconData)

	wantDescription, wantWeekdays := "", Weekdays(0)
	for i := range 3 {
		s, err := Open(dir)
		if err != nil {
			t.Fatalf("open #%d: %v", i+1, err)
		}
		if v := dbVersion(t, s); v != len(migrations) {
			t.Fatalf("open #%d: version = %d, want %d", i+1, v, len(migrations))
		}
		items, err := s.ListItems(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 2 {
			t.Fatalf("open #%d: len(items) = %d, want 2", i+1, len(items))
		}
		a, b := items[0], items[1]
		if a.ID != 3 || a.Title != "エアコンのフィルター" || a.IntervalDays != 30 || !a.HasIcon ||
			a.Description != wantDescription || a.PreferredWeekdays != wantWeekdays || a.CreatedAt.Format("2006-01-02T15:04:05Z") != "2026-01-02T03:04:05Z" {
			t.Fatalf("open #%d: items[0] = %+v", i+1, a)
		}
		if b.ID != 7 || b.Title != "浄水器" || b.IntervalDays != 90 || b.HasIcon || b.Description != "" || b.PreferredWeekdays != 0 {
			t.Fatalf("open #%d: items[1] = %+v", i+1, b)
		}
		icon, err := s.GetIcon(ctx, 3)
		if err != nil || icon.ContentType != "image/png" || !bytes.Equal(icon.Data, iconData) {
			t.Fatalf("open #%d: icon = %+v, err = %v", i+1, icon, err)
		}

		// 移行した後に書いた説明と希望の曜日が、次に開いたときも残ることを確かめる。
		wantDescription, wantWeekdays = "型番: A-1\n2枚入り", Weekdays(0).With(time.Sunday).With(time.Saturday)
		if _, err := s.UpdateItem(ctx, 3, ItemInput{Title: a.Title, Description: wantDescription, IntervalDays: 30, PreferredWeekdays: wantWeekdays}); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// 希望の曜日を足す前の版のDBを開くと、項目と実施の記録が残り、希望の曜日が選択なしになることを確かめる。
func TestOpenMigratesDBWithoutWeekdays(t *testing.T) {
	dir := t.TempDir()
	for _, stmt := range migrations[:3] {
		execRaw(t, dir, stmt)
	}
	execRaw(t, dir, `INSERT INTO items (id, title, description, interval_days, created_at) VALUES (3, 'フィルター', '2枚入り', 30, '2026-01-02T03:04:05Z')`)
	execRaw(t, dir, "INSERT INTO item_completions (item_id, done_on) VALUES (3, '2026-03-01')")
	execRaw(t, dir, "PRAGMA user_version = 3")

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	it, err := s.GetItem(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if it.Title != "フィルター" || it.Description != "2枚入り" || it.IntervalDays != 30 || it.PreferredWeekdays != 0 ||
		it.LastDoneOn.Format(time.DateOnly) != "2026-03-01" {
		t.Fatalf("item = %+v", it)
	}
}

// プログラムの知る版より新しいDBは開かず、版も変えないことを確かめる。
func TestOpenRejectsNewerDB(t *testing.T) {
	dir := t.TempDir()
	execRaw(t, dir, "PRAGMA user_version = 9999")
	for range 2 {
		if s, err := Open(dir); err == nil {
			s.Close()
			t.Fatal("Open succeeded, want error")
		}
	}
}

// 変更の途中で失敗したら、表も版も元のままになることを確かめる。
func TestApplyMigrationRollsBack(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := applyMigration(s.db, "CREATE TABLE extra (id INTEGER); INSERT INTO missing VALUES (1);", len(migrations)+1); err == nil {
		t.Fatal("applyMigration succeeded, want error")
	}
	if v := dbVersion(t, s); v != len(migrations) {
		t.Fatalf("version = %d, want %d", v, len(migrations))
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name = 'extra'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("extra table count = %d, err = %v; want 0", n, err)
	}
}
