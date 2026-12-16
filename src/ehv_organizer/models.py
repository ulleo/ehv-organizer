"""SQLAlchemy ORM models for ehv-organizer."""

from __future__ import annotations

from datetime import datetime, timezone

from sqlalchemy import (
    Boolean,
    Column,
    DateTime,
    Float,
    ForeignKey,
    Integer,
    String,
    Table,
    Text,
    UniqueConstraint,
)
from sqlalchemy.orm import Mapped, mapped_column, relationship

from .database import Base

# ── Association table: manga <-> series ───────────────────────────

manga_series = Table(
    "manga_series",
    Base.metadata,
    Column("manga_gid", String(64), ForeignKey("manga.gid"), primary_key=True),
    Column("series_id", Integer, ForeignKey("series.id"), primary_key=True),
    Column("chapter", String(32), nullable=True, comment="章节/卷号（支持范围如 '2-3'）"),
    Column("sort_order", Integer, default=0, comment="排序顺序"),
)


# ── Models ───────────────────────────────────────────────────────

class Manga(Base):
    """A single manga / gallery entry."""

    __tablename__ = "manga"

    gid: Mapped[str] = mapped_column(String(64), primary_key=True, comment="漫画唯一标识（如 ehv:123456 或 local:abc123）")
    token: Mapped[str | None] = mapped_column(String(128), nullable=True, comment="E-Hentai gallery token")
    title: Mapped[str] = mapped_column(String(512), nullable=False, default="", comment="原始标题")
    title_japanese: Mapped[str | None] = mapped_column(String(512), nullable=True, comment="日文标题")
    final_title: Mapped[str | None] = mapped_column(String(512), nullable=True, comment="整理后的标题（用于系列判断和文件名）")
    sub_title: Mapped[str | None] = mapped_column(String(512), nullable=True, comment="章节子标题（系列漫画的章节名称）")
    target_folder: Mapped[str | None] = mapped_column(String(256), nullable=True, comment="目标文件夹（artist/group 名称）")
    url: Mapped[str | None] = mapped_column(String(1024), nullable=True)
    source_path: Mapped[str] = mapped_column(String(1024), nullable=False, comment="源目录中的路径")
    category: Mapped[str | None] = mapped_column(String(128), nullable=True)
    language: Mapped[str | None] = mapped_column(String(64), nullable=True)
    status: Mapped[str] = mapped_column(
        String(32), default="pending", comment="pending / organized / packed / error"
    )
    packed_path: Mapped[str | None] = mapped_column(
        String(1024),
        nullable=True,
        comment="CBZ 相对 kavita_library 的路径（status=packed 时有效）",
    )
    notes: Mapped[str | None] = mapped_column(Text, nullable=True)
    is_special: Mapped[bool] = mapped_column(
        Boolean,
        default=False,
        server_default="0",
        nullable=False,
        comment="Kavita 特典（SP）标记：仅系列成员有效，手动标记不自动解析（CONTEXT.md §四）",
    )
    created_at: Mapped[datetime] = mapped_column(
        DateTime, default=lambda: datetime.now(timezone.utc)
    )
    updated_at: Mapped[datetime] = mapped_column(
        DateTime,
        default=lambda: datetime.now(timezone.utc),
        onupdate=lambda: datetime.now(timezone.utc),
    )

    # relationships
    tags: Mapped[list[Tag]] = relationship("Tag", back_populates="manga", cascade="all, delete-orphan")
    series: Mapped[list[Series]] = relationship(
        "Series", secondary=manga_series, back_populates="mangas"
    )

    def __repr__(self) -> str:
        return f"<Manga gid={self.gid} title={self.title!r}>"


class TagDefinition(Base):
    """Tag definition with translation support."""

    __tablename__ = "tag_definitions"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    namespace: Mapped[str] = mapped_column(
        String(64), nullable=False, comment="artist / group / female / male / language / etc."
    )
    name: Mapped[str] = mapped_column(String(128), nullable=False, comment="原始标签名 (英文)")
    display_name: Mapped[str | None] = mapped_column(String(256), nullable=True, comment="显示名称（中文翻译）")

    # Unique constraint on namespace + name
    __table_args__ = (
        UniqueConstraint("namespace", "name", name="uq_tag_namespace_name"),
    )
    source: Mapped[str] = mapped_column(
        String(32), default="ehtagtranslation", comment="来源：ehtagtranslation / user"
    )
    created_at: Mapped[datetime] = mapped_column(
        DateTime, default=lambda: datetime.now(timezone.utc)
    )
    updated_at: Mapped[datetime] = mapped_column(
        DateTime,
        default=lambda: datetime.now(timezone.utc),
        onupdate=lambda: datetime.now(timezone.utc),
    )

    # relationships
    tags: Mapped[list[Tag]] = relationship("Tag", back_populates="tag_definition")

    def __repr__(self) -> str:
        return f"<TagDefinition {self.namespace}:{self.name}>"


class Tag(Base):
    """A tag attached to a manga, linked to a tag definition."""

    __tablename__ = "tags"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    manga_gid: Mapped[str] = mapped_column(String(64), ForeignKey("manga.gid"), nullable=False)
    tag_def_id: Mapped[int] = mapped_column(
        Integer, ForeignKey("tag_definitions.id"), nullable=False, comment="关联标签定义"
    )
    origin: Mapped[str | None] = mapped_column(
        String(16),
        nullable=True,
        comment="标签来源: ehviewer=扫描导入 / exhentai=网站拉取 / manual=手动添加",
    )
    created_at: Mapped[datetime] = mapped_column(
        DateTime, default=lambda: datetime.now(timezone.utc)
    )

    # relationships
    manga: Mapped[Manga] = relationship("Manga", back_populates="tags")
    tag_definition: Mapped[TagDefinition] = relationship("TagDefinition", back_populates="tags")

    def __repr__(self) -> str:
        return f"<Tag {self.tag_definition.namespace}:{self.tag_definition.name}>"


class Series(Base):
    """A series that groups multiple mangas together."""

    __tablename__ = "series"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    name: Mapped[str] = mapped_column(String(256), nullable=False)
    description: Mapped[str | None] = mapped_column(Text, nullable=True)
    target_folder: Mapped[str | None] = mapped_column(String(256), nullable=True, comment="所属 artist/group 目录")
    created_at: Mapped[datetime] = mapped_column(
        DateTime, default=lambda: datetime.now(timezone.utc)
    )

    mangas: Mapped[list[Manga]] = relationship(
        "Manga", secondary=manga_series, back_populates="series"
    )

    def __repr__(self) -> str:
        return f"<Series id={self.id} name={self.name!r}>"


class ConfigKV(Base):
    """Key-value store for runtime configuration (DB-side)."""

    __tablename__ = "config"

    key: Mapped[str] = mapped_column(String(256), primary_key=True)
    value: Mapped[str | None] = mapped_column(Text, nullable=True)
    updated_at: Mapped[datetime] = mapped_column(
        DateTime,
        default=lambda: datetime.now(timezone.utc),
        onupdate=lambda: datetime.now(timezone.utc),
    )

    def __repr__(self) -> str:
        return f"<ConfigKV {self.key}={self.value!r}>"
