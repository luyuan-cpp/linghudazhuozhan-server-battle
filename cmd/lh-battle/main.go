package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/luyuan-cpp/linghudazhuozhan-server-battle/internal/server"
)

func main() {
	addr := strings.TrimSpace(os.Getenv("LH_BATTLE_ADDR"))
	if addr == "" {
		addr = ":19500"
	}
	env := strings.ToLower(strings.TrimSpace(os.Getenv("LH_ENV")))
	secret := strings.TrimSpace(os.Getenv("LH_SHARED_SECRET"))
	if secret == "" {
		if env == "production" {
			log.Fatal("LH_SHARED_SECRET is required when LH_ENV=production")
		}
		secret = "dev-linghudazhuozhan-shared-secret-local-only"
	}
	if env == "production" && (len(secret) < 24 || strings.HasPrefix(secret, "dev-")) {
		log.Fatal("LH_SHARED_SECRET must be >=24 chars and non-dev in production")
	}

	srv := server.NewBattleServer(secret)
	llmEnabled, llmModel := srv.DirectorEnabled()
	log.Printf("[lh-battle] listening on %s (env=%s, llm_slow_brain=%v, model=%q)", addr, env, llmEnabled, llmModel)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if err := httpSrv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
