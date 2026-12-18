package store

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// 登録した項目とアイコンが、DBを閉じて開き直しても残ることを確かめる。
func TestStorePersistsAcrossReopen(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "nested", "data") // 無いフォルダも作ることを確かめる

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.ListItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if items == nil || len(items) != 0 {
		t.Fatalf("empty list: got %#v, want empty non-nil slice", items)
	}

	icon := &Icon{ContentType: "image/png", Data: []byte("\x89PNG\r\n\x1a\ndummy")}
	a, err := s.CreateItem(ctx, ItemInput{Title: "エアコンのフィルター", Description: "型番: A-1\n2枚入り", IntervalDays: 30, PreferredWeekdays: Weekdays(0).With(time.Monday).With(time.Saturday), Icon: icon})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateItem(ctx, ItemInput{Title: "浄水器のカートリッジ", IntervalDays: 90})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	items, err = s.ListItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	for i, want := range []Item{a, b} {
		got := items[i]
		if got.ID != want.ID || got.Title != want.Title || got.Description != want.Description || got.IntervalDays != want.IntervalDays ||
			got.PreferredWeekdays != want.PreferredWeekdays ||
			got.HasIcon != want.HasIcon || !got.CreatedAt.Equal(want.CreatedAt) {
			t.Fatalf("items[%d] = %+v, want %+v", i, got, want)
		}
	}
	if !items[0].HasIcon || items[1].HasIcon {
		t.Fatalf("HasIcon = %v, %v; want true, false", items[0].HasIcon, items[1].HasIcon)
	}

	got, err := s.GetIcon(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContentType != icon.ContentType || !bytes.Equal(got.Data, icon.Data) {
		t.Fatalf("icon = %+v, want %+v", got, icon)
	}
	if _, err := s.GetIcon(ctx, b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("icon of item without icon: err = %v, want ErrNotFound", err)
	}
	if _, err := s.GetIcon(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("icon of missing item: err = %v, want ErrNotFound", err)
	}
}

// 項目を消すと、そのアイコンと実施の記録も消え、ほかの項目のものは残ることを確かめる。
func TestDeleteItem(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	icon := &Icon{ContentType: "image/png", Data: []byte("\x89PNG\r\n\x1a\ndummy")}
	var ids []int64
	for _, title := range []string{"A", "B"} {
		it, err := s.CreateItem(ctx, ItemInput{Title: title, IntervalDays: 30, Icon: icon})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.AddCompletion(ctx, it.ID, mustDate(t, "2026-03-10")); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.ID)
	}
	// rows は表に残っている、その項目の行数を返す。
	rows := func(table, column string, id int64) int {
		t.Helper()
		var n int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE "+column+" = ?", id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	if err := s.DeleteItem(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{0, 1} {
		for _, v := range [][2]string{{"items", "id"}, {"item_icons", "item_id"}, {"item_completions", "item_id"}} {
			if got := rows(v[0], v[1], ids[i]); got != want {
				t.Errorf("%s of item %d: %d rows, want %d", v[0], ids[i], got, want)
			}
		}
	}
	if err := s.DeleteItem(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: err = %v, want ErrNotFound", err)
	}
}
