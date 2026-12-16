"""Tests for manga CRUD API endpoints."""

from __future__ import annotations

import pytest
from datetime import datetime, timezone

from ehv_organizer.models import Manga, Tag, TagDefinition


@pytest.fixture()
def sample_mangas(db_session):
    """Create sample manga entries for testing."""
    # Create tag definitions
    artist_def = TagDefinition(namespace="artist", name="artist1", display_name="画师1")
    female_def = TagDefinition(namespace="female", name="big breasts", display_name="大胸")
    db_session.add_all([artist_def, female_def])
    db_session.flush()

    # Create mangas
    mangas = [
        Manga(
            gid="ehv:100001",
            title="Test Manga 1",
            title_japanese="テスト漫画1",
            source_path="/path/to/manga1",
            category="artistcg",
            language="japanese",
            status="pending",
            created_at=datetime(2024, 1, 1, tzinfo=timezone.utc),
            updated_at=datetime(2024, 1, 2, tzinfo=timezone.utc),
        ),
        Manga(
            gid="ehv:100002",
            title="Test Manga 2",
            title_japanese="テスト漫画2",
            source_path="/path/to/manga2",
            category="doujinshi",
            language="chinese",
            status="organized",
            created_at=datetime(2024, 1, 3, tzinfo=timezone.utc),
            updated_at=datetime(2024, 1, 4, tzinfo=timezone.utc),
        ),
        Manga(
            gid="ehv:100003",
            title="Another Manga",
            title_japanese="別の漫画",
            source_path="/path/to/manga3",
            category="doujinshi",
            language="japanese",
            status="error",
            created_at=datetime(2024, 1, 5, tzinfo=timezone.utc),
            updated_at=datetime(2024, 1, 6, tzinfo=timezone.utc),
        ),
    ]
    db_session.add_all(mangas)
    db_session.flush()

    # Add tags to first manga
    tag1 = Tag(manga_gid="ehv:100001", tag_def_id=artist_def.id)
    tag2 = Tag(manga_gid="ehv:100001", tag_def_id=female_def.id)
    db_session.add_all([tag1, tag2])
    db_session.commit()

    return mangas


@pytest.mark.anyio
async def test_list_manga_empty(client):
    """Test listing manga when database is empty."""
    resp = await client.get("/api/manga")
    assert resp.status_code == 200
    data = resp.json()
    assert data["items"] == []
    assert data["total"] == 0
    assert data["page"] == 1
    assert data["page_size"] == 20


@pytest.mark.anyio
async def test_list_manga_with_data(client, sample_mangas):
    """Test listing manga with data."""
    resp = await client.get("/api/manga")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 3
    assert data["total"] == 3


@pytest.mark.anyio
async def test_list_manga_pagination(client, sample_mangas):
    """Test manga list pagination."""
    # Get first page
    resp = await client.get("/api/manga?page=1&page_size=2")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 2
    assert data["total"] == 3
    assert data["page"] == 1
    assert data["page_size"] == 2

    # Get second page
    resp = await client.get("/api/manga?page=2&page_size=2")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 1
    assert data["total"] == 3


@pytest.mark.anyio
async def test_list_manga_filter_by_status(client, sample_mangas):
    """Test filtering manga by status."""
    resp = await client.get("/api/manga?status=pending")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 1
    assert data["items"][0]["gid"] == "ehv:100001"

    resp = await client.get("/api/manga?status=organized")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 1
    assert data["items"][0]["gid"] == "ehv:100002"


@pytest.mark.anyio
async def test_list_manga_filter_by_category(client, sample_mangas):
    """Test filtering manga by category."""
    resp = await client.get("/api/manga?category=doujinshi")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 2


@pytest.mark.anyio
async def test_list_manga_filter_by_language(client, sample_mangas):
    """Test filtering manga by language."""
    resp = await client.get("/api/manga?language=japanese")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 2


@pytest.mark.anyio
async def test_list_manga_search(client, sample_mangas):
    """Test searching manga by title."""
    resp = await client.get("/api/manga?search=Test")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 2

    resp = await client.get("/api/manga?search=Another")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 1
    assert data["items"][0]["gid"] == "ehv:100003"


@pytest.mark.anyio
async def test_list_manga_sort(client, sample_mangas):
    """Test sorting manga list."""
    # Sort by updated_at ascending
    resp = await client.get("/api/manga?sort_by=updated_at&sort_order=asc")
    assert resp.status_code == 200
    data = resp.json()
    assert data["items"][0]["gid"] == "ehv:100001"
    assert data["items"][2]["gid"] == "ehv:100003"

    # Sort by updated_at descending
    resp = await client.get("/api/manga?sort_by=updated_at&sort_order=desc")
    assert resp.status_code == 200
    data = resp.json()
    assert data["items"][0]["gid"] == "ehv:100003"
    assert data["items"][2]["gid"] == "ehv:100001"


@pytest.mark.anyio
async def test_list_manga_combined_filters(client, sample_mangas):
    """Test combining multiple filters."""
    resp = await client.get("/api/manga?category=doujinshi&language=japanese")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["items"]) == 1
    assert data["items"][0]["gid"] == "ehv:100003"


@pytest.mark.anyio
async def test_get_manga(client, sample_mangas):
    """Test getting manga details."""
    resp = await client.get("/api/manga/ehv:100001")
    assert resp.status_code == 200
    data = resp.json()
    assert data["gid"] == "ehv:100001"
    assert data["title"] == "Test Manga 1"
    assert data["title_japanese"] == "テスト漫画1"
    assert data["category"] == "artistcg"
    assert data["language"] == "japanese"
    assert data["status"] == "pending"


@pytest.mark.anyio
async def test_get_manga_with_tags(client, sample_mangas):
    """Test that manga details include tags."""
    resp = await client.get("/api/manga/ehv:100001")
    assert resp.status_code == 200
    data = resp.json()
    assert len(data["tags"]) == 2

    tag_names = {t["name"] for t in data["tags"]}
    assert "artist1" in tag_names
    assert "big breasts" in tag_names


@pytest.mark.anyio
async def test_get_manga_not_found(client, sample_mangas):
    """Test getting non-existent manga returns 404."""
    resp = await client.get("/api/manga/nonexistent")
    assert resp.status_code == 404
    assert "not found" in resp.json()["detail"].lower()


@pytest.mark.anyio
async def test_update_manga(client, sample_mangas):
    """Test updating manga information."""
    update_data = {
        "title": "Updated Title",
        "category": "manga",
        "status": "organized",
    }
    resp = await client.put("/api/manga/ehv:100001", json=update_data)
    assert resp.status_code == 200
    data = resp.json()
    assert data["title"] == "Updated Title"
    assert data["category"] == "manga"
    assert data["status"] == "organized"
    # Unchanged fields should remain
    assert data["title_japanese"] == "テスト漫画1"


@pytest.mark.anyio
async def test_update_manga_partial(client, sample_mangas):
    """Test partial update of manga."""
    update_data = {"notes": "Some notes"}
    resp = await client.put("/api/manga/ehv:100001", json=update_data)
    assert resp.status_code == 200
    data = resp.json()
    assert data["notes"] == "Some notes"
    # Title should be unchanged
    assert data["title"] == "Test Manga 1"


@pytest.mark.anyio
async def test_update_manga_not_found(client, sample_mangas):
    """Test updating non-existent manga returns 404."""
    resp = await client.put("/api/manga/nonexistent", json={"title": "test"})
    assert resp.status_code == 404
    assert "not found" in resp.json()["detail"].lower()


@pytest.mark.anyio
async def test_update_manga_final_title(client, sample_mangas):
    """Test updating final_title field."""
    update_data = {"final_title": "Final Title for File"}
    resp = await client.put("/api/manga/ehv:100001", json=update_data)
    assert resp.status_code == 200
    data = resp.json()
    assert data["final_title"] == "Final Title for File"


@pytest.mark.anyio
async def test_list_manga_response_structure(client, sample_mangas):
    """Test that list response has correct structure."""
    resp = await client.get("/api/manga")
    assert resp.status_code == 200
    data = resp.json()

    # Check top-level structure
    assert "items" in data
    assert "total" in data
    assert "page" in data
    assert "page_size" in data

    # Check item structure
    item = data["items"][0]
    assert "gid" in item
    assert "title" in item
    assert "title_japanese" in item
    assert "source_path" in item
    assert "status" in item
    assert "created_at" in item
    assert "updated_at" in item


@pytest.mark.anyio
async def test_get_manga_response_structure(client, sample_mangas):
    """Test that detail response has correct structure."""
    resp = await client.get("/api/manga/ehv:100001")
    assert resp.status_code == 200
    data = resp.json()

    # Check all fields
    assert "gid" in data
    assert "title" in data
    assert "title_japanese" in data
    assert "final_title" in data
    assert "url" in data
    assert "source_path" in data
    assert "category" in data
    assert "language" in data
    assert "status" in data
    assert "notes" in data
    assert "created_at" in data
    assert "updated_at" in data
    assert "tags" in data

    # Check tags structure
    if data["tags"]:
        tag = data["tags"][0]
        assert "id" in tag
        assert "namespace" in tag
        assert "name" in tag
        assert "display_name" in tag


@pytest.mark.anyio
async def test_update_manga_tags_diff_marks_new_as_manual(client, sample_mangas, db_session):
    """Editor save: kept tags retain origin, newly added ones are manual."""
    # Initial save: two existing tags (origin NULL from fixture)
    resp = await client.put("/api/manga/ehv:100001", json={
        "tags": [
            {"namespace": "artist", "name": "artist1"},
            {"namespace": "female", "name": "big breasts"},
            {"namespace": "tag", "name": "my note"},
        ],
    })
    assert resp.status_code == 200
    origins = {(t["namespace"], t["name"]): t["origin"] for t in resp.json()["tags"]}
    assert origins[("artist", "artist1")] is None            # kept, origin preserved
    assert origins[("female", "big breasts")] is None
    assert origins[("tag", "my note")] == "manual"           # newly added → manual


@pytest.mark.anyio
async def test_update_manga_tags_removal(client, sample_mangas):
    """Tags absent from the request are removed."""
    resp = await client.put("/api/manga/ehv:100001", json={
        "tags": [{"namespace": "artist", "name": "artist1"}],
    })
    assert resp.status_code == 200
    names = {(t["namespace"], t["name"]) for t in resp.json()["tags"]}
    assert names == {("artist", "artist1")}


@pytest.mark.anyio
async def test_tag_origin_toggle(client, sample_mangas, db_session):
    """PUT /tag-origin flips a tag to manual and back."""
    resp = await client.put("/api/manga/ehv:100001/tag-origin", json={
        "namespace": "artist", "name": "artist1", "origin": "manual",
    })
    assert resp.status_code == 200
    assert resp.json()["origin"] == "manual"

    detail = await client.get("/api/manga/ehv:100001")
    origins = {(t["namespace"], t["name"]): t["origin"] for t in detail.json()["tags"]}
    assert origins[("artist", "artist1")] == "manual"

    # And back to auto
    resp = await client.put("/api/manga/ehv:100001/tag-origin", json={
        "namespace": "artist", "name": "artist1", "origin": None,
    })
    assert resp.status_code == 200
    assert resp.json()["origin"] is None


@pytest.mark.anyio
async def test_tag_origin_toggle_not_found(client, sample_mangas):
    """Toggling a tag that doesn't exist on the manga returns 404."""
    resp = await client.put("/api/manga/ehv:100001/tag-origin", json={
        "namespace": "artist", "name": "ghost", "origin": "manual",
    })
    assert resp.status_code == 404


@pytest.mark.anyio
async def test_move_manga_sets_target_folder(client, sample_mangas, db_session):
    """Drag-to-folder move: target_folder is what actually regroups the tree."""
    resp = await client.post("/api/manga/ehv:100001/move", json={
        "target_folder": "エレクトさわる (erect sawaru)",
    })
    assert resp.status_code == 200
    manga = db_session.query(Manga).filter_by(gid="ehv:100001").first()
    db_session.refresh(manga)
    assert manga.target_folder == "エレクトさわる (erect sawaru)"
    # category must not be polluted with folder names
    assert manga.category == "artistcg"


@pytest.mark.anyio
async def test_move_manga_artist_invalidates_target_folder(client, sample_mangas, db_session):
    """Artist change clears a stale folder placement so grouping follows tags."""
    manga = db_session.query(Manga).filter_by(gid="ehv:100001").first()
    manga.target_folder = "old folder"
    db_session.commit()

    resp = await client.post("/api/manga/ehv:100001/move", json={"artist": "new artist"})
    assert resp.status_code == 200
    db_session.refresh(manga)
    assert manga.target_folder is None


@pytest.mark.anyio
async def test_move_to_tag(client, sample_mangas, db_session):
    """移动到目标分组: folder name formatted from the chosen tag."""
    resp = await client.post("/api/manga/ehv:100001/move-to-tag", json={
        "namespace": "artist", "name": "artist1",
    })
    assert resp.status_code == 200
    assert resp.json()["target_folder"] == "画师1 (artist1)"  # display (name)
    manga = db_session.query(Manga).filter_by(gid="ehv:100001").first()
    db_session.refresh(manga)
    assert manga.target_folder == "画师1 (artist1)"


@pytest.mark.anyio
async def test_move_to_tag_not_on_manga(client, sample_mangas):
    """Choosing a tag the manga doesn't have → 404."""
    resp = await client.post("/api/manga/ehv:100001/move-to-tag", json={
        "namespace": "artist", "name": "stranger",
    })
    assert resp.status_code == 404


@pytest.mark.anyio
async def test_move_to_tag_bad_namespace(client, sample_mangas):
    resp = await client.post("/api/manga/ehv:100001/move-to-tag", json={
        "namespace": "female", "name": "big breasts",
    })
    assert resp.status_code == 422
