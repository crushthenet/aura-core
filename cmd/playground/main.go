package main

import (
	"context"
	"net/http"
	"os"

	"github.com/crushthenet/aura-core/platform/config"
	"github.com/crushthenet/aura-core/platform/logger"
	"github.com/crushthenet/aura-core/webkit"
)

func main() {
	_ = config.LoadDotEnv()
	log := logger.NewFromEnv(config.String("APP_ENV", "dev"), config.String("LOG_LEVEL", "info"))

	srv := webkit.New(webkit.Config{Logger: log})
	srv.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		_ = webkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "aura-core playground"})
	})

	if err := srv.Run(context.Background()); err != nil {
		log.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}
