"""Migration script to change chapter field from Float to String.

This script migrates the manga_series table to support chapter ranges like "2-3".
"""

from __future__ import annotations

import sqlite3
from pathlib import Path


def migrate_chapter_field(db_path: str | Path) -> None:
    """Migrate chapter field from Float to String type.

    Parameters
    ----------
    db_path:
        Path to the SQLite database file.
    """
    conn = sqlite3.connect(str(db_path))
    cursor = conn.cursor()

    try:
        # Check if manga_series table exists
        cursor.execute(
            "SELECT name FROM sqlite_master WHERE type='table' AND name='manga_series'"
        )
        if not cursor.fetchone():
            print("manga_series table does not exist, skipping migration")
            return

        # Check current column type
        cursor.execute("PRAGMA table_info(manga_series)")
        columns = cursor.fetchall()
        chapter_col = None
        for col in columns:
            if col[1] == 'chapter':
                chapter_col = col
                break

        if chapter_col is None:
            print("chapter column does not exist, skipping migration")
            return

        # Check if already TEXT type
        col_type = chapter_col[2].upper()
        if col_type in ('TEXT', 'VARCHAR', 'STRING'):
            print("chapter column is already String type, skipping migration")
            return

        print(f"Migrating chapter column from {col_type} to TEXT...")

        # SQLite doesn't support ALTER COLUMN, so we need to recreate the table
        # 1. Create new table with correct schema
        cursor.execute("""
            CREATE TABLE manga_series_new (
                manga_gid VARCHAR(64) NOT NULL,
                series_id INTEGER NOT NULL,
                chapter VARCHAR(32),
                sort_order INTEGER DEFAULT 0,
                PRIMARY KEY (manga_gid, series_id),
                FOREIGN KEY (manga_gid) REFERENCES manga (gid),
                FOREIGN KEY (series_id) REFERENCES series (id)
            )
        """)

        # 2. Copy data, converting chapter float to string
        cursor.execute("""
            INSERT INTO manga_series_new (manga_gid, series_id, chapter, sort_order)
            SELECT manga_gid, series_id,
                   CASE
                       WHEN chapter IS NOT NULL THEN CAST(chapter AS TEXT)
                       ELSE NULL
                   END,
                   sort_order
            FROM manga_series
        """)

        # 3. Drop old table and rename new table
        cursor.execute("DROP TABLE manga_series")
        cursor.execute("ALTER TABLE manga_series_new RENAME TO manga_series")

        conn.commit()
        print("Migration completed successfully")

    except Exception as e:
        conn.rollback()
        print(f"Migration failed: {e}")
        raise
    finally:
        conn.close()


if __name__ == "__main__":
    import sys

    if len(sys.argv) > 1:
        db_path = sys.argv[1]
    else:
        # Default path
        db_path = Path.home() / "Project" / "ehv-organizer" / "data" / "organizer.db"

    migrate_chapter_field(db_path)
