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
