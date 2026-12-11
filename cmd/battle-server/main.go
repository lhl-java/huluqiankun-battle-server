package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/lhl-java/huluqiankun-battle-server/internal/battle"
)

func main() {
	addr := flag.String("addr", envOr("HULI_BATTLE_ADDR", ":19300"), "listen address")
	secret := flag.String("secret", envOr("HULI_SHARED_SECRET", "huli-dev-shared-secret"), "shared internal secret")
	platformURL := flag.String("platform-url", envOr("HULI_PLATFORM_URL", "http://127.0.0.1:19280"), "platform settlement callback base URL")
	tickMs := flag.Int("tick-ms", 100, "authoritative simulation tick interval in milliseconds")
	llmURL := flag.String("ai-llm-url", envOr("HULI_AI_LLM_URL", ""), "optional free OpenAI-compatible LLM chat completions URL (e.g. Ollama http://127.0.0.1:11434/v1/chat/completions)")
	llmModel := flag.String("ai-llm-model", envOr("HULI_AI_LLM_MODEL", "qwen2.5:3b"), "optional LLM model name for slow-brain tactical director")
	llmKey := flag.String("ai-llm-key", envOr("HULI_AI_LLM_API_KEY", ""), "optional Bearer API key (omit for local Ollama)")
	llmScope := flag.String("ai-llm-scope", envOr("HULI_AI_LLM_SCOPE", "boss_or_vow"), "external LLM trigger scope: boss_or_vow (default, saves free RPM) or all")
	llmMaxRPM := flag.Int("ai-llm-max-rpm", envIntOr("HULI_AI_LLM_MAX_RPM", 20), "process-wide max external LLM calls per minute")
	llmTimeoutMs := flag.Int("ai-llm-timeout-ms", envIntOr("HULI_AI_LLM_TIMEOUT_MS", 2500), "async LLM director timeout in milliseconds")
	llmCooldownMs := flag.Int("ai-llm-cooldown-ms", envIntOr("HULI_AI_LLM_COOLDOWN_MS", 9000), "minimum cooldown between async LLM director calls per room")
	tlsCert := flag.String("tls-cert", "", "optional TLS certificate for direct WSS")
	tlsKey := flag.String("tls-key", "", "optional TLS private key for direct WSS")
	flag.Parse()

	srv := battle.NewServer(battle.ServerConfig{
		SharedSecret:        *secret,
		PlatformCallbackURL: *platformURL,
		TickInterval:        time.Duration(*tickMs) * time.Millisecond,
		LLMDirector: battle.LLMDirectorConfig{
			EndpointURL: *llmURL,
			Model:       *llmModel,
			APIKey:      *llmKey,
			Scope:       *llmScope,
			MaxRPM:      *llmMaxRPM,
			Timeout:     time.Duration(*llmTimeoutMs) * time.Millisecond,
			Cooldown:    time.Duration(*llmCooldownMs) * time.Millisecond,
		},
	})

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	aiMode := "utility_local"
	if *llmURL != "" {
		aiMode = "utility_plus_llm(" + *llmModel + ",scope=" + *llmScope + ",maxRpm=" + strconv.Itoa(*llmMaxRPM) + ")"
	}
	log.Printf("[huluqiankun-battle-server] listening on %s (platform=%s, tick=%dms, ai=%s)", *addr, *platformURL, *tickMs, aiMode)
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

func envIntOr(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}
