# ビルドステージ。ホストにGoの環境が無くても、composeからbuildするだけでイメージが作れるようにする。
FROM golang:1.26 AS build
WORKDIR /src

# 依存だけを先に取得し、ソースを変えたときもこの層のキャッシュを使えるようにする。
# 外部依存がまだ無く go.sum が無いので、go.mod だけを写す。依存を足して go.sum ができたら、ここに足す。
COPY go.mod ./
RUN go mod download

COPY . .
# GOOS・GOARCHは指定せず、ビルドしたPCに合わせる。-trimpathと-ldflags="-s -w"で、ビルドしたPCのパスとシンボルを除く。
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/sorosoro-reminder ./cmd/server

# 実行ステージ。静的バイナリ1つで動くので、バイナリだけを入れる。
FROM scratch
COPY --from=build /out/sorosoro-reminder /sorosoro-reminder

# SQLiteのファイルを置くデータ用フォルダ。composeでボリュームをここにマウントする。
ENV SOROSORO_DATA_DIR=/data

EXPOSE 8080

# USERは指定せず、rootのままにする。
ENTRYPOINT ["/sorosoro-reminder"]
