package main

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/adortb/adortb-dpa/internal/api"
	"github.com/adortb/adortb-dpa/internal/auction"
	"github.com/adortb/adortb-dpa/internal/audience"
	"github.com/adortb/adortb-dpa/internal/catalog"
	"github.com/adortb/adortb-dpa/internal/pixel"
	tmpl "github.com/adortb/adortb-dpa/internal/template"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	dsn := getEnv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/adortb_dpa?sslmode=disable")
	addr := getEnv("LISTEN_ADDR", ":8106")

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		logger.Error("open db", "error", err)
		os.Exit(1)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		logger.Error("ping db", "error", err)
		os.Exit(1)
	}

	// 初始化各层组件
	feedStore := catalog.NewFeedStore(db)
	productStore := catalog.NewProductStore(db)
	updater := catalog.NewUpdater(feedStore, productStore, catalog.UpdaterConfig{})

	collector := pixel.NewCollector(db, pixel.CollectorConfig{})
	userProds := pixel.NewUserProductStore(db)

	templateStore := tmpl.NewTemplateStore(db)
	renderer := tmpl.NewRenderer()

	campaignStore := auction.NewCampaignStore(db)
	retargeter := audience.NewRetargetingEngine(db)
	matcher := auction.NewDPAMatcher(campaignStore, productStore, templateStore, retargeter, renderer)

	handler := api.NewHandler(
		feedStore, updater, collector, userProds,
		matcher, templateStore, renderer, campaignStore,
	)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	mux.Handle("/metrics", promhttp.Handler())

	// 后台 feed 同步
	go runFeedUpdater(updater, logger)

	srv := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
	}

	go func() {
		logger.Info("dpa server starting", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("shutting down")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutCancel()

	if err := collector.Stop(shutCtx); err != nil {
		logger.Error("flush collector", "error", err)
	}
	srv.Shutdown(shutCtx) //nolint
	db.Close()
}

func runFeedUpdater(updater *catalog.Updater, logger *slog.Logger) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		if err := updater.RunOnce(ctx); err != nil {
			logger.Error("feed update cycle", "error", err)
		}
		cancel()
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
