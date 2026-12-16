"""Factories for building EhViewer test fixtures.

Shared by test_ehviewer_source.py and test_scanner.py.
"""

from __future__ import annotations

import sqlite3
from pathlib import Path


def create_ehviewer_db(db_path: Path, manga_data: list[dict], tags_data: list[dict]) -> None:
    """Create a test EhViewer database with sample data."""
    conn = sqlite3.connect(db_path)
    cursor = conn.cursor()

    # Create DOWNLOADS table
    cursor.execute("""
        CREATE TABLE IF NOT EXISTS "DOWNLOADS" (
            "GID" INTEGER PRIMARY KEY NOT NULL,
            "TOKEN" TEXT,
            "TITLE" TEXT,
            "TITLE_JPN" TEXT,
            "THUMB" TEXT,
            "CATEGORY" INTEGER NOT NULL,
            "POSTED" TEXT,
            "UPLOADER" TEXT,
            "RATING" REAL NOT NULL,
            "SIMPLE_LANGUAGE" TEXT,
            "STATE" INTEGER NOT NULL,
            "LEGACY" INTEGER NOT NULL,
            "TIME" INTEGER NOT NULL,
            "LABEL" TEXT,
            "ARCHIVE_URI" TEXT
        )
    """)

    # Create Gallery_Tags table
    cursor.execute("""
        CREATE TABLE IF NOT EXISTS "Gallery_Tags" (
            "GID" INTEGER PRIMARY KEY NOT NULL,
            "ROWS" TEXT,
            "ARTIST" TEXT,
            "COSPLAYER" TEXT,
            "CHARACTER" TEXT,
            "FEMALE" TEXT,
            "GROUP" TEXT,
            "LANGUAGE" TEXT,
            "MALE" TEXT,
            "MISC" TEXT,
            "MIXED" TEXT,
            "OTHER" TEXT,
            "PARODY" TEXT,
            "RECLASS" TEXT,
            "CREATE_TIME" INTEGER,
            "UPDATE_TIME" INTEGER
        )
    """)

    # Insert manga data
    for manga in manga_data:
        cursor.execute(
            """
            INSERT INTO DOWNLOADS (GID, TOKEN, TITLE, TITLE_JPN, CATEGORY, UPLOADER, RATING, SIMPLE_LANGUAGE, STATE, LEGACY, TIME)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                manga["gid"],
                manga.get("token", "token123"),
                manga.get("title", "Test Title"),
                manga.get("title_jpn", "テストタイトル"),
                manga.get("category", 1),
                manga.get("uploader", "test_uploader"),
                manga.get("rating", 4.5),
                manga.get("simple_language", "Chinese"),
                manga.get("state", 1),
                manga.get("legacy", 0),
                manga.get("time", 1234567890),
            ),
        )

    # Insert tags data
    for tags in tags_data:
        cursor.execute(
            """
            INSERT INTO Gallery_Tags (GID, ARTIST, "GROUP", LANGUAGE, FEMALE, MALE, MISC)
            VALUES (?, ?, ?, ?, ?, ?, ?)
            """,
            (
                tags["gid"],
                tags.get("artist", ""),
                tags.get("group", ""),
                tags.get("language", ""),
                tags.get("female", ""),
                tags.get("male", ""),
                tags.get("misc", ""),
            ),
        )

    conn.commit()
    conn.close()


def create_manga_folder(base_path: Path, gid: int, title: str, num_images: int = 5) -> Path:
    """Create a test manga folder with images."""
    folder_name = f"{gid}-{title}"
    folder_path = base_path / folder_name
    folder_path.mkdir(parents=True, exist_ok=True)

    # Create test images
    for i in range(1, num_images + 1):
        image_path = folder_path / f"{i:08d}.jpg"
        image_path.write_bytes(b"fake image data")

    return folder_path
