# 開発起動の入口。Git Bash/WSLのshで実行する前提。

# 引数なしのmakeで開発サーバーが起動しないよう、ターゲットの一覧を出す。
.DEFAULT_GOAL := help

.PHONY: run help

# 開発起動。本番と同じDockerfileでイメージを作り、コンテナで動かす。-itで起動するので端末から実行する。Ctrl+Cで止めると--rmでコンテナが消える。
# ホストの8084番につなぎ、同じPCで開発するほかのアプリの開発起動とポートを分ける。データはリポジトリ直下のdataに置く。
# -vのホストのパスは$(CURDIR)で書く。「D:/…」の形ならGit Bashのパス変換で書き換わらないが、$(PWD)の「/d/…」の形は壊れる。
# 端末からクリックして開けるよう、起動の直前に開くURLを出す。
DEV_PORT := 8084

run: ## 開発起動(Docker、:8084)
	docker build -t sorosoro-reminder .
	@echo "http://localhost:$(DEV_PORT)/"
	docker run --rm -it -p $(DEV_PORT):8080 -v "$(CURDIR)/data:/data" sorosoro-reminder

# ターゲット行末尾の「## 説明」を拾って一覧にする。ターゲットを増やしてもここは書き換えない。
help: ## ターゲットの一覧を表示する
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  %-10s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
