-- ConvoPulse schema. The API also auto-creates these tables via SQLAlchemy;
-- this migration documents the production shape and its indexes.
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS transcripts (
    id            TEXT PRIMARY KEY,
    external_ref  TEXT UNIQUE,
    source        TEXT NOT NULL DEFAULT 'api',
    channel       TEXT NOT NULL DEFAULT 'chat',
    customer_ref  TEXT,
    agent_ref     TEXT,
    content       TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'queued',
    created_at    TIMESTAMP NOT NULL DEFAULT now(),
    analyzed_at   TIMESTAMP
);

CREATE TABLE IF NOT EXISTS analyses (
    id                 TEXT PRIMARY KEY DEFAULT gen_random_uuid()::text,
    transcript_id      TEXT NOT NULL UNIQUE REFERENCES transcripts(id) ON DELETE CASCADE,
    intent             TEXT NOT NULL,
    intent_confidence  DOUBLE PRECISION NOT NULL DEFAULT 0,
    summary            TEXT NOT NULL DEFAULT '',
    action_items       JSONB NOT NULL DEFAULT '[]',
    compliance_signals JSONB NOT NULL DEFAULT '[]',
    engine             TEXT NOT NULL DEFAULT 'rules',
    model              TEXT,
    latency_ms         INTEGER NOT NULL DEFAULT 0,
    created_at         TIMESTAMP NOT NULL DEFAULT now()
);

-- Hot lookup paths: status polling, intent filtering, recent-first listing.
CREATE INDEX IF NOT EXISTS idx_transcripts_status ON transcripts (status);
CREATE INDEX IF NOT EXISTS idx_transcripts_created_at ON transcripts (created_at);
CREATE INDEX IF NOT EXISTS idx_analyses_intent ON analyses (intent);
CREATE INDEX IF NOT EXISTS idx_analyses_signals_gin ON analyses USING GIN (compliance_signals);
