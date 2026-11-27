// Package processor is the worker loop: pop a job, analyze, store, retry
// or dead-letter on failure. Kept separate from main so tests can drive it.
package processor

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/ChethankumarGS/convopulse/worker/internal/analyzer"
	"github.com/ChethankumarGS/convopulse/worker/internal/queue"
	"github.com/ChethankumarGS/convopulse/worker/internal/store"
)

// TranscriptFetcher loads transcript content by id (the API owns the row).
type TranscriptFetcher interface {
	FetchContent(ctx context.Context, transcriptID string) (string, error)
}

// StaticFetcher serves tests and demos without a database.
type StaticFetcher map[string]string

func (s StaticFetcher) FetchContent(_ context.Context, id string) (string, error) {
	if c, ok := s[id]; ok {
		return c, nil
	}
	return "", errors.New("transcript not found")
}

type Processor struct {
	Queue    *queue.Queue
	Store    store.Store
	Analyzer analyzer.Analyzer
	Fetch    TranscriptFetcher
}

// ProcessOnce handles a single job, blocking up to popTimeout for one.
func (p *Processor) ProcessOnce(ctx context.Context, popTimeout time.Duration) error {
	job, err := p.Queue.Pop(ctx, popTimeout)
	if err != nil {
		return err
	}
	if err := p.Store.MarkAnalyzing(ctx, job.TranscriptID); err != nil {
		log.Printf("mark analyzing %s: %v", job.TranscriptID, err)
	}
	content, err := p.Fetch.FetchContent(ctx, job.TranscriptID)
	if err != nil {
		return p.fail(ctx, job, err)
	}
	res, err := p.Analyzer.Analyze(ctx, content)
	if err != nil {
		return p.fail(ctx, job, err)
	}
	if err := p.Store.SaveAnalysis(ctx, job.TranscriptID, res); err != nil {
		return p.fail(ctx, job, err)
	}
	log.Printf("analyzed %s intent=%s engine=%s signals=%d items=%d in %dms",
		job.TranscriptID, res.Intent, res.Engine,
		len(res.ComplianceSignals), len(res.ActionItems), res.LatencyMs)
	return nil
}

func (p *Processor) fail(ctx context.Context, job *queue.Job, cause error) error {
	log.Printf("job %s attempt %d failed: %v", job.TranscriptID, job.Attempt, cause)
	if job.Attempt+1 >= queue.MaxAttempts {
		if err := p.Store.MarkFailed(ctx, job.TranscriptID); err != nil {
			log.Printf("mark failed %s: %v", job.TranscriptID, err)
		}
	}
	return p.Queue.Requeue(ctx, job)
}
