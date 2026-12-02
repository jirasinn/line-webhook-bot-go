// Command server runs the LINE webhook bot.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jirasinn/line-webhook-bot-go/internal/bot"
	"github.com/jirasinn/line-webhook-bot-go/internal/gold"
	"github.com/jirasinn/line-webhook-bot-go/internal/line"
	"github.com/jirasinn/line-webhook-bot-go/internal/notify"
	"github.com/jirasinn/line-webhook-bot-go/internal/storage"
	"github.com/jirasinn/line-webhook-bot-go/internal/webhook"
)

const dedupeTTL = 24 * time.Hour

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	secret, err := requiredEnv("LINE_CHANNEL_SECRET")
	if err != nil {
		return err
	}
	token, err := requiredEnv("LINE_CHANNEL_ACCESS_TOKEN")
	if err != nil {
		return err
	}
	port := envOr("PORT", "8080")
	cardURL := envOr("CARD_BUTTON_URL", "https://example.com")

	// Stop on Ctrl+C / SIGTERM (docker stop sends SIGTERM).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Pick backends. Default = in-memory. Setting MONGO_URI / REDIS_ADDR switches
	// that part to the real database. If you ask for a database and it is not
	// reachable we stop at startup instead of silently falling back to memory:
	// a bot that thinks it is saving to Mongo but is not would be worse.
	var store bot.Store = bot.NewMemoryStore()
	var deduper bot.Deduper = bot.NewMemoryDeduper(dedupeTTL)

	if uri := os.Getenv("MONGO_URI"); uri != "" {
		ms, err := storage.NewMongoStore(ctx, uri, envOr("MONGO_DB", "linebot"))
		if err != nil {
			return err
		}
		defer func() { _ = ms.Close(context.WithoutCancel(ctx)) }()
		store = ms
		log.Info("message store: mongodb")
	} else {
		log.Info("message store: in-memory (set MONGO_URI to use MongoDB)")
	}

	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		rd, err := storage.NewRedisDeduper(ctx, addr, os.Getenv("REDIS_PASSWORD"), dedupeTTL)
		if err != nil {
			return err
		}
		defer func() { _ = rd.Close() }()
		deduper = rd
		log.Info("dedupe: redis")
	} else {
		log.Info("dedupe: in-memory (set REDIS_ADDR to use Redis)")
	}

	lineClient := line.NewClient(token)
	if baseURL := os.Getenv("LINE_API_BASE_URL"); baseURL != "" {
		lineClient.BaseURL = baseURL
	}

	defaultUserID := os.Getenv("LINE_DEFAULT_USER_ID")
	var goldCtrl bot.GoldController
	if goldBase := os.Getenv("GOLD_API_BASE_URL"); goldBase != "" {
		goldCtrl = gold.NewClient(goldBase)
		log.Info("2-way gold-quant-terminal control enabled", "url", goldBase)
	}

	b := bot.New(lineClient, deduper, store, bot.Config{
		CardButtonURL: cardURL,
		Gold:          goldCtrl,
		OwnerUserID:   defaultUserID,
	}, log)
	hook := webhook.NewHandler(secret, b, log)
	notifier := notify.NewHandler(
		lineClient,
		defaultUserID,
		os.Getenv("NOTIFY_API_KEY"),
		log,
	)

	mux := http.NewServeMux()
	mux.Handle("/webhook", hook)
	mux.Handle("/api/notify", notifier)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second, // protects against slow-header attacks
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		// ListenAndServe only returns on failure here (e.g. port already in use).
		return err
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("shutdown: %w", err)
	}
	hook.Wait() // let in-flight replies finish BEFORE the deferred DB closes run
	return nil
}

func requiredEnv(key string) (string, error) {
	v := os.Getenv(key)
	if v == "" {
		return "", fmt.Errorf("missing required env var %s", key)
	}
	return v, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
