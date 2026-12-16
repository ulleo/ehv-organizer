"""FastAPI application factory and API routes."""

from __future__ import annotations

import asyncio
import json
import os
from pathlib import Path

from fastapi import FastAPI, Query, Request
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import HTMLResponse, StreamingResponse
from fastapi.staticfiles import StaticFiles
from pydantic import BaseModel

from .config import Config
from .database import make_engine, make_session_factory, init_db
from .migrate_is_special import migrate_is_special
from .migrate_series_scope import migrate_series_scope
from .organizer import clear_standalone_specials
from . import models  # noqa: F401 — register models on Base.metadata before init_db
from .scanner import scan_directory, fetch_tags_from_exhentai
from .scan_task import scan_task_manager, TaskStatus
from .tag_sync import TagSyncResult, sync_tags_from_file, get_tag_definitions, delete_tag_definition
from .routers.manga import create_manga_router
from .routers.tree import create_tree_router
from .routers.series import create_series_router, create_manga_operations_router
from .routers.filesystem import create_filesystem_router


# ── Pydantic schemas ─────────────────────────────────────────────

class HealthResponse(BaseModel):
    status: str = "ok"
    version: str = "0.1.0"


class ConfigResponse(BaseModel):
    data: dict


class ConfigUpdateRequest(BaseModel):
    data: dict


# ── Application factory ──────────────────────────────────────────

def create_cli_app() -> FastAPI:
    """Uvicorn factory retaining the CLI config in reload subprocesses."""
    return create_app(os.environ.get("EHV_ORGANIZER_CONFIG"))


def create_app(config_path: str | Path | None = None) -> FastAPI:
    """Create and configure the FastAPI application.

    Parameters
    ----------
    config_path:
        Path to config.yaml.  ``None`` uses the project default.
    """

    cfg = Config(config_path)

    engine = make_engine(cfg.database_path)
    SessionLocal = make_session_factory(engine)
    try:
        init_db(engine)
        # Finish compatibility upgrades before any request can query Manga.
        migrate_is_special(cfg.database_path)
        migrate_series_scope(cfg.database_path)
        with SessionLocal() as session:
            clear_standalone_specials(session)
            session.commit()
    except Exception:
        engine.dispose()
        raise

    app = FastAPI(
        title="EHV Organizer",
        description="EHV 漫画整理系统",
        version="0.1.0",
    )

    # CORS — allow the dev server / any origin during development
    app.add_middleware(
        CORSMiddleware,
        allow_origins=["*"],
        allow_credentials=True,
        allow_methods=["*"],
        allow_headers=["*"],
    )

    # Store references on the app instance for dependency injection
    app.state.config = cfg
    app.state.engine = engine
    app.state.SessionLocal = SessionLocal

    # ── API routes ───────────────────────────────────────────────

    @app.get("/api/health", response_model=HealthResponse)
    async def health_check():
        return HealthResponse()

    @app.get("/api/stats")
    async def get_stats():
        """Get manga statistics by status."""
        session = SessionLocal()
        try:
            from .models import Manga
            from sqlalchemy import func

            stats = session.query(
                Manga.status,
                func.count(Manga.gid)
            ).group_by(Manga.status).all()

            result = {"total": 0, "pending": 0, "organized": 0, "packed": 0, "error": 0}
            for status, count in stats:
                result[status] = count
                result["total"] += count

            return result
        finally:
            session.close()

    @app.get("/api/config", response_model=ConfigResponse)
    async def get_config():
        return ConfigResponse(data=cfg.to_dict())

    @app.put("/api/config", response_model=ConfigResponse)
    async def update_config(req: ConfigUpdateRequest):
        for key, value in req.data.items():
            cfg.set(key, value)
        cfg.save()
        return ConfigResponse(data=cfg.to_dict())

    @app.post("/api/scan")
    async def scan_manga():
        """Scan new-download directory and import manga information. Starts task and returns immediately."""
        if scan_task_manager.is_running():
            return {"status": "error", "message": "Scan already in progress"}

        def _run_scan():
            session = SessionLocal()
            try:
                result = scan_directory(cfg, session, scan_task_manager)
                # Surface packed-status changes in the final message
                # (green = CBZ exists and matches the DB)
                notes = []
                if result.stale_packed:
                    notes.append(f"{result.stale_packed} 本回退待重打")
                if result.restored_packed:
                    notes.append(f"{result.restored_packed} 本恢复已入库")
                if notes:
                    scan_task_manager.update(message="扫描完成：" + "，".join(notes))
                scan_task_manager.complete(result.model_dump())
            except Exception as e:
                scan_task_manager.fail(str(e))
            finally:
                session.close()

        # Start in background
        scan_task_manager.start(_run_scan)
        return {"status": "started", "message": "Scan started"}

    @app.get("/api/scan/progress")
    async def get_scan_progress():
        """Get current scan progress."""
        progress = scan_task_manager.progress
        return {
            "status": progress.status.value,
            "current": progress.current,
            "total": progress.total,
            "phase": progress.phase,
            "message": progress.message,
            "errors": progress.errors,
        }

    @app.get("/api/progress/stream")
    async def progress_stream():
        """SSE endpoint for real-time progress updates."""
        async def event_generator():
            last_status = None
            last_current = -1
            while True:
                progress = scan_task_manager.progress
                # Only send if progress changed
                if progress.status.value != last_status or progress.current != last_current:
                    data = {
                        "status": progress.status.value,
                        "current": progress.current,
                        "total": progress.total,
                        "phase": progress.phase,
                        "message": progress.message,
                    }
                    yield f"data: {json.dumps(data)}\n\n"
                    last_status = progress.status.value
                    last_current = progress.current

                # Stop if task is completed or failed
                if progress.status in (TaskStatus.COMPLETED, TaskStatus.FAILED, TaskStatus.IDLE):
                    break

                await asyncio.sleep(0.3)

        return StreamingResponse(
            event_generator(),
            media_type="text/event-stream",
            headers={
                "Cache-Control": "no-cache",
                "Connection": "keep-alive",
                "X-Accel-Buffering": "no",
            },
        )

    @app.post("/api/tags/fetch")
    async def fetch_tags(gids: list[str] | None = None):
        """Fetch tags from exhentai for manga without tags. Starts task and returns immediately."""
        if scan_task_manager.is_running():
            return {"status": "error", "message": "Another task is in progress"}

        def _run_fetch():
            session = SessionLocal()
            try:
                result = fetch_tags_from_exhentai(cfg, session, gids, scan_task_manager)
                scan_task_manager.complete(result.model_dump())
            except Exception as e:
                scan_task_manager.fail(str(e))
            finally:
                session.close()

        # Start in background
        scan_task_manager.start(_run_fetch)
        return {"status": "started", "message": "Tag fetching started"}

    @app.post("/api/pack")
    async def pack_all(request: Request):
        """Pack every grouped manga into kavita_library (whole library).

        Selects all manga with a valid target folder (anything not
        _unknown / un-grouped); already-packed manga with unchanged paths
        are skipped inside the batch. Starts a background task and
        returns immediately.
        """
        from .packer import pack_batch, packable_gids

        if scan_task_manager.is_running():
            return {"status": "error", "message": "Another task is in progress"}

        SessionLocal = request.app.state.SessionLocal
        kavita_root = cfg.kavita_library_path
        count_session = SessionLocal()
        try:
            total = len(packable_gids(count_session))
        finally:
            count_session.close()

        def _run_pack():
            session = SessionLocal()
            try:
                result = pack_batch(session, packable_gids(session), kavita_root, scan_task_manager)
                scan_task_manager.complete({
                    'total': result.total,
                    'packed': result.packed,
                    'skipped_unchanged': result.skipped_unchanged,
                    'failed': result.failed,
                    'warnings': result.warnings,
                    'errors': result.errors,
                })
            except Exception as e:
                scan_task_manager.fail(str(e))
            finally:
                session.close()

        # Start in background
        scan_task_manager.start(_run_pack)
        return {"status": "started", "message": "Library pack started", "total": total}

    # ── Tag management API ───────────────────────────────────────

    @app.post("/api/tags/sync", response_model=TagSyncResult)
    async def sync_tags():
        """Sync tag definitions from tag_translations.json."""
        session = SessionLocal()
        try:
            result = sync_tags_from_file(cfg, session)
            return result
        finally:
            session.close()

    @app.get("/api/tags")
    async def get_tags(namespace: str | None = None):
        """Get tag definitions, optionally filtered by namespace."""
        session = SessionLocal()
        try:
            tags = get_tag_definitions(session, namespace)
            return [
                {
                    "id": t.id,
                    "namespace": t.namespace,
                    "name": t.name,
                    "display_name": t.display_name,
                    "source": t.source,
                }
                for t in tags
            ]
        finally:
            session.close()

    @app.get("/api/tags/namespaces")
    async def get_tag_namespaces():
        """Get all unique tag namespaces."""
        session = SessionLocal()
        try:
            from .models import TagDefinition
            from sqlalchemy import distinct

            namespaces = session.query(distinct(TagDefinition.namespace)).all()
            return sorted([ns[0] for ns in namespaces])
        finally:
            session.close()

    @app.get("/api/tags/search")
    async def search_tags(
        request: Request,
        q: str = Query(..., min_length=1, description="Match raw name or display name"),
        namespace: str | None = Query(None, description="Restrict to one namespace"),
        limit: int = Query(20, ge=1, le=50),
    ):
        """Search tag definitions for the editor's tag autocomplete.

        Matches the raw name and the translated display name (substring,
        case-insensitive). Results are ranked: name prefix first, then
        display-name prefix, then substring; ties broken by usage count
        (how many manga carry the tag).
        """
        session = request.app.state.SessionLocal()
        try:
            from sqlalchemy import func

            from .models import Tag, TagDefinition

            escaped = q.replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_")
            pattern = f"%{escaped}%"

            query = (
                session.query(TagDefinition, func.count(Tag.id))
                .outerjoin(Tag, Tag.tag_def_id == TagDefinition.id)
                .filter(
                    TagDefinition.name.ilike(pattern, escape="\\")
                    | TagDefinition.display_name.ilike(pattern, escape="\\")
                )
            )
            if namespace:
                query = query.filter(TagDefinition.namespace == namespace)
            rows = query.group_by(TagDefinition.id).all()

            ql = q.lower()

            def _rank(row):
                tag_def, usage = row
                name = (tag_def.name or "").lower()
                display = (tag_def.display_name or "").lower()
                if name.startswith(ql):
                    tier = 0
                elif display.startswith(ql):
                    tier = 1
                else:
                    tier = 2
                return (tier, -usage, name)

            rows.sort(key=_rank)
            return [
                {
                    "namespace": td.namespace,
                    "name": td.name,
                    "display_name": td.display_name,
                    "usage": usage,
                }
                for td, usage in rows[:limit]
            ]
        finally:
            session.close()

    @app.delete("/api/tags/{tag_def_id}")
    async def delete_tag(tag_def_id: int):
        """Delete a tag definition."""
        session = SessionLocal()
        try:
            success = delete_tag_definition(session, tag_def_id)
            if success:
                return {"status": "ok"}
            return {"status": "not_found"}
        finally:
            session.close()

    # ── Manga CRUD API ───────────────────────────────────────────

    manga_router = create_manga_router()
    app.include_router(manga_router)

    # ── Tree view API ───────────────────────────────────────────

    tree_router = create_tree_router()
    app.include_router(tree_router)

    # ── Series management API ──────────────────────────────────

    series_router = create_series_router()
    app.include_router(series_router)

    manga_ops_router = create_manga_operations_router()
    app.include_router(manga_ops_router)

    filesystem_router = create_filesystem_router()
    app.include_router(filesystem_router)

    # ── Serve frontend ───────────────────────────────────────────

    _static_dir = Path(__file__).resolve().parent / "static"

    # Mount static files (CSS, JS, assets)
    app.mount("/assets", StaticFiles(directory=str(_static_dir / "assets")), name="assets")

    @app.get("/", response_class=HTMLResponse)
    async def serve_index():
        index_file = _static_dir / "index.html"
        return HTMLResponse(content=index_file.read_text(encoding="utf-8"))

    return app
