"""Pydantic schemas for API request/response models."""

from __future__ import annotations

from datetime import datetime
from typing import Literal

from pydantic import BaseModel, Field


# ── Tag schemas ────────────────────────────────────────────────────

class TagDefinitionOut(BaseModel):
    """Tag definition response schema."""
    id: int
    namespace: str
    name: str
    display_name: str | None = None
    source: str = "ehtagtranslation"


class TagOut(BaseModel):
    """Tag attached to a manga."""
    id: int
    namespace: str
    name: str
    display_name: str | None = None
    origin: str | None = None


# ── Manga schemas ──────────────────────────────────────────────────

class MangaSummary(BaseModel):
    """Summary view for manga list (omits large fields)."""
    gid: str
    token: str | None = None
    title: str
    title_japanese: str | None = None
    final_title: str | None = None
    sub_title: str | None = None
    target_folder: str | None = None
    url: str | None = None
    source_path: str
    category: str | None = None
    language: str | None = None
    status: str = "pending"
    packed_path: str | None = None
    created_at: datetime
    updated_at: datetime

    @property
    def exhentai_url(self) -> str | None:
        """Construct E-Hentai gallery URL from gid and token."""
        if self.token and self.gid.startswith("ehv:"):
            numeric_gid = self.gid.split(":")[1]
            return f"https://exhentai.org/g/{numeric_gid}/{self.token}"
        return self.url


class MangaSeriesInfo(BaseModel):
    """Series info for manga detail."""
    id: int
    name: str
    chapter: str | None = None


class MangaDetail(BaseModel):
    """Full manga detail including tags and series."""
    gid: str
    token: str | None = None
    title: str
    title_japanese: str | None = None
    final_title: str | None = None
    sub_title: str | None = None
    target_folder: str | None = None
    url: str | None = None
    source_path: str
    source_exists: bool = True
    category: str | None = None
    language: str | None = None
    status: str = "pending"
    packed_path: str | None = None
    notes: str | None = None
    is_special: bool = False
    created_at: datetime
    updated_at: datetime
    tags: list[TagOut] = []
    series: list[MangaSeriesInfo] = []

    @property
    def exhentai_url(self) -> str | None:
        """Construct E-Hentai gallery URL from gid and token."""
        if self.token and self.gid.startswith("ehv:"):
            numeric_gid = self.gid.split(":")[1]
            return f"https://exhentai.org/g/{numeric_gid}/{self.token}"
        return self.url


class MangaListResponse(BaseModel):
    """Paginated manga list response."""
    items: list[MangaSummary]
    total: int
    page: int = 1
    page_size: int = 20


class TagUpdate(BaseModel):
    """Tag update item."""
    namespace: str
    name: str


class MangaUpdateRequest(BaseModel):
    """Request body for updating a manga."""
    title: str | None = None
    title_japanese: str | None = None
    final_title: str | None = None
    sub_title: str | None = None
    url: str | None = None
    category: str | None = None
    language: str | None = None
    status: Literal["pending", "organized", "error", "packed"] | None = Field(
        default=None, description="仅可设置待整理、已整理或有错误。兼容旧表单，忽略 packed 和 null。",
    )
    notes: str | None = None
    is_special: bool | None = None
    tags: list[TagUpdate] | None = None


class ErrorResponse(BaseModel):
    """Standard error response."""
    detail: str
