"""Filesystem browsing API for path selection."""

from __future__ import annotations

import os
import subprocess
import sys
from pathlib import Path
from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query
from pydantic import BaseModel
from sqlalchemy.orm import Session

from .dependencies import get_db_session


# ── Pydantic models ──────────────────────────────────────────────


class FileInfo(BaseModel):
    """File or directory information."""
    name: str
    path: str
    is_dir: bool
    size: int | None = None


class BrowseResponse(BaseModel):
    """Response for directory browsing."""
    current_path: str
    parent_path: str | None
    items: list[FileInfo]


# ── Router factory ───────────────────────────────────────────────


def create_filesystem_router() -> APIRouter:
    """Create the filesystem router."""
    router = APIRouter(prefix="/api/filesystem", tags=["filesystem"])

    @router.get("/browse", response_model=BrowseResponse)
    async def browse_directory(
        path: str = Query(default="~", description="Directory path to browse"),
    ):
        """Browse directory contents.

        Returns list of files and directories in the specified path.
        """
        try:
            # Expand user home directory
            expanded_path = Path(os.path.expanduser(path)).resolve()

            if not expanded_path.exists():
                raise HTTPException(status_code=404, detail="Path not found")

            if not expanded_path.is_dir():
                raise HTTPException(status_code=400, detail="Path is not a directory")

            # Get parent path
            parent_path = str(expanded_path.parent) if expanded_path.parent != expanded_path else None

            # List directory contents
            items = []
            try:
                for item in sorted(expanded_path.iterdir(), key=lambda x: (not x.is_dir(), x.name.lower())):
                    # Skip hidden files
                    if item.name.startswith('.'):
                        continue

                    items.append(FileInfo(
                        name=item.name,
                        path=str(item),
                        is_dir=item.is_dir(),
                        size=item.stat().st_size if item.is_file() else None,
                    ))
            except PermissionError:
                pass

            return BrowseResponse(
                current_path=str(expanded_path),
                parent_path=parent_path,
                items=items,
            )
        except HTTPException:
            raise
        except Exception as e:
            raise HTTPException(status_code=500, detail=str(e))

    @router.get("/home")
    async def get_home_directory():
        """Get user home directory path."""
        return {"path": str(Path.home())}

    @router.post("/open")
    async def open_directory(path: str = Query(..., description="Directory path to open")):
        """Open directory in system file explorer."""
        try:
            expanded_path = Path(os.path.expanduser(path)).resolve()

            if not expanded_path.exists():
                raise HTTPException(status_code=404, detail="Path not found")

            # Open directory based on OS
            if sys.platform == "darwin":  # macOS
                subprocess.Popen(["open", str(expanded_path)])
            elif sys.platform == "win32":  # Windows
                subprocess.Popen(["explorer", str(expanded_path)])
            else:  # Linux
                subprocess.Popen(["xdg-open", str(expanded_path)])

            return {"status": "ok", "path": str(expanded_path)}
        except HTTPException:
            raise
        except Exception as e:
            raise HTTPException(status_code=500, detail=str(e))

    return router
