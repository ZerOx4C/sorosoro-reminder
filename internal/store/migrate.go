package store

import (
	"database/sql"
	"fmt"
)

// migrations は表の定義の変更を古い順に並べたもの。i番目(0始まり)を当てるとDBの版が i+1 になる。
// 当て終えたDBには二度と流れないので、既存の要素は書き換えず、変更は末尾に足す。
var migrations = []string{
	// 版を記録する前に作られたDB(版は0)にもこの表があるので、1番目だけは IF NOT EXISTS を付ける。
	// アイコン画像は items とは別の表に置き、一覧の問い合わせで画像の中身を読まないようにする。
	`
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
`,
	`ALTER TABLE items ADD COLUMN description TEXT NOT NULL DEFAULT '';`,
	// 実施の履歴。done_on は日本時間での日付(YYYY-MM-DD)で、同じ日に何件あってもよい。
	// 消した記録のidを使い回すと、古い画面からの取り消しが別の記録を消すので、AUTOINCREMENT を付ける。
	`
CREATE TABLE item_completions (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	done_on TEXT    NOT NULL
);
CREATE INDEX item_completions_item_id_done_on ON item_completions (item_id, done_on);
`,
	// 希望の曜日。Weekdays の値をそのまま入れる。0は選択なし。
	`ALTER TABLE items ADD COLUMN preferred_weekdays INTEGER NOT NULL DEFAULT 0;`,
}

// migrate は、DBの版(PRAGMA user_version)より新しい migrations を順に当てる。
// DBの版がこのプログラムの知る版より新しければ、何も変えずにエラーを返す。
func migrate(db *sql.DB) error {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read version: %w", err)
	}
	if version < 0 || version > len(migrations) {
		return fmt.Errorf("unsupported db version %d (this program supports up to %d)", version, len(migrations))
	}
	for ; version < len(migrations); version++ {
		if err := applyMigration(db, migrations[version], version+1); err != nil {
			return fmt.Errorf("apply version %d: %w", version+1, err)
		}
	}
	return nil
}

// applyMigration は変更と版の記録を1つのトランザクションで行い、途中で失敗したら両方とも戻す。
func applyMigration(db *sql.DB, stmt string, version int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(stmt); err != nil {
		return err
	}
	// PRAGMAにはプレースホルダーを使えないので、数を文字列に埋め込む。
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return err
	}
	return tx.Commit()
}
