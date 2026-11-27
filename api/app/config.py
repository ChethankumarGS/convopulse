"""Runtime configuration. Everything comes from the environment; sane local
defaults keep the API runnable with zero setup (SQLite + in-memory queue)."""
import os

DATABASE_URL = os.environ.get("DATABASE_URL", "sqlite:///./convopulse.db")
REDIS_URL = os.environ.get("REDIS_URL", "redis://localhost:6379/0")
# Optional shared secret. When set, mutating endpoints require
# `X-API-Key: <key>`. Empty means open (local dev / demo).
API_KEY = os.environ.get("CONVOPULSE_API_KEY", "")
