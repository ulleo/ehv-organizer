"""EHV Organizer — 漫画整理系统."""

from __future__ import annotations

import argparse
import os
from pathlib import Path
import sys


def main() -> None:
    """CLI entry point: start the uvicorn server."""
    parser = argparse.ArgumentParser(description="EHV 漫画整理系统")
    parser.add_argument("--host", default="127.0.0.1", help="绑定地址 (default: 127.0.0.1)")
    parser.add_argument("--port", type=int, default=8000, help="端口 (default: 8000)")
    parser.add_argument("--config", default=None, help="config.yaml 路径")
    parser.add_argument("--reload", action="store_true", help="开发模式自动重载")
    args = parser.parse_args()

    try:
        import uvicorn
    except ImportError:
        print("错误: uvicorn 未安装。请运行 'uv sync' 安装依赖。", file=sys.stderr)
        sys.exit(1)

    # Uvicorn reload spawns a fresh process: pass the selected path through
    # the inherited environment, not a parent-only closure or global.
    if args.config is not None:
        os.environ["EHV_ORGANIZER_CONFIG"] = str(Path(args.config).expanduser().resolve())
    else:
        os.environ.pop("EHV_ORGANIZER_CONFIG", None)

    uvicorn.run(
        "ehv_organizer.app:create_cli_app",
        factory=True,
        host=args.host,
        port=args.port,
        reload=args.reload,
    )
