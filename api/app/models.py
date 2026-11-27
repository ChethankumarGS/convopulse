import datetime
import uuid

from sqlalchemy import (Column, DateTime, Float, ForeignKey, Integer, String,
                        Text)
from sqlalchemy.dialects.postgresql import JSONB
from sqlalchemy.orm import relationship
from sqlalchemy.types import JSON

from .db import Base

# Portable JSON column: real JSONB on PostgreSQL, plain JSON elsewhere.
JsonColumn = JSON().with_variant(JSONB, "postgresql")


def _uuid() -> str:
    return str(uuid.uuid4())


def _utcnow() -> datetime.datetime:
    return datetime.datetime.now(datetime.timezone.utc).replace(tzinfo=None)


class Transcript(Base):
    __tablename__ = "transcripts"

    id = Column(String(36), primary_key=True, default=_uuid)
    external_ref = Column(String(128), unique=True, nullable=True, index=True)
    source = Column(String(64), nullable=False, default="api")
    channel = Column(String(32), nullable=False, default="chat")
    customer_ref = Column(String(128), nullable=True)
    agent_ref = Column(String(128), nullable=True)
    content = Column(Text, nullable=False)
    # queued -> analyzing -> analyzed | failed
    status = Column(String(16), nullable=False, default="queued", index=True)
    created_at = Column(DateTime, default=_utcnow, index=True)
    analyzed_at = Column(DateTime, nullable=True)

    analysis = relationship("Analysis", back_populates="transcript",
                            uselist=False, cascade="all, delete-orphan")


class Analysis(Base):
    __tablename__ = "analyses"

    id = Column(String(36), primary_key=True, default=_uuid)
    transcript_id = Column(String(36), ForeignKey("transcripts.id"),
                           unique=True, nullable=False, index=True)
    intent = Column(String(64), nullable=False, index=True)
    intent_confidence = Column(Float, nullable=False, default=0.0)
    summary = Column(Text, nullable=False, default="")
    action_items = Column(JsonColumn, nullable=False, default=list)
    compliance_signals = Column(JsonColumn, nullable=False, default=list)
    engine = Column(String(32), nullable=False, default="rules")
    model = Column(String(64), nullable=True)
    latency_ms = Column(Integer, nullable=False, default=0)
    created_at = Column(DateTime, default=_utcnow)

    transcript = relationship("Transcript", back_populates="analysis")
