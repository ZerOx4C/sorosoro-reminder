# sorosoro-reminder

家庭内LAN限定・個人利用の、繰り返す作業(フィルター交換など)の前回実施日と周期を記録し、そろそろやる時期の項目を知らせるWebアプリ。Dockerで動かすPCにデプロイして常時稼働させる想定。

## 現在の機能

- 仮のトップページだけ(項目の登録と一覧の機能はこれから作る)

## 必要環境

- Go 1.26 以上
- make(Git Bash または WSL から実行)

## セットアップ・開発時の起動

引数なしの `make`(または `make help`)でターゲットの一覧が出る。開発起動は `make run` を明示する。

```bash
make run
```

`http://localhost:8084/` を開く。HTML/JSは保存するだけで反映され、Goのコードを変えたときは再起動する。

環境変数で設定を変えられる。

| 変数 | 既定値 | 内容 |
|---|---|---|
| `SOROSORO_ADDR` | `:8080` | 待ち受けアドレス。`make run` では `:8084` |
| `DEV_MODE` | (未設定) | `1` のとき画面ファイルをディスクから配信する。`make run` では自動で `1` |
| `SOROSORO_DATA_DIR` | `data` | SQLiteのファイルを置くフォルダ。相対パスは起動したときの作業フォルダから数える。Dockerのイメージでは `/data`。今はまだ何も保存しない |

## Windowsでの稼働(Dockerでの稼働に移るまでのつなぎ)

1. `make build-win` を実行すると `bin/sorosoro-reminder-windows.exe` ができる。動かしている間は上書きできないので、先に止めておく。
2. 任意のフォルダへコピーして実行する。画面はexeに含まれているので、コピーするのはexe1つだけでよい。コンソールウィンドウは出ず、バックグラウンドで動く。データは、起動したときの作業フォルダ(エクスプローラーやショートカットから起動すると、ふつうはexeのフォルダ)の `data` フォルダに置かれる。
3. 初回起動時のWindowsファイアウォールの確認で「プライベートネットワーク」を許可すると、LAN内のほかの端末から `http://<PCのIPアドレス>:8080/` で使える。ほかのアプリが `:8080` を使っているときは、`SOROSORO_ADDR` で別のポートを指定する。
4. 開発用の `make run` は `:8084` で待ち受けるので、このexe(`:8080`)と同時に動かせる。

- **ログ**: コンソールが無いので、ログはどこにも出ない。ブラウザで開けないときは、ポートがほかのアプリと重なっていないか確かめる。
- **止め方**: ウィンドウが無いので、タスクマネージャーの「詳細」タブで `sorosoro-reminder-windows.exe` を選んで「タスクの終了」を押すか、`taskkill /F /IM sorosoro-reminder-windows.exe` を実行する。
- **ログオン時の自動起動**: `Win+R` で `shell:startup` を開き、exeのショートカットを置く。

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
