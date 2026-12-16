"""Tag synchronization service for importing and managing tag definitions."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

from pydantic import BaseModel
from sqlalchemy.orm import Session

from .config import Config
from .models import Tag, TagDefinition
from .packer import format_tag, mark_stale


# ── Pydantic models ──────────────────────────────────────────────


class TagSyncResult(BaseModel):
    """Result of a tag sync operation."""

    total: int
    imported: int
    updated: int
    errors: list[str] = []


class TagInfo(BaseModel):
    """Tag information for display."""

    id: int
    namespace: str
    name: str
    display_name: str | None
    source: str


# ── Helper functions ─────────────────────────────────────────────


def _parse_tag_key(tag_key: str) -> tuple[str, str]:
    """Parse tag key in format 'namespace:name'.

    Parameters
    ----------
    tag_key:
        Tag key in format 'namespace:name' (e.g., 'artist:shindol').

    Returns
    -------
    tuple[str, str]:
        (namespace, name) pair.

    Raises
    ------
    ValueError:
        If tag key format is invalid.
    """
    parts = tag_key.split(":", 1)
    if len(parts) != 2:
        raise ValueError(f"Invalid tag key format: {tag_key}")
    return parts[0], parts[1]


def _set_translation(tag_def: TagDefinition, display_name: str) -> bool:
    """Return whether the translation changes the generated ComicInfo fields."""
    before = format_tag(tag_def)
    tag_def.display_name = display_name
    return format_tag(tag_def) != before


def _invalidate_translations(session: Session, definition_ids: list[int]) -> None:
    if not definition_ids:
        return
    affected = session.query(Tag.manga_gid).filter(Tag.tag_def_id.in_(definition_ids)).distinct()
    mark_stale(session, *(gid for (gid,) in affected))


# ── Main sync function ───────────────────────────────────────────


def sync_tags_from_file(
    config: Config,
    db_session: Session,
    file_path: Path | None = None,
) -> TagSyncResult:
    """Sync tag definitions from tag_translations.json file.

    Parameters
    ----------
    config:
        Application configuration.
    db_session:
        SQLAlchemy database session.
    file_path:
        Path to tag_translations.json. If None, uses config default.

    Returns
    -------
    TagSyncResult:
        Summary of the sync operation.
    """
    if file_path is None:
        file_path = config.translations_path

    if not file_path.exists():
        return TagSyncResult(
            total=0,
            imported=0,
            updated=0,
            errors=[f"Tag translations file not found: {file_path}"],
        )

    # Read tag translations
    try:
        with open(file_path, "r", encoding="utf-8") as f:
            translations: dict[str, str] = json.load(f)
    except Exception as e:
        return TagSyncResult(
            total=0,
            imported=0,
            updated=0,
            errors=[f"Failed to read tag translations: {e}"],
        )

    total = len(translations)
    imported = 0
    updated = 0
    changed_definitions = []
    errors: list[str] = []

    # Sync each tag
    for tag_key, display_name in translations.items():
        # Skip header rows (e.g., "artist:原始标签" -> "名称")
        if display_name in ("名称", "----"):
            continue

        try:
            namespace, name = _parse_tag_key(tag_key)
        except ValueError:
            errors.append(f"Invalid tag key: {tag_key}")
            continue

        # Check if tag already exists
        existing = (
            db_session.query(TagDefinition)
            .filter_by(namespace=namespace, name=name)
            .first()
        )

        if existing:
            # Update display name if changed
            if existing.display_name != display_name:
                if _set_translation(existing, display_name):
                    changed_definitions.append(existing.id)
                updated += 1
        else:
            # Create new tag definition
            tag_def = TagDefinition(
                namespace=namespace,
                name=name,
                display_name=display_name,
                source="ehtagtranslation",
            )
            db_session.add(tag_def)
            imported += 1

    # Commit changes
    try:
        _invalidate_translations(db_session, changed_definitions)
        db_session.commit()
    except Exception as e:
        db_session.rollback()
        errors.append(f"Failed to commit to database: {e}")
        return TagSyncResult(
            total=total,
            imported=imported,
            updated=updated,
            errors=errors,
        )

    return TagSyncResult(
        total=total,
        imported=imported,
        updated=updated,
        errors=errors,
    )


def find_tag_definition(
    db_session: Session,
    namespace: str,
    name: str,
) -> TagDefinition | None:
    """Find a tag definition by namespace and name.

    Parameters
    ----------
    db_session:
        SQLAlchemy database session.
    namespace:
        Tag namespace (e.g., 'artist', 'group').
    name:
        Tag name (e.g., 'shindol').

    Returns
    -------
    TagDefinition or None:
        Found tag definition, or None if not found.
    """
    return (
        db_session.query(TagDefinition)
        .filter_by(namespace=namespace, name=name)
        .first()
    )


def get_or_create_tag_definition(
    db_session: Session,
    namespace: str,
    name: str,
    display_name: str | None = None,
    source: str = "user",
) -> TagDefinition:
    """Get or create a tag definition.

    Parameters
    ----------
    db_session:
        SQLAlchemy database session.
    namespace:
        Tag namespace.
    name:
        Tag name.
    display_name:
        Optional display name (translation).
    source:
        Tag source ('ehtagtranslation' or 'user').

    Returns
    -------
    TagDefinition:
        Found or created tag definition.
    """
    existing = find_tag_definition(db_session, namespace, name)
    if existing:
        return existing

    tag_def = TagDefinition(
        namespace=namespace,
        name=name,
        display_name=display_name,
        source=source,
    )
    db_session.add(tag_def)
    db_session.flush()  # Get the ID
    return tag_def


def get_tag_definitions(
    db_session: Session,
    namespace: str | None = None,
) -> list[TagDefinition]:
    """Get tag definitions, optionally filtered by namespace.

    Parameters
    ----------
    db_session:
        SQLAlchemy database session.
    namespace:
        Optional namespace filter.

    Returns
    -------
    list[TagDefinition]:
        List of tag definitions.
    """
    query = db_session.query(TagDefinition)
    if namespace:
        query = query.filter_by(namespace=namespace)
    return query.order_by(TagDefinition.namespace, TagDefinition.name).all()


def delete_tag_definition(
    db_session: Session,
    tag_def_id: int,
) -> bool:
    """Delete a tag definition.

    Parameters
    ----------
    db_session:
        SQLAlchemy database session.
    tag_def_id:
        ID of the tag definition to delete.

    Returns
    -------
    bool:
        True if deleted, False if not found.
    """
    tag_def = db_session.query(TagDefinition).filter_by(id=tag_def_id).first()
    if not tag_def:
        return False

    # Check if any tags are using this definition
    tags_using = db_session.query(Tag).filter_by(tag_def_id=tag_def_id).count()
    if tags_using > 0:
        # Cannot delete if tags are using it
        return False

    db_session.delete(tag_def)
    db_session.commit()
    return True


def update_tag_definition(
    db_session: Session,
    tag_def_id: int,
    display_name: str | None = None,
) -> TagDefinition | None:
    """Update a tag definition's display name.

    Parameters
    ----------
    db_session:
        SQLAlchemy database session.
    tag_def_id:
        ID of the tag definition to update.
    display_name:
        New display name (translation).

    Returns
    -------
    TagDefinition or None:
        Updated tag definition, or None if not found.
    """
    tag_def = db_session.query(TagDefinition).filter_by(id=tag_def_id).first()
    if not tag_def:
        return None

    if display_name is not None and _set_translation(tag_def, display_name):
        _invalidate_translations(db_session, [tag_def.id])

    db_session.commit()
    return tag_def


def create_user_tag(
    db_session: Session,
    namespace: str,
    name: str,
    display_name: str | None = None,
) -> TagDefinition:
    """Create a user-defined tag definition.

    Parameters
    ----------
    db_session:
        SQLAlchemy database session.
    namespace:
        Tag namespace.
    name:
        Tag name.
    display_name:
        Optional display name.

    Returns
    -------
    TagDefinition:
        Created tag definition.

    Raises
    ------
    ValueError:
        If tag already exists.
    """
    existing = find_tag_definition(db_session, namespace, name)
    if existing:
        raise ValueError(f"Tag {namespace}:{name} already exists")

    tag_def = TagDefinition(
        namespace=namespace,
        name=name,
        display_name=display_name,
        source="user",
    )
    db_session.add(tag_def)
    db_session.commit()
    return tag_def
