"""Migration: re-point flattened `tag:` namespace tags to their real namespace.

Historical exhentai fetches flattened female/male/mixed/other/reclass to
the "tag" namespace, which has no entries in EhTagTranslation — those
598+ definitions ended up with zero translations. This script finds each
flattened name's home namespace (female > male > mixed > other > reclass
> rows > location, first hit wins), re-points the tag links, dedupes,
and deletes the orphaned "tag" definitions.
"""
from __future__ import annotations

import sqlite3
from pathlib import Path

# Search order for the home namespace. Names ambiguous across namespaces
# (e.g. "group" exists as female/male/mixed) carry the same translation,
# so the order only needs to be deterministic.
_NS_SEARCH_ORDER = ("female", "male", "mixed", "other", "reclass", "rows", "location")


def migrate_tag_namespace(db_path: str | Path) -> dict:
    """Re-point flattened tag: links to their original-namespace definitions.

    Returns a summary dict with counts.
    """
    conn = sqlite3.connect(str(db_path))
    cursor = conn.cursor()

    try:
        cursor.execute(
            "SELECT name FROM sqlite_master WHERE type='table' AND name='tag_definitions'"
        )
        if not cursor.fetchone():
            print("tag_definitions table does not exist, skipping migration")
            return {}

        # Existing definition ids by (namespace, name)
        def_ids: dict[tuple[str, str], int] = {}
        for ns, name, def_id in cursor.execute(
            "SELECT namespace, name, id FROM tag_definitions"
        ).fetchall():
            def_ids[(ns, name)] = def_id

        flat_defs: list[tuple[int, str]] = [
            (def_id, name) for (ns, name), def_id in def_ids.items() if ns == "tag"
        ]
        if not flat_defs:
            print("no flattened tag: definitions, nothing to migrate")
            return {"flat_defs": 0}

        repointed = 0
        deduped = 0
        unresolved: list[str] = []
        for old_id, name in flat_defs:
            target_id = None
            for ns in _NS_SEARCH_ORDER:
                target_id = def_ids.get((ns, name))
                if target_id:
                    break
            if not target_id:
                unresolved.append(name)
                continue

            # Drop old-ns rows whose manga already links the target (dedupe)
            cursor.execute(
                """
                DELETE FROM tags WHERE tag_def_id = ? AND manga_gid IN (
                    SELECT manga_gid FROM tags WHERE tag_def_id = ?
                )
                """,
                (old_id, target_id),
            )
            deduped += cursor.rowcount

            cursor.execute(
                "UPDATE tags SET tag_def_id = ? WHERE tag_def_id = ?",
                (target_id, old_id),
            )
            repointed += cursor.rowcount

        # Remove tag: definitions that no longer carry any link
        cursor.execute(
            """
            DELETE FROM tag_definitions
            WHERE namespace = 'tag'
              AND id NOT IN (SELECT DISTINCT tag_def_id FROM tags)
            """
        )
        removed_defs = cursor.rowcount

        conn.commit()
        summary = {
            "flat_defs": len(flat_defs),
            "repointed_links": repointed,
            "deduped_links": deduped,
            "removed_definitions": removed_defs,
            "unresolved_names": unresolved,
        }
        print(f"Migration completed: {summary}")
        return summary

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
        db_path = Path.home() / "Project" / "ehv-organizer" / "data" / "organizer.db"

    migrate_tag_namespace(db_path)
