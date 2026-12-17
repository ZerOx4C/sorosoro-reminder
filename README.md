# sorosoro-reminder

家庭内LAN限定・個人利用の、繰り返す作業(フィルター交換など)の前回実施日と周期を記録し、そろそろやる時期の項目を知らせるWebアプリ。Dockerで動かすPCにデプロイして常時稼働させる想定。

## 現在の機能

- ブラウザから項目(タイトル・説明・周期の日数・希望の曜日・任意のアイコン画像)を登録・編集し、一覧と詳細で見る
- 詳細の画面の「やった」ボタンで実施した日を記録し、一覧で最後にやった日からの日数を見る。一覧は次の実施時期が早い順に並ぶ
- 周期と希望の曜日から決めた推奨実施日を、一覧と詳細で見る

## 必要環境

- Docker
- make(Git Bash または WSL から実行)
- Go 1.26 以上(`go test` などを手元で実行するとき)

## セットアップ・開発時の起動

引数なしの `make`(または `make help`)でターゲットの一覧が出る。開発起動は `make run` を明示する。

```bash
make run
```

Dockerのイメージを作り、コンテナを起動する。`http://localhost:8084/` を開く。止めるときは Ctrl+C を押す。画面はイメージのバイナリに含まれるので、HTML/JSやGoのコードを変えたときは、止めてから `make run` をやり直す。データ用フォルダには、リポジトリ直下の `data` がマウントされる。

コンテナを端末につないで起動するので、Git Bashの専用ウィンドウ(mintty)では `cannot attach stdin` のエラーになることがある。そのときは Windows Terminal の Git Bash から実行する。

環境変数で設定を変えられる。下の表はサーバーが読む変数で、`make run` を実行するシェルで指定してもコンテナには渡らない。

| 変数 | 既定値 | 内容 |
|---|---|---|
| `SOROSORO_ADDR` | `:8080` | 待ち受けアドレス。`make run` はコンテナの中を既定のままにし、ホストの8084番につなぐ |
| `DEV_MODE` | (未設定) | `1` のとき画面ファイルを作業フォルダの `web/static` から配信する。`make run` では使わない |
| `SOROSORO_DATA_DIR` | `data` | SQLiteのファイルを置くフォルダ。相対パスは起動したときの作業フォルダから数える。Dockerのイメージでは `/data`。無ければ起動時に作る |

## Dockerでの稼働

デプロイ先のPCで、このリポジトリとcompose用リポジトリを兄弟のフォルダに置き、compose側から `build` でイメージを作る。compose用リポジトリに置く `compose.yaml` の例:

```yaml
services:
  sorosoro-reminder:
    build: ../sorosoro-reminder
    restart: unless-stopped
    volumes:
      # SQLiteのファイルを置くデータ用フォルダ。コンテナを作り直しても残るよう、ホストのフォルダをマウントする。
      - ./sorosoro-reminder-data:/data
    # リバースプロキシと同じネットワークにつなぎ、コンテナの8080番へ転送させる。
    # 直接開いて試すときは ports: ["8080:8080"] を足す。
```

- **ログ**: `docker compose logs sorosoro-reminder` で見る。
- **更新**: このリポジトリを `git pull` してから、compose側で `docker compose up -d --build` を実行する。
