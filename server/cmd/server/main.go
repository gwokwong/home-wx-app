package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"familyhandover/internal/clock"
	"familyhandover/internal/config"
	"familyhandover/internal/handler"
	"familyhandover/internal/service"
	"familyhandover/internal/store"
	"familyhandover/internal/wechat"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) == 2 && os.Args[1] == "--check-config" {
		if _, err := config.Load(); err != nil {
			log.Error("configuration invalid", "error", err)
			os.Exit(1)
		}
		log.Info("configuration valid; database connection not checked")
		return
	}
	if e := run(log); e != nil {
		log.Error("server stopped", "error", e)
		os.Exit(1)
	}
}
func run(log *slog.Logger) error {
	if e := clock.Init(); e != nil {
		return e
	}
	cfg, e := config.Load()
	if e != nil {
		return e
	}
	if cfg.Auth.JWTSecret == "" {
		raw := make([]byte, 32)
		if _, e = rand.Read(raw); e != nil {
			return e
		}
		cfg.Auth.JWTSecret = hex.EncodeToString(raw)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, e := store.Open(ctx, cfg.MySQL.DSN, cfg.MySQL.MaxOpen, cfg.MySQL.MaxIdle, cfg.MySQL.MaxLifetime)
	if e != nil {
		return e
	}
	defer db.Close()
	if cfg.MySQL.AutoMigrate {
		if e = store.Migrate(ctx, db, log); e != nil {
			return e
		}
	}
	idem := store.NewIdem(db)
	wx := wechat.New(cfg, db, log)
	svc := service.New(cfg, db, wx, idem, log)
	h := handler.New(svc, cfg, db, log)
	server := &http.Server{Addr: cfg.HTTP.Addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	listener, err := net.Listen("tcp", cfg.HTTP.Addr)
	if err != nil {
		return err
	}
	schedulerCtx, cancelScheduler := context.WithCancel(ctx)
	schedulerDone := make(chan struct{})
	go func() { defer close(schedulerDone); svc.RunScheduler(schedulerCtx) }()
	defer func() { cancelScheduler(); <-schedulerDone }()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	log.Info("family handover ready", "address", cfg.HTTP.Addr, "demo", h.Demo())
	e = server.Serve(listener)
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
