"""Tests for the tag search API (editor autocomplete data source)."""

from __future__ import annotations

import pytest

from ehv_organizer.models import Manga, Tag, TagDefinition


@pytest.fixture()
def tag_defs(db_session):
    """Tag definitions covering the ranking tiers and usage counts.

    For q="hom":
    - name prefix (tier 0): homura (usage 2), homunculus (usage 1),
      homeland (usage 0)
    - display-name prefix (tier 1): other-name / "homestuck"
    - substring (tier 2): abchomd
    """
    defs = [
        TagDefinition(namespace="artist", name="homunculus", display_name="霍尔蒙克鲁斯"),
        TagDefinition(namespace="artist", name="homura", display_name="小暑"),
        TagDefinition(namespace="group", name="homeland", display_name=None),
        TagDefinition(namespace="female", name="horns", display_name="角"),
        TagDefinition(namespace="parody", name="other-name", display_name="homestuck"),
        TagDefinition(namespace="male", name="abchomd", display_name="无"),
    ]
    db_session.add_all(defs)
    db_session.flush()

    m1 = Manga(gid="ehv:1", title="t1", source_path="/p/1")
    m2 = Manga(gid="ehv:2", title="t2", source_path="/p/2")
    db_session.add_all([m1, m2])
    db_session.flush()
    db_session.add_all([
        Tag(manga_gid="ehv:1", tag_def_id=defs[0].id),  # homunculus ×1
        Tag(manga_gid="ehv:1", tag_def_id=defs[1].id),
        Tag(manga_gid="ehv:2", tag_def_id=defs[1].id),  # homura ×2
    ])
    db_session.commit()
    return defs


@pytest.mark.anyio
async def test_search_ranks_prefix_then_usage(client, tag_defs):
    """Name-prefix matches first, ordered by usage count, then display-prefix, then substring."""
    resp = await client.get("/api/tags/search", params={"q": "hom"})
    assert resp.status_code == 200
    names = [item["name"] for item in resp.json()]
    assert names == ["homura", "homunculus", "homeland", "other-name", "abchomd"]
    homura = resp.json()[0]
    assert homura["namespace"] == "artist"
    assert homura["display_name"] == "小暑"
    assert homura["usage"] == 2


@pytest.mark.anyio
async def test_search_by_display_name(client, tag_defs):
    """The translated display name matches too (substring)."""
    resp = await client.get("/api/tags/search", params={"q": "角"})
    assert resp.status_code == 200
    names = [item["name"] for item in resp.json()]
    assert names == ["horns"]


@pytest.mark.anyio
async def test_search_namespace_filter(client, tag_defs):
    """The namespace param restricts the search."""
    resp = await client.get("/api/tags/search", params={"q": "hom", "namespace": "group"})
    assert resp.status_code == 200
    names = [item["name"] for item in resp.json()]
    assert names == ["homeland"]


@pytest.mark.anyio
async def test_search_no_match(client, tag_defs):
    """Queries with no hits return an empty list."""
    resp = await client.get("/api/tags/search", params={"q": "zzz-not-a-tag"})
    assert resp.status_code == 200
    assert resp.json() == []


@pytest.mark.anyio
async def test_search_rejects_empty_query(client):
    """An empty query is a validation error, not a full-dictionary dump."""
    resp = await client.get("/api/tags/search", params={"q": ""})
    assert resp.status_code == 422
