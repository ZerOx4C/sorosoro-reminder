# sorosoro-reminder

家庭内LAN限定・個人利用の、フィルター交換などの繰り返す作業の前回実施日と周期を記録し、時期の近い項目を知らせるWebアプリ。Dockerで動かすPCで常時稼働させ、ブラウザから使う。
機能は小さく区切って1つずつ完成させる。

## ドキュメントの役割

情報は1箇所にだけ書き、他からはリンクする。必要になった時だけ読む。開発の進め方(作業の手順・役割分担・コミットの作法)はこのリポジトリに書かない。開発フローを替えても資料がそのまま通用するようにするため。

| ファイル | 内容 | 読むタイミング |
|---|---|---|
| CLAUDE.md | 概要・ドキュメントの案内・プロジェクト設定(常時読込のため最小限) | 常時 |
| [docs/architecture.md](docs/architecture.md) | コード構成・エンドポイント・画面の現状と設計判断(決まった仕様を含む) | 設計・実装時 |
| [docs/development.md](docs/development.md) | 技術制約・実装規約・動作確認の方法 | 設計・実装・依存追加の検討時 |
| [README.md](README.md) | 人間向けの概要・ビルド・デプロイ手順 | デプロイ時 |

## プロジェクト設定

| 項目 | 内容 |
|---|---|
| 設計ドキュメント | [docs/architecture.md](docs/architecture.md)。現状は1〜3節、設計判断は4節「設計判断」の該当する見出しの下に書く |
| 開発規約 | [docs/development.md](docs/development.md) |
| 検証コマンド | `go build ./...` と `go vet ./...`、`go test ./...` |
| 動作確認 | 画面に関わる変更は `make run` で起動して `http://localhost:8084/` で確かめ、終わったら止める。詳細は [docs/development.md](docs/development.md) の「動作確認」 |
