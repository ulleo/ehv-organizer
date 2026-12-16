"""Background scan task with progress tracking."""

from __future__ import annotations

import threading
import time
from collections import deque
from collections.abc import Callable
from copy import deepcopy
from dataclasses import dataclass, field
from enum import Enum
from typing import Any
from uuid import uuid4


class TaskStatus(str, Enum):
    """Status of a background task."""
    IDLE = "idle"
    RUNNING = "running"
    COMPLETED = "completed"
    FAILED = "failed"


@dataclass
class ScanProgress:
    """Progress of a scan task."""
    task_id: str | None = None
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
            "task_id": self.task_id,
            "status": self.status.value,
            "current": self.current,
            "total": self.total,
            "phase": self.phase,
            "message": self.message,
            "errors": self.errors,
            "result": self.result,
        }

    def fail(self, message: str) -> None:
        self.status = TaskStatus.FAILED
        self.message = message
        self.completed_at = time.time()


class TaskStartError(RuntimeError):
    """A task was allocated but its worker could not start."""

    def __init__(self, task_id: str, message: str) -> None:
        super().__init__(message)
        self.task_id = task_id


class ScanTaskManager:
    """Manages background scan tasks with progress tracking."""

    def __init__(self) -> None:
        self._progress = ScanProgress()
        self._recent: deque[ScanProgress] = deque(maxlen=16)
        self._lock = threading.Lock()
        self._thread: threading.Thread | None = None

    @property
    def progress(self) -> ScanProgress:
        """Get current progress (thread-safe)."""
        with self._lock:
            return deepcopy(self._progress)

    def watch(self, task_id: str | None = None) -> Callable[[], ScanProgress]:
        """Bind a reader to one task, even if newer tasks evict it from history."""
        with self._lock:
            task = self._progress
            if task_id is not None and task_id != task.task_id:
                task = next((p for p in self._recent if p.task_id == task_id), None)
                if task is None:
                    raise KeyError(task_id)

        def read() -> ScanProgress:
            with self._lock:
                return deepcopy(task)

        return read

    def update(self, **kwargs: Any) -> None:
        """Update progress (thread-safe)."""
        with self._lock:
            for key, value in kwargs.items():
                if hasattr(self._progress, key):
                    setattr(self._progress, key, value)

    def start(self, target: Any, *args: Any, phase: str = "", **kwargs: Any) -> str | None:
        """Return the new task ID, or None if another task is running."""
        with self._lock:
            if self._progress.status == TaskStatus.RUNNING:
                return None

            if self._progress.task_id is not None:
                self._recent.append(self._progress)
            task_id = uuid4().hex
            self._progress = ScanProgress(
                task_id=task_id,
                status=TaskStatus.RUNNING,
                phase=phase,
                started_at=time.time(),
            )
            try:
                self._thread = threading.Thread(
                    target=self._run_wrapper,
                    args=(self._progress, target, *args),
                    kwargs=kwargs,
                    daemon=True,
                )
                self._thread.start()
            except Exception as exc:
                self._thread = None
                self._progress.fail(f"后台线程启动失败：{exc}")
                raise TaskStartError(task_id, self._progress.message) from exc
            return task_id

    def _run_wrapper(self, task: ScanProgress, target: Any, *args: Any, **kwargs: Any) -> None:
        """Wrapper to catch exceptions and update status."""
        try:
            target(*args, **kwargs)
        except Exception as e:
            # A previous worker can still be closing its session after complete().
            with self._lock:
                if task.status == TaskStatus.RUNNING:
                    task.fail(f"Task failed: {e}")

    def complete(self, result: dict[str, Any] | None = None) -> None:
        """Mark task as completed."""
        self.update(
            status=TaskStatus.COMPLETED,
            completed_at=time.time(),
            result=result or {},
        )

    def fail(self, message: str) -> None:
        """Mark task as failed."""
        with self._lock:
            self._progress.fail(message)

    def is_running(self) -> bool:
        """Check if task is currently running."""
        with self._lock:
            return self._progress.status == TaskStatus.RUNNING


# Global instance
scan_task_manager = ScanTaskManager()


def start_task_response(
    target: Callable[[], None], *, phase: str, message: str,
    busy_message: str = "Another task is in progress", **extra: Any,
) -> dict[str, Any]:
    """Share the startup contract across all background task endpoints."""
    try:
        task_id = scan_task_manager.start(target, phase=phase)
    except TaskStartError as exc:
        return {"status": "error", "message": str(exc), "task_id": exc.task_id}
    if not task_id:
        return {"status": "error", "message": busy_message}
    return {"status": "started", "message": message, "task_id": task_id, **extra}
