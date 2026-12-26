package logging

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	fileMaxSizeMB  = 50
	fileMaxAgeDays = 90
	// 大量アクセスでディスクを使い切らないための上限。日次の 90 個より十分大きくしておく。
	fileMaxBackups = 200
)

// EnableFile は、既定の slog の出力を標準エラーに加えて path にも書くようにする。
// lumberjack は複数プロセスからの書き込みに対応しないため、サーバプロセスだけで呼ぶこと。
func EnableFile(path string) error {
	// lumberjack は初回の書き込みまでファイルを開かず、slog は書き込みエラーを捨てる。
	// 権限不足などに気づけるよう、ここで開けることを確かめる。
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	file := newRotatingFile(path)
	// MultiWriter は最初のエラーで止まる。ファイルに書けなくても標準エラーには残るよう、この順にする。
	slog.SetDefault(slog.New(slog.NewJSONHandler(io.MultiWriter(os.Stderr, file), nil)))
	go rotateDaily(file)
	return nil
}

func newRotatingFile(path string) *lumberjack.Logger {
	return &lumberjack.Logger{
		Filename:   path,
		MaxSize:    fileMaxSizeMB,
		MaxAge:     fileMaxAgeDays,
		MaxBackups: fileMaxBackups,
		Compress:   true,
	}
}

// rotateDaily は毎日 0 時（UTC）にファイルを切り替える。
// lumberjack 自身はサイズ超過でしか切り替えず、アクセスが少ないと古い行が消えないため。
func rotateDaily(file *lumberjack.Logger) {
	for {
		time.Sleep(untilNextRotation(time.Now()))
		if err := file.Rotate(); err != nil {
			slog.Error("log rotation failed")
		}
	}
}

func untilNextRotation(now time.Time) time.Duration {
	return now.Truncate(24 * time.Hour).Add(24 * time.Hour).Sub(now)
}
