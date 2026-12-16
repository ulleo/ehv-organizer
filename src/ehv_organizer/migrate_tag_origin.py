"""Migration script to add the tags.origin column.

origin records where a tag link came from:
- 'ehviewer'  — imported by scanning the EhViewer database
- 'exhentai'  — fetched from exhentai
- 'manual'    — added by the user in the editor (never deleted by fetch)

Backfill: tag links whose definition was user-created (source='user')
are marked 'manual'. Everything else stays NULL (unknown/auto) until
the next scan/fetch confirms it.
"""

from __future__ import annotations

import sqlite3
from pathlib import Path


def migrate_tag_origin(db_path: str | Path) -> None:
    """Add tags.origin column and backfill manual links.

    Parameters
    ----------
    db_path:
        Path to the SQLite database file.
    """
    conn = sqlite3.connect(str(db_path))
    cursor = conn.cursor()

    try:
        cursor.execute("SELECT name FROM sqlite_master WHERE type='table' AND name='tags'")
        if not cursor.fetchone():
            print("tags table does not exist, skipping migration")
            return

        cursor.execute("PRAGMA table_info(tags)")
        columns = [col[1] for col in cursor.fetchall()]
        if "origin" in columns:
            print("tags.origin already exists, skipping")
            return

        cursor.execute("ALTER TABLE tags ADD COLUMN origin VARCHAR(16)")
        print("Added tags.origin column")

        # Backfill layer 1: links to user-created definitions are manual
        cursor.execute(
            """
            UPDATE tags
            SET origin = 'manual'
            WHERE id IN (
                SELECT t.id FROM tags t
                JOIN tag_definitions td ON td.id = t.tag_def_id
                WHERE td.source = 'user'
            )
            """
        )
        marked = cursor.rowcount
        conn.commit()
        print(f"Marked {marked} tag links as 'manual' (user-created definitions)")
    finally:
        conn.close()


if __name__ == "__main__":
    import sys

    db = sys.argv[1] if len(sys.argv) > 1 else "data/organizer.db"
    migrate_tag_origin(db)
