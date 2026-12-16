"""Tests for the EhViewer source module.

The source seam: locate (config) + read (EhViewer sqlite format).
Two adapters prove the seam real — a configured file in production,
a tmp sqlite file here.
"""

from __future__ import annotations

import sqlite3
from pathlib import Path

from ehv_organizer.config import Config
from ehv_organizer.ehviewer_source import category_name, load, read_all

from ehviewer_db_factory import create_ehviewer_db


MANGA_DATA = [
    {
        "gid": 1009453,
        "title": "Test Title",
        "title_jpn": "テストタイトル",
        "category": 1,
        "uploader": "test_uploader",
        "rating": 4.5,
        "simple_language": "Chinese",
    }
]

TAGS_DATA = [
    {
        "gid": 1009453,
        "artist": "Artist Name",
        "group": "Group Name",
        "language": "Chinese",
        "female": "tag1,tag2",
        "male": "tag3",
        "misc": "misc_tag",
    }
]


def write_config(tmp_path: Path, ehviewer_database: str | None) -> Config:
    """Write a temp config with an optional ehviewer_database path."""
    cfg_path = tmp_path / "config.yaml"
    lines = [f"paths:\n  ehviewer_download: '{tmp_path / 'new-download'}'\n"]
    if ehviewer_database is not None:
        lines.append(f"  ehviewer_database: '{ehviewer_database}'\n")
    cfg_path.write_text("".join(lines), encoding="utf-8")
    return Config(cfg_path)


class TestLoad:
    """Test locating the database through the config value."""

    def test_load_configured_file(self, tmp_path: Path):
        """A configured existing file is read."""
        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, MANGA_DATA, TAGS_DATA)
        config = write_config(tmp_path, str(db_path))

        data = load(config)

        assert data is not None
        assert len(data.manga_list) == 1
        assert data.token_by_gid["ehv:1009453"] == "token123"

    def test_load_unset_returns_none(self, tmp_path: Path):
        """No configured path → None (degradation, not an error)."""
        config = write_config(tmp_path, None)

        assert load(config) is None

    def test_load_empty_string_returns_none(self, tmp_path: Path):
        """Empty configured path → None."""
        config = write_config(tmp_path, "")

        assert load(config) is None

    def test_load_missing_file_returns_none(self, tmp_path: Path):
        """Configured file deleted (EhViewer rotates exports) → None."""
        config = write_config(tmp_path, str(tmp_path / "ghost.db"))

        assert load(config) is None

    def test_load_corrupt_file_raises(self, tmp_path: Path):
        """Existing but unreadable file → a real failure, raises."""
        db_path = tmp_path / "broken.db"
        db_path.write_text("this is not sqlite")
        config = write_config(tmp_path, str(db_path))

        try:
            load(config)
        except sqlite3.DatabaseError:
            pass
        else:
            raise AssertionError("expected sqlite3.DatabaseError for corrupt file")


class TestReadAll:
    """Test reading the EhViewer sqlite format."""

    def test_read_all_data(self, tmp_path: Path):
        """Manga rows, tokens and tags are parsed with ehv: prefix."""
        db_path = tmp_path / "test.db"
        create_ehviewer_db(db_path, MANGA_DATA, TAGS_DATA)

        data = read_all(db_path)

        assert len(data.manga_list) == 1
        assert data.manga_list[0]["gid"] == "ehv:1009453"
        assert data.manga_list[0]["title"] == "Test Title"
        assert data.manga_list[0]["title_jpn"] == "テストタイトル"
        assert data.manga_list[0]["category"] == 1
        assert data.manga_list[0]["uploader"] == "test_uploader"
        assert data.manga_list[0]["rating"] == 4.5
        assert data.manga_list[0]["simple_language"] == "Chinese"

        assert data.token_by_gid["ehv:1009453"] == "token123"

        tags = data.tags_by_gid["ehv:1009453"]
        assert len(tags) == 7  # artist, group, language, female (2), male, misc
        assert any(t["namespace"] == "artist" and t["key"] == "Artist Name" for t in tags)
        assert any(t["namespace"] == "group" and t["key"] == "Group Name" for t in tags)
        assert any(t["namespace"] == "language" and t["key"] == "Chinese" for t in tags)

    def test_read_all_data_empty(self, tmp_path: Path):
        """An existing but empty database yields empty data, not None."""
        db_path = tmp_path / "test.db"
        create_ehviewer_db(db_path, [], [])

        data = read_all(db_path)

        assert len(data.manga_list) == 0
        assert len(data.tags_by_gid) == 0
        assert len(data.token_by_gid) == 0

    def test_read_all_data_tag_deduplication(self, tmp_path: Path):
        """Duplicate tags within one gallery are deduplicated."""
        db_path = tmp_path / "test.db"
        create_ehviewer_db(db_path, MANGA_DATA, [])
        conn = sqlite3.connect(db_path)
        conn.execute(
            'INSERT INTO Gallery_Tags (GID, ARTIST, "GROUP", LANGUAGE, FEMALE) VALUES (?, ?, ?, ?, ?)',
            (1009453, "Artist Name", "Group Name", "Chinese", "tag1,tag1,tag2"),
        )
        conn.commit()
        conn.close()

        data = read_all(db_path)

        tags = data.tags_by_gid["ehv:1009453"]
        # artist, group, language, tag1, tag2 (deduplicated)
        assert len(tags) == 5
        assert any(t["namespace"] == "tag" and t["key"] == "tag1" for t in tags)
        assert any(t["namespace"] == "tag" and t["key"] == "tag2" for t in tags)


class TestCategoryName:
    """Test EhViewer category ID mapping."""

    def test_known_categories(self):
        assert category_name(1) == "Doujinshi"
        assert category_name(2) == "Manga"

    def test_unknown_category(self):
        assert category_name(99) is None
