"""Thin Redis list queue. The API LPUSHes jobs; the Go worker BLPOPs them.

Set REDIS_URL=fake:// to swap in an in-memory fakeredis client, which is what
the test-suite and zero-dependency local runs use.
"""
import json
import os

import redis

QUEUE_KEY = "convopulse:jobs"
DLQ_KEY = "convopulse:jobs:dead"

_client = None


def get_client():
    global _client
    if _client is None:
        url = os.environ.get("REDIS_URL", "redis://localhost:6379/0")
        if url.startswith("fake://"):
            import fakeredis
            _client = fakeredis.FakeStrictRedis(decode_responses=True)
        else:
            _client = redis.Redis.from_url(url, decode_responses=True)
    return _client


def reset_client():
    """Tests call this after changing REDIS_URL."""
    global _client
    _client = None


def enqueue(transcript_id: str) -> None:
    get_client().lpush(QUEUE_KEY, json.dumps({
        "transcript_id": transcript_id,
        "attempt": 0,
    }))
