import datetime
from typing import List, Optional

from pydantic import BaseModel, Field, field_validator

ALLOWED_CHANNELS = {"chat", "call", "email"}


class TranscriptIn(BaseModel):
    external_ref: Optional[str] = Field(default=None, max_length=128)
    source: str = Field(default="api", max_length=64)
    channel: str = Field(default="chat")
    customer_ref: Optional[str] = Field(default=None, max_length=128)
    agent_ref: Optional[str] = Field(default=None, max_length=128)
    content: str = Field(min_length=1, max_length=100_000)

    @field_validator("channel")
    @classmethod
    def _check_channel(cls, v: str) -> str:
        if v not in ALLOWED_CHANNELS:
            raise ValueError(f"channel must be one of {sorted(ALLOWED_CHANNELS)}")
        return v


class ActionItem(BaseModel):
    text: str
    owner: str


class ComplianceSignal(BaseModel):
    type: str
    severity: str
    evidence: str


class AnalysisOut(BaseModel):
    transcript_id: str
    intent: str
    intent_confidence: float
    summary: str
    action_items: List[ActionItem]
    compliance_signals: List[ComplianceSignal]
    engine: str
    model: Optional[str] = None
    latency_ms: int
    created_at: datetime.datetime

    model_config = {"from_attributes": True}


class TranscriptOut(BaseModel):
    id: str
    external_ref: Optional[str]
    source: str
    channel: str
    status: str
    created_at: datetime.datetime
    analyzed_at: Optional[datetime.datetime]

    model_config = {"from_attributes": True}


class TranscriptAccepted(BaseModel):
    id: str
    status: str
    deduplicated: bool = False
