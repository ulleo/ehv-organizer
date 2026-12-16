"""Tests for organizer title extraction (CONTEXT.md §一)."""

from __future__ import annotations

from ehv_organizer.organizer import extract_clean_title


class TestExtractCleanTitle:
    """Test clean title extraction rules."""

    def test_prefers_title_jpn(self):
        assert extract_clean_title("[Artist] English Title", "[Artist] 日本語タイトル") == "日本語タイトル"

    def test_english_fallback(self):
        assert extract_clean_title("(C99) [Artist (Circle)] English Title [Digital]") == "English Title"

    def test_removes_single_leading_group(self):
        assert extract_clean_title("[Artist] Title") == "Title"
        assert extract_clean_title("(C80) Title") == "Title"

    def test_removes_all_leading_groups(self):
        """Multiple leading bracket groups are removed repeatedly (CONTEXT.md §一)."""
        assert extract_clean_title("(C99) [Artist (Circle)] Title") == "Title"

    def test_removes_all_trailing_groups(self):
        """Multiple trailing [xxx] tags are removed repeatedly (CONTEXT.md §一)."""
        assert extract_clean_title("Title [中国翻訳] [DL版]") == "Title"

    def test_removes_leading_and_trailing_groups(self):
        assert extract_clean_title("[Artist] Title [中国翻訳] [DL版]") == "Title"

    def test_keeps_inner_brackets(self):
        assert extract_clean_title("[Artist] PANDRA -白き欲望 黒の希望- [Chinese]") == "PANDRA -白き欲望 黒の希望-"

    def test_realistic_title(self):
        title = "(C80) [Ruu Kikaku (Ruuen Rouga)] FARFALLA Due [Chinese] [lvlvbubu个人汉化]"
        assert extract_clean_title(title) == "FARFALLA Due"

    def test_normalizes_spaces(self):
        assert extract_clean_title("[Artist]  Multiple   Spaces ") == "Multiple Spaces"

    def test_falls_back_to_original_when_emptied(self):
        """Cleaning everything away falls back to the original title."""
        assert extract_clean_title("[Artist]") == "[Artist]"

    def test_title_without_groups_unchanged(self):
        assert extract_clean_title("Plain Title") == "Plain Title"


# ── Classification & placement rules (CONTEXT.md §整理分组) ─────────


def _make_manga(db_session, gid, artists=(), groups=(), cosplayers=(), target_folder=None):
    """Seed one manga with author-ish tags."""
    from ehv_organizer.models import Manga, Tag, TagDefinition

    manga = Manga(
        gid=gid,
        title="[Circle (Artist)] Some Title [Chinese]",
        title_japanese=None,
        source_path=f"/tmp/{gid}",
        status="pending",
        target_folder=target_folder,
    )
    db_session.add(manga)
    for ns, names in (("artist", artists), ("group", groups), ("cosplayer", cosplayers)):
        for name in names:
            td = db_session.query(TagDefinition).filter_by(namespace=ns, name=name).first()
            if not td:
                td = TagDefinition(namespace=ns, name=name)
                db_session.add(td)
                db_session.flush()
            db_session.add(Tag(manga_gid=gid, tag_def_id=td.id, origin='exhentai'))
    db_session.commit()
    return manga


class TestClassifyManga:
    """Unplaced classification rules."""

    def _classify(self, db_session, **kw):
        from ehv_organizer.organizer import classify_manga
        manga = _make_manga(db_session, f"ehv:{id(kw)}", **kw)
        return classify_manga(manga)

    def test_single_artist_wins_over_group(self, db_session):
        """A=1, G=1 → artist folder (artist takes precedence)."""
        r = self._classify(db_session, artists=["artist1"], groups=["group1"])
        assert r.suggested_folder == "artist1"
        assert r.classification == "artist"

    def test_single_group_no_artist(self, db_session):
        r = self._classify(db_session, groups=["group1"])
        assert r.suggested_folder == "group1"
        assert r.classification == "group"

    def test_single_cosplayer_no_artist_group(self, db_session):
        r = self._classify(db_session, cosplayers=["cos1"])
        assert r.suggested_folder == "cos1"
        assert r.classification == "cosplayer"

    def test_cosplayer_below_group(self, db_session):
        """G=1, C=1 → group folder (cosplayer is lowest priority)."""
        r = self._classify(db_session, groups=["group1"], cosplayers=["cos1"])
        assert r.suggested_folder == "group1"

    def test_multiple_artists_to_multi(self, db_session):
        r = self._classify(db_session, artists=["a1", "a2"], groups=["g1"])
        assert r.suggested_folder == "多作者"
        assert r.classification == "multi"

    def test_multiple_groups_to_multi(self, db_session):
        r = self._classify(db_session, groups=["g1", "g2"])
        assert r.suggested_folder == "多作者"

    def test_no_author_tags_unknown(self, db_session):
        r = self._classify(db_session)
        assert r.suggested_folder == "_unknown"
        assert r.classification == "unknown"


class TestOrganizePlacement:
    """Placement behavior depends on whether the manga is already in a
    real folder (target_folder set and not _unknown)."""

    def _organize(self, db_session, **kw):
        from ehv_organizer.organizer import organize_manga
        manga = _make_manga(db_session, f"ehv:{id(kw)}", **kw)
        result = organize_manga(db_session, manga.gid)
        db_session.refresh(manga)
        return result, manga

    def test_unplaced_multi_goes_to_multi_folder(self, db_session):
        r, manga = self._organize(db_session, artists=["a1", "a2"])
        assert manga.target_folder == "多作者"
        assert manga.status == "organized"
        # clean title also applied
        assert manga.final_title == "Some Title"

    def test_unplaced_artist_group_combo_goes_to_artist(self, db_session):
        r, manga = self._organize(db_session, artists=["a1"], groups=["g1"])
        assert manga.target_folder == "a1"

    def test_placed_single_tag_moves(self, db_session):
        r, manga = self._organize(db_session, artists=["a1"], target_folder="old folder")
        assert manga.target_folder == "a1"

    def test_placed_ambiguous_keeps_current_folder(self, db_session):
        """A=1&G=1 while already placed → keep, classification 'kept'."""
        r, manga = self._organize(db_session, artists=["a1"], groups=["g1"], target_folder="old folder")
        assert manga.target_folder == "old folder"
        assert r.classification == "kept"

    def test_placed_multiple_artists_keeps_current_folder(self, db_session):
        r, manga = self._organize(db_session, artists=["a1", "a2"], target_folder="old folder")
        assert manga.target_folder == "old folder"

    def test_placed_no_tags_moves_to_unknown(self, db_session):
        r, manga = self._organize(db_session, target_folder="old folder")
        assert manga.target_folder == "_unknown"

    def test_unknown_folder_counts_as_unplaced(self, db_session):
        """target_folder='_unknown' → treated as unplaced, multi → 多作者."""
        r, manga = self._organize(db_session, artists=["a1", "a2"], target_folder="_unknown")
        assert manga.target_folder == "多作者"
