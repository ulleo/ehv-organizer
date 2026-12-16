"""Tests for the tag sync service."""

from __future__ import annotations

import json
from pathlib import Path

import pytest
from sqlalchemy.orm import Session

from ehv_organizer.config import Config
from ehv_organizer.models import Tag, TagDefinition
from ehv_organizer.tag_sync import (
    TagSyncResult,
    _parse_tag_key,
    delete_tag_definition,
    find_tag_definition,
    get_or_create_tag_definition,
    get_tag_definitions,
    sync_tags_from_file,
)


# ── Helper functions ──────────────────────────────────────────────


def create_tag_translations_file(tmp_path: Path, tags: dict[str, str]) -> Path:
    """Create a test tag_translations.json file."""
    file_path = tmp_path / "tag_translations.json"
    with open(file_path, "w", encoding="utf-8") as f:
        json.dump(tags, f, ensure_ascii=False)
    return file_path


# ── Tests ─────────────────────────────────────────────────────────


class TestParseTagKey:
    """Test tag key parsing."""

    def test_parse_valid_key(self):
        """Test parsing valid tag key."""
        namespace, name = _parse_tag_key("artist:shindol")
        assert namespace == "artist"
        assert name == "shindol"

    def test_parse_key_with_colon(self):
        """Test parsing tag key with colon in name."""
        namespace, name = _parse_tag_key("tag:value:with:colons")
        assert namespace == "tag"
        assert name == "value:with:colons"

    def test_parse_invalid_key(self):
        """Test parsing invalid tag key."""
        with pytest.raises(ValueError):
            _parse_tag_key("invalid_key")


class TestSyncTagsFromFile:
    """Test tag synchronization from file."""

    def test_sync_tags_success(self, tmp_path: Path, config: Config, db_session: Session):
        """Test successful tag sync."""
        tags = {
            "artist:shindol": "ShindoL",
            "group:nanawind": "七风社",
            "language:chinese": "汉语",
            "artist:原始标签": "名称",  # Should be skipped
        }
        file_path = create_tag_translations_file(tmp_path, tags)

        result = sync_tags_from_file(config, db_session, file_path)

        assert result.total == 4
        assert result.imported == 3  # Skipped header row
        assert result.updated == 0
        assert len(result.errors) == 0

        # Verify database
        tag_defs = db_session.query(TagDefinition).all()
        assert len(tag_defs) == 3

        artist_tag = db_session.query(TagDefinition).filter_by(namespace="artist", name="shindol").first()
        assert artist_tag is not None
        assert artist_tag.display_name == "ShindoL"

    def test_sync_tags_update_existing(self, tmp_path: Path, config: Config, db_session: Session):
        """Test updating existing tags."""
        # Create initial tags
        tags = {"artist:shindol": "Old Name"}
        file_path = create_tag_translations_file(tmp_path, tags)
        sync_tags_from_file(config, db_session, file_path)

        # Update tags
        tags = {"artist:shindol": "New Name"}
        file_path = create_tag_translations_file(tmp_path, tags)
        result = sync_tags_from_file(config, db_session, file_path)

        assert result.total == 1
        assert result.imported == 0
        assert result.updated == 1

        # Verify update
        tag_def = db_session.query(TagDefinition).filter_by(namespace="artist", name="shindol").first()
        assert tag_def.display_name == "New Name"

    def test_sync_tags_file_not_found(self, config: Config, db_session: Session):
        """Test sync with non-existent file."""
        file_path = Path("/nonexistent/file.json")
        result = sync_tags_from_file(config, db_session, file_path)

        assert result.total == 0
        assert result.imported == 0
        assert len(result.errors) > 0

    def test_sync_tags_invalid_json(self, tmp_path: Path, config: Config, db_session: Session):
        """Test sync with invalid JSON."""
        file_path = tmp_path / "invalid.json"
        file_path.write_text("invalid json")

        result = sync_tags_from_file(config, db_session, file_path)

        assert result.total == 0
        assert result.imported == 0
        assert len(result.errors) > 0


class TestFindTagDefinition:
    """Test tag definition lookup."""

    def test_find_existing_tag(self, db_session: Session):
        """Test finding an existing tag definition."""
        tag_def = TagDefinition(namespace="artist", name="shindol", display_name="ShindoL")
        db_session.add(tag_def)
        db_session.commit()

        result = find_tag_definition(db_session, "artist", "shindol")
        assert result is not None
        assert result.id == tag_def.id

    def test_find_nonexistent_tag(self, db_session: Session):
        """Test finding a non-existent tag definition."""
        result = find_tag_definition(db_session, "artist", "nonexistent")
        assert result is None


class TestGetOrCreateTagDefinition:
    """Test get or create tag definition."""

    def test_get_existing_tag(self, db_session: Session):
        """Test getting an existing tag definition."""
        tag_def = TagDefinition(namespace="artist", name="shindol", display_name="ShindoL")
        db_session.add(tag_def)
        db_session.commit()

        result = get_or_create_tag_definition(db_session, "artist", "shindol")
        assert result.id == tag_def.id

    def test_create_new_tag(self, db_session: Session):
        """Test creating a new tag definition."""
        result = get_or_create_tag_definition(
            db_session,
            namespace="artist",
            name="newartist",
            display_name="New Artist",
            source="user",
        )

        assert result.id is not None
        assert result.namespace == "artist"
        assert result.name == "newartist"
        assert result.display_name == "New Artist"
        assert result.source == "user"


class TestGetTagDefinitions:
    """Test getting tag definitions."""

    def test_get_all_tags(self, db_session: Session):
        """Test getting all tag definitions."""
        tags = [
            TagDefinition(namespace="artist", name="artist1"),
            TagDefinition(namespace="group", name="group1"),
            TagDefinition(namespace="artist", name="artist2"),
        ]
        db_session.add_all(tags)
        db_session.commit()

        result = get_tag_definitions(db_session)
        assert len(result) == 3

    def test_get_tags_by_namespace(self, db_session: Session):
        """Test getting tag definitions filtered by namespace."""
        tags = [
            TagDefinition(namespace="artist", name="artist1"),
            TagDefinition(namespace="group", name="group1"),
            TagDefinition(namespace="artist", name="artist2"),
        ]
        db_session.add_all(tags)
        db_session.commit()

        result = get_tag_definitions(db_session, namespace="artist")
        assert len(result) == 2


class TestDeleteTagDefinition:
    """Test deleting tag definitions."""

    def test_delete_tag_definition(self, db_session: Session):
        """Test deleting a tag definition."""
        tag_def = TagDefinition(namespace="artist", name="shindol")
        db_session.add(tag_def)
        db_session.commit()

        result = delete_tag_definition(db_session, tag_def.id)
        assert result is True

        # Verify deletion
        deleted = db_session.query(TagDefinition).filter_by(id=tag_def.id).first()
        assert deleted is None

    def test_delete_tag_definition_with_tags(self, db_session: Session):
        """Test deleting a tag definition that has associated tags."""
        tag_def = TagDefinition(namespace="artist", name="shindol")
        db_session.add(tag_def)
        db_session.flush()

        # Create a manga first
        from ehv_organizer.models import Manga
        manga = Manga(gid="ehv:123456", title="Test", source_path="/test")
        db_session.add(manga)
        db_session.flush()

        # Create a tag linked to the definition
        tag = Tag(manga_gid="ehv:123456", tag_def_id=tag_def.id)
        db_session.add(tag)
        db_session.commit()

        result = delete_tag_definition(db_session, tag_def.id)
        assert result is False  # Cannot delete because tags are using it

    def test_delete_nonexistent_tag(self, db_session: Session):
        """Test deleting a non-existent tag definition."""
        result = delete_tag_definition(db_session, 99999)
        assert result is False


class TestTagSyncResult:
    """Test TagSyncResult model."""

    def test_tag_sync_result_model(self):
        """Test TagSyncResult model creation."""
        result = TagSyncResult(total=10, imported=5, updated=3, errors=["error1"])
        assert result.total == 10
        assert result.imported == 5
        assert result.updated == 3
        assert result.errors == ["error1"]

    def test_tag_sync_result_defaults(self):
        """Test TagSyncResult model with defaults."""
        result = TagSyncResult(total=0, imported=0, updated=0)
        assert result.errors == []
