"""Shared test fixtures for ehv-organizer."""

from __future__ import annotations

import tempfile
from pathlib import Path

import pytest
from sqlalchemy.orm import sessionmaker

from ehv_organizer.config import Config
from ehv_organizer.database import init_db, make_engine


@pytest.fixture()
def tmp_config_path(tmp_path: Path) -> Path:
    """Return a temporary config.yaml path."""
    return tmp_path / "config.yaml"


@pytest.fixture()
def config(tmp_config_path: Path, tmp_path: Path) -> Config:
    """Return a Config pointing at a temp directory tree."""
    cfg_content = (
        f"paths:\n"
        f"  ehviewer_download: '{tmp_path / 'new-download'}'\n"
        f"  kavita_library: '{tmp_path / 'kavita_library'}'\n"
        f"  translations: '{tmp_path / 'tag_translations.json'}'\n"
        f"  database: '{tmp_path / 'organizer.db'}'\n"
    )
    tmp_config_path.write_text(cfg_content, encoding="utf-8")
    return Config(tmp_config_path)


@pytest.fixture()
def db_engine(tmp_path: Path):
    """Return a file-backed engine (same factory as production).

    File-backed, not :memory:, so background-task endpoints (scan,
    batch pack…) can share the database across threads exactly like
    the real server does.
    """
    engine = make_engine(tmp_path / "test-organizer.db")
    init_db(engine)
    return engine


@pytest.fixture()
def db_session(db_engine):
    """Return a SQLAlchemy session bound to the in-memory engine."""
    Session = sessionmaker(bind=db_engine, expire_on_commit=False)
    session = Session()
    yield session
    session.close()


@pytest.fixture()
def app(config: Config, db_engine):
    """Return a FastAPI test app configured with temp paths and test database."""
    from ehv_organizer.app import create_app

    test_app = create_app(config_path=config._path)
    # Override the app's engine and session factory to use the test database
    test_app.state.engine = db_engine
    test_app.state.SessionLocal = sessionmaker(bind=db_engine, expire_on_commit=False)
    return test_app


@pytest.fixture()
def client(app):
    """Return a httpx.AsyncClient for the test app."""
    from httpx import ASGITransport, AsyncClient

    return AsyncClient(transport=ASGITransport(app=app), base_url="http://test")
