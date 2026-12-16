"""Series management API endpoints."""

from __future__ import annotations

import hashlib
import json
from collections import defaultdict
from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query
from pydantic import BaseModel, field_validator
from sqlalchemy.orm import Session, selectinload

from ..database import begin_immediate
from ..models import Manga, Series, manga_series
from ..packer import _series_info, mark_stale, sp_label
from ..organizer import clear_standalone_specials
from ..series_detector import DetectionResult, SeriesGroup, detect_series as _detect_series
from .dependencies import get_db_session


# ── Pydantic models ──────────────────────────────────────────────


class SeriesBase(BaseModel):
    """Base series schema."""
    name: str
    description: str | None = None


class SeriesCreate(SeriesBase):
    """Request body for creating a series."""
    manga_gids: list[str] = []
    target_folder: str | None = None


class SeriesUpdate(BaseModel):
    """Request body for updating a series."""
    name: str | None = None
    description: str | None = None


class SeriesOut(SeriesBase):
    """Series response schema."""
    id: int
    manga_count: int = 0
    target_folder: str | None = None

    model_config = {"from_attributes": True}


class SeriesDetail(SeriesOut):
    """Detailed series response with manga list."""
    mangas: list[dict] = []


class MangaInSeries(BaseModel):
    """Manga entry in a series."""
    gid: str
    chapter: str | int | float | None = None
    sort_order: int = 0

    @field_validator('chapter', mode='before')
    @classmethod
    def normalize_chapter(cls, v):
        """Convert chapter to string if it's a number."""
        if v is None:
            return None
        if isinstance(v, (int, float)):
            # Convert to string, remove trailing .0 for integers
            if isinstance(v, float) and v == int(v):
                return str(int(v))
            return str(v)
        return v


class AddMangaToSeriesRequest(BaseModel):
    """Request body for adding manga to a series."""
    manga: list[MangaInSeries]


class ReorderMangaRequest(BaseModel):
    """Request body for reordering manga in a series."""
    manga_order: list[MangaInSeries]


class MoveMangaRequest(BaseModel):
    """Request body for moving manga to a different category."""
    category: str | None = None
    artist: str | None = None
    group: str | None = None
    target_folder: str | None = None


class MoveToTagRequest(BaseModel):
    """Request body for placing a manga into the folder of one of its
    author-ish tags (移动到目标分组 picker)."""
    namespace: str
    name: str


# ── Series detection schemas ──────────────────────────────────────


class DetectSeriesRequest(BaseModel):
    """Request body for detecting series."""
    gids: list[str]


class DetectedManga(BaseModel):
    """A manga in a detected series."""
    gid: str
    title: str
    part: str | None = None


class SeriesCandidate(BaseModel):
    id: int
    name: str


class DetectedSeriesGroup(BaseModel):
    """A detected series with its manga."""
    series_name: str
    mangas: list[DetectedManga]
    preview_token: str
    existing_series_id: int | None = None  # If matched to an existing series
    target_folder: str | None = None
    existing_series_name: str | None = None
    existing_series_candidates: list[SeriesCandidate] = []


class DetectSeriesResponse(BaseModel):
    """Response for series detection."""
    series_groups: list[DetectedSeriesGroup]
    single_works: list[DetectedManga]
    skipped_in_series: list[DetectedManga] = []  # Manga already in a series


class ApplySeriesManga(BaseModel):
    """Manga entry for applying series."""
    gid: str
    chapter: str | int | float | None = None
    sort_order: int = 0

    @field_validator('chapter', mode='before')
    @classmethod
    def normalize_chapter(cls, v):
        """Convert chapter to string if it's a number."""
        if v is None:
            return None
        if isinstance(v, (int, float)):
            # Convert to string, remove trailing .0 for integers
            if isinstance(v, float) and v == int(v):
                return str(int(v))
            return str(v)
        return v


class ApplySeriesItem(BaseModel):
    """A detected group to create or explicitly join, checked again at confirmation."""
    name: str
    mangas: list[ApplySeriesManga]
    existing_series_id: int | None = None
    target_folder: str | None = None
    detected_name: str | None = None
    candidate_ids: set[int] | None = None
    preview_token: str | None = None

    @property
    def has_preview(self) -> bool:
        return bool(self.model_fields_set & {'preview_token', 'detected_name', 'candidate_ids'})

    @field_validator('name')
    @classmethod
    def validate_name(cls, value):
        value = value.strip()
        if not value or len(value) > 256:
            raise ValueError('系列名称须为 1–256 个字符')
        return value


class ApplySeriesRequest(BaseModel):
    """Request body for applying detected series."""
    series: list[ApplySeriesItem]


class ApplySeriesResponse(BaseModel):
    """Response for applying series."""
    created: int
    linked: int


# ── Router factory ───────────────────────────────────────────────


def _series_folders(series: Series) -> set[str | None]:
    """Use current members for legacy/moved series; an empty series uses its folder."""
    if series.mangas:
        return {m.target_folder for m in series.mangas}
    return {series.target_folder}


def _series_folder(series: Series) -> str | None:
    folders = _series_folders(series)
    return next(iter(folders)) if len(folders) == 1 else None


def _series_by_folder(session: Session) -> dict[str | None, list[dict]]:
    """Detection and confirmation both exclude cross-directory series."""
    grouped = defaultdict(list)
    for series in session.query(Series).options(selectinload(Series.mangas).load_only(Manga.target_folder)):
        folders = _series_folders(series)
        if len(folders) == 1:
            grouped[next(iter(folders))].append({
                'id': series.id, 'name': series.name,
                'created_at': series.created_at.isoformat() if series.created_at else None,
            })
    return grouped


def _detection_input(manga: Manga) -> dict:
    return {'gid': manga.gid, 'title': manga.final_title or manga.title}


def _preview_token(folder: str | None, group: SeriesGroup) -> str:
    """Bind the preview to the effective titles and candidates, including reused SQLite IDs."""
    members = sorted((m.gid, m.title, m.part) for m in group.mangas)
    candidates = sorted((c['id'], c['name'], c['created_at']) for c in group.existing_series_candidates)
    snapshot = json.dumps([folder, group.series_name, members, candidates])
    return hashlib.sha256(snapshot.encode()).hexdigest()


def _check_preview(item: ApplySeriesItem, members: list[Manga], folder: str | None,
                   existing: list[dict]) -> None:
    """Derive matches from the current members, never from the submitted series name."""
    result = _detect_series([_detection_input(m) for m in members], existing)
    if item.existing_series_id is None:
        for group in result.series_groups:
            if len(group.existing_series_candidates) > 1 and item.name == group.series_name:
                raise HTTPException(status_code=409, detail="同目录匹配到多个系列，请选择具体系列或改名新建")
        # Legacy clients can create a custom series even from a single work.
        if not item.has_preview:
            return

    if len(result.series_groups) != 1 or result.single_works:
        raise HTTPException(status_code=409, detail="系列成员已变化，请重新检测")
    group = result.series_groups[0]
    if item.preview_token is not None and item.preview_token != _preview_token(folder, group):
        raise HTTPException(status_code=409, detail="系列预览已失效，请重新检测")
    if item.detected_name is not None and item.detected_name != group.series_name:
        raise HTTPException(status_code=409, detail="检测名称已变化，请重新检测")
    # Older direct calls can assign chapters manually without detection fields.
    if item.has_preview or 'target_folder' in item.model_fields_set:
        parts = {m.gid: m.part for m in group.mangas}
        if any((item.preview_token is not None or 'chapter' in m.model_fields_set)
               and m.chapter != parts[m.gid] for m in item.mangas):
            raise HTTPException(status_code=409, detail="检测章节已变化，请重新检测")

    candidates = group.existing_series_candidates
    if item.candidate_ids is not None and item.candidate_ids != {c['id'] for c in candidates}:
        raise HTTPException(status_code=409, detail="候选系列已变化，请重新检测并选择系列")
    if item.existing_series_id is not None:
        if len(candidates) > 1 and (item.detected_name is None or item.candidate_ids is None):
            raise HTTPException(status_code=409, detail="同目录匹配到多个系列，请重新检测并选择系列")
        if not any(c['id'] == item.existing_series_id and c['name'].strip() == item.name for c in candidates):
            raise HTTPException(status_code=409, detail="所选系列已变化，请重新检测并选择系列")


def _name_conflicts(session: Session, name: str, folders: set[str | None],
                    exclude_id: int | None = None) -> bool:
    candidates = session.query(Series).options(selectinload(Series.mangas)).filter(Series.name == name)
    if exclude_id is not None:
        candidates = candidates.filter(Series.id != exclude_id)
    return any(_series_folders(s) & folders for s in candidates)


def create_series_router() -> APIRouter:
    """Create the series router with proper dependency injection."""
    router = APIRouter(prefix="/api/series", tags=["series"])

    @router.get("", response_model=list[SeriesOut])
    async def list_series(
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """List all series."""
        try:
            series_list = session.query(Series).options(selectinload(Series.mangas)).all()
            result = []
            for s in series_list:
                result.append(SeriesOut(
                    id=s.id,
                    name=s.name,
                    description=s.description,
                    manga_count=len(s.mangas),
                    target_folder=_series_folder(s),
                ))
            return result
        finally:
            session.close()

    @router.post("", response_model=SeriesOut)
    async def create_series(
        req: SeriesCreate,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Create a new series and optionally add manga to it."""
        try:
            members = session.query(Manga).filter(Manga.gid.in_(req.manga_gids)).all()
            folders = {m.target_folder for m in members} or {req.target_folder}
            if _name_conflicts(session, req.name, folders):
                raise HTTPException(status_code=400, detail="该目录下已有同名系列")

            # Create series
            series = Series(name=req.name, description=req.description, target_folder=req.target_folder)
            session.add(series)
            session.flush()  # Get the ID

            # Add manga to series
            linked_gids = []
            for i, gid in enumerate(req.manga_gids):
                manga = session.query(Manga).filter(Manga.gid == gid).first()
                if manga:
                    stmt = manga_series.insert().values(
                        manga_gid=gid,
                        series_id=series.id,
                        sort_order=i,
                    )
                    session.execute(stmt)
                    linked_gids.append(gid)

            # Joining a series changes the pack path — roll members back
            mark_stale(session, *linked_gids)

            session.commit()
            session.refresh(series)
            return SeriesOut(
                id=series.id,
                name=series.name,
                description=series.description,
                manga_count=len(series.mangas),
                target_folder=_series_folder(series),
            )
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.get("/{series_id}", response_model=SeriesDetail)
    async def get_series(
        series_id: int,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Get series details with manga list."""
        try:
            series = session.query(Series).filter(Series.id == series_id).first()
            if not series:
                raise HTTPException(status_code=404, detail="Series not found")

            # Get manga with series info
            mangas = []
            for manga in series.mangas:
                # Get chapter and sort_order from association
                result = session.execute(
                    manga_series.select().where(
                        (manga_series.c.manga_gid == manga.gid) &
                        (manga_series.c.series_id == series_id)
                    )
                ).first()
                chapter = result.chapter if result else None
                # The chapter box doubles as the SP number for specials
                sp = sp_label(chapter) if manga.is_special else None
                mangas.append({
                    "gid": manga.gid,
                    "title": manga.title,
                    "final_title": manga.final_title,
                    "chapter": chapter,
                    "sort_order": result.sort_order if result else 0,
                    "is_special": bool(manga.is_special),
                    "sp": sp,
                    # sort key: specials trail the regulars by number
                    "_sp_num": int(sp[2:]) if sp else None,
                })

            # Sort by sort_order; specials trail the regulars — numbered
            # ones in SP01.. order, unnumbered last (same as the tree)
            mangas.sort(key=lambda x: (
                x["is_special"],
                x["_sp_num"] if x["_sp_num"] is not None else 10**9,
                x["sort_order"],
            ))
            for m in mangas:
                m.pop("_sp_num", None)

            return SeriesDetail(
                id=series.id,
                name=series.name,
                description=series.description,
                manga_count=len(mangas),
                mangas=mangas,
                target_folder=_series_folder(series),
            )
        except HTTPException:
            raise
        except Exception as e:
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.put("/{series_id}", response_model=SeriesOut)
    async def update_series(
        series_id: int,
        req: SeriesUpdate,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Update series information."""
        try:
            series = session.query(Series).filter(Series.id == series_id).first()
            if not series:
                raise HTTPException(status_code=404, detail="Series not found")

            if req.name is not None:
                # Check for duplicate name
                if _name_conflicts(session, req.name, _series_folders(series), series_id):
                    raise HTTPException(status_code=400, detail="该目录下已有同名系列")
                if series.name != req.name:
                    series.name = req.name
                    # The series name is part of every member's pack path
                    mark_stale(session, *[m.gid for m in series.mangas])

            if req.description is not None:
                series.description = req.description

            session.commit()
            session.refresh(series)
            return SeriesOut(
                id=series.id,
                name=series.name,
                description=series.description,
                manga_count=len(series.mangas),
                target_folder=_series_folder(series),
            )
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.delete("/{series_id}")
    async def delete_series(
        series_id: int,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Delete a series (manga are not deleted)."""
        try:
            series = session.query(Series).filter(Series.id == series_id).first()
            if not series:
                raise HTTPException(status_code=404, detail="Series not found")

            member_gids = [m.gid for m in series.mangas]
            session.delete(series)
            clear_standalone_specials(session, member_gids)
            # Members lost their series folder/chapter numbering
            mark_stale(session, *member_gids)
            session.commit()
            return {"status": "ok"}
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.post("/{series_id}/manga")
    async def add_manga_to_series(
        series_id: int,
        req: AddMangaToSeriesRequest,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Add manga to a series."""
        try:
            series = session.query(Series).filter(Series.id == series_id).first()
            if not series:
                raise HTTPException(status_code=404, detail="Series not found")

            # Get current max sort_order
            result = session.execute(
                manga_series.select().where(manga_series.c.series_id == series_id)
            ).fetchall()
            max_sort = max([r.sort_order for r in result], default=-1)

            added = []
            for item in req.manga:
                manga = session.query(Manga).filter(Manga.gid == item.gid).first()
                if not manga:
                    continue

                # Check if already in series
                existing = session.execute(
                    manga_series.select().where(
                        (manga_series.c.manga_gid == item.gid) &
                        (manga_series.c.series_id == series_id)
                    )
                ).first()

                if not existing:
                    max_sort += 1
                    stmt = manga_series.insert().values(
                        manga_gid=item.gid,
                        series_id=series_id,
                        chapter=item.chapter,
                        sort_order=item.sort_order if item.sort_order else max_sort,
                    )
                    session.execute(stmt)
                    added.append(item.gid)

            # Joining changes the pack path (series subfolder + chapter)
            mark_stale(session, *added)

            session.commit()
            return {"status": "ok", "added": added}
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.delete("/{series_id}/manga/{manga_gid}")
    async def remove_manga_from_series(
        series_id: int,
        manga_gid: str,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Remove manga from a series."""
        try:
            series = session.query(Series).filter(Series.id == series_id).first()
            if not series:
                raise HTTPException(status_code=404, detail="Series not found")

            stmt = manga_series.delete().where(
                (manga_series.c.manga_gid == manga_gid) &
                (manga_series.c.series_id == series_id)
            )
            result = session.execute(stmt)
            # Leaving a series changes the pack path back to flat naming
            if result.rowcount:
                clear_standalone_specials(session, [manga_gid])
                mark_stale(session, manga_gid)
            session.commit()

            if result.rowcount == 0:
                raise HTTPException(status_code=404, detail="Manga not in series")

            return {"status": "ok"}
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.put("/{series_id}/reorder")
    async def reorder_manga_in_series(
        series_id: int,
        req: ReorderMangaRequest,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Reorder manga within a series."""
        try:
            series = session.query(Series).filter(Series.id == series_id).first()
            if not series:
                raise HTTPException(status_code=404, detail="Series not found")

            # A legacy multi-series member can switch its packed series
            # when only sort_order changes. Use the packer's tie-breaker.
            current = {
                row.manga_gid: row
                for row in session.execute(
                    manga_series.select().where(manga_series.c.series_id == series_id)
                ).fetchall()
            }
            reordered = [
                item.gid for item in req.manga_order
                if item.gid in current and 'sort_order' in item.model_fields_set
                and current[item.gid].sort_order != item.sort_order
            ]
            before = {
                manga: _series_info(session, manga)
                for manga in session.query(Manga).filter(
                    Manga.gid.in_(reordered),
                    Manga.series.any(Series.id != series_id),
                )
            }

            # A chapter edit must not reorder the series, or vice versa.
            changed_gids = set()
            for item in req.manga_order:
                changes = item.model_dump(exclude_unset=True, exclude={'gid'})
                if item.gid not in current or not changes:
                    continue
                session.execute(
                    manga_series.update()
                    .where(
                        (manga_series.c.manga_gid == item.gid) &
                        (manga_series.c.series_id == series_id)
                    )
                    .values(**changes)
                )
                if 'chapter' in changes and current[item.gid].chapter != item.chapter:
                    changed_gids.add(item.gid)

            for manga, previous in before.items():
                if _series_info(session, manga) != previous:
                    changed_gids.add(manga.gid)
            mark_stale(session, *changed_gids)

            session.commit()
            return {"status": "ok"}
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.post("/detect", response_model=DetectSeriesResponse)
    async def detect_series(
        req: DetectSeriesRequest,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Detect series from manga titles.

        Analyzes final_title of each manga to find series patterns.
        Skips manga that are already in a series.
        Tries to match detected series to existing series.
        """
        try:
            # Get existing series list
            existing_series = _series_by_folder(session)

            # Get manga GIDs that are already in a series
            manga_in_series = set()
            for row in session.execute(manga_series.select()).fetchall():
                manga_in_series.add(row.manga_gid)

            # Get manga list with final_title
            mangas_by_folder = defaultdict(list)
            for gid in dict.fromkeys(req.gids):
                manga = session.query(Manga).filter(Manga.gid == gid).first()
                if manga:
                    mangas_by_folder[manga.target_folder].append(_detection_input(manga))

            # Run detection with existing series info
            result = DetectionResult()
            group_folders = []
            for folder, mangas in mangas_by_folder.items():
                scoped = _detect_series(
                    mangas,
                    existing_series=existing_series[folder],
                    manga_in_series=manga_in_series,
                )
                result.series_groups.extend(scoped.series_groups)
                group_folders.extend([folder] * len(scoped.series_groups))
                result.single_works.extend(scoped.single_works)
                result.skipped_in_series.extend(scoped.skipped_in_series)

            # Convert to response format
            response = DetectSeriesResponse(
                series_groups=[
                    DetectedSeriesGroup(
                        series_name=group.series_name,
                        preview_token=_preview_token(folder, group),
                        mangas=[
                            DetectedManga(
                                gid=m.gid,
                                title=m.title,
                                part=m.part,
                            )
                            for m in group.mangas
                        ],
                        existing_series_id=group.existing_series_id,
                        target_folder=folder,
                        existing_series_name=(group.existing_series_candidates[0]['name']
                                              if group.existing_series_id is not None else None),
                        existing_series_candidates=group.existing_series_candidates,
                    )
                    for group, folder in zip(result.series_groups, group_folders)
                ],
                single_works=[
                    DetectedManga(
                        gid=m.gid,
                        title=m.title,
                        part=m.part,
                    )
                    for m in result.single_works
                ],
                skipped_in_series=[
                    DetectedManga(
                        gid=m.gid,
                        title=m.title,
                        part=m.part,
                    )
                    for m in result.skipped_in_series
                ],
            )

            return response
        except Exception as e:
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.post("/apply", response_model=ApplySeriesResponse)
    async def apply_series(
        req: ApplySeriesRequest,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Apply detected series - create series and link manga.

        Create independent series per directory, or join an explicitly chosen
        existing series in the same directory. All groups commit atomically.
        """
        try:
            # Older previews lack creation identity and cannot detect SQLite ID reuse.
            if any(item.has_preview and not item.preview_token for item in req.series):
                raise HTTPException(status_code=409, detail="系列预览缺少校验信息，请刷新页面并重新检测")
            created = 0
            linked = 0
            linked_gids = []
            # Keep SQLite writers out between confirmation checks and linking.
            begin_immediate(session)
            existing_series = _series_by_folder(session)

            for series_item in req.series:
                members = [session.get(Manga, item.gid) for item in series_item.mangas]
                if not members:
                    raise HTTPException(status_code=409 if series_item.has_preview else 400,
                                        detail="系列成员为空，请重新检测")
                if any(m is None for m in members):
                    raise HTTPException(status_code=409, detail="漫画已不存在，请重新检测")
                folders = {m.target_folder for m in members}
                if 'target_folder' in series_item.model_fields_set and folders != {series_item.target_folder}:
                    raise HTTPException(status_code=409, detail="漫画目录已改变，请重新检测")
                if len(folders) != 1:
                    raise HTTPException(status_code=409 if series_item.has_preview else 400,
                                        detail="检测系列不能跨目录，请重新检测")
                folder = next(iter(folders))
                _check_preview(series_item, members, folder, existing_series[folder])
                if series_item.existing_series_id is not None:
                    series = session.get(Series, series_item.existing_series_id)
                else:
                    if _name_conflicts(session, series_item.name, {folder}):
                        raise HTTPException(status_code=409, detail="该目录下已有同名系列，请修改名称或选择加入已有系列")
                    series = Series(name=series_item.name, target_folder=folder)
                    session.add(series)
                    session.flush()
                    created += 1

                for manga_item in series_item.mangas:
                    links = session.execute(manga_series.select().where(
                        manga_series.c.manga_gid == manga_item.gid)).fetchall()
                    if links:
                        if series_item.has_preview or any(link.series_id != series.id for link in links):
                            raise HTTPException(status_code=409, detail="漫画已加入系列，请重新检测")
                        # A repeated direct call for the same link is idempotent.
                        continue

                    session.execute(manga_series.insert().values(
                        manga_gid=manga_item.gid,
                        series_id=series.id,
                        chapter=manga_item.chapter,
                        sort_order=manga_item.sort_order,
                    ))
                    session.expire(series, ['mangas'])
                    linked += 1
                    linked_gids.append(manga_item.gid)

            # Newly linked members get series-style pack paths
            mark_stale(session, *linked_gids)

            session.commit()
            return ApplySeriesResponse(created=created, linked=linked)
        except HTTPException:
            session.rollback()
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    return router


# ── Standalone endpoints for manga operations ────────────────────


def create_manga_operations_router() -> APIRouter:
    """Create router for manga operations (move category, etc.)."""
    router = APIRouter(prefix="/api/manga", tags=["manga-operations"])

    @router.post("/{gid}/move")
    async def move_manga(
        gid: str,
        req: MoveMangaRequest,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Move manga to a different category or update artist/group tags."""
        try:
            from ..models import Tag, TagDefinition
            from ..tag_sync import get_or_create_tag_definition

            manga = session.query(Manga).filter(Manga.gid == gid).first()
            if not manga:
                raise HTTPException(status_code=404, detail="Manga not found")

            # Snapshot for the packed-consistency rollback
            before_folder = manga.target_folder
            before_category = manga.category
            before_author_tags = set(
                session.query(TagDefinition.namespace, TagDefinition.name)
                .join(Tag, Tag.tag_def_id == TagDefinition.id)
                .filter(
                    Tag.manga_gid == gid,
                    TagDefinition.namespace.in_(('artist', 'group', 'cosplayer')),
                )
                .all()
            )

            # Update category if provided
            if req.category is not None:
                manga.category = req.category

            # Explicit folder placement (drag onto a group directory in the
            # tree). The tree groups by target_folder first, so this is what
            # actually moves the manga between directories.
            if req.target_folder is not None:
                manga.target_folder = req.target_folder

            # Artist/group changes invalidate a previously computed folder
            # placement — clear it so grouping falls back to the new tags
            if req.artist is not None or req.group is not None:
                manga.target_folder = None

            # Update artist tag if provided
            if req.artist is not None:
                # Remove existing artist tags
                artist_tags = (
                    session.query(Tag)
                    .join(TagDefinition)
                    .filter(
                        Tag.manga_gid == gid,
                        TagDefinition.namespace == 'artist'
                    )
                ).all()
                for tag in artist_tags:
                    session.delete(tag)

                # Add new artist tag — explicit user move, mark manual
                # so exhentai fetch won't undo it
                if req.artist:
                    tag_def = get_or_create_tag_definition(
                        session, namespace='artist', name=req.artist
                    )
                    tag = Tag(manga_gid=gid, tag_def_id=tag_def.id, origin='manual')
                    session.add(tag)

            # Update group tag if provided
            if req.group is not None:
                # Remove existing group tags
                group_tags = (
                    session.query(Tag)
                    .join(TagDefinition)
                    .filter(
                        Tag.manga_gid == gid,
                        TagDefinition.namespace == 'group'
                    )
                ).all()
                for tag in group_tags:
                    session.delete(tag)

                # Add new group tag — explicit user move, mark manual
                if req.group:
                    tag_def = get_or_create_tag_definition(
                        session, namespace='group', name=req.group
                    )
                    tag = Tag(manga_gid=gid, tag_def_id=tag_def.id, origin='manual')
                    session.add(tag)

            # Folder move / category / author-tag change breaks the packed
            # invariant (path or ComicInfo content) — roll back
            after_author_tags = set(
                session.query(TagDefinition.namespace, TagDefinition.name)
                .join(Tag, Tag.tag_def_id == TagDefinition.id)
                .filter(
                    Tag.manga_gid == gid,
                    TagDefinition.namespace.in_(('artist', 'group', 'cosplayer')),
                )
                .all()
            )
            if (
                manga.target_folder != before_folder
                or manga.category != before_category
                or after_author_tags != before_author_tags
            ):
                mark_stale(session, gid)

            session.commit()
            session.refresh(manga)
            return {"status": "ok", "gid": gid}
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    @router.post("/{gid}/move-to-tag")
    async def move_manga_to_tag(
        gid: str,
        req: MoveToTagRequest,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Place a manga into the folder of one of its own author-ish tags.

        Used by the 移动到目标分组 picker for ambiguous manga (several
        artist/group/cosplayer tags): the chosen tag's folder name is
        formatted by the single source of truth in organizer.
        """
        try:
            from ..organizer import _format_folder_name
            from ..models import Tag, TagDefinition

            if req.namespace not in ("artist", "group", "cosplayer"):
                raise HTTPException(
                    status_code=422,
                    detail="namespace must be artist, group or cosplayer",
                )

            manga = session.query(Manga).filter(Manga.gid == gid).first()
            if not manga:
                raise HTTPException(status_code=404, detail=f"Manga not found: {gid}")

            # The tag must belong to this manga
            tag_def = (
                session.query(TagDefinition)
                .join(Tag, Tag.tag_def_id == TagDefinition.id)
                .filter(
                    Tag.manga_gid == gid,
                    TagDefinition.namespace == req.namespace,
                    TagDefinition.name == req.name,
                )
                .first()
            )
            if not tag_def:
                raise HTTPException(
                    status_code=404,
                    detail=f"Tag not found on manga: {req.namespace}:{req.name}",
                )

            before_folder = manga.target_folder
            manga.target_folder = _format_folder_name(tag_def)
            if manga.target_folder != before_folder:
                mark_stale(session, gid)
            session.commit()
            return {
                "status": "ok",
                "gid": gid,
                "target_folder": manga.target_folder,
            }
        except HTTPException:
            raise
        except Exception as e:
            session.rollback()
            raise HTTPException(status_code=500, detail=str(e))
        finally:
            session.close()

    return router
