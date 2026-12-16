"""Database engine, session factory, and Base declarative class."""

from __future__ import annotations

from pathlib import Path

from sqlalchemy import create_engine
from sqlalchemy.orm import DeclarativeBase, Session, sessionmaker


class Base(DeclarativeBase):
    """Shared declarative base for all ORM models."""
    pass


def make_engine(db_path: str | Path):
    """Create a SQLAlchemy engine for the given SQLite path."""
    path = Path(db_path)
    path.parent.mkdir(parents=True, exist_ok=True)
    url = f"sqlite:///{path}"
    return create_engine(url, echo=False)


def make_session_factory(engine):
    """Return a configured sessionmaker for *engine*."""
    return sessionmaker(bind=engine, expire_on_commit=False)


def begin_immediate(session: Session) -> None:
    """Keep other SQLite writers out during a short read-check-write operation."""
    session.flush()
    connection = session.connection()
    if not connection.connection.driver_connection.in_transaction:
        connection.exec_driver_sql("BEGIN IMMEDIATE")


def init_db(engine) -> None:
    """Create all tables defined on Base."""
    Base.metadata.create_all(engine)
