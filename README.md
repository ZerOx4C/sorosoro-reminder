# sorosoro-reminder

家庭内LANとTailscale(tailnet内)から使う個人利用の、繰り返す作業(フィルター交換など)の前回実施日と周期を記録し、そろそろやる時期の項目を知らせるWebアプリ。Dockerで動かすPCにデプロイして常時稼働させる想定。インターネットには公開しない。

## 現在の機能

- 繰り返す作業を、周期や希望の曜日を付けて項目として管理する
- 実施した日を記録し、次にやる日の目安を出す。一覧は時期の近い順に並ぶ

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

デプロイ先のPCにこのリポジトリを置き、Docker Composeでイメージを作って起動する。このリポジトリの1つ上のフォルダに置く `compose.yaml` の例:

```yaml
services:
  sorosoro-reminder:
    build: ./sorosoro-reminder
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      # SQLiteのファイルを置くデータ用フォルダ。コンテナを作り直しても残るよう、ホストのフォルダをマウントする。
      - ./data/sorosoro-reminder:/data
```

`docker compose up -d --build` で起動し、`http://<PCのアドレス>:8080/` を開く。

- **ログ**: `docker compose logs sorosoro-reminder` で見る。
- **更新**: このリポジトリを `git pull` してから、`compose.yaml` のフォルダで `docker compose up -d --build` を実行する。
