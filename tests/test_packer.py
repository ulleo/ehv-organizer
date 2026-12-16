"""Tests for the CBZ packing module (CONTEXT.md §四 spec v1.1)."""

from __future__ import annotations

import asyncio
import zipfile
from pathlib import Path
from xml.etree import ElementTree as ET

import pytest
from sqlalchemy.orm import Session

from ehv_organizer.models import Manga, Series, Tag, TagDefinition, manga_series
from ehv_organizer.packer import (
    build_comicinfo,
    format_tag,
    mark_stale,
    normalize_chapter,
    pack_batch,
    pack_manga,
    sanitize_name,
    sp_label,
)
from ehv_organizer.tag_sync import get_or_create_tag_definition


# ── Fixtures ──────────────────────────────────────────────────────


@pytest.fixture()
def kavita_root(tmp_path: Path) -> Path:
    root = tmp_path / "kavita_library"
    root.mkdir()
    return root


@pytest.fixture()
def source_dir(tmp_path: Path) -> Path:
    """A source folder with natural-sort traps, a hidden file and a subdir."""
    src = tmp_path / "new-download" / "1009453-Test Gallery"
    src.mkdir(parents=True)
    (src / "10.jpg").write_bytes(b"ten")
    (src / "2.jpg").write_bytes(b"two")
    (src / "1.jpg").write_bytes(b"one")
    (src / ".thumb").write_bytes(b"hidden")
    (src / ".ehviewer").write_bytes(b"hidden")
    (src / "extra").mkdir()
    (src / "extra" / "nested.jpg").write_bytes(b"nested")
    return src


def _add_tag(session: Session, gid: str, namespace: str, name: str,
             display_name: str | None = None) -> None:
    tag_def = get_or_create_tag_definition(
        session, namespace=namespace, name=name, display_name=display_name
    )
    session.add(Tag(manga_gid=gid, tag_def_id=tag_def.id, origin="ehviewer"))


@pytest.fixture()
def manga(db_session, source_dir) -> Manga:
    """A grouped, non-series manga with a variety of tags."""
    m = Manga(
        gid="ehv:1009453",
        token="tok123",
        title="Raw Title",
        final_title="Final: Title?",
        target_folder="Artist A (artist_a)",
        source_path=str(source_dir),
        category="Manga",
        language="JA",
        status="organized",
        notes="我的备注",
    )
    db_session.add(m)
    _add_tag(db_session, "ehv:1009453", "artist", "artist_a", "艺术家A")
    _add_tag(db_session, "ehv:1009453", "group", "circle_x", "社团X")
    _add_tag(db_session, "ehv:1009453", "female", "mind control", "催眠")
    _add_tag(db_session, "ehv:1009453", "female", "horns", "![](https://eht.x/horns.png)角")
    db_session.commit()
    return m


# ── sanitize / normalize ──────────────────────────────────────────


class TestSanitizeName:
    def test_illegal_chars(self):
        assert sanitize_name('a/b\\c:d*e?f"g<h>i') == "a_b_c_d_e_f_g_h_i"

    def test_pipe_to_katakana_middle_dot(self):
        assert sanitize_name("A|B") == "A・B"

    def test_trailing_dots_and_spaces(self):
        assert sanitize_name("name. . ") == "name"
        assert sanitize_name("  name  ") == "name"

    def test_keeps_intermediate_dots(self):
        assert sanitize_name("v1.2 chapter") == "v1.2 chapter"

    def test_no_length_handling(self):
        long = "x" * 300
        assert len(sanitize_name(long)) == 300


class TestNormalizeChapter:
    def test_single_float(self):
        assert normalize_chapter("4.0") == "4"

    def test_single_int_untouched(self):
        assert normalize_chapter("4") == "4"
        assert normalize_chapter("4.5") == "4.5"

    def test_range_kept(self):
        assert normalize_chapter("2-3") == "2-3"
        assert normalize_chapter("2.0-3.0") == "2-3"

    def test_text_chapter_untouched(self):
        assert normalize_chapter("前編") == "前編"
        assert normalize_chapter("EX") == "EX"

    def test_none(self):
        assert normalize_chapter(None) is None

    def test_numeric_input(self):
        # Pre-migration rows store floats in the VARCHAR chapter column
        assert normalize_chapter(1.0) == "1"
        assert normalize_chapter(2.5) == "2.5"
        assert normalize_chapter(3) == "3"
        assert normalize_chapter("") is None


# ── tag formatting ────────────────────────────────────────────────


class TestFormatTag:
    def test_with_translation(self):
        td = TagDefinition(namespace="female", name="mind control", display_name="催眠")
        assert format_tag(td) == "催眠(female:mind control)"

    def test_icons_stripped(self):
        td = TagDefinition(
            namespace="female", name="horns",
            display_name="![](https://eht.x/horns.png)角",
        )
        assert format_tag(td) == "角(female:horns)"

    def test_without_translation(self):
        td = TagDefinition(namespace="group", name="circle_x", display_name=None)
        assert format_tag(td) == "group:circle_x"

    def test_translation_equals_name(self):
        td = TagDefinition(namespace="artist", name="artist_a", display_name="artist_a")
        assert format_tag(td) == "artist:artist_a"


# ── ComicInfo.xml ─────────────────────────────────────────────────


def _parse(xml_bytes: bytes) -> ET.Element:
    return ET.fromstring(xml_bytes)


def _text(root: ET.Element, tag: str) -> str | None:
    el = root.find(tag)
    return el.text if el is not None else None


class TestBuildComicInfo:
    def test_non_series_mapping(self, db_session, manga):
        root = _parse(build_comicinfo(db_session, manga))

        assert _text(root, "Title") == "Final: Title?"
        # Standalone works carry their own Series + Volume 1: without
        # volume/chapter info Kavita files them as Specials under the
        # folder-name series
        assert _text(root, "Series") == "Final: Title?"
        assert _text(root, "Volume") == "1"
        assert root.find("Number") is None
        assert root.find("SubTitle") is None  # no sub_title on this manga
        assert _text(root, "Writer") == "艺术家A(artist:artist_a)"
        assert _text(root, "Teams") == "社团X(group:circle_x)"
        assert _text(root, "Coser") is None
        assert _text(root, "Characters") is None
        assert _text(root, "Genre") == "Manga"
        assert _text(root, "LanguageISO") == "ja"
        assert _text(root, "Web") == "https://exhentai.org/g/1009453/tok123"
        assert _text(root, "Notes") == "我的备注"
        assert _text(root, "Gid") == "ehv:1009453"
        assert root.find("Count") is None
        assert root.find("PageCount") is None
        # Tags carries every tag in the uniform format
        tags = _text(root, "Tags")
        assert "催眠(female:mind control)" in tags
        assert "角(female:horns)" in tags

    def test_non_series_sub_title_in_custom_element(self, db_session, manga):
        manga.sub_title = "章節副標"
        root = _parse(build_comicinfo(db_session, manga))

        # sub_title is recorded, NOT concatenated into Title
        assert _text(root, "Title") == "Final: Title?"
        assert _text(root, "SubTitle") == "章節副標"

    def test_series_title_composition(self, db_session, manga):
        series = Series(name="Fall Collection", target_folder="Artist A (artist_a)")
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter="4.0",
        ))
        db_session.commit()

        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "Title") == "Fall Collection 4"  # no sub_title → skipped
        assert _text(root, "Series") == "Fall Collection"
        assert _text(root, "Number") == "4"  # normalized 4.0
        assert root.find("SubTitle") is None  # no sub_title → element omitted

        manga.sub_title = "雨の日"
        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "Title") == "Fall Collection 4 雨の日"
        # sub_title is recorded for every manga, series members included
        assert _text(root, "SubTitle") == "雨の日"

    def test_series_member_without_chapter(self, db_session, manga):
        series = Series(name="Fall Collection")
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter=None,
        ))
        db_session.commit()

        root = _parse(build_comicinfo(db_session, manga))
        # Empty chapter segment is skipped in Title
        assert _text(root, "Title") == "Fall Collection"
        assert _text(root, "Number") is None
        # No Number → Kavita would file it as a Special; Volume 1 instead
        assert _text(root, "Volume") == "1"

    def test_genre_whitelist(self, db_session, manga):
        for category, expected in [
            ("Doujinshi", "Doujinshi"),
            ("Non-H", "Non-H"),      # DB spelling
            ("western", "Western"),  # case-insensitive
            ("Image Set", None),     # not in whitelist → element omitted
            ("Asian Porn", None),
            (None, None),
        ]:
            manga.category = category
            root = _parse(build_comicinfo(db_session, manga))
            assert _text(root, "Genre") == expected, f"category={category!r}"

    def test_language_iso_with_tag_fallback(self, db_session, manga):
        manga.language = None
        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "LanguageISO") is None  # no language anywhere

        _add_tag(db_session, manga.gid, "language", "translated")
        _add_tag(db_session, manga.gid, "language", "chinese")
        db_session.commit()
        db_session.expire(manga)  # reload the tags relationship
        root = _parse(build_comicinfo(db_session, manga))
        # translated has no mapping; chinese wins as first mappable tag
        assert _text(root, "LanguageISO") == "zh"

    def test_writer_includes_cosplayer(self, db_session, manga):
        _add_tag(db_session, manga.gid, "cosplayer", "kotori", "琴子")
        db_session.commit()
        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "Writer") == "艺术家A(artist:artist_a), 琴子(cosplayer:kotori)"
        assert _text(root, "Coser") == "琴子(cosplayer:kotori)"

    def test_notes_never_contains_gid(self, db_session, manga):
        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "Notes") == "我的备注"
        assert "1009453" not in (_text(root, "Notes") or "")

    def test_title_falls_back_to_raw(self, db_session, manga):
        manga.final_title = None
        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "Title") == "Raw Title"


# ── pack_manga ────────────────────────────────────────────────────


class TestPackManga:
    def test_pack_non_series(self, db_session, manga, kavita_root):
        result = pack_manga(db_session, manga.gid, kavita_root)

        assert result.success
        assert result.path == "Artist A (artist_a)/Final_ Title_.cbz"
        assert result.pages == 3
        assert result.skipped == ["子目录跳过: extra/"]
        assert result.rebuild is False

        cbz = kavita_root / result.path
        assert cbz.is_file()
        with zipfile.ZipFile(cbz) as zf:
            names = [i.filename for i in zf.infolist()]
            # ComicInfo first, images in natural order, hidden files excluded
            assert names == ["ComicInfo.xml", "1.jpg", "2.jpg", "10.jpg"]
            # XML deflated, images stored (JPEG/PNG don't compress)
            by_name = {i.filename: i for i in zf.infolist()}
            assert by_name["ComicInfo.xml"].compress_type == zipfile.ZIP_DEFLATED
            assert by_name["10.jpg"].compress_type == zipfile.ZIP_STORED

        assert manga.status == "packed"
        assert manga.packed_path == result.path

    def test_pack_series_member(self, db_session, manga, kavita_root):
        series = Series(name="Fall: Collection?")
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter="4.0",
        ))
        db_session.commit()

        result = pack_manga(db_session, manga.gid, kavita_root)

        assert result.success
        # Series subfolder + normalized chapter; both sanitized
        assert result.path == "Artist A (artist_a)/Fall_ Collection_/4.cbz"

    def test_pack_series_member_without_chapter_uses_title(self, db_session, manga, kavita_root):
        series = Series(name="Fall")
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter=None,
        ))
        db_session.commit()

        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.path == "Artist A (artist_a)/Fall/Final_ Title_.cbz"

    def test_gid_suffix_on_collision(self, db_session, manga, source_dir, kavita_root):
        # Another manga already occupies the target path
        other = Manga(
            gid="ehv:999999",
            title="Final: Title?",
            final_title="Final: Title?",
            target_folder="Artist A (artist_a)",
            source_path=str(source_dir),
            status="organized",
        )
        db_session.add(other)
        db_session.commit()
        first = pack_manga(db_session, other.gid, kavita_root)
        assert first.path == "Artist A (artist_a)/Final_ Title_.cbz"

        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.success
        assert result.path == "Artist A (artist_a)/Final_ Title_ [ehv_1009453].cbz"

    def test_repack_overwrites_own_artifact(self, db_session, manga, kavita_root):
        pack_manga(db_session, manga.gid, kavita_root)
        # Tag change rolls back → repack lands on the same path, no duplicate
        manga.status = "organized"
        db_session.commit()
        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.path == "Artist A (artist_a)/Final_ Title_.cbz"
        assert list((kavita_root / "Artist A (artist_a)").glob("*.cbz")) == [
            kavita_root / "Artist A (artist_a)" / "Final_ Title_.cbz"
        ]

    def test_repack_with_new_path_cleans_old(self, db_session, manga, kavita_root):
        pack_manga(db_session, manga.gid, kavita_root)
        old_cbz = kavita_root / manga.packed_path

        # Move into a series → new path under a series subfolder
        series = Series(name="Fall")
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter="1",
        ))
        db_session.commit()

        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.path == "Artist A (artist_a)/Fall/1.cbz"
        assert not old_cbz.exists()
        assert (kavita_root / "Artist A (artist_a)" / "Fall" / "1.cbz").is_file()

        # Leaving the series empties the series dir → pruned, old CBZ gone
        db_session.execute(manga_series.delete().where(
            manga_series.c.manga_gid == manga.gid
        ))
        db_session.commit()
        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.path == "Artist A (artist_a)/Final_ Title_.cbz"
        assert not (kavita_root / "Artist A (artist_a)" / "Fall").exists()
        assert not (kavita_root / "Artist A (artist_a)" / "1.cbz").exists()

    def test_unknown_group_rejected(self, db_session, manga, kavita_root):
        manga.target_folder = "_unknown"
        db_session.commit()
        result = pack_manga(db_session, manga.gid, kavita_root)
        assert not result.success
        assert "_unknown" in result.error

    def test_ungrouped_rejected(self, db_session, manga, kavita_root):
        manga.target_folder = None
        db_session.commit()
        result = pack_manga(db_session, manga.gid, kavita_root)
        assert not result.success

    def test_missing_manga(self, db_session, kavita_root):
        result = pack_manga(db_session, "ehv:404", kavita_root)
        assert not result.success
        assert "not found" in result.error

    def test_no_source_no_cbz_rejected(self, db_session, manga, kavita_root):
        manga.source_path = str(kavita_root / "gone")
        db_session.commit()
        result = pack_manga(db_session, manga.gid, kavita_root)
        assert not result.success
        assert "源目录" in result.error

    def test_no_source_rebuild_from_cbz(self, db_session, manga, kavita_root, tmp_path):
        first = pack_manga(db_session, manga.gid, kavita_root)
        old_cbz = kavita_root / first.path

        # Source deleted by the user; notes edited afterwards
        manga.source_path = str(tmp_path / "deleted")
        manga.notes = "新备注"
        db_session.commit()

        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.success
        assert result.rebuild is True
        assert result.pages == 3  # images copied as-is
        assert result.path == first.path  # same location → in-place rewrite

        with zipfile.ZipFile(old_cbz) as zf:
            names = [i.filename for i in zf.infolist()]
            assert names == ["ComicInfo.xml", "1.jpg", "2.jpg", "10.jpg"]
            by_name = {i.filename: i for i in zf.infolist()}
            assert by_name["ComicInfo.xml"].compress_type == zipfile.ZIP_DEFLATED
            assert by_name["1.jpg"].compress_type == zipfile.ZIP_STORED
            root = ET.fromstring(zf.read("ComicInfo.xml"))
            assert root.find("Notes").text == "新备注"

    def test_no_source_rebuild_moves_path(self, db_session, manga, kavita_root, tmp_path):
        first = pack_manga(db_session, manga.gid, kavita_root)
        old_cbz = kavita_root / first.path

        series = Series(name="Fall")
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter="3",
        ))
        manga.source_path = str(tmp_path / "deleted")
        db_session.commit()

        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.success
        assert result.path == "Artist A (artist_a)/Fall/3.cbz"
        assert not old_cbz.exists()  # moved away
        assert (kavita_root / result.path).is_file()

    def test_atomic_no_tmp_left_behind(self, db_session, manga, kavita_root):
        pack_manga(db_session, manga.gid, kavita_root)
        assert not list((kavita_root / "Artist A (artist_a)").glob("*.tmp"))


# ── pack_batch ────────────────────────────────────────────────────


class TestPackBatch:
    def test_batch_packs_and_skips_unchanged(self, db_session, manga, source_dir, kavita_root):
        other = Manga(
            gid="ehv:2000000",
            title="Other",
            final_title="Other Title",
            target_folder="Artist A (artist_a)",
            source_path=str(source_dir),
            status="organized",
        )
        db_session.add(other)
        db_session.commit()

        result = pack_batch(db_session, [manga.gid, other.gid], kavita_root)
        assert (result.total, result.packed, result.skipped_unchanged, result.failed) == (2, 2, 0, 0)

        # Roll back one of them (edit) → only it repacks, other is skipped
        manga.status = "organized"
        db_session.commit()
        result = pack_batch(db_session, [manga.gid, other.gid], kavita_root)
        assert (result.packed, result.skipped_unchanged, result.failed) == (1, 1, 0)

        # Both packed & unchanged → all skipped
        result2 = pack_batch(db_session, [manga.gid, other.gid], kavita_root)
        assert (result2.packed, result2.skipped_unchanged, result2.failed) == (0, 2, 0)

    def test_batch_reports_failures_and_multi_series(self, db_session, manga, kavita_root):
        s1 = Series(name="S1")
        s2 = Series(name="S2")
        db_session.add_all([s1, s2])
        db_session.flush()
        db_session.execute(manga_series.insert().values(manga_gid=manga.gid, series_id=s1.id, chapter="1"))
        db_session.execute(manga_series.insert().values(manga_gid=manga.gid, series_id=s2.id, chapter="1"))
        db_session.commit()

        result = pack_batch(db_session, [manga.gid, "ehv:404"], kavita_root)
        assert result.packed == 1
        assert result.failed == 1
        assert any("系列" in w for w in result.warnings)
        assert any("404" in e for e in result.errors)


# ── mark_stale ────────────────────────────────────────────────────


class TestMarkStale:
    def test_only_downgrades_packed(self, db_session, manga, source_dir, kavita_root):
        pack_manga(db_session, manga.gid, kavita_root)  # → packed

        other = Manga(
            gid="ehv:2000000",
            title="Other",
            source_path=str(source_dir),
            status="organized",
        )
        third = Manga(
            gid="ehv:3000000",
            title="Third",
            source_path=str(source_dir),
            status="error",
        )
        db_session.add_all([other, third])
        db_session.commit()

        n = mark_stale(db_session, manga.gid, other.gid, third.gid, "ehv:missing")
        db_session.commit()

        assert n == 1
        assert manga.status == "organized"
        assert other.status == "organized"
        assert third.status == "error"  # untouched

    def test_keeps_packed_path_for_no_source_repack(self, db_session, manga, kavita_root):
        """Rollback must not clear packed_path — it's the rebuild source."""
        pack_manga(db_session, manga.gid, kavita_root)
        mark_stale(db_session, manga.gid)
        db_session.commit()
        assert manga.status == "organized"
        assert manga.packed_path == "Artist A (artist_a)/Final_ Title_.cbz"


# ── Rollback hooks (the packed invariant) ─────────────────────────


def _packed(db_session, manga, kavita_root) -> Manga:
    """Pack the manga and re-fetch it so assertions see fresh state."""
    pack_manga(db_session, manga.gid, kavita_root)
    db_session.expire_all()
    return db_session.query(Manga).filter_by(gid=manga.gid).first()


class TestEditSaveRollback:
    @pytest.mark.anyio
    async def test_field_change_rolls_back(self, client, db_session, manga, kavita_root):
        m = _packed(db_session, manga, kavita_root)
        assert m.status == "packed"

        resp = await client.put(f"/api/manga/{manga.gid}", json={"notes": "new note"})
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"  # 待重打
        assert m.packed_path  # kept — it's the rebuild source

    @pytest.mark.anyio
    async def test_unchanged_save_keeps_packed(self, client, db_session, manga, kavita_root):
        m = _packed(db_session, manga, kavita_root)

        # Save the same values back — nothing actually changed
        resp = await client.put(f"/api/manga/{manga.gid}", json={"notes": m.notes})
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"

    @pytest.mark.anyio
    async def test_tag_change_rolls_back(self, client, db_session, manga, kavita_root):
        m = _packed(db_session, manga, kavita_root)

        resp = await client.put(f"/api/manga/{manga.gid}", json={
            "tags": [{"namespace": "artist", "name": "artist_a"}],
        })
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"

    @pytest.mark.anyio
    async def test_same_tag_set_keeps_packed(self, client, db_session, manga, kavita_root):
        m = _packed(db_session, manga, kavita_root)
        same_tags = [
            {"namespace": "artist", "name": "artist_a"},
            {"namespace": "group", "name": "circle_x"},
            {"namespace": "female", "name": "mind control"},
            {"namespace": "female", "name": "horns"},
        ]
        resp = await client.put(f"/api/manga/{manga.gid}", json={"tags": same_tags})
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"


class TestSeriesOpsRollback:
    def _pack_with_series(self, db_session, manga, kavita_root) -> tuple[Manga, Series]:
        series = Series(name="Fall", target_folder=manga.target_folder)
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter="1",
        ))
        db_session.commit()
        m = _packed(db_session, manga, kavita_root)
        return m, series

    @pytest.mark.anyio
    async def test_series_rename_rolls_back_members(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)

        resp = await client.put(f"/api/series/{series.id}", json={"name": "Fall Redux"})
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"

    @pytest.mark.anyio
    async def test_series_rename_same_name_keeps_packed(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)

        resp = await client.put(f"/api/series/{series.id}", json={"name": "Fall"})
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"

    @pytest.mark.anyio
    async def test_series_delete_rolls_back_members(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)

        resp = await client.delete(f"/api/series/{series.id}")
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"

    @pytest.mark.anyio
    async def test_add_to_series_rolls_back(
        self, client, db_session, manga, kavita_root
    ):
        m = _packed(db_session, manga, kavita_root)
        series = Series(name="Fall")
        db_session.add(series)
        db_session.commit()

        resp = await client.post(
            f"/api/series/{series.id}/manga",
            json={"manga": [{"gid": manga.gid, "chapter": "2"}]},
        )
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"

    @pytest.mark.anyio
    async def test_remove_from_series_rolls_back(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)

        resp = await client.delete(f"/api/series/{series.id}/manga/{manga.gid}")
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"

    @pytest.mark.anyio
    async def test_chapter_change_rolls_back(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)

        resp = await client.put(f"/api/series/{series.id}/reorder", json={
            "manga_order": [{"gid": manga.gid, "chapter": "5", "sort_order": 0}],
        })
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"

    @pytest.mark.anyio
    async def test_sort_only_change_keeps_packed(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)

        resp = await client.put(f"/api/series/{series.id}/reorder", json={
            "manga_order": [{"gid": manga.gid, "chapter": "1", "sort_order": 9}],
        })
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"  # sort_order doesn't reach the CBZ


class TestMoveRollback:
    @pytest.mark.anyio
    async def test_move_to_folder_rolls_back(self, client, db_session, manga, kavita_root):
        m = _packed(db_session, manga, kavita_root)

        resp = await client.post(
            f"/api/manga/{manga.gid}/move", json={"target_folder": "New Folder"}
        )
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"

    @pytest.mark.anyio
    async def test_move_same_folder_keeps_packed(self, client, db_session, manga, kavita_root):
        m = _packed(db_session, manga, kavita_root)

        resp = await client.post(
            f"/api/manga/{manga.gid}/move", json={"target_folder": m.target_folder}
        )
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"

    @pytest.mark.anyio
    async def test_move_to_tag_rolls_back(self, client, db_session, manga, kavita_root):
        m = _packed(db_session, manga, kavita_root)

        resp = await client.post(
            f"/api/manga/{manga.gid}/move-to-tag",
            json={"namespace": "group", "name": "circle_x"},
        )
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"
        assert m.target_folder == "社团X (circle_x)"


class TestOrganizeRerun:
    def test_organize_without_path_change_keeps_packed(
        self, db_session, manga, kavita_root
    ):
        from ehv_organizer.organizer import organize_manga

        m = _packed(db_session, manga, kavita_root)
        organize_manga(db_session, m.gid)

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"

    def test_organize_with_path_change_rolls_back(
        self, db_session, manga, kavita_root
    ):
        from ehv_organizer.organizer import organize_manga

        # Single artist → organize keeps the same folder → packed survives.
        # Removing the artist tag leaves only the group → classification
        # changes the folder → packed must roll back.
        artist_ids = [
            row[0] for row in db_session.query(TagDefinition.id)
            .filter(TagDefinition.namespace == "artist").all()
        ]
        db_session.query(Tag).filter(
            Tag.manga_gid == manga.gid, Tag.tag_def_id.in_(artist_ids)
        ).delete(synchronize_session=False)
        db_session.commit()

        m = _packed(db_session, manga, kavita_root)
        organize_manga(db_session, m.gid)

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"
        assert m.target_folder == "社团X (circle_x)"


class TestFetchTagsRollback:
    @pytest.fixture()
    def fetch_env(self, manga, tmp_path, config, db_session):
        """EhViewer source with a token, for patching fetch_gallery_with_retry."""
        from ehviewer_db_factory import create_ehviewer_db

        db_path = tmp_path / "ehviewer.db"
        create_ehviewer_db(db_path, [{"gid": 1009453, "title": "T", "token": "tok123"}], [])
        config.set("paths.ehviewer_database", str(db_path))

        manga.token = "tok123"
        db_session.commit()
        return manga

    def test_tag_change_rolls_back(self, tmp_path, config, db_session, kavita_root,
                                   fetch_env):
        from unittest.mock import patch

        from ehv_organizer.exhentai import ExhentaiResult
        from ehv_organizer.scanner import fetch_tags_from_exhentai

        m = _packed(db_session, fetch_env, kavita_root)

        with patch(
            "ehv_organizer.scanner.fetch_gallery_with_retry",
            return_value=ExhentaiResult(tags={"artist": ["artist_a", "new_artist"]}),
        ):
            fetch_tags_from_exhentai(config, db_session, [m.gid])

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=m.gid).first()
        assert m.status == "organized"  # tag set changed → 待重打

    def test_unchanged_tags_keep_packed(self, tmp_path, config, db_session, kavita_root,
                                        fetch_env):
        from unittest.mock import patch

        from ehv_organizer.exhentai import ExhentaiResult
        from ehv_organizer.scanner import fetch_tags_from_exhentai

        m = _packed(db_session, fetch_env, kavita_root)

        # exhentai reports the same set the DB already carries — including
        # the real female: namespace (no flattening since the translation
        # fix)
        with patch(
            "ehv_organizer.scanner.fetch_gallery_with_retry",
            return_value=ExhentaiResult(tags={
                "artist": ["artist_a"],
                "group": ["circle_x"],
                "female": ["mind control", "horns"],
            }),
        ):
            fetch_tags_from_exhentai(config, db_session, [m.gid])

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=m.gid).first()
        assert m.status == "packed"  # same tag set → green survives


# ── API endpoints ─────────────────────────────────────────────────


class TestPackEndpoints:
    @pytest.mark.anyio
    async def test_pack_endpoint(self, client, db_session, manga, kavita_root):
        resp = await client.post(f"/api/manga/{manga.gid}/pack")
        assert resp.status_code == 200
        data = resp.json()
        assert data["path"] == "Artist A (artist_a)/Final_ Title_.cbz"
        assert data["pages"] == 3
        assert data["rebuild"] is False

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"

    @pytest.mark.anyio
    async def test_pack_endpoint_unknown_group(self, client, db_session, manga, kavita_root):
        manga.target_folder = "_unknown"
        db_session.commit()
        resp = await client.post(f"/api/manga/{manga.gid}/pack")
        assert resp.status_code == 400

    @pytest.mark.anyio
    async def test_pack_endpoint_missing(self, client, kavita_root):
        resp = await client.post("/api/manga/ehv:404/pack")
        assert resp.status_code == 404

    @pytest.mark.anyio
    async def test_detail_includes_packed_fields(self, client, db_session, manga, kavita_root):
        await client.post(f"/api/manga/{manga.gid}/pack")
        resp = await client.get(f"/api/manga/{manga.gid}")
        assert resp.status_code == 200
        data = resp.json()
        assert data["packed_path"] == "Artist A (artist_a)/Final_ Title_.cbz"
        assert data["source_exists"] is True

    @pytest.mark.anyio
    async def test_detail_source_missing(self, client, db_session, manga, kavita_root):
        manga.source_path = str(kavita_root / "gone")
        db_session.commit()
        resp = await client.get(f"/api/manga/{manga.gid}")
        assert resp.json()["source_exists"] is False


class TestTreeStatus:
    """The tree must reflect real manga status — packed shows 已入库."""

    def _find(self, node, gid):
        if node.get("gid") == gid:
            return node
        for child in node.get("children", []):
            found = self._find(child, gid)
            if found:
                return found
        return None

    def _find_dir(self, node, name):
        if node.get("type") == "directory" and node.get("name") == name:
            return node
        for child in node.get("children", []):
            found = self._find_dir(child, name)
            if found:
                return found
        return None

    @pytest.mark.anyio
    async def test_tree_shows_packed_after_pack(self, client, db_session, manga,
                                                source_dir, kavita_root):
        # A second manga in the same folder stays organized
        other = Manga(
            gid="ehv:2000000",
            title="Other",
            final_title="Other Title",
            target_folder="Artist A (artist_a)",
            source_path=str(source_dir),
            status="organized",
        )
        db_session.add(other)
        db_session.commit()

        resp = await client.get("/api/tree")
        assert resp.status_code == 200
        tree = resp.json()["root"]

        node = self._find(tree, manga.gid)
        assert node["status"] == "organized"  # before packing
        group = self._find_dir(tree, "Artist A (artist_a)")
        assert group["status"] == "organized"

        await client.post(f"/api/manga/{manga.gid}/pack")

        resp = await client.get("/api/tree")
        tree = resp.json()["root"]
        node = self._find(tree, manga.gid)
        assert node["status"] == "packed"
        # Mixed directory: one packed + one organized → stays organized
        group = self._find_dir(tree, "Artist A (artist_a)")
        assert group["status"] == "organized"

        # Pack the other too → directory goes green
        await client.post(f"/api/manga/{other.gid}/pack")
        resp = await client.get("/api/tree")
        tree = resp.json()["root"]
        assert self._find_dir(tree, "Artist A (artist_a)")["status"] == "packed"
        assert resp.json()["stats"]["packed"] == 2


class TestPackAll:
    """Whole-library packing (仪表盘「📦 批量入库」)."""

    def test_packable_gids_filters_ungrouped(self, db_session, manga, source_dir):
        from ehv_organizer.packer import packable_gids

        pending_placed = Manga(
            gid="ehv:2000000", title="P", final_title="P Title",
            target_folder="Some Folder", source_path=str(source_dir), status="pending",
        )
        unknown = Manga(
            gid="ehv:3000000", title="U", target_folder="_unknown",
            source_path=str(source_dir), status="pending",
        )
        ungrouped = Manga(
            gid="ehv:4000000", title="N", source_path=str(source_dir), status="organized",
        )
        db_session.add_all([pending_placed, unknown, ungrouped])
        db_session.commit()

        gids = packable_gids(db_session)
        assert manga.gid in gids           # organized + grouped
        assert "ehv:2000000" in gids       # pending but placed → packable
        assert "ehv:3000000" not in gids   # _unknown excluded
        assert "ehv:4000000" not in gids   # un-grouped excluded

    @pytest.mark.anyio
    async def test_pack_all_endpoint_starts_and_completes(
        self, client, db_session, manga, kavita_root
    ):
        from ehv_organizer.scan_task import scan_task_manager, TaskStatus

        resp = await client.post("/api/pack")
        assert resp.status_code == 200
        data = resp.json()
        assert data["status"] == "started"
        assert data["total"] == 1  # only the grouped manga counts

        # Wait for the background task to finish (bounded)
        for _ in range(100):
            if not scan_task_manager.is_running():
                break
            await asyncio.sleep(0.05)
        assert scan_task_manager.progress.status == TaskStatus.COMPLETED
        # The worker thread shared the DB — it really packed the manga
        assert scan_task_manager.progress.result["packed"] == 1

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"
        assert (kavita_root / m.packed_path).is_file()


# ── SP (special) marking ──────────────────────────────────────────


def _add_source(tmp_path: Path, name: str) -> Path:
    src = tmp_path / name
    src.mkdir(parents=True)
    (src / "1.jpg").write_bytes(b"one")
    return src


def _make_manga(db_session: Session, source: Path, gid: str, title: str) -> Manga:
    m = Manga(
        gid=gid,
        title=title,
        final_title=title,
        target_folder="Artist A (artist_a)",
        source_path=str(source),
        status="organized",
    )
    db_session.add(m)
    db_session.commit()
    return m


def _link(
    db_session: Session, series: Series, gid: str,
    chapter: str | None, sort_order: int,
) -> None:
    db_session.execute(manga_series.insert().values(
        manga_gid=gid, series_id=series.id, chapter=chapter, sort_order=sort_order,
    ))
    db_session.commit()


class TestSpLabel:
    def test_numeric_forms_normalize(self):
        # The chapter box doubles as the SP number — user types a digit
        assert sp_label("1") == "SP01"
        assert sp_label("01") == "SP01"
        assert sp_label(1.0) == "SP01"
        assert sp_label("10") == "SP10"

    def test_non_numeric_or_empty_yields_none(self):
        # No index → title-only filename, Kavita natural sort fallback
        assert sp_label(None) is None
        assert sp_label("") is None
        assert sp_label("EX") is None
        assert sp_label("前編") is None

    def test_fractional_rejected(self):
        assert sp_label("1.5") is None


class TestSpPacking:
    def _series_member(self, db_session, manga, chapter="1") -> Series:
        series = Series(name="Fall", target_folder=manga.target_folder)
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter=chapter,
        ))
        db_session.commit()
        return series

    def test_comicinfo_special(self, db_session, manga):
        self._series_member(db_session, manga, chapter="2")
        manga.is_special = True
        db_session.commit()

        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "Format") == "Special"  # exact, case-sensitive
        # Number records the SP label (Kavita's special branch ignores
        # it; sort comes from the filename) — no plain Volume written
        assert _text(root, "Number") == "SP02"
        assert root.find("Volume") is None
        assert _text(root, "Series") == "Fall"
        # Title prefers sub_title, falls back to final_title
        assert _text(root, "Title") == "Fall SP02 Final: Title?"

        manga.sub_title = "番外編"
        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "Title") == "Fall SP02 番外編"

    def test_comicinfo_special_without_number(self, db_session, manga):
        # Empty / non-numeric chapter → no SP segment anywhere
        self._series_member(db_session, manga, chapter="EX")
        manga.is_special = True
        db_session.commit()

        root = _parse(build_comicinfo(db_session, manga))
        assert _text(root, "Format") == "Special"
        assert _text(root, "Title") == "Fall Final: Title?"
        assert root.find("Number") is None  # nothing numeric to record

    def test_comicinfo_standalone_special_is_inert(self, db_session, manga):
        # Leftover mark on a standalone (e.g. moved out of the series)
        # packs as a regular standalone — never bricks the pack
        manga.is_special = True
        db_session.commit()

        root = _parse(build_comicinfo(db_session, manga))
        assert root.find("Format") is None
        assert _text(root, "Series") == "Final: Title?"
        assert _text(root, "Volume") == "1"

    def test_pack_sp_filename(self, db_session, manga, kavita_root):
        self._series_member(db_session, manga, chapter="1")
        manga.is_special = True
        manga.sub_title = "番外編"
        db_session.commit()

        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.success
        assert result.path == "Artist A (artist_a)/Fall/SP01 番外編.cbz"

        # The Specials-tab sort key lives in the filename, so it must
        # survive inside the CBZ untouched too
        with zipfile.ZipFile(kavita_root / result.path) as zf:
            root = _parse(zf.read("ComicInfo.xml"))
        assert _text(root, "Format") == "Special"

    def test_pack_sp_without_number_uses_title(self, db_session, manga, kavita_root):
        self._series_member(db_session, manga, chapter=None)
        manga.is_special = True
        db_session.commit()

        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.success
        assert result.path == "Artist A (artist_a)/Fall/Final_ Title_.cbz"

    def test_number_edit_moves_artifact(self, db_session, manga, kavita_root):
        self._series_member(db_session, manga, chapter="1")
        manga.is_special = True
        db_session.commit()
        first = pack_manga(db_session, manga.gid, kavita_root)
        assert first.path.endswith("SP01 Final_ Title_.cbz")

        # The user renumbers 1 → 2 — repack moves the file and cleans
        # the old artifact
        db_session.execute(manga_series.update().where(
            manga_series.c.manga_gid == manga.gid).values(chapter="2"))
        db_session.commit()

        result = pack_manga(db_session, manga.gid, kavita_root)
        assert result.success
        assert result.path.endswith("SP02 Final_ Title_.cbz")
        assert not (kavita_root / first.path).exists()


class TestSpRollback:
    def _pack_with_series(self, db_session, manga, kavita_root) -> tuple[Manga, Series]:
        series = Series(name="Fall", target_folder=manga.target_folder)
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter="1",
        ))
        db_session.commit()
        m = _packed(db_session, manga, kavita_root)
        return m, series

    @pytest.mark.anyio
    async def test_mark_special_rolls_back(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)

        resp = await client.put(f"/api/manga/{manga.gid}", json={"is_special": True})
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"  # 待重打
        assert m.is_special

    @pytest.mark.anyio
    async def test_unmark_special_rolls_back(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)
        m.is_special = True
        db_session.commit()
        m = _packed(db_session, manga, kavita_root)

        resp = await client.put(f"/api/manga/{manga.gid}", json={"is_special": False})
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"
        assert not m.is_special

    @pytest.mark.anyio
    async def test_same_special_value_keeps_packed(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)
        m.is_special = True
        db_session.commit()
        m = _packed(db_session, manga, kavita_root)

        resp = await client.put(f"/api/manga/{manga.gid}", json={"is_special": True})
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "packed"

    @pytest.mark.anyio
    async def test_mark_special_on_standalone_rejected(
        self, client, db_session, manga, kavita_root
    ):
        m = _packed(db_session, manga, kavita_root)  # no series

        resp = await client.put(f"/api/manga/{manga.gid}", json={"is_special": True})
        assert resp.status_code == 400

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert not m.is_special

    @pytest.mark.anyio
    @pytest.mark.parametrize("delete_whole_series", [False, True])
    async def test_leaving_last_series_clears_sp_and_allows_edit(
        self, client, db_session, manga, kavita_root, delete_whole_series
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)
        m.is_special = True
        db_session.commit()
        m = _packed(db_session, manga, kavita_root)
        old_path = m.packed_path
        old_bytes = (kavita_root / old_path).read_bytes()

        endpoint = f"/api/series/{series.id}"
        if not delete_whole_series:
            endpoint += f"/manga/{m.gid}"
        response = await client.delete(endpoint)
        assert response.status_code == 200
        detail = (await client.get(f"/api/manga/{m.gid}")).json()
        assert detail["is_special"] is False
        assert detail["series"] == []
        assert detail["status"] == "organized"
        assert detail["packed_path"] == old_path
        assert (kavita_root / old_path).read_bytes() == old_bytes
        saved = await client.put(f"/api/manga/{m.gid}", json={
            "title": "移出后的标题", "notes": "可继续编辑", "is_special": detail["is_special"],
        })
        assert saved.status_code == 200
        assert saved.json()["notes"] == "可继续编辑"

    @pytest.mark.anyio
    @pytest.mark.parametrize("delete_whole_series", [False, True])
    async def test_leaving_one_of_multiple_series_keeps_sp(
        self, client, db_session, manga, kavita_root, delete_whole_series
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)
        other = Series(name="仍属于这个系列", target_folder=m.target_folder)
        other.mangas.append(m)
        db_session.add(other)
        m.is_special = True
        db_session.commit()
        endpoint = f"/api/series/{series.id}"
        if not delete_whole_series:
            endpoint += f"/manga/{m.gid}"
        assert (await client.delete(endpoint)).status_code == 200
        detail = (await client.get(f"/api/manga/{m.gid}")).json()
        assert detail["is_special"] is True
        assert [item["id"] for item in detail["series"]] == [other.id]
        assert detail["status"] == "organized"

    @pytest.mark.anyio
    async def test_sp_number_edit_rolls_back(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)
        m.is_special = True
        db_session.commit()
        m = _packed(db_session, manga, kavita_root)

        # The chapter box is the SP number — editing it renames the CBZ
        resp = await client.put(f"/api/series/{series.id}/reorder", json={
            "manga_order": [{"gid": manga.gid, "chapter": "3", "sort_order": 0}],
        })
        assert resp.status_code == 200

        db_session.expire_all()
        m = db_session.query(Manga).filter_by(gid=manga.gid).first()
        assert m.status == "organized"

    @pytest.mark.anyio
    async def test_update_response_keeps_series(
        self, client, db_session, manga, kavita_root
    ):
        m, series = self._pack_with_series(db_session, manga, kavita_root)

        resp = await client.put(f"/api/manga/{manga.gid}", json={"notes": "x"})
        assert resp.status_code == 200
        data = resp.json()
        # Without the session the serializer drops the series list and
        # the editor's 所属系列 box vanishes after every save
        assert data["series"], "series must survive a save"
        assert data["series"][0]["name"] == "Fall"
