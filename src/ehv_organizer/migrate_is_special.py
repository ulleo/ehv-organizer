"""Migration script to add manga.is_special (Kavita SP special marking).

Adds the is_special column to existing databases; create_all already
handles fresh databases. See CONTEXT.md §四.
"""
from __future__ import annotations

import sqlite3
from pathlib import Path


def migrate_is_special(db_path: str | Path) -> None:
    """Add is_special column to the manga table if missing.

    Parameters
    ----------
    db_path:
        Path to the SQLite database file.
    """
    conn = sqlite3.connect(str(db_path))
    cursor = conn.cursor()

    try:
        cursor.execute("SELECT name FROM sqlite_master WHERE type='table' AND name='manga'")
        if not cursor.fetchone():
            print("manga table does not exist, skipping migration")
            return

        cursor.execute("PRAGMA table_info(manga)")
        columns = [col[1] for col in cursor.fetchall()]
        if 'is_special' in columns:
            print("is_special column already exists, skipping migration")
            return

        print("Adding is_special column to manga...")
        cursor.execute("ALTER TABLE manga ADD COLUMN is_special BOOLEAN NOT NULL DEFAULT 0")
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

    migrate_is_special(db_path)
