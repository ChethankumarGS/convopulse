// ConvoPulse worker: consumes analysis jobs from Redis, extracts intent,
// action items and compliance signals, and writes results to PostgreSQL.
package main

import (
	"context"
	"errors"
	"log"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ChethankumarGS/convopulse/worker/internal/analyzer"
	"github.com/ChethankumarGS/convopulse/worker/internal/processor"
	"github.com/ChethankumarGS/convopulse/worker/internal/queue"
	"github.com/ChethankumarGS/convopulse/worker/internal/store"
)

func main() {
	log.SetPrefix("[convopulse-worker] ")

	q := queue.New(redisAddr(), redisPassword(), 0)
	defer q.Close()

	pg, err := store.NewPostgres(mustEnv("DATABASE_URL"))
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pg.Close()

	an := buildAnalyzer()
	log.Printf("analysis engine: %s", an.Name())

	p := &processor.Processor{Queue: q, Store: pg, Analyzer: an, Fetch: pg}

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("listening on %s", queue.MainKey)
	for {
		if ctx.Err() != nil {
			log.Printf("shutting down")
			return
		}
		err := p.ProcessOnce(ctx, 5*time.Second)
		switch {
		case errors.Is(err, queue.ErrEmpty):
			// idle poll, loop again
		case err != nil:
			log.Printf("process: %v", err)
			time.Sleep(time.Second)
		}
	}
}

// buildAnalyzer picks Gemini when GEMINI_API_KEY is present, otherwise the
// deterministic rules engine; LLM failures fall back to rules per job.
func buildAnalyzer() analyzer.Analyzer {
	rules := analyzer.NewRules()
	if key := os.Getenv("GEMINI_API_KEY"); key != "" {
		return analyzer.WithFallback(
			analyzer.NewGemini(key, os.Getenv("GEMINI_MODEL")), rules)
	}
	return rules
}

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("%s is required (e.g. postgres://user:pass@host:5432/convopulse?sslmode=disable)", key)
	}
	return v
}

func redisAddr() string {
	raw := os.Getenv("REDIS_URL")
	if raw == "" {
		return "localhost:6379"
	}
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

func redisPassword() string {
	raw := os.Getenv("REDIS_URL")
	if raw == "" || !strings.Contains(raw, "://") {
		return ""
	}
	if u, err := url.Parse(raw); err == nil && u.User != nil {
		pw, _ := u.User.Password()
		return pw
	}
	return ""
}
