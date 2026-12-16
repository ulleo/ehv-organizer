"""Unit tests for SQLAlchemy ORM models."""

from __future__ import annotations

import pytest
from sqlalchemy.orm import Session

from ehv_organizer.models import Manga, Tag, TagDefinition, Series, ConfigKV, manga_series


class TestMangaModel:
    """CRUD operations on Manga."""

    def test_create_manga(self, db_session: Session):
        m = Manga(gid="ehv:12345", title="Test Manga", source_path="/path/to/manga")
        db_session.add(m)
        db_session.commit()

        fetched = db_session.get(Manga, "ehv:12345")
        assert fetched is not None
        assert fetched.title == "Test Manga"
        assert fetched.status == "pending"

    def test_update_manga(self, db_session: Session):
        m = Manga(gid="ehv:1", title="Old", source_path="/p")
        db_session.add(m)
        db_session.commit()

        m.title = "New"
        db_session.commit()
        assert db_session.get(Manga, "ehv:1").title == "New"

    def test_delete_manga(self, db_session: Session):
        m = Manga(gid="ehv:2", title="ToDelete", source_path="/p")
        db_session.add(m)
        db_session.commit()

        db_session.delete(m)
        db_session.commit()
        assert db_session.get(Manga, "ehv:2") is None

    def test_manga_repr(self, db_session: Session):
        m = Manga(gid="ehv:99", title="Repr", source_path="/p")
        assert "gid=ehv:99" in repr(m)


class TestTagDefinitionModel:
    """Tag definitions with translations."""

    def test_create_tag_definition(self, db_session: Session):
        td = TagDefinition(namespace="artist", name="shindol", display_name="ShindoL")
        db_session.add(td)
        db_session.commit()

        assert td.id is not None
        assert td.namespace == "artist"
        assert td.name == "shindol"
        assert td.display_name == "ShindoL"

    def test_tag_definition_unique(self, db_session: Session):
        td1 = TagDefinition(namespace="artist", name="shindol")
        td2 = TagDefinition(namespace="artist", name="shindol")
        db_session.add_all([td1, td2])
        with pytest.raises(Exception):  # IntegrityError
            db_session.commit()


class TestTagModel:
    """Tags attached to a manga."""

    def test_create_tag(self, db_session: Session):
        m = Manga(gid="ehv:10", title="M", source_path="/p")
        td = TagDefinition(namespace="artist", name="artist_name")
        db_session.add_all([m, td])
        db_session.flush()

        t = Tag(manga_gid="ehv:10", tag_def_id=td.id)
        db_session.add(t)
        db_session.commit()

        assert len(m.tags) == 1
        assert m.tags[0].tag_definition is not None
        assert m.tags[0].tag_definition.namespace == "artist"
        assert m.tags[0].tag_definition.name == "artist_name"

    def test_create_custom_tag(self, db_session: Session):
        m = Manga(gid="ehv:10", title="M", source_path="/p")
        td = TagDefinition(namespace="tag", name="custom_tag", source="user")
        db_session.add_all([m, td])
        db_session.flush()

        t = Tag(manga_gid="ehv:10", tag_def_id=td.id)
        db_session.add(t)
        db_session.commit()

        assert len(m.tags) == 1
        assert m.tags[0].tag_definition is not None
        assert m.tags[0].tag_definition.name == "custom_tag"
        assert m.tags[0].tag_definition.source == "user"

    def test_cascade_delete(self, db_session: Session):
        m = Manga(gid="ehv:11", title="M2", source_path="/p")
        td = TagDefinition(namespace="tag", name="t1")
        db_session.add_all([m, td])
        db_session.flush()

        t = Tag(manga_gid="ehv:11", tag_def_id=td.id)
        db_session.add(t)
        db_session.commit()

        db_session.delete(m)
        db_session.commit()
        # Tag should be gone too
        remaining = db_session.query(Tag).filter_by(manga_gid="ehv:11").all()
        assert remaining == []


class TestSeriesModel:
    """Series and manga-series association."""

    def test_create_series(self, db_session: Session):
        s = Series(name="Test Series")
        db_session.add(s)
        db_session.commit()
        assert s.id is not None

    def test_associate_manga_with_series(self, db_session: Session):
        m = Manga(gid="ehv:20", title="M", source_path="/p")
        s = Series(name="S1")
        db_session.add_all([m, s])
        db_session.commit()

        m.series.append(s)
        db_session.commit()

        assert len(m.series) == 1
        assert m.series[0].name == "S1"
        assert len(s.mangas) == 1

    def test_series_same_name_in_different_directories(self, db_session: Session):
        s1 = Series(name="Shared", target_folder="Artist A")
        s2 = Series(name="Shared", target_folder="Artist B")
        db_session.add_all([s1, s2])
        db_session.commit()
        assert s1.id != s2.id


class TestConfigKVModel:
    """Key-value config store."""

    def test_create_config_entry(self, db_session: Session):
        kv = ConfigKV(key="ai.model", value="gpt-4")
        db_session.add(kv)
        db_session.commit()

        fetched = db_session.get(ConfigKV, "ai.model")
        assert fetched is not None
        assert fetched.value == "gpt-4"

    def test_update_config_entry(self, db_session: Session):
        kv = ConfigKV(key="theme", value="light")
        db_session.add(kv)
        db_session.commit()

        kv.value = "dark"
        db_session.commit()
        assert db_session.get(ConfigKV, "theme").value == "dark"
