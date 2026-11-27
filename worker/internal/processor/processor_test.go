package processor

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/ChethankumarGS/convopulse/worker/internal/analyzer"
	"github.com/ChethankumarGS/convopulse/worker/internal/queue"
	"github.com/ChethankumarGS/convopulse/worker/internal/store"
)

type failingFetcher struct{}

func (failingFetcher) FetchContent(_ context.Context, id string) (string, error) {
	return "", context.DeadlineExceeded
}

func setup(t *testing.T) (*Processor, *store.Memory, *miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	q := queue.NewFromClient(c)
	mem := store.NewMemory()
	p := &Processor{
		Queue:    q,
		Store:    mem,
		Analyzer: analyzer.NewRules(),
		Fetch: StaticFetcher{
			"t-1": "Customer: I was charged twice and I want a refund.\nAgent: I will raise the refund request today.",
		},
	}
	return p, mem, mr, c
}

func push(t *testing.T, mr *miniredis.Miniredis, id string, attempt int) {
	t.Helper()
	buf, _ := json.Marshal(queue.Job{TranscriptID: id, Attempt: attempt})
	if _, err := mr.Lpush(queue.MainKey, string(buf)); err != nil {
		t.Fatal(err)
	}
}

func TestProcessOnceEndToEnd(t *testing.T) {
	p, mem, mr, _ := setup(t)
	push(t, mr, "t-1", 0)

	if err := p.ProcessOnce(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	res := mem.Saved["t-1"]
	if res == nil {
		t.Fatal("nothing saved")
	}
	if res.Intent != "refund_request" {
		t.Fatalf("intent = %s", res.Intent)
	}
	if mem.Status["t-1"] != "analyzed" {
		t.Fatalf("status = %s", mem.Status["t-1"])
	}
	if len(res.ActionItems) == 0 {
		t.Fatal("expected action items")
	}
}

func TestFailureRetriesThenDeadLetters(t *testing.T) {
	p, mem, mr, c := setup(t)
	p.Fetch = failingFetcher{}

	push(t, mr, "t-bad", 0)
	for i := 0; i < queue.MaxAttempts; i++ {
		if err := p.ProcessOnce(context.Background(), time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if int(c.LLen(context.Background(), queue.DeadKey).Val()) != 1 {
		t.Fatalf("dead queue len = %d", int(c.LLen(context.Background(), queue.DeadKey).Val()))
	}
	if mem.Status["t-bad"] != "failed" {
		t.Fatalf("status = %s", mem.Status["t-bad"])
	}
}
