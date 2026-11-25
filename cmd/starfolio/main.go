// Starfolio — a small, self-hosted manager for your GitHub stars.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"starfolio/internal/ai"
	"starfolio/internal/api"
	"starfolio/internal/config"
	"starfolio/internal/ghclient"
	"starfolio/internal/logging"
	"starfolio/internal/secretbox"
	"starfolio/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}
	log, closeLog, err := logging.New(logging.Options{
		Dir: cfg.LogDir, Rotate: cfg.LogRotate, Level: cfg.LogLevel,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "logger init error:", err)
		os.Exit(1)
	}
	defer closeLog()

	box, err := secretbox.New(cfg.SessionSecret)
	if err != nil {
		log.Error("init secretbox", "err", err)
		os.Exit(1)
	}
	st, err := store.Open(cfg, log)
	if err != nil {
		log.Error("init database", "err", err)
		os.Exit(1)
	}
	if cfg.SessionSecret == "" {
		log.Warn("SESSION_SECRET 未设置：已使用临时密钥，重启后需要重新登录。生产环境请务必配置。")
		_ = st.DeleteAllSessions()
	}

	aiClient := ai.New(cfg.AI)
	srv := api.New(cfg, st, ghclient.New(cfg.GitHub), aiClient, box, log)
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      5 * time.Minute, // a full star sync can be slow
		IdleTimeout:       60 * time.Second,
	}

	// Auto-sync lives in this process: it keeps running after the browser closes
	// and stops with the server, so no external cron is needed.
	ctx, stopScheduler := context.WithCancel(context.Background())
	defer stopScheduler()
	srv.StartAutoSync(ctx)

	go func() {
		log.Info("Starfolio 已启动",
			"addr", "http://localhost"+cfg.Addr,
			"db", cfg.Driver,
			"oauth", cfg.GitHub.IsConfigured(),
			"ai", aiClient.Enabled(),
			"log_dir", cfg.LogDir,
			"log_rotate", cfg.LogRotate)
		if !cfg.GitHub.IsConfigured() {
			log.Warn("未配置 GitHub OAuth，请复制 .env.example 为 .env 并填写凭据")
		}
		if !aiClient.Enabled() {
			log.Warn("未配置 DEEPSEEK_API_KEY，AI 简介与 AI 分类将不可用")
		}
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server stopped", "err", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	stopScheduler() // stop scheduling new auto syncs before the DB goes away
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutCtx); err != nil {
		log.Error("graceful shutdown failed", "err", err)
	}
	log.Info("bye")
}
