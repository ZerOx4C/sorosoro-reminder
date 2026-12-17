package store

import (
	"testing"
	"time"
)

// 推奨実施日が決まりどおりに決まることを確かめる。2026-03-01 は日曜。
func TestRecommendedOn(t *testing.T) {
	days := func(ds ...time.Weekday) Weekdays {
		var w Weekdays
		for _, d := range ds {
			w = w.With(d)
		}
		return w
	}
	const sun, mon, tue, wed, thu, fri, sat = time.Sunday, time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday

	for _, tc := range []struct {
		name      string
		createdAt string // 空なら実施の記録より前の日時
		lastDone  string // 空なら未実施
		interval  int
		weekdays  Weekdays
		today     string
		want      string
	}{
		{"予定日が希望曜日", "", "2026-03-01", 10, days(wed), "2026-03-01", "2026-03-11"},
		{"予定日より前の希望曜日", "", "2026-03-01", 10, days(tue), "2026-03-01", "2026-03-10"},
		{"予定日の6日前の希望曜日", "", "2026-03-01", 10, days(thu), "2026-03-01", "2026-03-05"},
		{"複数の曜日では最も遅い日", "", "2026-03-01", 10, days(sun, mon, fri), "2026-03-01", "2026-03-09"},
		{"期間内に希望曜日が無い", "", "2026-03-01", 3, days(fri, sat), "2026-03-01", "2026-03-04"},
		{"前回実施日と同じ日は選ばない", "", "2026-03-01", 3, days(sun), "2026-03-01", "2026-03-04"},
		{"前回実施日の翌日は選ぶ", "", "2026-03-01", 3, days(mon), "2026-03-01", "2026-03-02"},
		{"周期7日では次の同じ曜日", "", "2026-03-01", 7, days(sun), "2026-03-01", "2026-03-08"},
		{"選択なし", "", "2026-03-01", 10, 0, "2026-03-01", "2026-03-11"},
		{"未実施は日本時間の登録日から数える", "2026-02-28T15:00:00Z", "", 10, days(tue), "2026-03-01", "2026-03-10"},
		{"未実施では登録日と同じ日を選ばない", "2026-02-28T15:00:00Z", "", 3, days(sun), "2026-03-01", "2026-03-04"},
		{"推奨実施日が今日", "", "2026-03-01", 10, days(tue), "2026-03-10", "2026-03-10"},
		{"選択なしで予定日が今日", "", "2026-03-01", 10, 0, "2026-03-11", "2026-03-11"},
		{"推奨実施日を過ぎたら予定日を越えても次の希望曜日", "", "2026-03-01", 10, days(tue), "2026-03-11", "2026-03-17"},
		{"過ぎたら複数の曜日のうち最も近い日", "", "2026-03-01", 10, days(tue, fri), "2026-03-11", "2026-03-13"},
		{"過ぎていて今日が希望曜日", "", "2026-03-01", 10, days(tue), "2026-03-24", "2026-03-24"},
		{"期間内に希望曜日が無いまま過ぎた", "", "2026-03-01", 3, days(sat), "2026-03-05", "2026-03-07"},
		{"選択なしで過ぎた", "", "2026-03-01", 10, 0, "2026-03-12", "2026-03-12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := Item{IntervalDays: tc.interval, PreferredWeekdays: tc.weekdays}
			if tc.createdAt == "" {
				tc.createdAt = "2026-01-01T00:00:00Z"
			}
			var err error
			if it.CreatedAt, err = time.Parse(time.RFC3339, tc.createdAt); err != nil {
				t.Fatal(err)
			}
			if tc.lastDone != "" {
				it.LastDoneOn = mustDate(t, tc.lastDone)
			}
			if got := it.RecommendedOn(mustDate(t, tc.today)); !got.Equal(mustDate(t, tc.want)) {
				t.Fatalf("RecommendedOn = %s, want %s", got.Format(time.DateOnly), tc.want)
			}
		})
	}
}
