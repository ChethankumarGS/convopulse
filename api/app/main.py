"""ConvoPulse API: transcript ingestion + analysis retrieval."""
from contextlib import asynccontextmanager

from fastapi import Depends, FastAPI, Header, HTTPException, Query
from sqlalchemy import func
from sqlalchemy.orm import Session

from . import config, models, queue, schemas
from .db import engine, get_db


@asynccontextmanager
async def lifespan(app: FastAPI):
    models.Base.metadata.create_all(bind=engine)
    yield


app = FastAPI(
    title="ConvoPulse",
    version="1.0.0",
    description=("AI conversation & transcript intelligence pipeline. "
                 "Ingest customer interactions, extract intent, action items "
                 "and compliance signals."),
    lifespan=lifespan,
)


def require_key(x_api_key: str = Header(default="")):
    if config.API_KEY and x_api_key != config.API_KEY:
        raise HTTPException(status_code=401, detail="invalid or missing API key")


@app.get("/healthz")
def healthz(db: Session = Depends(get_db)):
    db.execute(func.now().select())
    return {"status": "ok"}


@app.post("/v1/transcripts", response_model=schemas.TranscriptAccepted,
          status_code=202, dependencies=[Depends(require_key)])
def ingest_transcript(payload: schemas.TranscriptIn,
                      db: Session = Depends(get_db)):
    # Idempotent ingest: a repeated external_ref returns the original row
    # instead of double-queuing analysis work.
    if payload.external_ref:
        existing = (db.query(models.Transcript)
                    .filter_by(external_ref=payload.external_ref)
                    .one_or_none())
        if existing:
            return schemas.TranscriptAccepted(id=existing.id,
                                              status=existing.status,
                                              deduplicated=True)
    t = models.Transcript(
        external_ref=payload.external_ref,
        source=payload.source,
        channel=payload.channel,
        customer_ref=payload.customer_ref,
        agent_ref=payload.agent_ref,
        content=payload.content,
        status="queued",
    )
    db.add(t)
    db.commit()
    db.refresh(t)
    queue.enqueue(t.id)
    return schemas.TranscriptAccepted(id=t.id, status=t.status)


@app.get("/v1/transcripts/{transcript_id}",
         response_model=schemas.TranscriptOut)
def get_transcript(transcript_id: str, db: Session = Depends(get_db)):
    t = db.get(models.Transcript, transcript_id)
    if not t:
        raise HTTPException(status_code=404, detail="transcript not found")
    return t


@app.get("/v1/transcripts/{transcript_id}/analysis",
         response_model=schemas.AnalysisOut)
def get_analysis(transcript_id: str, db: Session = Depends(get_db)):
    t = db.get(models.Transcript, transcript_id)
    if not t:
        raise HTTPException(status_code=404, detail="transcript not found")
    if not t.analysis:
        raise HTTPException(status_code=404,
                            detail=f"analysis not ready (status={t.status})")
    return t.analysis


@app.get("/v1/analyses", response_model=list[schemas.AnalysisOut])
def list_analyses(intent: str | None = Query(default=None),
                  has_compliance: bool | None = Query(default=None),
                  limit: int = Query(default=50, ge=1, le=200),
                  offset: int = Query(default=0, ge=0),
                  db: Session = Depends(get_db)):
    q = db.query(models.Analysis)
    if intent:
        q = q.filter(models.Analysis.intent == intent)
    rows = (q.order_by(models.Analysis.created_at.desc())
             .offset(offset).limit(limit).all())
    if has_compliance is not None:
        rows = [r for r in rows
                if bool(r.compliance_signals) == has_compliance]
    return rows


@app.get("/v1/stats")
def stats(db: Session = Depends(get_db)):
    total = db.query(func.count(models.Transcript.id)).scalar() or 0
    by_status = dict(db.query(models.Transcript.status,
                              func.count()).group_by(
                                  models.Transcript.status).all())
    by_intent = dict(db.query(models.Analysis.intent,
                              func.count()).group_by(
                                  models.Analysis.intent).all())
    avg_latency = db.query(func.avg(models.Analysis.latency_ms)).scalar()
    flagged = 0
    signal_counts: dict[str, int] = {}
    for signals, in db.query(models.Analysis.compliance_signals).all():
        if signals:
            flagged += 1
            for s in signals:
                signal_counts[s.get("type", "unknown")] = \
                    signal_counts.get(s.get("type", "unknown"), 0) + 1
    return {
        "transcripts_total": total,
        "by_status": by_status,
        "by_intent": by_intent,
        "compliance_flagged": flagged,
        "compliance_signal_counts": signal_counts,
        "avg_analysis_latency_ms": round(avg_latency or 0, 2),
    }
