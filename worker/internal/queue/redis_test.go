package queue

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func testQueue(t *testing.T) (*Queue, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	c := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	return NewFromClient(c), c
}

func TestPopEmptyTimesOut(t *testing.T) {
	q, _ := testQueue(t)
	_, err := q.Pop(context.Background(), 50*time.Millisecond)
	if err != ErrEmpty {
		t.Fatalf("err = %v, want ErrEmpty", err)
	}
}

func TestRequeueBumpsAttemptAndDeadLetters(t *testing.T) {
	q, c := testQueue(t)
	ctx := context.Background()
	job := &Job{TranscriptID: "t-1", Attempt: 0}

	if err := q.Requeue(ctx, job); err != nil {
		t.Fatal(err)
	}
	got, err := q.Pop(ctx, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got.Attempt != 1 || got.TranscriptID != "t-1" {
		t.Fatalf("got %+v", got)
	}

	// drive it to the dead-letter queue
	for i := 0; i < MaxAttempts-1; i++ {
		if err := q.Requeue(ctx, got); err != nil {
			t.Fatal(err)
		}
	}
	if n := int(c.LLen(ctx, DeadKey).Val()); n != 1 {
		t.Fatalf("dead queue len = %d", n)
	}
}
