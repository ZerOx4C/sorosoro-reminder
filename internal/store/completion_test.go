package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// 日付が、日本時間の0時に切り替わることを確かめる。
func TestDateOf(t *testing.T) {
	for in, want := range map[string]string{
		"2026-03-01T14:59:59Z":      "2026-03-01",
		"2026-03-01T15:00:00Z":      "2026-03-02", // 日本時間の0時
		"2026-03-01T23:59:59Z":      "2026-03-02", // 日本時間の8時59分
		"2026-03-02T00:00:00Z":      "2026-03-02",
		"2026-12-31T15:00:00Z":      "2027-01-01",
		"2026-03-02T00:30:00+09:00": "2026-03-02",
	} {
		tm, err := time.Parse(time.RFC3339, in)
		if err != nil {
			t.Fatal(err)
		}
		if got := DateOf(tm); !got.Equal(mustDate(t, want)) {
			t.Errorf("DateOf(%s) = %s, want %s", in, got, want)
		}
	}
}

// 前回実施日が、記録した順ではなく最も新しい日付になり、取り消しが指定した記録だけを消すことを確かめる。
func TestCompletions(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	a, err := s.CreateItem(ctx, ItemInput{Title: "A", IntervalDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateItem(ctx, ItemInput{Title: "B", IntervalDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	if !a.LastDoneOn.IsZero() {
		t.Fatalf("new item LastDoneOn = %v, want zero", a.LastDoneOn)
	}
	add := func(date, wantLast string) int64 {
		t.Helper()
		id, it, err := s.AddCompletion(ctx, a.ID, mustDate(t, date))
		if err != nil || it.ID != a.ID || !it.LastDoneOn.Equal(mustDate(t, wantLast)) {
			t.Fatalf("add %s: item = %+v, err = %v; want last %s", date, it, err, wantLast)
		}
		return id
	}
	del := func(id int64, wantLast string) {
		t.Helper()
		want := time.Time{}
		if wantLast != "" {
			want = mustDate(t, wantLast)
		}
		it, err := s.DeleteCompletion(ctx, a.ID, id)
		if err != nil || !it.LastDoneOn.Equal(want) {
			t.Fatalf("delete %d: item = %+v, err = %v; want last %q", id, it, err, wantLast)
		}
	}

	first := add("2026-03-10", "2026-03-10")
	older := add("2026-02-01", "2026-03-10")
	same := add("2026-03-10", "2026-03-10")
	newest := add("2026-03-11", "2026-03-11")

	if got, err := s.GetItem(ctx, b.ID); err != nil || !got.LastDoneOn.IsZero() {
		t.Fatalf("other item = %+v, err = %v", got, err)
	}
	// ほかの項目を指定したときと、無い項目・記録では、何も変えない。
	if _, err := s.DeleteCompletion(ctx, b.ID, newest); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete via other item: err = %v, want ErrNotFound", err)
	}
	if _, _, err := s.AddCompletion(ctx, 9999, mustDate(t, "2026-03-10")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("add to missing item: err = %v, want ErrNotFound", err)
	}

	del(newest, "2026-03-10")
	if _, err := s.DeleteCompletion(ctx, a.ID, newest); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: err = %v, want ErrNotFound", err)
	}
	// 消した記録のidは使い回さない。
	if id := add("2026-03-11", "2026-03-11"); id == newest {
		t.Fatalf("id %d was reused", id)
	} else {
		del(id, "2026-03-10")
	}
	del(same, "2026-03-10") // 同じ日の以前の記録は残る
	del(first, "2026-02-01")
	del(older, "")
}

// 推奨実施日が早い順に並び、未実施の項目は日本時間の登録日から数え、同じ日なら登録順になることを確かめる。
func TestListItemsOrder(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	for _, v := range []struct {
		title     string
		interval  int
		createdAt string
		doneOn    string
		weekdays  Weekdays
	}{
		{"実施済み 4/10", 30, "2026-01-01T00:00:00Z", "2026-03-11", 0},
		{"希望は日曜 4/5(予定日は4/11)", 30, "2026-01-01T00:00:00Z", "2026-03-12", Weekdays(0).With(time.Sunday)},
		{"未実施 4/2(UTCでは4/1)", 1, "2026-03-31T15:00:00Z", "", 0},
		{"未実施 4/1", 1, "2026-03-31T14:59:59Z", "", 0},
		{"実施済み 4/2", 2, "2026-03-01T00:00:00Z", "2026-03-31", 0},
		{"未実施 4/10", 10, "2026-03-31T00:00:00Z", "", 0},
		{"実施済み 3/5", 1, "2026-03-31T00:00:00Z", "2026-03-04", 0},
	} {
		it, err := s.CreateItem(ctx, ItemInput{Title: v.title, IntervalDays: v.interval, PreferredWeekdays: v.weekdays})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec("UPDATE items SET created_at = ? WHERE id = ?", v.createdAt, it.ID); err != nil {
			t.Fatal(err)
		}
		if v.doneOn != "" {
			if _, _, err := s.AddCompletion(ctx, it.ID, mustDate(t, v.doneOn)); err != nil {
				t.Fatal(err)
			}
		}
	}
	items, err := s.ListItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		got = append(got, it.Title)
	}
	want := []string{"実施済み 3/5", "未実施 4/1", "未実施 4/2(UTCでは4/1)", "実施済み 4/2", "希望は日曜 4/5(予定日は4/11)", "実施済み 4/10", "未実施 4/10"}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %q, want %q", got, want)
	}
}

// 更新で前回実施日を指定すると、最も新しい記録だけが書き換わることを確かめる。
func TestUpdateItemLastDoneOn(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	created, err := s.CreateItem(ctx, ItemInput{Title: "フィルター", IntervalDays: 30})
	if err != nil {
		t.Fatal(err)
	}

	// records は記録を「id:日付」の形でidの順に返す。
	records := func() string {
		t.Helper()
		var got string
		err := s.db.QueryRow("SELECT COALESCE(group_concat(id || ':' || done_on, ' ' ORDER BY id), '') FROM item_completions").Scan(&got)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	update := func(date, title string) (Item, error) {
		in := ItemInput{Title: title, IntervalDays: 30}
		if date != "" {
			in.LastDoneOn = mustDate(t, date)
		}
		return s.UpdateItem(ctx, created.ID, in)
	}
	mustUpdate := func(date, wantRecords string) {
		t.Helper()
		it, err := update(date, "フィルター")
		if err != nil {
			t.Fatal(err)
		}
		if date != "" && !it.LastDoneOn.Equal(mustDate(t, date)) {
			t.Fatalf("LastDoneOn = %v, want %s", it.LastDoneOn, date)
		}
		if got := records(); got != wantRecords {
			t.Fatalf("records = %q, want %q", got, wantRecords)
		}
	}

	mustUpdate("", "")
	mustUpdate("2026-12-01", "1:2026-12-01")
	mustUpdate("2026-11-01", "1:2026-11-01") // 記録が1件なら、いくらでも前にできる

	for _, d := range []string{"2026-12-05", "2026-12-05"} {
		if _, _, err := s.AddCompletion(ctx, created.ID, mustDate(t, d)); err != nil {
			t.Fatal(err)
		}
	}
	// 同じ日なら、idが大きい記録を書き換える。
	mustUpdate("2026-12-05", "1:2026-11-01 2:2026-12-05 3:2026-12-05")
	mustUpdate("2026-12-08", "1:2026-11-01 2:2026-12-05 3:2026-12-08")
	mustUpdate("2026-12-05", "1:2026-11-01 2:2026-12-05 3:2026-12-05")

	if _, err := update("2026-12-04", "変更後"); !errors.Is(err, ErrDoneOnTooOld) {
		t.Fatalf("err = %v, want ErrDoneOnTooOld", err)
	}
	it, err := s.GetItem(ctx, created.ID)
	if err != nil || it.Title != "フィルター" {
		t.Fatalf("item = %+v, err %v, want unchanged", it, err)
	}
}
