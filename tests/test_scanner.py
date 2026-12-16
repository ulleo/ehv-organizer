"""Tests for the scanner service."""

from __future__ import annotations

from pathlib import Path
from unittest.mock import patch

import pytest
from sqlalchemy.orm import Session

from ehv_organizer.config import Config
from ehv_organizer.exhentai import ExhentaiResult
from ehv_organizer.models import Manga, Tag, TagDefinition
from ehv_organizer.scanner import (
    ScanResult,
    extract_gid_from_folder_name,
    fetch_tags_from_exhentai,
    scan_directory,
)

from ehviewer_db_factory import create_ehviewer_db, create_manga_folder


# ── Tests ─────────────────────────────────────────────────────────


class TestExtractGidFromFolderName:
    """Test GID extraction from folder names."""

    def test_extract_gid_simple(self):
        """Test extracting GID from simple folder name."""
        assert extract_gid_from_folder_name("1009453-Test Title") == "ehv:1009453"

    def test_extract_gid_with_complex_title(self):
        """Test extracting GID from folder name with complex title."""
        folder_name = "1009453-(C80) [Ruu Kikaku (Ruuen Rouga)] FARFALLA Due [Chinese] [lvlvbubu个人汉化]"
        assert extract_gid_from_folder_name(folder_name) == "ehv:1009453"

    def test_extract_gid_invalid_format(self):
        """Test extracting GID from invalid folder name."""
        with pytest.raises(ValueError):
            extract_gid_from_folder_name("invalid-folder")

    def test_extract_gid_no_dash(self):
        """Test extracting GID from folder name without dash."""
        with pytest.raises(ValueError):
            extract_gid_from_folder_name("1009453")


class TestScanDirectory:
    """Test the main scan directory function.

    The EhViewer database is located through the configured value
    (``paths.ehviewer_database``) — no auto-detection, so the fixtures
    simply point the config at a tmp sqlite file.
    """

    def test_scan_directory_new_manga(self, tmp_path: Path, config: Config, db_session: Session):
        """Test scanning directory with new manga."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "Test Title", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [
            {
                "gid": 1009453,
                "title": "Test Title",
                "title_jpn": "テストタイトル",
                "category": 1,
                "uploader": "test_uploader",
                "rating": 4.5,
                "simple_language": "Chinese",
            }
        ], [
            {
                "gid": 1009453,
                "artist": "Artist Name",
                "group": "Group Name",
                "language": "Chinese",
                "female": "tag1,tag2",
            }
        ])
        config.set("paths.ehviewer_database", str(db_path))

        result = scan_directory(config, db_session)

        assert result.total == 1
        assert result.new == 1
        assert result.updated == 0
        assert len(result.errors) == 0

        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga is not None
        assert manga.title == "Test Title"
        assert manga.title_japanese == "テストタイトル"
        assert manga.token == "token123"
        assert manga.status == "pending"

        tags = db_session.query(Tag).filter_by(manga_gid="ehv:1009453").all()
        assert len(tags) > 0

        tag_defs = db_session.query(TagDefinition).all()
        assert len(tag_defs) > 0
        assert any(t.namespace == "artist" and t.name == "Artist Name" for t in tag_defs)
        assert any(t.namespace == "group" and t.name == "Group Name" for t in tag_defs)

    def test_scan_directory_update_existing(self, tmp_path: Path, config: Config, db_session: Session):
        """Test scanning directory updates existing manga."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "Test Title", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [
            {
                "gid": 1009453,
                "title": "Updated Title",
                "title_jpn": "更新タイトル",
                "category": 1,
                "uploader": "test_uploader",
                "rating": 4.5,
                "simple_language": "Chinese",
            }
        ], [])
        config.set("paths.ehviewer_database", str(db_path))

        existing_manga = Manga(
            gid="ehv:1009453",
            title="Old Title",
            source_path=str(download_dir / "1009453-Test Title"),
            status="organized",
        )
        db_session.add(existing_manga)
        db_session.commit()

        result = scan_directory(config, db_session)

        assert result.total == 1
        assert result.new == 0
        assert result.updated == 1
        assert len(result.errors) == 0

        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga.title == "Updated Title"
        assert manga.status == "organized"  # preserved

    def test_scan_directory_multiple_manga(self, tmp_path: Path, config: Config, db_session: Session):
        """Test scanning directory with multiple manga."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "Title 1", 5)
        create_manga_folder(download_dir, 1009454, "Title 2", 10)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [
            {"gid": 1009453, "title": "Title 1"},
            {"gid": 1009454, "title": "Title 2"},
        ], [])
        config.set("paths.ehviewer_database", str(db_path))

        result = scan_directory(config, db_session)

        assert result.total == 2
        assert result.new == 2
        assert result.updated == 0
        assert len(result.errors) == 0

    def test_scan_directory_read_only(self, tmp_path: Path, config: Config, db_session: Session):
        """Test that scan directory does not modify source directory."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        manga_folder = create_manga_folder(download_dir, 1009453, "Test Title", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009453, "title": "Test Title"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        original_files = set(manga_folder.rglob("*"))
        scan_directory(config, db_session)

        assert set(manga_folder.rglob("*")) == original_files

    def test_scan_directory_manga_not_in_db(self, tmp_path: Path, config: Config, db_session: Session):
        """A folder missing from an available DB is archived from the folder
        name (stale export), with a summary notice — rescan with an
        up-to-date DB fills in the metadata later."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "Test Title", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [], [])
        config.set("paths.ehviewer_database", str(db_path))

        result = scan_directory(config, db_session)

        assert result.new == 1
        assert any("不在 EhViewer 数据库" in e for e in result.errors)
        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga is not None
        assert manga.token is None
        assert manga.title == "Test Title"  # folder name minus GID

    def test_scan_not_in_db_then_rescan_with_db_fills_metadata(self, tmp_path: Path, config: Config, db_session: Session):
        """Folder-name archive first, then an up-to-date DB enriches it on rescan."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "Test Title", 5)

        # 1st scan: empty DB → archived from folder name
        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [], [])
        config.set("paths.ehviewer_database", str(db_path))
        scan_directory(config, db_session)
        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga.token is None

        # 2nd scan: DB now contains the manga → update path fills metadata
        from ehviewer_db_factory import create_ehviewer_db as rebuild
        db_path.unlink()
        rebuild(db_path, [
            {"gid": 1009453, "title": "Real Title", "title_jpn": "本タイトル"}
        ], [
            {"gid": 1009453, "artist": "Artist Name"}
        ])
        result = scan_directory(config, db_session)
        db_session.refresh(manga)
        assert result.updated == 1
        assert manga.title == "Real Title"
        assert manga.title_japanese == "本タイトル"
        assert manga.token == "token123"

    def test_scan_preserves_existing_titles_against_empty_db_values(self, tmp_path, config, db_session):
        """Empty TITLE/TITLE_JPN in the EhViewer DB must not wipe existing values."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "Test Title", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [
            {"gid": 1009453, "title": None, "title_jpn": None, "simple_language": None}
        ], [])
        config.set("paths.ehviewer_database", str(db_path))

        existing = Manga(
            gid="ehv:1009453",
            title="Fetched From Exhentai",
            title_japanese="取得済みの日本語タイトル",
            token="oldtoken",
            source_path=str(download_dir / "1009453-Test Title"),
            status="organized",
        )
        db_session.add(existing)
        db_session.commit()

        scan_directory(config, db_session)

        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga.title == "Fetched From Exhentai"
        assert manga.title_japanese == "取得済みの日本語タイトル"

    def test_scan_imports_tags_with_ehviewer_origin(self, tmp_path, config, db_session):
        """Tags imported from the EhViewer DB are marked origin='ehviewer'."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "Test Title", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009453, "title": "T"}], [
            {"gid": 1009453, "artist": "Some Artist"}
        ])
        config.set("paths.ehviewer_database", str(db_path))

        scan_directory(config, db_session)

        keys = _tag_keys(db_session, "ehv:1009453")
        assert keys.get(("artist", "Some Artist")) == "ehviewer"


class TestScanDirectoryDegraded:
    """Degraded mode: the EhViewer source is unavailable (unset or
    missing file). The scan proceeds — manga are archived from folder
    names only, token stays NULL, no ehv metadata."""

    def test_scan_degraded_no_config(self, tmp_path: Path, config: Config, db_session: Session):
        """Unset ehviewer_database → scan continues from folder names."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "(C80) [Artist] Title [Chinese]", 5)

        result = scan_directory(config, db_session)

        assert result.total == 1
        assert result.new == 1
        assert result.updated == 0
        # Degradation notice present, no per-manga errors
        assert len(result.errors) == 1
        assert "不可用" in result.errors[0]

        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga is not None
        assert manga.token is None
        assert manga.title == "(C80) [Artist] Title [Chinese]"  # folder name minus GID
        assert manga.status == "pending"
        # No tags imported
        assert db_session.query(Tag).filter_by(manga_gid="ehv:1009453").count() == 0

    def test_scan_degraded_missing_file(self, tmp_path: Path, config: Config, db_session: Session):
        """Configured but deleted file (EhViewer rotation) → same degradation."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009453, "Test Title", 5)

        config.set("paths.ehviewer_database", str(tmp_path / "ghost.db"))

        result = scan_directory(config, db_session)

        assert result.new == 1
        assert any("不可用" in e for e in result.errors)
        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga.token is None

    def test_scan_degraded_preserves_organized_manga(self, tmp_path: Path, config: Config, db_session: Session):
        """Degraded rescan keeps existing organized fields."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        folder = create_manga_folder(download_dir, 1009453, "Test Title", 5)

        existing = Manga(
            gid="ehv:1009453",
            title="Original",
            final_title="Kept Final Title",
            status="organized",
            source_path=str(folder),
        )
        db_session.add(existing)
        db_session.commit()

        result = scan_directory(config, db_session)

        assert result.new == 0
        assert result.updated == 1
        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga.title == "Original"  # degraded scan doesn't touch titles
        assert manga.final_title == "Kept Final Title"
        assert manga.status == "organized"


class TestFetchTagsDegraded:
    """fetch_tags with an unavailable source returns softly."""

    def test_fetch_tags_no_source(self, config: Config, db_session: Session):
        """No EhViewer database → warning + fetched=0, not an exception."""
        result = fetch_tags_from_exhentai(config, db_session)

        assert result.total == 0
        assert result.fetched == 0
        assert result.skipped == 0
        assert len(result.errors) == 1
        assert "不可用" in result.errors[0]


def _seed_fetch_manga(tmp_path, config, db_session):
    """Seed one manga with token plus a manual and a stale-auto tag."""
    download_dir = tmp_path / "new-download"
    download_dir.mkdir()
    create_manga_folder(download_dir, 1009453, "Test Title", 5)

    db_path = tmp_path / "ehviewer.db"
    create_ehviewer_db(db_path, [{"gid": 1009453, "title": "Test Title"}], [])
    config.set("paths.ehviewer_database", str(db_path))

    db_session.add(Manga(
        gid="ehv:1009453",
        title="Test Title",
        title_japanese="既存の日本語タイトル",
        token="token123",
        source_path=str(download_dir / "1009453-Test Title"),
        status="pending",
    ))
    from ehv_organizer.tag_sync import get_or_create_tag_definition
    manual_def = get_or_create_tag_definition(db_session, namespace="tag", name="my manual tag")
    stale_def = get_or_create_tag_definition(db_session, namespace="tag", name="stale auto tag")
    db_session.add(Tag(manga_gid="ehv:1009453", tag_def_id=manual_def.id, origin="manual"))
    db_session.add(Tag(manga_gid="ehv:1009453", tag_def_id=stale_def.id, origin=None))
    db_session.commit()
    return "ehv:1009453"


def _tag_keys(db_session, gid):
    from ehv_organizer.models import TagDefinition
    rows = (
        db_session.query(Tag, TagDefinition)
        .join(TagDefinition, TagDefinition.id == Tag.tag_def_id)
        .filter(Tag.manga_gid == gid)
        .all()
    )
    return {(td.namespace, td.name): t.origin for t, td in rows}


class TestFetchTagsMerge:
    """Merge semantics: manual tags survive, stale auto tags go."""

    @patch("ehv_organizer.scanner.fetch_gallery_with_retry")
    def test_manual_preserved_stale_auto_deleted(self, mock_fetch, tmp_path, config, db_session):
        """Manual tag survives fetch; stale auto tag is removed; new tags added."""
        gid = _seed_fetch_manga(tmp_path, config, db_session)
        mock_fetch.return_value = ExhentaiResult(
            title="New Title",
            title_jpn=None,  # exhentai has no Japanese title
            tags={"artist": ["artist1"], "female": ["big breasts"]},
        )

        result = fetch_tags_from_exhentai(config, db_session, [gid])

        assert result.fetched == 1
        keys = _tag_keys(db_session, gid)
        assert ("tag", "my manual tag") in keys               # manual survives
        assert keys[("tag", "my manual tag")] == "manual"
        assert ("tag", "stale auto tag") not in keys          # stale auto deleted
        assert ("artist", "artist1") in keys
        assert keys[("artist", "artist1")] == "exhentai"
        assert ("female", "big breasts") in keys              # real namespace kept

        # empty title_jpn from exhentai does not overwrite existing
        manga = db_session.query(Manga).filter_by(gid=gid).first()
        assert manga.title == "New Title"
        assert manga.title_japanese == "既存の日本語タイトル"

    @patch("ehv_organizer.scanner.fetch_gallery_with_retry")
    def test_additive_mode_deletes_nothing(self, mock_fetch, tmp_path, config, db_session):
        """additive=True keeps stale tags (initial full-library pass)."""
        gid = _seed_fetch_manga(tmp_path, config, db_session)
        mock_fetch.return_value = ExhentaiResult(tags={"artist": ["artist1"]})

        fetch_tags_from_exhentai(config, db_session, [gid], additive=True)

        keys = _tag_keys(db_session, gid)
        assert ("tag", "stale auto tag") in keys              # kept in additive mode
        assert ("artist", "artist1") in keys

    @patch("ehv_organizer.scanner.fetch_gallery_with_retry")
    def test_confirmed_existing_tag_origin_refreshed(self, mock_fetch, tmp_path, config, db_session):
        """An auto tag also present in exhentai's set gets origin='exhentai'."""
        gid = _seed_fetch_manga(tmp_path, config, db_session)
        mock_fetch.return_value = ExhentaiResult(tags={"tag": ["stale auto tag"]})

        fetch_tags_from_exhentai(config, db_session, [gid])

        keys = _tag_keys(db_session, gid)
        assert keys[("tag", "stale auto tag")] == "exhentai"


class TestScanResult:
    """Test ScanResult model."""

    def test_scan_result_model(self):
        """Test ScanResult model creation."""
        result = ScanResult(total=10, new=5, updated=3, errors=["error1", "error2"])
        assert result.total == 10
        assert result.new == 5
        assert result.updated == 3
        assert result.errors == ["error1", "error2"]

    def test_scan_result_defaults(self):
        """Test ScanResult model with defaults."""
        result = ScanResult(total=0, new=0, updated=0)
        assert result.errors == []


class TestScanPrune:
    """Prune semantics (user-confirmed): source folder gone AND not present
    under kavita_library → the record is stale and is removed, regardless
    of status. A copy sitting in kavita_library protects the record."""

    def test_manga_removed_when_source_gone_and_not_in_library(self, tmp_path, config, db_session):
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009454, "Other", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009454, "title": "Other"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        db_session.add(Manga(
            gid="ehv:1009453",
            title="Gone From Source",
            source_path=str(tmp_path / "gone"),
            status="organized",
            target_folder="Some Artist",
        ))
        db_session.commit()

        scan_directory(config, db_session)

        assert db_session.query(Manga).filter_by(gid="ehv:1009453").first() is None

    def test_manga_kept_when_packed_cbz_exists(self, tmp_path, config, db_session):
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009454, "Other", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009454, "title": "Other"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        # Simulate a packed CBZ already sitting in kavita_library — the
        # packed CBZ keeps the record alive after the source is gone
        # (CONTEXT.md §四 源目录清理闭环)
        cbz = tmp_path / "kavita_library" / "Some Artist" / "Packed Away.cbz"
        cbz.parent.mkdir(parents=True)
        cbz.write_bytes(b"fake cbz")

        db_session.add(Manga(
            gid="ehv:1009453",
            title="Packed Away",
            source_path=str(tmp_path / "gone"),
            status="packed",
            target_folder="Some Artist",
            packed_path="Some Artist/Packed Away.cbz",
        ))
        db_session.commit()

        scan_directory(config, db_session)

        assert db_session.query(Manga).filter_by(gid="ehv:1009453").first() is not None

    def test_manga_pruned_when_source_and_cbz_both_gone(self, tmp_path, config, db_session):
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        create_manga_folder(download_dir, 1009454, "Other", 5)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009454, "title": "Other"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        # Source gone AND the recorded CBZ is gone too → record dies.
        # (An artist folder existing in the library no longer keeps it.)
        (tmp_path / "kavita_library" / "Some Artist").mkdir(parents=True)

        db_session.add(Manga(
            gid="ehv:1009453",
            title="Packed Away",
            source_path=str(tmp_path / "gone"),
            status="packed",
            target_folder="Some Artist",
            packed_path="Some Artist/Packed Away.cbz",
        ))
        db_session.commit()

        scan_directory(config, db_session)

        assert db_session.query(Manga).filter_by(gid="ehv:1009453").first() is None

    def test_packed_rolled_back_when_cbz_deleted(self, tmp_path, config, db_session):
        """Source present but packed CBZ gone (cleaned target dir) → 待重打."""
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        folder = create_manga_folder(download_dir, 1009453, "Kept Source", 3)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009453, "title": "Kept Source"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        db_session.add(Manga(
            gid="ehv:1009453",
            title="Kept Source",
            final_title="Kept Source",
            source_path=str(folder),
            status="packed",
            target_folder="Some Artist",
            packed_path="Some Artist/Kept Source.cbz",
        ))
        db_session.commit()

        result = scan_directory(config, db_session)

        assert result.stale_packed == 1
        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga is not None          # record survives (source exists)
        assert manga.status == "organized"  # green requires the CBZ
        assert manga.packed_path == "Some Artist/Kept Source.cbz"  # kept as reference
        assert any("CBZ 不存在" in e for e in result.errors)

    def test_packed_stays_when_cbz_exists(self, tmp_path, config, db_session):
        """Source present and a valid current CBZ still there → stays packed."""
        from ehv_organizer.packer import pack_manga
        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        folder = create_manga_folder(download_dir, 1009453, "Kept Source", 3)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009453, "title": "Kept Source"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        db_session.add(Manga(
            gid="ehv:1009453",
            title="Kept Source",
            final_title="Kept Source",
            source_path=str(folder),
            status="packed",
            target_folder="Some Artist",
            packed_path="Some Artist/Kept Source.cbz",
        ))
        db_session.commit()

        scan_directory(config, db_session)
        assert pack_manga(db_session, "ehv:1009453", config.kavita_library_path).success

        result = scan_directory(config, db_session)

        assert result.stale_packed == 0
        manga = db_session.query(Manga).filter_by(gid="ehv:1009453").first()
        assert manga.status == "packed"

    def test_packed_restored_when_cbz_reappears_matching(self, tmp_path, config, db_session):
        """待重打 manga whose CBZ came back and still matches the DB → green again."""
        import zipfile as zf_zipfile

        from ehv_organizer.packer import build_comicinfo

        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        folder = create_manga_folder(download_dir, 1009453, "Kept Source", 3)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009453, "title": "Kept Source"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        manga = Manga(
            gid="ehv:1009453",
            title="Kept Source",
            final_title="Kept Source",
            source_path=str(folder),
            status="organized",
            target_folder="Some Artist",
            packed_path="Some Artist/Kept Source.cbz",
        )
        db_session.add(manga)
        db_session.commit()

        # First scan normalizes token/category/language into the record;
        # the CBZ must reflect that post-scan state
        scan_directory(config, db_session)

        cbz = tmp_path / "kavita_library" / "Some Artist" / "Kept Source.cbz"
        cbz.parent.mkdir(parents=True)
        with zf_zipfile.ZipFile(cbz, "w") as zf:
            zf.writestr("ComicInfo.xml", build_comicinfo(db_session, manga))
            zf.writestr("1.jpg", b"img")

        # As rolled back earlier while the library was missing
        manga.status = "organized"
        db_session.commit()

        result = scan_directory(config, db_session)

        assert result.restored_packed == 1
        assert db_session.query(Manga).filter_by(gid="ehv:1009453").first().status == "packed"
        assert any("恢复" in e for e in result.errors)

    def test_stale_cbz_not_restored(self, tmp_path, config, db_session):
        """待重打 manga whose CBZ predates an edit → stays organized."""
        import zipfile as zf_zipfile

        from ehv_organizer.packer import build_comicinfo

        download_dir = tmp_path / "new-download"
        download_dir.mkdir()
        folder = create_manga_folder(download_dir, 1009453, "Kept Source", 3)

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009453, "title": "Kept Source"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        manga = Manga(
            gid="ehv:1009453",
            title="Kept Source",
            final_title="Kept Source",
            source_path=str(folder),
            status="organized",
            target_folder="Some Artist",
            packed_path="Some Artist/Kept Source.cbz",
        )
        db_session.add(manga)
        db_session.commit()

        scan_directory(config, db_session)

        # CBZ built from the post-scan state (as originally packed)…
        cbz = tmp_path / "kavita_library" / "Some Artist" / "Kept Source.cbz"
        cbz.parent.mkdir(parents=True)
        with zf_zipfile.ZipFile(cbz, "w") as zf:
            zf.writestr("ComicInfo.xml", build_comicinfo(db_session, manga))
            zf.writestr("1.jpg", b"img")

        # …then the DB moved on (an edit after packing)
        manga.notes = "newer note"
        db_session.commit()

        result = scan_directory(config, db_session)

        assert result.restored_packed == 0
        assert db_session.query(Manga).filter_by(gid="ehv:1009453").first().status == "organized"
