"""Manga CRUD API endpoints."""

from __future__ import annotations

from pathlib import Path
from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query, Request
from pydantic import BaseModel
from sqlalchemy.orm import Session, joinedload

from ..models import Manga, Tag, TagDefinition, manga_series
from ..schemas import (
    ErrorResponse,
    MangaDetail,
    MangaListResponse,
    MangaSummary,
    MangaUpdateRequest,
    TagOut,
)
from ..tag_sync import get_or_create_tag_definition
from ..organizer import OrganizeResult, organize_manga, batch_organize_manga, BatchOrganizeResult
from ..packer import mark_stale, pack_manga as _pack_one, pack_batch
from ..scan_task import scan_task_manager, TaskStatus
from .dependencies import get_db_session

# Valid sort fields for manga list (whitelist to prevent injection of relationship attributes)
_VALID_SORT_FIELDS = frozenset({
    "gid", "title", "title_japanese", "final_title",
    "category", "language", "status",
    "created_at", "updated_at",
})


class TagOriginUpdate(BaseModel):
    """Request body for marking a tag as manual / auto."""
    namespace: str
    name: str
    origin: str | None = None


def _manga_to_summary(manga: Manga) -> MangaSummary:
    """Convert a Manga ORM object to a summary schema."""
    return MangaSummary(
        gid=manga.gid,
        token=manga.token,
        title=manga.title,
        title_japanese=manga.title_japanese,
        final_title=manga.final_title,
        sub_title=manga.sub_title,
        target_folder=manga.target_folder,
        url=manga.url,
        source_path=manga.source_path,
        category=manga.category,
        language=manga.language,
        status=manga.status,
        packed_path=manga.packed_path,
        created_at=manga.created_at,
        updated_at=manga.updated_at,
    )


def _manga_to_detail(manga: Manga, session: Session = None) -> MangaDetail:
    """Convert a Manga ORM object to a detail schema with tags."""
    from ..schemas import MangaSeriesInfo

    tags = []
    for tag in manga.tags:
        if tag.tag_definition:
            tags.append(
                TagOut(
                    id=tag.id,
                    namespace=tag.tag_definition.namespace,
                    name=tag.tag_definition.name,
                    display_name=tag.tag_definition.display_name,
                    origin=tag.origin,
                )
            )

    # Get series info with chapter numbers
    series_list = []
    if session:
        from ..models import Series, manga_series
        for series in manga.series:
            # Get chapter from manga_series association
            result = session.execute(
                manga_series.select().where(
                    (manga_series.c.manga_gid == manga.gid) &
                    (manga_series.c.series_id == series.id)
                )
            ).first()
            chapter = result.chapter if result else None
            # Convert float to string if needed (for old data)
            if chapter is not None and isinstance(chapter, (int, float)):
                chapter = str(int(chapter)) if isinstance(chapter, float) and chapter == int(chapter) else str(chapter)
            series_list.append(MangaSeriesInfo(
                id=series.id,
                name=series.name,
                chapter=chapter,
            ))

    return MangaDetail(
        gid=manga.gid,
        token=manga.token,
        title=manga.title,
        title_japanese=manga.title_japanese,
        final_title=manga.final_title,
        sub_title=manga.sub_title,
        target_folder=manga.target_folder,
        url=manga.url,
        source_path=manga.source_path,
        source_exists=Path(manga.source_path).is_dir() if manga.source_path else False,
        category=manga.category,
        language=manga.language,
        status=manga.status,
        packed_path=manga.packed_path,
        notes=manga.notes,
        is_special=bool(manga.is_special),
        created_at=manga.created_at,
        updated_at=manga.updated_at,
        tags=tags,
        series=series_list,
    )


def _escape_like(value: str) -> str:
    """Escape SQL LIKE metacharacters (% and _)."""
    return value.replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_")


def create_manga_router() -> APIRouter:
    """Create the manga router with proper dependency injection."""
    router = APIRouter(prefix="/api/manga", tags=["manga"])

    @router.get("", response_model=MangaListResponse)
    async def list_manga(
        session: Annotated[Session, Depends(get_db_session)],
        page: int = Query(1, ge=1, description="Page number"),
        page_size: int = Query(20, ge=1, le=100, description="Items per page"),
        status: str | None = Query(None, description="Filter by status (pending/organized/error)"),
        category: str | None = Query(None, description="Filter by category"),
        language: str | None = Query(None, description="Filter by language"),
        search: str | None = Query(None, description="Search in title"),
        sort_by: str = Query("updated_at", description="Sort field"),
        sort_order: str = Query("desc", description="Sort order (asc/desc)"),
    ):
        """List manga with pagination and filtering.

        Supports:
        - Pagination via page/page_size
        - Filtering by status, category, language
        - Search by title (case-insensitive partial match)
        - Sorting by whitelisted manga fields
        """
        try:
            query = session.query(Manga)

            # Apply filters
            if status:
                query = query.filter(Manga.status == status)
            if category:
                query = query.filter(Manga.category == category)
            if language:
                query = query.filter(Manga.language == language)
            if search:
                escaped = _escape_like(search)
                query = query.filter(
                    Manga.title.ilike(f"%{escaped}%", escape="\\") |
                    Manga.final_title.ilike(f"%{escaped}%", escape="\\")
                )

            # Get total count
            total = query.count()

            # Apply sorting (whitelist to prevent accessing relationship attributes)
            if sort_by not in _VALID_SORT_FIELDS:
                sort_by = "updated_at"
            sort_column = getattr(Manga, sort_by)
            if sort_order.lower() == "desc":
                query = query.order_by(sort_column.desc())
            else:
                query = query.order_by(sort_column.asc())

            # Apply pagination
            offset = (page - 1) * page_size
            mangas = query.offset(offset).limit(page_size).all()

            return MangaListResponse(
                items=[_manga_to_summary(m) for m in mangas],
                total=total,
                page=page,
                page_size=page_size,
            )
        finally:
            session.close()

    @router.put("/{gid}/tag-origin")
    async def set_tag_origin(
        gid: str,
        body: TagOriginUpdate,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Mark or unmark a single tag as manually added.

        origin='manual' protects the tag from exhentai fetch cleanup;
        origin=None returns it to auto management.
        """
        try:
            manga = (
                session.query(Manga)
                .options(joinedload(Manga.tags).joinedload(Tag.tag_definition))
                .filter(Manga.gid == gid)
                .first()
            )
            if not manga:
                raise HTTPException(status_code=404, detail=f"Manga not found: {gid}")

            target = body.origin if body.origin in ("manual", None) else None
            if body.origin not in ("manual", None):
                raise HTTPException(status_code=422, detail="origin must be 'manual' or null")

            for tag in manga.tags:
                if (
                    tag.tag_definition
                    and tag.tag_definition.namespace == body.namespace
                    and tag.tag_definition.name == body.name
                ):
                    tag.origin = target
                    session.commit()
                    return {"status": "ok", "gid": gid, "origin": target}

            raise HTTPException(
                status_code=404,
                detail=f"Tag not found: {body.namespace}:{body.name}",
            )
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.post("/batch-organize")
    async def batch_organize(gids: list[str], request: Request):
        """Organize multiple manga in batch. Starts task and returns immediately."""
        if scan_task_manager.is_running():
            return {"status": "error", "message": "Another task is in progress"}

        SessionLocal = request.app.state.SessionLocal

        def _run_organize():
            session = SessionLocal()
            try:
                result = batch_organize_manga(session, gids, scan_task_manager)
                scan_task_manager.complete({
                    'total': result.total,
                    'success': result.success,
                    'failed': result.failed,
                    'errors': result.errors,
                })
            except Exception as e:
                scan_task_manager.fail(str(e))
            finally:
                session.close()

        # Start in background
        if not scan_task_manager.start(_run_organize, phase="organizing"):
            return {"status": "error", "message": "Another task is in progress"}
        return {"status": "started", "message": "Batch organize started"}

    @router.post("/{gid}/pack")
    async def pack_single_manga(gid: str, request: Request):
        """Pack a single manga as CBZ into kavita_library (synchronous).

        Returns the CBZ path (relative to kavita_library), page count and
        skipped entries. Ungrouped manga (_unknown / no target folder)
        are rejected.
        """
        if scan_task_manager.is_running():
            raise HTTPException(status_code=409, detail="已有后台任务正在运行，请稍后再打包")
        session = request.app.state.SessionLocal()
        try:
            from ..models import Manga

            manga = session.query(Manga).filter(Manga.gid == gid).first()
            if not manga:
                raise HTTPException(status_code=404, detail=f"Manga not found: {gid}")

            result = _pack_one(session, gid, request.app.state.config.kavita_library_path)
            if not result.success:
                raise HTTPException(status_code=400, detail=result.error)
            return {
                "gid": result.gid,
                "path": result.path,
                "pages": result.pages,
                "skipped": result.skipped,
                "rebuild": result.rebuild,
            }
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.post("/batch-pack")
    async def batch_pack(gids: list[str], request: Request):
        """Pack multiple manga as CBZ. Starts a background task and returns immediately."""
        if scan_task_manager.is_running():
            return {"status": "error", "message": "Another task is in progress"}

        SessionLocal = request.app.state.SessionLocal
        kavita_root = request.app.state.config.kavita_library_path

        def _run_pack():
            session = SessionLocal()
            try:
                result = pack_batch(session, gids, kavita_root, scan_task_manager)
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
        if not scan_task_manager.start(_run_pack, phase="packing"):
            return {"status": "error", "message": "Another task is in progress"}
        return {"status": "started", "message": "Batch pack started"}

    @router.post("/{gid}/organize", response_model=OrganizeResult)
    async def organize_single_manga(gid: str, session: Annotated[Session, Depends(get_db_session)]):
        """Organize a single manga - auto-classify and set clean title."""
        try:
            result = organize_manga(session, gid)
            return result
        finally:
            session.close()

    @router.get("/{gid}", response_model=MangaDetail, responses={404: {"model": ErrorResponse}})
    async def get_manga(
        gid: str,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Get manga details by GID.

        Returns full manga information including tags.
        """
        try:
            manga = (
                session.query(Manga)
                .options(joinedload(Manga.tags).joinedload(Tag.tag_definition))
                .filter(Manga.gid == gid)
                .first()
            )
            if not manga:
                raise HTTPException(status_code=404, detail=f"Manga not found: {gid}")
            return _manga_to_detail(manga, session)
        finally:
            session.close()

    @router.put("/{gid}", response_model=MangaDetail, responses={404: {"model": ErrorResponse}})
    async def update_manga(
        gid: str,
        update: MangaUpdateRequest,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Update manga information.

        Only packing and scan reconciliation can grant packed status.
        Tags can be updated by providing a list of {namespace, name} objects.
        """
        try:
            manga = (
                session.query(Manga)
                .options(joinedload(Manga.tags).joinedload(Tag.tag_definition))
                .filter(Manga.gid == gid)
                .first()
            )
            if not manga:
                raise HTTPException(status_code=404, detail=f"Manga not found: {gid}")

            # SP marking is a series-member concept (CONTEXT.md §四) — a
            # standalone has nothing to be special *of*
            member_row = session.execute(
                manga_series.select().where(manga_series.c.manga_gid == gid)
            ).first()
            if update.is_special and not member_row:
                raise HTTPException(
                    status_code=400,
                    detail="只有系列成员才能标记特典（SP）——先将其加入系列",
                )

            # Snapshot for the packed-consistency rollback (status itself
            # excluded — the invariant concern is data, not the label)
            snapshot_fields = (
                'title', 'title_japanese', 'final_title', 'sub_title',
                'target_folder', 'url', 'category', 'language', 'notes',
                'is_special',
            )
            before = {f: getattr(manga, f) for f in snapshot_fields}
            before_tag_keys = {
                (t.tag_definition.namespace, t.tag_definition.name)
                for t in manga.tags if t.tag_definition
            }

            # Update basic fields
            update_data = update.model_dump(exclude_unset=True)
            update_data.pop('tags', None)  # Handle tags separately
            # Legacy forms echo the old status even after a chapter change.
            # Save their edits without restoring an unverified green state.
            if update.status in (None, 'packed'):
                update_data.pop('status', None)

            for field, value in update_data.items():
                setattr(manga, field, value)

            # Update tags if provided — diff-merge so newly added tags
            # are marked manual (preserved by exhentai fetch), while
            # kept tags retain their origin
            if update.tags is not None:
                existing_by_key = {}
                for tag in manga.tags:
                    if tag.tag_definition:
                        existing_by_key[(tag.tag_definition.namespace, tag.tag_definition.name)] = tag

                request_keys = {(t.namespace, t.name) for t in update.tags}

                # Remove tags absent from the request
                for key, tag in existing_by_key.items():
                    if key not in request_keys:
                        session.delete(tag)

                # Keep existing, add new ones as manual
                for tag_update in update.tags:
                    key = (tag_update.namespace, tag_update.name)
                    if key in existing_by_key:
                        continue
                    tag_def = get_or_create_tag_definition(
                        session,
                        namespace=tag_update.namespace,
                        name=tag_update.name,
                    )
                    tag = Tag(
                        manga_gid=manga.gid,
                        tag_def_id=tag_def.id,
                        origin='manual',
                    )
                    session.add(tag)

            # Any real change (fields or tag set) breaks the packed
            # invariant — roll back to organized（待重打）, never auto-repack
            changed = any(getattr(manga, f) != v for f, v in before.items())
            if not changed and update.tags is not None:
                after_keys = {(t.namespace, t.name) for t in update.tags}
                changed = after_keys != before_tag_keys
            if changed and manga.status == 'packed':
                mark_stale(session, gid)

            session.commit()
            session.refresh(manga)
            # With session — without it the series list comes back empty
            # and the editor's 所属系列 box vanishes after a save
            return _manga_to_detail(manga, session)
        finally:
            session.close()

    return router
