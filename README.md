# ConvoPulse — AI Conversation & Transcript Intelligence Pipeline

ConvoPulse ingests customer-support conversations (calls, chats, emails) and
turns them into structured intelligence: **intent**, **action items** and
**compliance signals**, stored in PostgreSQL and queryable over a REST API.

## Architecture

```
                ┌────────────┐   LPUSH   ┌───────┐   BLPOP   ┌──────────────┐
 transcripts →  │ FastAPI    │ ────────▶ │ Redis │ ────────▶ │ Golang       │
  (REST)        │ ingest API │           │ queue │           │ analyzer     │
                └─────┬──────┘           └───────┘           │ worker       │
                      │                                      └──────┬───────┘
                      ▼                                             ▼
                ┌─────────────────────── PostgreSQL ───────────────────────┐
                │ transcripts (status, content) · analyses (intent, items, │
                │ compliance signals, engine, latency)                     │
                └──────────────────────────────────────────────────────────┘
```

- **API (Python / FastAPI)** — ingestion, idempotency on `external_ref`,
  retrieval, filtering and stats. SQLAlchemy models, portable JSON that maps
  to JSONB on PostgreSQL.
- **Worker (Golang)** — concurrent queue consumer with retry and
  dead-lettering (`convopulse:jobs:dead`) after 3 failed attempts.
- **Analysis engines** — a deterministic rules engine that runs fully
  offline (default), and an optional Gemini engine (`GEMINI_API_KEY`) that
  returns strict-JSON output and falls back to rules per job on any LLM
  error, so a job never dies because the model is unreachable.
- **Compliance detection** — payment-card numbers validated with the Luhn
  checksum (masked in evidence), government-ID patterns, profanity, legal
  threats, regulatory references (GDPR/RBI/PCI-DSS/…), customer hardship
  and agent commitments.

## Quick start (Docker)

```bash
cp .env.example .env
docker compose up --build
```

The API listens on `http://localhost:8000` (docs at `/docs`). Seed the five
sample conversations:

```bash
python scripts/seed.py http://localhost:8000
```

### Without Docker

```bash
cd api && pip install -r requirements-dev.txt
REDIS_URL=fake:// uvicorn app.main:app --reload   # SQLite + in-memory queue
cd worker && go run ./cmd/worker                   # needs Postgres + Redis
```

## API

| Method | Path                              | Purpose                                  |
|--------|-----------------------------------|------------------------------------------|
| POST   | `/v1/transcripts`                 | Ingest a transcript (202, deduplicates on `external_ref`) |
| GET    | `/v1/transcripts/{id}`            | Transcript + processing status           |
| GET    | `/v1/transcripts/{id}/analysis`   | Intent, action items, compliance signals |
| GET    | `/v1/analyses?intent=&has_compliance=` | Filter analyzed conversations      |
| GET    | `/v1/stats`                       | Totals by status/intent, compliance counts, avg latency |
| GET    | `/healthz`                        | Liveness + DB check                      |

### Example

```bash
curl -X POST http://localhost:8000/v1/transcripts \
  -H 'Content-Type: application/json' \
  -d '{"channel": "call", "content": "Customer: I was charged twice and I want a refund.\nAgent: I will raise a refund request today."}'
```

```json
{
  "intent": "refund_request",
  "intent_confidence": 0.68,
  "summary": "I was charged twice and I want a refund.",
  "action_items": [{"text": "I will raise a refund request today", "owner": "agent"}],
  "compliance_signals": [{"type": "agent_commitment", "severity": "medium",
                          "evidence": "I will raise a refund request today"}],
  "engine": "rules",
  "latency_ms": 0
}
```

## What is measured vs what is not

Honest engineering notes:

- The rules engine analyzes a typical support transcript in **~0.13 ms**
  (local Go benchmark, `BenchmarkAnalyzeRules`).
- **17 automated tests** (7 Python/pytest for the API, 10 Go tests covering
  intent classification, action-item extraction, compliance detection,
  queue retry/dead-letter behavior and the end-to-end job pipeline).
- The LLM engine is wired and schema-validated, but the default deployment
  runs the rules engine with zero external calls.
- The `docker compose` stack (Postgres 16 + Redis 7 + API + worker) is the
  production-shaped run path; the automated suites run against SQLite,
  fakeredis and miniredis.

## Layout

```
api/                 FastAPI ingestion service (Python)
  app/               config, db, models, queue, schemas, routes
  tests/             pytest suite (SQLite + fakeredis)
worker/              analysis worker (Go)
  cmd/worker/        entrypoint
  internal/analyzer/ rules engine, Gemini engine, fallback
  internal/queue/    Redis list queue, retry + DLQ
  internal/store/    PostgreSQL store (+ in-memory test store)
  internal/processor/job pipeline (pop → analyze → save)
db/migrations/       production schema + indexes
samples/             realistic sample conversations
scripts/seed.py      seeds samples into a running API
```
