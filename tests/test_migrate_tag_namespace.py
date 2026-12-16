"""Tests for the flattened tag:-namespace migration."""

from __future__ import annotations

from pathlib import Path

import pytest
from sqlalchemy import create_engine
from sqlalchemy.orm import sessionmaker

from ehv_organizer.database import init_db
from ehv_organizer.migrate_tag_namespace import migrate_tag_namespace
from ehv_organizer.models import Manga, Tag, TagDefinition


@pytest.fixture()
def file_db(tmp_path: Path) -> Path:
    """A file-backed database (the migration opens its own connection)."""
    db_path = tmp_path / "organizer.db"
    engine = create_engine(f"sqlite:///{db_path}")
    init_db(engine)
    return db_path


@pytest.fixture()
def seed(file_db: Path):
    """Flattened tag: definitions mixed with their real-namespace homes.

    - tag:tomboy → female:tomboy (translated) — plain re-point
    - tag:ffm threesome → mixed:ffm threesome — later-namespace hit
    - tag:3d → other:3d — later-namespace hit
    - tag:ill → no home anywhere — stays as tag:
    - manga B already links female:tomboy AND tag:tomboy — dedupe case
    """
    engine = create_engine(f"sqlite:///{file_db}")
    Session = sessionmaker(bind=engine)
    session = Session()
    try:
        defs = {
            "tag:tomboy": TagDefinition(namespace="tag", name="tomboy"),
            "female:tomboy": TagDefinition(namespace="female", name="tomboy", display_name="假小子"),
            "tag:ffm threesome": TagDefinition(namespace="tag", name="ffm threesome"),
            "mixed:ffm threesome": TagDefinition(namespace="mixed", name="ffm threesome", display_name="二女一男"),
            "tag:3d": TagDefinition(namespace="tag", name="3d"),
            "other:3d": TagDefinition(namespace="other", name="3d", display_name="3D"),
            "tag:ill": TagDefinition(namespace="tag", name="ill"),
        }
        session.add_all(defs.values())
        session.flush()

        a = Manga(gid="ehv:1", title="A", source_path="/a", status="organized")
        b = Manga(gid="ehv:2", title="B", source_path="/b", status="organized")
        session.add_all([a, b])
        session.flush()

        session.add_all([
            Tag(manga_gid="ehv:1", tag_def_id=defs["tag:tomboy"].id, origin="exhentai"),
            Tag(manga_gid="ehv:1", tag_def_id=defs["tag:ffm threesome"].id, origin="exhentai"),
            Tag(manga_gid="ehv:1", tag_def_id=defs["tag:3d"].id, origin="exhentai"),
            Tag(manga_gid="ehv:1", tag_def_id=defs["tag:ill"].id, origin="exhentai"),
            # B already has the real home — the flattened link is a duplicate
            Tag(manga_gid="ehv:2", tag_def_id=defs["female:tomboy"].id, origin="exhentai"),
            Tag(manga_gid="ehv:2", tag_def_id=defs["tag:tomboy"].id, origin="exhentai"),
        ])
        session.commit()

        # Refresh ids after commit for the assertions
        for key, d in defs.items():
            session.refresh(d)
        return {key: d.id for key, d in defs.items()}
    finally:
        session.close()
        engine.dispose()


def _links(session):
    rows = (
        session.query(Tag.manga_gid, TagDefinition.namespace, TagDefinition.name)
        .join(TagDefinition, TagDefinition.id == Tag.tag_def_id)
        .order_by(Tag.manga_gid, TagDefinition.namespace, TagDefinition.name)
        .all()
    )
    return rows


class TestMigrateTagNamespace:
    def test_repoints_and_cleans(self, file_db, seed):
        summary = migrate_tag_namespace(file_db)

        assert summary["flat_defs"] == 4
        assert summary["unresolved_names"] == ["ill"]

        engine = create_engine(f"sqlite:///{file_db}")
        session = sessionmaker(bind=engine)()
        try:
            links = _links(session)
            # All of A's flattened links found their real namespaces
            assert ("ehv:1", "female", "tomboy") in links
            assert ("ehv:1", "mixed", "ffm threesome") in links
            assert ("ehv:1", "other", "3d") in links
            assert ("ehv:1", "tag", "ill") in links  # no home → stays
            # B keeps exactly one female:tomboy link (dedupe)
            assert links.count(("ehv:2", "female", "tomboy")) == 1
            assert ("ehv:2", "tag", "tomboy") not in links

            # Orphaned tag: definitions removed; the unresolvable one kept
            remaining = {
                (ns, name)
                for ns, name in session.query(TagDefinition.namespace, TagDefinition.name)
                .filter(TagDefinition.namespace == "tag").all()
            }
            assert remaining == {("tag", "ill")}

            # Translations now reachable through the re-pointed defs
            tomboy = session.query(TagDefinition).filter_by(
                namespace="female", name="tomboy").first()
            assert tomboy.display_name == "假小子"
        finally:
            session.close()
            engine.dispose()

    def test_idempotent(self, file_db, seed):
        migrate_tag_namespace(file_db)
        summary = migrate_tag_namespace(file_db)  # second run is a no-op
        assert summary["flat_defs"] == 1  # only the unresolvable tag:ill remains
        assert summary["repointed_links"] == 0

    def test_no_tag_defs_noop(self, file_db):
        summary = migrate_tag_namespace(file_db)
        assert summary == {"flat_defs": 0}
