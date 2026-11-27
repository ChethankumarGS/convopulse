import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from fastapi.testclient import TestClient

from app import models, queue
from app.db import SessionLocal
from app.main import app

client = TestClient(app)

SAMPLE = ("Agent: Thanks for calling, how can I help?\n"
          "Customer: I was charged twice on my credit card this month and "
          "I want a refund.\n"
          "Agent: I am sorry about that. I will raise a refund request "
          "right away and call you back tomorrow.")


def test_healthz():
    r = client.get("/healthz")
    assert r.status_code == 200
    assert r.json()["status"] == "ok"


def test_ingest_queues_job():
    r = client.post("/v1/transcripts", json={
        "channel": "call",
        "customer_ref": "cust-1",
        "content": SAMPLE,
    })
    assert r.status_code == 202
    body = r.json()
    assert body["status"] == "queued"
    assert body["deduplicated"] is False

    jobs = queue.get_client().lrange(queue.QUEUE_KEY, 0, -1)
    assert len(jobs) == 1
    assert body["id"] in jobs[0]


def test_ingest_validates_channel_and_content():
    r = client.post("/v1/transcripts",
                    json={"channel": "fax", "content": "hi"})
    assert r.status_code == 422
    r = client.post("/v1/transcripts",
                    json={"channel": "chat", "content": ""})
    assert r.status_code == 422


def test_ingest_is_idempotent_on_external_ref():
    payload = {"external_ref": "crm-9001", "channel": "chat",
               "content": SAMPLE}
    first = client.post("/v1/transcripts", json=payload)
    second = client.post("/v1/transcripts", json=payload)
    assert first.status_code == 202
    assert second.status_code == 202
    assert first.json()["id"] == second.json()["id"]
    assert second.json()["deduplicated"] is True
    # only one analysis job was queued
    assert queue.get_client().llen(queue.QUEUE_KEY) == 1


def test_get_transcript_and_missing_analysis():
    tid = client.post("/v1/transcripts",
                      json={"content": SAMPLE}).json()["id"]
    r = client.get(f"/v1/transcripts/{tid}")
    assert r.status_code == 200
    assert r.json()["status"] == "queued"

    r = client.get(f"/v1/transcripts/{tid}/analysis")
    assert r.status_code == 404
    assert "not ready" in r.json()["detail"]

    assert client.get("/v1/transcripts/nope").status_code == 404


def _store_analysis(transcript_id: str, intent: str = "refund_request",
                    signals: list | None = None, latency: int = 3):
    db = SessionLocal()
    try:
        t = db.get(models.Transcript, transcript_id)
        t.status = "analyzed"
        db.add(models.Analysis(
            transcript_id=transcript_id,
            intent=intent,
            intent_confidence=0.87,
            summary="Customer was double-charged and wants a refund.",
            action_items=[{"text": "raise a refund request",
                           "owner": "agent"}],
            compliance_signals=signals or [],
            engine="rules",
            model=None,
            latency_ms=latency,
        ))
        db.commit()
    finally:
        db.close()


def test_analysis_roundtrip_and_filters():
    tid1 = client.post("/v1/transcripts",
                       json={"content": SAMPLE}).json()["id"]
    tid2 = client.post("/v1/transcripts",
                       json={"content": "Customer: what are your "
                                        "support hours?"}).json()["id"]
    _store_analysis(tid1, signals=[{"type": "refund_promise",
                                    "severity": "medium",
                                    "evidence": "I will raise a refund"}])
    _store_analysis(tid2, intent="general_inquiry", latency=5)

    r = client.get(f"/v1/transcripts/{tid1}/analysis")
    assert r.status_code == 200
    body = r.json()
    assert body["intent"] == "refund_request"
    assert body["action_items"][0]["owner"] == "agent"
    assert body["compliance_signals"][0]["type"] == "refund_promise"

    r = client.get("/v1/analyses", params={"intent": "refund_request"})
    assert len(r.json()) == 1
    r = client.get("/v1/analyses", params={"has_compliance": "true"})
    assert len(r.json()) == 1
    r = client.get("/v1/analyses", params={"has_compliance": "false"})
    assert len(r.json()) == 1


def test_stats_aggregation():
    tid = client.post("/v1/transcripts",
                      json={"content": SAMPLE}).json()["id"]
    _store_analysis(tid, signals=[{"type": "legal_threat",
                                   "severity": "high",
                                   "evidence": "I will sue"}])
    r = client.get("/v1/stats")
    assert r.status_code == 200
    body = r.json()
    assert body["transcripts_total"] == 1
    assert body["by_status"] == {"analyzed": 1}
    assert body["by_intent"] == {"refund_request": 1}
    assert body["compliance_flagged"] == 1
    assert body["compliance_signal_counts"] == {"legal_threat": 1}
    assert body["avg_analysis_latency_ms"] == 3.0
