"""Shared dependencies for routers."""

from __future__ import annotations

from fastapi import Request
from sqlalchemy.orm import Session


def get_db_session(request: Request) -> Session:
    """Get a database session from app state.

    This is a shared dependency that can be used by all routers.

    Parameters
    ----------
    request:
        The FastAPI request object.

    Returns
    -------
    Session:
        A SQLAlchemy database session.
    """
    return request.app.state.SessionLocal()
