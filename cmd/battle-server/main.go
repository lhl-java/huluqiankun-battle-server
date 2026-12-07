package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/lhl-java/huluqiankun-battle-server/internal/battle"
)

func main() {
	addr := flag.String("addr", envOr("HULI_BATTLE_ADDR", ":19300"), "listen address")
	secret := flag.String("secret", envOr("HULI_SHARED_SECRET", "huli-dev-shared-secret"), "shared internal secret")
	platformURL := flag.String("platform-url", envOr("HULI_PLATFORM_URL", "http://127.0.0.1:19280"), "platform settlement callback base URL")
	tickMs := flag.Int("tick-ms", 100, "authoritative simulation tick interval in milliseconds")
	tlsCert := flag.String("tls-cert", "", "optional TLS certificate for direct WSS")
	tlsKey := flag.String("tls-key", "", "optional TLS private key for direct WSS")
	flag.Parse()

	srv := battle.NewServer(battle.ServerConfig{
		SharedSecret:        *secret,
		PlatformCallbackURL: *platformURL,
		TickInterval:        time.Duration(*tickMs) * time.Millisecond,
	})

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("[huluqiankun-battle-server] listening on %s (platform=%s, tick=%dms)", *addr, *platformURL, *tickMs)
	var err error
	if *tlsCert != "" && *tlsKey != "" {
		err = httpSrv.ListenAndServeTLS(*tlsCert, *tlsKey)
	} else {
		err = httpSrv.ListenAndServe()
	}
	if err != nil {
		log.Fatalf("server exited: %v", err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
