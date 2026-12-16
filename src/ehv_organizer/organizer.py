"""Organizer service for manga classification and title cleaning."""

from __future__ import annotations

import re
from dataclasses import dataclass
from typing import Any

from sqlalchemy.orm import Session

from .models import Manga, Tag, TagDefinition
from .packer import mark_stale


# ── Data models ──────────────────────────────────────────────────


@dataclass
class OrganizeResult:
    """Result of organizing a manga."""
    success: bool
    suggested_folder: str | None = None
    suggested_title: str | None = None
    classification: str | None = None  # 'artist', 'group', 'cosplayer', 'multi', 'unknown'
    error: str | None = None


# ── Clean title extraction ───────────────────────────────────────


def extract_clean_title(title: str, title_jpn: str | None = None) -> str:
    """Extract clean title from original title.

    Priority:
    1. title_jpn (if not empty)
    2. title (if contains Japanese characters)
    3. title (English fallback)

    Cleaning steps:
    1. Remove leading (xxx) and [xxx] groups (repeatedly)
    2. Remove trailing [xxx] tags (repeatedly)
    3. Normalize spaces

    Parameters
    ----------
    title:
        Original title.
    title_jpn:
        Japanese title (optional).

    Returns
    -------
    str:
        Cleaned title.
    """
    # Choose best title
    if title_jpn and title_jpn.strip():
        clean = title_jpn
    elif _contains_japanese(title):
        clean = title
    else:
        clean = title

    # Remove leading (xxx) and [xxx] groups, e.g.
    # "(C99) [Artist (Circle)] Title" → "Title"
    # A [xxx] group closes on the first ']' so nested () inside circle
    # names ("Ruu Kikaku (Ruuen Rouga)") don't break the match.
    leading_group = re.compile(r'^\s*(\[[^\]]*\]|\([^)]*\))\s*')
    previous = None
    while previous != clean:
        previous = clean
        clean = leading_group.sub('', clean)

    # Remove trailing [xxx] tags, e.g.
    # "Title [中国翻訳] [DL版]" → "Title"
    trailing_group = re.compile(r'\s*\[[^\]]*\]\s*$')
    previous = None
    while previous != clean:
        previous = clean
        clean = trailing_group.sub('', clean)

    # Normalize spaces
    clean = re.sub(r'\s+', ' ', clean).strip()

    return clean if clean else title


def _contains_japanese(text: str) -> bool:
    """Check if text contains Japanese characters (hiragana/katakana)."""
    return bool(re.search(r'[぀-ゟ゠-ヿ]', text))


# ── Classification logic ─────────────────────────────────────────


def _format_folder_name(tag_definition) -> str:
    """Format folder name from tag definition.

    Format: "display_name (name)" if display_name exists, otherwise just "name"

    Parameters
    ----------
    tag_definition:
        TagDefinition object with name and display_name.

    Returns
    -------
    str:
        Formatted folder name.
    """
    if tag_definition.display_name and tag_definition.display_name != tag_definition.name:
        return f"{tag_definition.display_name} ({tag_definition.name})"
    return tag_definition.name


def _author_tags(manga: Manga) -> tuple[list, list, list]:
    """Collect artist/group/cosplayer tag definitions of a manga."""
    artists, groups, cosplayers = [], [], []
    for tag in manga.tags:
        if tag.tag_definition:
            ns = tag.tag_definition.namespace
            if ns == 'artist':
                artists.append(tag.tag_definition)
            elif ns == 'group':
                groups.append(tag.tag_definition)
            elif ns == 'cosplayer':
                cosplayers.append(tag.tag_definition)
    return artists, groups, cosplayers


def is_ambiguous(artists: list, groups: list, cosplayers: list) -> bool:
    """True when the folder can't be decided automatically.

    That's whenever more than one author-ish tag exists in total —
    either multiple in one namespace (2 artists) or a combination
    (artist + group), each offering a different candidate folder.
    """
    return len(artists) + len(groups) + len(cosplayers) > 1


def classify_manga(manga: Manga) -> OrganizeResult:
    """Classify manga based on tags and suggest folder/title.

    Unplaced rules (待整理/_unknown, see CONTEXT.md §整理分组):
    1. Any namespace with multiple tags (2+ artists/groups/cosplayers)
       → '多作者'
    2. Single artist → artist folder (regardless of group/cosplayer)
    3. No artist, single group → group folder
    4. No artist/group, single cosplayer → cosplayer folder
    5. None at all → '_unknown'

    Folder name format: "display_name (name)" if has translation, otherwise just "name"

    Parameters
    ----------
    manga:
        Manga object with tags loaded.

    Returns
    -------
    OrganizeResult:
        Classification result with suggested folder and title.
    """
    artists, groups, cosplayers = _author_tags(manga)

    suggested_title = extract_clean_title(manga.title, manga.title_japanese)

    if len(artists) > 1 or len(groups) > 1 or len(cosplayers) > 1:
        # Multiple tags in one namespace — can't pick automatically
        return OrganizeResult(
            success=True,
            suggested_folder='多作者',
            suggested_title=suggested_title,
            classification='multi',
        )

    if artists:
        return OrganizeResult(
            success=True,
            suggested_folder=_format_folder_name(artists[0]),
            suggested_title=suggested_title,
            classification='artist',
        )
    if groups:
        return OrganizeResult(
            success=True,
            suggested_folder=_format_folder_name(groups[0]),
            suggested_title=suggested_title,
            classification='group',
        )
    if cosplayers:
        return OrganizeResult(
            success=True,
            suggested_folder=_format_folder_name(cosplayers[0]),
            suggested_title=suggested_title,
            classification='cosplayer',
        )
    return OrganizeResult(
        success=True,
        suggested_folder='_unknown',
        suggested_title=suggested_title,
        classification='unknown',
    )


# ── Organize function ────────────────────────────────────────────


def organize_manga(db_session: Session, gid: str) -> OrganizeResult:
    """Organize a single manga.

    Parameters
    ----------
    db_session:
        Database session.
    gid:
        Manga GID.

    Returns
    -------
    OrganizeResult:
        Organization result.
    """
    from sqlalchemy.orm import joinedload

    # Get manga with tags and tag definitions eagerly loaded
    from .models import Tag, TagDefinition
    manga = db_session.query(Manga).options(
        joinedload(Manga.tags).joinedload(Tag.tag_definition)
    ).filter_by(gid=gid).first()
    if not manga:
        return OrganizeResult(success=False, error=f"Manga {gid} not found")

    # Classify manga
    result = classify_manga(manga)

    # Placement rules depend on whether the manga already sits in a real
    # folder (target_folder set and not _unknown):
    # - unplaced: always apply the suggested folder (multiples → 多作者)
    # - placed with exactly one author tag: move to the suggested folder
    # - placed with several author tags (artist+group, multiples): KEEP
    #   the current folder — ambiguous, user resolves via 移动到目标分组
    artists, groups, cosplayers = _author_tags(manga)
    placed = bool(manga.target_folder) and manga.target_folder != '_unknown'
    keep_current = placed and is_ambiguous(artists, groups, cosplayers)

    if result.success:
        old_folder = manga.target_folder
        old_title = manga.final_title
        # Only update final_title if it's not already set (preserve user edits)
        if not manga.final_title:
            manga.final_title = result.suggested_title
        if keep_current:
            result.suggested_folder = manga.target_folder
            result.classification = 'kept'
        else:
            manga.target_folder = result.suggested_folder
        # 整理重跑只有改变了打包路径（分组/标题）才回退 packed，否则保持绿色
        path_changed = manga.target_folder != old_folder or manga.final_title != old_title
        if manga.status != 'packed':
            manga.status = 'organized'
        elif path_changed:
            mark_stale(db_session, manga.gid)
        db_session.commit()

    return result


@dataclass
class BatchOrganizeResult:
    """Result of batch organizing manga."""
    total: int
    success: int
    failed: int
    errors: list[str]


def batch_organize_manga(
    db_session: Session,
    gids: list[str],
    task_manager=None,
) -> BatchOrganizeResult:
    """Organize multiple manga.

    Parameters
    ----------
    db_session:
        Database session.
    gids:
        List of manga GIDs.
    task_manager:
        Optional task manager for progress tracking.

    Returns
    -------
    BatchOrganizeResult:
        Batch organization result.
    """
    total = len(gids)
    success = 0
    failed = 0
    errors = []

    for i, gid in enumerate(gids):
        try:
            # Update progress
            if task_manager:
                manga = db_session.query(Manga).filter_by(gid=gid).first()
                title = manga.title[:30] if manga else gid
                task_manager.update(
                    current=i + 1,
                    total=total,
                    phase='organizing',
                    message=f'正在整理 ({i + 1}/{total}): {title}'
                )

            result = organize_manga(db_session, gid)
            if result.success:
                success += 1
            else:
                failed += 1
                errors.append(f"{gid}: {result.error}")
        except Exception as e:
            failed += 1
            errors.append(f"{gid}: {str(e)}")

    return BatchOrganizeResult(
        total=total,
        success=success,
        failed=failed,
        errors=errors,
    )


def clear_standalone_specials(session: Session, gids: list[str] | None = None) -> None:
    """Clear SP after the last series association disappears; caller commits."""
    session.flush()
    query = session.query(Manga).filter(
        Manga.is_special.is_(True), ~Manga.series.any(),
    )
    if gids is not None:
        query = query.filter(Manga.gid.in_(gids))
    mangas = query.all()
    for manga in mangas:
        manga.is_special = False
    mark_stale(session, *(manga.gid for manga in mangas))
