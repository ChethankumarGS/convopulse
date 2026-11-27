// Package queue wraps the Redis list shared with the Python API:
// jobs are LPUSHed by the API and BLPOPed here. Failed jobs are requeued
// with a bumped attempt count and dead-lettered after MaxAttempts.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	MainKey     = "convopulse:jobs"
	DeadKey     = "convopulse:jobs:dead"
	MaxAttempts = 3
)

type Job struct {
	TranscriptID string `json:"transcript_id"`
	Attempt      int    `json:"attempt"`
}

type Queue struct {
	client *redis.Client
}

func New(addr, password string, db int) *Queue {
	return &Queue{client: redis.NewClient(&redis.Options{
		Addr: addr, Password: password, DB: db,
	})}
}

func NewFromClient(c *redis.Client) *Queue { return &Queue{client: c} }

var ErrEmpty = errors.New("queue empty")

// Pop blocks up to timeout for the next job.
func (q *Queue) Pop(ctx context.Context, timeout time.Duration) (*Job, error) {
	res, err := q.client.BRPop(ctx, timeout, MainKey).Result()
	if errors.Is(err, redis.Nil) {
		return nil, ErrEmpty
	}
	if err != nil {
		return nil, err
	}
	if len(res) != 2 {
		return nil, ErrEmpty
	}
	var j Job
	if err := json.Unmarshal([]byte(res[1]), &j); err != nil {
		return nil, err
	}
	return &j, nil
}

// Requeue puts a failed job back with attempt+1, or dead-letters it.
func (q *Queue) Requeue(ctx context.Context, j *Job) error {
	j.Attempt++
	key := MainKey
	if j.Attempt >= MaxAttempts {
		key = DeadKey
	}
	buf, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return q.client.LPush(ctx, key, buf).Err()
}

func (q *Queue) Close() error { return q.client.Close() }
