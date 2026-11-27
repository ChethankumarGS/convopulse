// Package store persists analysis results in the same PostgreSQL schema the
// API reads, and exposes a Memory implementation for tests.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"time"

	_ "github.com/lib/pq"

	"github.com/ChethankumarGS/convopulse/worker/internal/analyzer"
)

type Store interface {
	MarkAnalyzing(ctx context.Context, transcriptID string) error
	SaveAnalysis(ctx context.Context, transcriptID string, r *analyzer.Result) error
	MarkFailed(ctx context.Context, transcriptID string) error
}

type Postgres struct {
	db *sql.DB
}

func NewPostgres(dsn string) (*Postgres, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		return nil, err
	}
	return &Postgres{db: db}, nil
}

func (p *Postgres) MarkAnalyzing(ctx context.Context, id string) error {
	_, err := p.db.ExecContext(ctx,
		`UPDATE transcripts SET status='analyzing' WHERE id=$1`, id)
	return err
}

func (p *Postgres) SaveAnalysis(ctx context.Context, id string, r *analyzer.Result) error {
	items, err := json.Marshal(r.ActionItems)
	if err != nil {
		return err
	}
	signals, err := json.Marshal(r.ComplianceSignals)
	if err != nil {
		return err
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO analyses (id, transcript_id, intent, intent_confidence,
			summary, action_items, compliance_signals, engine, model,
			latency_ms, created_at)
		VALUES (gen_random_uuid()::text, $1, $2, $3, $4, $5, $6, $7, $8, $9, now())
		ON CONFLICT (transcript_id) DO UPDATE SET
			intent = EXCLUDED.intent,
			intent_confidence = EXCLUDED.intent_confidence,
			summary = EXCLUDED.summary,
			action_items = EXCLUDED.action_items,
			compliance_signals = EXCLUDED.compliance_signals,
			engine = EXCLUDED.engine,
			model = EXCLUDED.model,
			latency_ms = EXCLUDED.latency_ms`,
		id, r.Intent, r.IntentConfidence, r.Summary, items, signals,
		r.Engine, nullString(r.Model), r.LatencyMs); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE transcripts SET status='analyzed', analyzed_at=now()
		WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Postgres) MarkFailed(ctx context.Context, id string) error {
	_, err := p.db.ExecContext(ctx,
		`UPDATE transcripts SET status='failed' WHERE id=$1`, id)
	return err
}

func (p *Postgres) Close() error { return p.db.Close() }

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Memory is an in-memory Store used by worker tests.
type Memory struct {
	mu     sync.Mutex
	Saved  map[string]*analyzer.Result
	Status map[string]string
}

func NewMemory() *Memory {
	return &Memory{Saved: map[string]*analyzer.Result{}, Status: map[string]string{}}
}

func (m *Memory) MarkAnalyzing(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Status[id] = "analyzing"
	return nil
}

func (m *Memory) SaveAnalysis(_ context.Context, id string, r *analyzer.Result) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Saved[id] = r
	m.Status[id] = "analyzed"
	return nil
}

func (m *Memory) MarkFailed(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Status[id] = "failed"
	return nil
}

// FetchContent loads transcript text so the worker never needs the API.
func (p *Postgres) FetchContent(ctx context.Context, id string) (string, error) {
	var content string
	err := p.db.QueryRowContext(ctx,
		`SELECT content FROM transcripts WHERE id=$1`, id).Scan(&content)
	return content, err
}
