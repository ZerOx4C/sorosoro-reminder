package config

import "os"

// Config はアプリケーション全体の設定。環境変数から読み込む。
type Config struct {
	// Addr は待ち受けアドレス(SOROSORO_ADDR、既定 ":8080")。
	Addr string
	// DevMode がtrueのとき、画面ファイルをembedではなくディスクから配信する(DEV_MODE=1)。
	DevMode bool
	// DataDir はデータ用フォルダ(SOROSORO_DATA_DIR、既定 "data")。SQLiteのファイルを置く。相対パスは作業フォルダから数える。
	DataDir string
}

// Load は環境変数から設定を読み込む。
func Load() Config {
	return Config{
		Addr:    getEnv("SOROSORO_ADDR", ":8080"),
		DevMode: os.Getenv("DEV_MODE") == "1",
		DataDir: getEnv("SOROSORO_DATA_DIR", "data"),
	}
}

// getEnv は環境変数の値を返す。未設定または空文字のときはfallbackを返す。
func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
