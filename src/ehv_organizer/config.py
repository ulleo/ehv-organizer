"""Configuration management - loads and saves config.yaml."""

from __future__ import annotations

import os
from pathlib import Path
from typing import Any

import yaml

_DEFAULT_CONFIG_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "config.yaml"

_DEFAULT_CONFIG: dict[str, Any] = {
    "paths": {
        "ehviewer_download": "",
        "kavita_library": "",
        "ehviewer_database": "",
        "database": "~/Project/ehv-organizer/data/organizer.db",
    },
    "exhentai": {
        "cookie": "",
        "proxy": "",
        "delay": 1.5,
    },
    "ai": {
        "model": "",
        "api_base": "",
        "api_key": "",
    },
}


def _resolve(path: Path) -> Path:
    """Expand user home (~) and resolve to absolute."""
    return Path(os.path.expanduser(str(path))).resolve()


class Config:
    """Application configuration backed by a YAML file."""

    def __init__(self, path: Path | str | None = None) -> None:
        self._path = Path(path) if path else _DEFAULT_CONFIG_PATH
        self._data: dict[str, Any] = {}
        self.load()
        # First start: materialize the config file so it can be edited
        # in place (config lives under data/, outside version control)
        if not self._path.exists():
            self.save()

    # ── persistence ──────────────────────────────────────────────

    def load(self) -> None:
        """Load config from YAML file, creating defaults if missing."""
        if self._path.exists():
            with open(self._path, "r", encoding="utf-8") as f:
                self._data = yaml.safe_load(f) or {}
        else:
            self._data = {}
        # merge defaults for missing keys
        self._data = _deep_merge(_DEFAULT_CONFIG, self._data)

    def save(self) -> None:
        """Persist current config to YAML file."""
        self._path.parent.mkdir(parents=True, exist_ok=True)
        with open(self._path, "w", encoding="utf-8") as f:
            yaml.dump(self._data, f, allow_unicode=True, default_flow_style=False)

    # ── accessors ────────────────────────────────────────────────

    def get(self, dotpath: str, default: Any = None) -> Any:
        """Get a value by dot-separated path, e.g. 'paths.ehviewer_download'."""
        keys = dotpath.split(".")
        node = self._data
        for k in keys:
            if isinstance(node, dict) and k in node:
                node = node[k]
            else:
                return default
        return node

    def set(self, dotpath: str, value: Any) -> None:
        """Set a value by dot-separated path."""
        keys = dotpath.split(".")
        node = self._data
        for k in keys[:-1]:
            if k not in node or not isinstance(node[k], dict):
                node[k] = {}
            node = node[k]
        node[keys[-1]] = value

    def to_dict(self) -> dict[str, Any]:
        """Return a copy of the full config data."""
        import copy
        return copy.deepcopy(self._data)

    # ── resolved paths ───────────────────────────────────────────

    @property
    def ehviewer_download_path(self) -> Path:
        # EhViewer's download output folder (ehv: gids). Falls back to the
        # pre-rename key so old configs keep working.
        value = (
            self.get("paths.ehviewer_download")
            or self.get("paths.new_download")
            or "~/Downloads/ehv/new-download/download"
        )
        return _resolve(Path(value))

    @property
    def kavita_library_path(self) -> Path:
        return _resolve(Path(self.get("paths.kavita_library", "~/Downloads/ehv/kavita_library")))

    @property
    def database_path(self) -> Path:
        return _resolve(Path(self.get("paths.database", "~/Project/ehv-organizer/data/organizer.db")))

    @property
    def ehviewer_database_path(self) -> Path:
        return _resolve(Path(self.get("paths.ehviewer_database", "")))

    @property
    def translations_path(self) -> Path:
        return _resolve(Path(self.get("paths.translations", "~/Downloads/ehv/tag_translations.json")))

    @property
    def exhentai_cookie(self) -> str:
        """Get exhentai cookie string directly from config."""
        return self.get("exhentai.cookie", "")

    @property
    def exhentai_proxy(self) -> str:
        return self.get("exhentai.proxy", "http://127.0.0.1:7890")

    @property
    def exhentai_delay(self) -> float:
        return float(self.get("exhentai.delay", 1.5))

    @property
    def ai_model(self) -> str:
        return self.get("ai.model", "gpt-3.5-turbo")

    @property
    def ai_api_base(self) -> str:
        return self.get("ai.api_base", "https://api.openai.com/v1")

    @property
    def ai_api_key(self) -> str:
        return self.get("ai.api_key", "")


def _deep_merge(base: dict, override: dict) -> dict:
    """Recursively merge *override* into a copy of *base*."""
    merged = base.copy()
    for key, val in override.items():
        if key in merged and isinstance(merged[key], dict) and isinstance(val, dict):
            merged[key] = _deep_merge(merged[key], val)
        else:
            merged[key] = val
    return merged
