"""Scanner service for reading manga from new-download directory."""

from __future__ import annotations

import re
import zipfile
import zlib

from pydantic import BaseModel
from sqlalchemy.orm import Session

from .config import Config
from .ehviewer_source import category_name, load as load_ehviewer
from .exhentai import ExhentaiResult, _split_tags, fetch_gallery_with_retry
from .models import Manga, Tag
from .packer import _path_candidates, build_comicinfo, mark_stale
from .tag_sync import get_or_create_tag_definition


# ── Pydantic models ──────────────────────────────────────────────


class ScanResult(BaseModel):
    """Result of a scan operation."""

    total: int
    new: int
    updated: int
    removed: int = 0
    stale_packed: int = 0
    restored_packed: int = 0
    errors: list[str] = []


class FetchTagsResult(BaseModel):
    """Result of a tag fetch operation."""

    total: int
    fetched: int
    skipped: int
    errors: list[str] = []


# ── Helper functions ─────────────────────────────────────────────


def extract_gid_from_folder_name(folder_name: str) -> str:
    """Extract GID from folder name.

    Folder names follow the pattern: {GID}-{Title}
    Example: "1009453-(C80) [Ruu Kikaku (Ruuen Rouga)] FARFALLA Due [Chinese]"

    The GID is prefixed with "ehv:" to indicate it's from EhViewer.

    Parameters
    ----------
    folder_name:
        Name of the folder (not the full path).

    Returns
    -------
    str:
        The extracted GID in format "ehv:{number}".

    Raises
    ------
    ValueError:
        If the folder name doesn't match the expected pattern.
    """
    match = re.match(r"^(\d+)-", folder_name)
    if not match:
        raise ValueError(f"Invalid folder name format: {folder_name}")
    return f"ehv:{match.group(1)}"


# ── Main scan function (local only) ──────────────────────────────


def scan_directory(config: Config, db_session: Session, progress_manager=None) -> ScanResult:
    """Scan new-download directory and import manga basic information.

    This function only reads local data:
    - Directory structure from new-download path
    - Basic info from EhViewer database (titles, category, language)
    - Tags from EhViewer database (if available)

    No network requests are made. Tag fetching from exhentai is a separate step.

    Parameters
    ----------
    config:
        Application configuration.
    db_session:
        SQLAlchemy database session.
    progress_manager:
        Optional ScanTaskManager for progress updates.

    Returns
    -------
    ScanResult:
        Summary of the scan operation.
    """
    download_dir = config.ehviewer_download_path

    errors: list[str] = []
    total = 0
    new = 0
    updated = 0
    not_in_db_count = 0

    # Check if download directory exists
    if not download_dir.exists():
        errors.append(f"Download directory not found: {download_dir}")
        return ScanResult(total=0, new=0, updated=0, errors=errors)

    # Load EhViewer source. The configured value is authoritative; an
    # unavailable source (unset or file gone) degrades the scan instead
    # of aborting it — manga are archived from folder names only.
    ehviewer_data = load_ehviewer(config)
    if ehviewer_data is None:
        errors.append(
            "EhViewer 数据库不可用（未配置或文件不存在），本次扫描漫画仅从文件名建档"
        )
        manga_by_gid: dict[str, dict] = {}
        tags_by_gid = {}
        token_by_gid = {}
    else:
        try:
            manga_by_gid = {m["gid"]: m for m in ehviewer_data.manga_list}
            tags_by_gid = ehviewer_data.tags_by_gid
            token_by_gid = ehviewer_data.token_by_gid
        except Exception as e:
            errors.append(f"Failed to read manga from database: {e}")
            return ScanResult(total=0, new=0, updated=0, errors=errors)

    # Count manga folders first for progress tracking
    manga_folders = [f for f in download_dir.iterdir() if f.is_dir()]
    total_folders = len(manga_folders)

    if progress_manager:
        progress_manager.update(
            total=total_folders,
            phase="scanning",
            message=f"Found {total_folders} manga folders"
        )

    # Scan download directory for manga folders
    for idx, folder_path in enumerate(manga_folders, 1):
        folder_name = folder_path.name

        # Extract GID from folder name
        try:
            gid = extract_gid_from_folder_name(folder_name)
        except ValueError:
            errors.append(f"Invalid folder name: {folder_name}")
            continue

        total += 1

        # Update progress
        if progress_manager:
            progress_manager.update(
                current=idx,
                message=f"Processing: {folder_name[:50]}..."
            )

        # Check if manga exists in EhViewer database
        if gid not in manga_by_gid:
            # Not in the EhViewer database — either the export is stale
            # (new downloads after the export) or no source at all.
            # Archive from the folder name only: token stays NULL (UI
            # shows the 无EHV badge); a rescan with an up-to-date export
            # fills in titles/tokens/tags via the update path.
            title_from_folder = re.sub(r"^\d+-", "", folder_name, count=1)
            existing_not_in_db = db_session.query(Manga).filter_by(gid=gid).first()
            if existing_not_in_db:
                existing_not_in_db.source_path = str(folder_path)
                updated += 1
            else:
                db_session.add(Manga(
                    gid=gid,
                    title=title_from_folder,
                    source_path=str(folder_path),
                    status="pending",
                ))
                new += 1
            not_in_db_count += 1
            continue

        manga_info = manga_by_gid[gid]

        # Get tags from local EhViewer database
        tags_data = tags_by_gid.get(gid, [])

        # Get category name and token
        category = category_name(manga_info.get("category", 0))
        token = token_by_gid.get(gid)

        # Check if manga already exists in database
        existing_manga = db_session.query(Manga).filter_by(gid=gid).first()

        if existing_manga:
            # Update basic info only, preserve organized data.
            # Empty values never overwrite what we already have — the
            # EhViewer DB is often missing TITLE_JPN, and a scan must
            # not degrade titles fetched from exhentai earlier.
            existing_manga.token = token
            if manga_info["title"]:
                existing_manga.title = manga_info["title"]
            if manga_info.get("title_jpn"):
                existing_manga.title_japanese = manga_info.get("title_jpn")
            existing_manga.source_path = str(folder_path)
            existing_manga.category = category
            if manga_info.get("simple_language"):
                existing_manga.language = manga_info.get("simple_language")
            # Preserve final_title, target_folder, status, notes
            # Only reset status if it was pending (not organized/packed/error)
            if existing_manga.status == 'pending':
                existing_manga.status = 'pending'
            updated += 1

            # Get existing tag keys to avoid duplicates
            existing_tag_keys = set()
            for tag in existing_manga.tags:
                if tag.tag_definition:
                    existing_tag_keys.add((tag.tag_definition.namespace, tag.tag_definition.name))
        else:
            # Create new manga
            new_manga = Manga(
                gid=gid,
                token=token,
                title=manga_info["title"],
                title_japanese=manga_info.get("title_jpn"),
                source_path=str(folder_path),
                category=category,
                language=manga_info.get("simple_language"),
                status="pending",
            )
            db_session.add(new_manga)
            new += 1

        # Import tags from local database (only add new ones)
        for tag_info in tags_data:
            namespace = tag_info["namespace"]
            name = tag_info["key"]

            # Skip if tag already exists
            if existing_manga and (namespace, name) in existing_tag_keys:
                continue

            # Find or create tag definition
            tag_def = get_or_create_tag_definition(
                db_session,
                namespace=namespace,
                name=name,
                source="ehtagtranslation",
            )

            # Create tag linking manga to tag definition
            tag = Tag(
                manga_gid=gid,
                tag_def_id=tag_def.id,
                origin='ehviewer',
            )
            db_session.add(tag)

    # Summary notice for folder-name archiving (skip when the whole source
    # is unavailable — its degradation notice already covers everything)
    if not_in_db_count and ehviewer_data is not None:
        errors.append(f"{not_in_db_count} 本漫画不在 EhViewer 数据库中，仅从文件名建档")

    # Remove manga from database that no longer exist in source directory
    existing_gids_in_source = set()
    for folder_path in manga_folders:
        try:
            gid = extract_gid_from_folder_name(folder_path.name)
            existing_gids_in_source.add(gid)
        except ValueError:
            pass

    # Get kavita_library path for checking "已入库" status
    kavita_library = config.kavita_library_path

    # Find all manga in database
    all_manga = db_session.query(Manga).all()
    removed = 0
    for manga in all_manga:
        if manga.gid not in existing_gids_in_source:
            # Source directory doesn't have this manga. The packed CBZ is
            # the only other thing keeping the record alive (CONTEXT.md §四
            # 源目录清理闭环): CBZ exists → keep the record; gone too → prune.
            if manga.packed_path and (kavita_library / manga.packed_path).is_file():
                continue  # Packed CBZ still in library, keep the record

            # Not in source and not in library - remove from database
            db_session.query(Tag).filter_by(manga_gid=manga.gid).delete()
            db_session.delete(manga)
            removed += 1

    # Reconcile both historical and newly imported metadata against the CBZ.
    # Retain packed_path so stale records can be rebuilt without their source.
    db_session.flush()
    stale_packed = 0
    restored_packed = 0
    for manga in db_session.query(Manga).all():
        if manga.status not in {"packed", "organized"}:
            continue
        # Tag links were inserted by foreign key; reload the relationship
        # before rendering current metadata in this same scan.
        db_session.expire(manga, ["tags"])
        cbz_path = kavita_library / manga.packed_path if manga.packed_path else None
        problem = None
        if cbz_path is None or not cbz_path.is_file():
            problem = "CBZ 不存在"
        elif (not manga.target_folder or manga.target_folder == "_unknown"
              or manga.packed_path not in _path_candidates(db_session, manga)):
            problem = "CBZ 路径与当前整理结果不一致"
        else:
            try:
                with zipfile.ZipFile(cbz_path) as zf:
                    metadata = [info for info in zf.infolist()
                                if info.filename.casefold() == "comicinfo.xml"]
                    if len(metadata) != 1:
                        raise ValueError("ComicInfo 元数据缺失或存在多个同名条目")
                    stored = zf.read(metadata[0])
                if stored != build_comicinfo(db_session, manga):
                    problem = "ComicInfo 与当前数据库不一致"
            except (OSError, zipfile.BadZipFile, KeyError, ValueError, RuntimeError, EOFError, zlib.error) as exc:
                problem = f"CBZ 元数据无法读取：{exc}"
        if problem:
            if manga.status == "packed":
                stale_packed += mark_stale(db_session, manga.gid)
            if manga.packed_path:
                errors.append(f"{manga.gid}: {problem}，保持待重打")
        elif manga.status == "organized":
            manga.status = "packed"
            restored_packed += 1
    if restored_packed:
        errors.append(f"{restored_packed} 本待重打漫画的 CBZ 与数据库一致（目标目录回来了？），已恢复为已入库")

    # Commit all changes
    try:
        db_session.commit()
    except Exception as e:
        db_session.rollback()
        errors.append(f"Failed to commit to database: {e}")
        return ScanResult(total=total, new=new, updated=updated, errors=errors)

    if progress_manager:
        progress_manager.update(errors=errors)

    return ScanResult(
        total=total,
        new=new,
        updated=updated,
        removed=removed,
        stale_packed=stale_packed,
        restored_packed=restored_packed,
        errors=errors,
    )


# ── Fetch tags from exhentai ─────────────────────────────────────


def fetch_tags_from_exhentai(
    config: Config,
    db_session: Session,
    gids: list[str] | None = None,
    progress_manager=None,
    additive: bool = False,
) -> FetchTagsResult:
    """Fetch tags from exhentai for manga that don't have tags.

    Merge semantics: manually added tags (origin='manual') are never
    deleted; stale auto tags (origin NULL/'ehviewer'/'exhentai') not in
    exhentai's response are removed. Existing links confirmed by
    exhentai get origin='exhentai'; missing ones are added.

    Parameters
    ----------
    config:
        Application configuration.
    db_session:
        SQLAlchemy database session.
    gids:
        Optional list of specific GIDs to fetch tags for. If None, fetches for all manga without tags.
    progress_manager:
        Optional ScanTaskManager for progress updates.
    additive:
        When True, never delete existing tags — only add/refresh. Used
        for the initial full-library pass while origins are still
        unknown.

    Returns
    -------
    FetchTagsResult:
        Summary of the tag fetch operation.
    """
    errors: list[str] = []
    fetched = 0
    skipped = 0

    # Load tokens from the EhViewer source. Unavailable source (unset
    # or missing file) is a soft return, not an error.
    ehviewer_data = load_ehviewer(config)
    if ehviewer_data is None:
        errors.append("EhViewer 数据库不可用（未配置或文件不存在），无法拉取标签")
        return FetchTagsResult(total=0, fetched=0, skipped=0, errors=errors)

    token_by_gid = ehviewer_data.token_by_gid

    # Get manga to fetch tags for
    if gids:
        manga_list = db_session.query(Manga).filter(Manga.gid.in_(gids)).all()
    else:
        # Find manga without tags
        from sqlalchemy import func
        manga_with_tags = db_session.query(Tag.manga_gid).distinct().subquery()
        manga_list = db_session.query(Manga).filter(
            ~Manga.gid.in_(db_session.query(manga_with_tags.c.manga_gid))
        ).all()

    total = len(manga_list)

    if progress_manager:
        progress_manager.update(
            total=total,
            phase="fetching_tags",
            message=f"Found {total} manga to fetch tags for"
        )

    for idx, manga in enumerate(manga_list, 1):
        gid = manga.gid

        # Update progress
        if progress_manager:
            progress_manager.update(
                current=idx,
                message=f"Fetching tags: {manga.title[:50]}..."
            )

        # Get token for this manga
        token = token_by_gid.get(gid)
        if not token:
            skipped += 1
            continue

        # Extract numeric GID
        try:
            numeric_gid = int(gid.split(":")[1])
        except (ValueError, IndexError):
            errors.append(f"Invalid GID format: {gid}")
            skipped += 1
            continue

        # Fetch from exhentai
        exhentai_result = fetch_gallery_with_retry(numeric_gid, token, config)

        if exhentai_result.error:
            if "network" in exhentai_result.error:
                errors.append(f"Exhentai fetch failed for {gid}: {exhentai_result.error}")
            skipped += 1
            continue

        # Update titles if available (never overwrite existing values with empty)
        if exhentai_result.title:
            manga.title = exhentai_result.title
        if exhentai_result.title_jpn:
            manga.title_japanese = exhentai_result.title_jpn

        # Map existing tag links by (namespace, name)
        existing_tags: dict[tuple[str, str], Tag] = {}
        for tag in db_session.query(Tag).filter_by(manga_gid=gid).all():
            if tag.tag_definition:
                existing_tags[(tag.tag_definition.namespace, tag.tag_definition.name)] = tag

        # Collect the exhentai tag set as (namespace, name) pairs,
        # preserving the real namespace — EhTagTranslation keys
        # translations by namespace (female:tomboy → 假小子), so
        # flattening female/male/mixed/other to "tag" would orphan
        # every translation (see migrate_tag_namespace.py)
        exhentai_keys: set[tuple[str, str]] = set()
        for namespace, tag_values in exhentai_result.tags.items():
            ns = namespace.lower().strip() or "tag"
            for tag_value in tag_values:
                for split_value in _split_tags([tag_value]):
                    exhentai_keys.add((ns, split_value))

        # Remove stale auto tags (manual tags are never touched)
        tags_changed = False
        if not additive:
            for key, tag in existing_tags.items():
                if key not in exhentai_keys and tag.origin != 'manual':
                    db_session.delete(tag)
                    tags_changed = True

        # Add missing tags, refresh origin on confirmed existing ones
        for ns, name in exhentai_keys:
            existing = existing_tags.get((ns, name))
            if existing:
                if existing.origin != 'manual':
                    existing.origin = 'exhentai'
                continue
            tag_def = get_or_create_tag_definition(
                db_session,
                namespace=ns,
                name=name,
                source="ehtagtranslation",
            )
            db_session.add(Tag(
                manga_gid=gid,
                tag_def_id=tag_def.id,
                origin='exhentai',
            ))
            tags_changed = True

        # Tag content changed → the packed CBZ is no longer consistent
        # with the DB; roll back to organized（待重打）. Origin refreshes
        # don't count — they never reach ComicInfo.xml.
        if tags_changed and manga.status == 'packed':
            manga.status = 'organized'

        # Commit after each manga
        try:
            db_session.commit()
            fetched += 1
        except Exception as e:
            db_session.rollback()
            errors.append(f"Failed to commit tags for {gid}: {e}")
            skipped += 1

    return FetchTagsResult(
        total=total,
        fetched=fetched,
        skipped=skipped,
        errors=errors,
    )
