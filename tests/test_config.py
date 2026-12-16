"""Unit tests for the config system."""

from __future__ import annotations

from pathlib import Path

import pytest

from ehv_organizer.config import Config


class TestConfigLoad:
    """Config loading and default merging."""

    def test_load_creates_defaults_when_file_missing(self, tmp_path: Path):
        cfg = Config(tmp_path / "nonexistent.yaml")
        assert cfg.get("paths.ehviewer_download") is not None
        assert cfg.get("paths.kavita_library") is not None

    def test_load_reads_existing_yaml(self, tmp_config_path: Path):
        tmp_config_path.write_text(
            "paths:\n  ehviewer_download: '/custom/path'\n", encoding="utf-8"
        )
        cfg = Config(tmp_config_path)
        assert cfg.get("paths.ehviewer_download") == "/custom/path"
        # defaults still merged for missing keys
        assert cfg.get("paths.kavita_library") is not None

    def test_deep_merge_preserves_nested_defaults(self, tmp_config_path: Path):
        tmp_config_path.write_text(
            "paths:\n  ehviewer_download: '/a'\n", encoding="utf-8"
        )
        cfg = Config(tmp_config_path)
        assert cfg.get("paths.ehviewer_download") == "/a"
        assert cfg.get("paths.database") is not None


class TestConfigAccessors:
    """Get / set operations."""

    def test_get_returns_default_for_missing_key(self, config: Config):
        assert config.get("nonexistent.key", "fallback") == "fallback"

    def test_set_and_get_roundtrip(self, config: Config):
        config.set("paths.ehviewer_download", "/new/value")
        assert config.get("paths.ehviewer_download") == "/new/value"

    def test_set_creates_nested_path(self, config: Config):
        config.set("ai.model", "gpt-4")
        assert config.get("ai.model") == "gpt-4"

    def test_to_dict_returns_copy(self, config: Config):
        d = config.to_dict()
        d["paths"]["ehviewer_download"] = "mutated"
        assert config.get("paths.ehviewer_download") != "mutated"


class TestConfigPersistence:
    """Save / reload."""

    def test_save_and_reload(self, config: Config):
        config.set("paths.ehviewer_download", "/saved/path")
        config.save()
        reloaded = Config(config._path)
        assert reloaded.get("paths.ehviewer_download") == "/saved/path"


class TestConfigPaths:
    """Resolved path properties."""

    def test_database_path_is_absolute(self, config: Config):
        assert config.database_path.is_absolute()

    def test_ehviewer_download_path_is_absolute(self, config: Config):
        assert config.ehviewer_download_path.is_absolute()
