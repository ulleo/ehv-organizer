"""Integration tests for API endpoints."""

from __future__ import annotations

import pytest


@pytest.mark.anyio
async def test_health_returns_200(client):
    resp = await client.get("/api/health")
    assert resp.status_code == 200
    data = resp.json()
    assert data["status"] == "ok"
    assert "version" in data


@pytest.mark.anyio
async def test_get_config(client):
    resp = await client.get("/api/config")
    assert resp.status_code == 200
    data = resp.json()
    assert "data" in data
    assert "paths" in data["data"]


@pytest.mark.anyio
async def test_update_config(client):
    # First get current config
    resp = await client.get("/api/config")
    current = resp.json()["data"]

    # Update a value
    current["paths"]["ehviewer_download"] = "/updated/path"
    resp = await client.put("/api/config", json={"data": current})
    assert resp.status_code == 200
    assert resp.json()["data"]["paths"]["ehviewer_download"] == "/updated/path"


@pytest.mark.anyio
async def test_serve_index(client):
    resp = await client.get("/")
    assert resp.status_code == 200
    assert "EHV Organizer" in resp.text
