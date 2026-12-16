"""Background scan task with progress tracking."""

from __future__ import annotations

import threading
import time
from dataclasses import dataclass, field
from enum import Enum
from typing import Any

from pydantic import BaseModel


class TaskStatus(str, Enum):
    """Status of a background task."""
    IDLE = "idle"
    RUNNING = "running"
    COMPLETED = "completed"
    FAILED = "failed"


@dataclass
class ScanProgress:
    """Progress of a scan task."""
    status: TaskStatus = TaskStatus.IDLE
    current: int = 0
    total: int = 0
    phase: str = ""
    message: str = ""
    errors: list[str] = field(default_factory=list)
    started_at: float = 0.0
    completed_at: float = 0.0
    result: dict[str, Any] = field(default_factory=dict)

    def payload(self) -> dict[str, Any]:
        """Public snapshot shared by the progress endpoint and SSE."""
        return {
            "status": self.status.value,
            "current": self.current,
            "total": self.total,
            "phase": self.phase,
            "message": self.message,
            "errors": self.errors,
            "result": self.result,
        }


class ScanTaskManager:
    """Manages background scan tasks with progress tracking."""

    def __init__(self) -> None:
        self._progress = ScanProgress()
        self._lock = threading.Lock()
        self._thread: threading.Thread | None = None

    @property
    def progress(self) -> ScanProgress:
        """Get current progress (thread-safe)."""
        with self._lock:
            return ScanProgress(
                status=self._progress.status,
                current=self._progress.current,
                total=self._progress.total,
                phase=self._progress.phase,
                message=self._progress.message,
                errors=self._progress.errors.copy(),
                started_at=self._progress.started_at,
                completed_at=self._progress.completed_at,
                result=self._progress.result.copy(),
            )

    def update(self, **kwargs: Any) -> None:
        """Update progress (thread-safe)."""
        with self._lock:
            for key, value in kwargs.items():
                if hasattr(self._progress, key):
                    setattr(self._progress, key, value)

    def start(self, target: Any, *args: Any, phase: str = "", **kwargs: Any) -> bool:
        """Start a background task. Returns False if already running."""
        with self._lock:
            if self._progress.status == TaskStatus.RUNNING:
                return False

            self._progress = ScanProgress(
                status=TaskStatus.RUNNING,
                phase=phase,
                started_at=time.time(),
            )
            self._thread = threading.Thread(
                target=self._run_wrapper,
                args=(target, *args),
                kwargs=kwargs,
                daemon=True,
            )
            self._thread.start()
            return True

    def _run_wrapper(self, target: Any, *args: Any, **kwargs: Any) -> None:
        """Wrapper to catch exceptions and update status."""
        try:
            target(*args, **kwargs)
        except Exception as e:
            self.update(
                status=TaskStatus.FAILED,
                message=f"Task failed: {e}",
                completed_at=time.time(),
            )

    def complete(self, result: dict[str, Any] | None = None) -> None:
        """Mark task as completed."""
        self.update(
            status=TaskStatus.COMPLETED,
            completed_at=time.time(),
            result=result or {},
        )

    def fail(self, message: str) -> None:
        """Mark task as failed."""
        self.update(
            status=TaskStatus.FAILED,
            message=message,
            completed_at=time.time(),
        )

    def is_running(self) -> bool:
        """Check if task is currently running."""
        return self.progress.status == TaskStatus.RUNNING


# Global instance
scan_task_manager = ScanTaskManager()
