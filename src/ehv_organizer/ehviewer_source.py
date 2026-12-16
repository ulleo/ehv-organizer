"""EhViewer local database source.

This module owns every fact about EhViewer's private sqlite format:
where the database file lives (the configured path — there is no
auto-detection) and how to read it (DOWNLOADS / Gallery_Tags tables,
category IDs). See CONTEXT.md §术语.

Degradation contract: an unavailable source (not configured, or the
configured file is gone — EhViewer rotates its timestamped exports) is
*not* an error. ``load`` returns None and callers degrade: manga are
archived from folder names only, with ``token=NULL``.
"""

from __future__ import annotations

import sqlite3
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from .config import Config


# ── Data models ───────────────────────────────────────────────────


@dataclass
class EhViewerData:
    """Everything the app needs from the EhViewer database."""

    manga_list: list[dict[str, Any]] = field(default_factory=list)
    tags_by_gid: dict[str, list[dict[str, str]]] = field(default_factory=dict)
    token_by_gid: dict[str, str] = field(default_factory=dict)


# ── Locating the database ─────────────────────────────────────────


def load(config: Config) -> EhViewerData | None:
    """Load EhViewer data from the configured database file.

    The config value (``paths.ehviewer_database``) is authoritative.
    Returns None when the source is unavailable — callers degrade,
    they don't fail. A file that exists but can't be read raises
    (that is a real failure, not a degraded mode).

    Parameters
    ----------
    config:
        Application configuration.

    Returns
    -------
    EhViewerData or None:
        Parsed database content, or None when unavailable.
    """
    db_path = config.ehviewer_database_path
    if not db_path.is_file():
        return None
    return read_all(db_path)


# ── Reading the database ──────────────────────────────────────────


def read_all(db_path: Path) -> EhViewerData:
    """Read all manga and tags information from the EhViewer database
    in a single connection.

    Parameters
    ----------
    db_path:
        Path to the EhViewer .db file.

    Returns
    -------
    EhViewerData:
        Parsed manga rows, tags grouped by GID, and tokens by GID.
        GID keys carry the "ehv:" prefix.
    """
    conn = sqlite3.connect(db_path)
    conn.row_factory = sqlite3.Row
    cursor = conn.cursor()

    try:
        # Read manga
        cursor.execute("""
            SELECT GID, TOKEN, TITLE, TITLE_JPN, CATEGORY, UPLOADER, RATING, SIMPLE_LANGUAGE
            FROM DOWNLOADS
        """)
        rows = cursor.fetchall()

        manga_list: list[dict[str, Any]] = []
        token_by_gid: dict[str, str] = {}
        for row in rows:
            gid = f"ehv:{row['GID']}"
            manga_list.append({
                "gid": gid,
                "title": row["TITLE"] or "",
                "title_jpn": row["TITLE_JPN"],
                "category": row["CATEGORY"],
                "uploader": row["UPLOADER"],
                "rating": row["RATING"],
                "simple_language": row["SIMPLE_LANGUAGE"],
            })
            token_by_gid[gid] = row["TOKEN"]

        # Read all tags
        cursor.execute("""
            SELECT GID, ARTIST, COSPLAYER, CHARACTER, FEMALE, "GROUP", LANGUAGE, MALE, MISC, MIXED, OTHER, PARODY
            FROM Gallery_Tags
        """)
        tag_rows = cursor.fetchall()

        # Map column names to namespace names
        namespace_map = {
            "ARTIST": "artist",
            "COSPLAYER": "cosplayer",
            "CHARACTER": "character",
            "GROUP": "group",
            "LANGUAGE": "language",
            "PARODY": "parody",
        }

        # Multi-value namespaces (comma-separated)
        multi_value_columns = ["FEMALE", "MALE", "MISC", "MIXED", "OTHER"]

        tags_by_gid: dict[str, list[dict[str, str]]] = {}
        for row in tag_rows:
            gid = f"ehv:{row['GID']}"
            tags = []

            # Single-value namespaces
            for column, namespace in namespace_map.items():
                value = row[column]
                if value and value.strip():
                    tags.append({"namespace": namespace, "key": value.strip()})

            # Multi-value namespaces
            for column in multi_value_columns:
                value = row[column]
                if value and value.strip():
                    for tag_value in value.split(","):
                        tag_value = tag_value.strip()
                        if tag_value:
                            tags.append({"namespace": "tag", "key": tag_value})

            # Deduplicate tags
            seen = set()
            unique_tags = []
            for tag in tags:
                tag_key = (tag["namespace"], tag["key"])
                if tag_key not in seen:
                    seen.add(tag_key)
                    unique_tags.append(tag)

            tags_by_gid[gid] = unique_tags

        return EhViewerData(
            manga_list=manga_list,
            tags_by_gid=tags_by_gid,
            token_by_gid=token_by_gid,
        )
    finally:
        conn.close()


def category_name(category_id: int) -> str | None:
    """Convert EhViewer category ID to category name.

    Parameters
    ----------
    category_id:
        The category ID from EhViewer.

    Returns
    -------
    str or None:
        Category name, or None if unknown.
    """
    # EhViewer category mapping
    categories = {
        1: "Doujinshi",
        2: "Manga",
        3: "Artist CG",
        4: "Game CG",
        5: "Western",
        6: "Non-H",
        7: "Image Set",
        8: "Cosplay",
        9: "Asian Porn",
        10: "Misc",
    }
    return categories.get(category_id)
