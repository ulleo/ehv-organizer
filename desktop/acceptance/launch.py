"""Verify the local production build without loading the user's preferences."""
import os
from pathlib import Path
import plistlib
import re
import subprocess
import sys
import time


def executable():
    build = Path(__file__).resolve().parents[1] / "build"
    if sys.platform == "darwin":
        app = build / "EHV Organizer.app"
        contents = app / "Contents"
        info = plistlib.loads((contents / "Info.plist").read_bytes())
        binary = contents / "MacOS" / info["CFBundleExecutable"]
        versions = subprocess.check_output(["xcrun", "vtool", "-show-build", binary], text=True)
        assert f"minos {info['LSMinimumSystemVersion']}" in versions
        subprocess.run(["codesign", "--verify", "--strict", app], check=True)
        return binary
    return build / "EHV Organizer.exe"


def close_visible_window(app, deadline):
    # The Wails single-instance window is hidden. Require a visible main
    # window owned by this exact child before asking it to close.
    import ctypes
    from ctypes.wintypes import DWORD, HWND, LPCWSTR, LPARAM, WPARAM

    user = ctypes.windll.user32
    user.FindWindowExW.argtypes = [HWND, HWND, LPCWSTR, LPCWSTR]
    user.FindWindowExW.restype = HWND
    user.GetWindowThreadProcessId.argtypes = [HWND, ctypes.POINTER(DWORD)]
    user.IsWindowVisible.argtypes = [HWND]
    user.PostMessageW.argtypes = [HWND, ctypes.c_uint, WPARAM, LPARAM]
    owner = DWORD()
    while time.monotonic() < deadline:
        window = None
        while window := user.FindWindowExW(None, window, None, "EHV Organizer"):
            user.GetWindowThreadProcessId(window, ctypes.byref(owner))
            if owner.value == app.pid and user.IsWindowVisible(window):
                assert user.PostMessageW(window, 0x0010, 0, 0)  # WM_CLOSE
                return
        assert app.poll() is None, f"等待窗口时应用退出，退出码 {app.returncode}"
        time.sleep(0.5)
    raise AssertionError("未找到 EHV Organizer 可见主窗口")


def launch_desktop(root):
    env = dict(os.environ, CFFIXED_USER_HOME=str(root), TMPDIR=str(root),
               WEBVIEW2_USER_DATA_FOLDER=str(root / "webview"))
    log = root / "stderr.log"
    with log.open("wb") as stderr, subprocess.Popen(
        [executable()], cwd=root, env=env, stderr=stderr, stdout=subprocess.DEVNULL,
    ) as app:
        try:
            deadline = time.monotonic() + 75  # WebView2 cold startup allows 60 seconds.
            time.sleep(10)
            assert app.poll() is None, f"桌面进程提前退出，退出码 {app.returncode}"
            if sys.platform == "win32":
                close_visible_window(app, deadline)
            else:
                app.terminate()  # Wails handles SIGTERM via app.Quit.
            assert app.wait(timeout=30) == 0
        except Exception:
            # Report only error categories, never paths, accounts or stack traces.
            markers = re.findall(
                rb"\[WebView2 Error\]|Environment created successfully|error starting service|panic:|fatal error:"
                rb"|WebView2 controller did not complete initialisation within [0-9.ms]+"
                rb"|error creating controller with [0-9a-f]+|failed to create WebView2 environment: HRESULT 0x[0-9a-f]+"
                rb"|The parameter is incorrect\.|Access is denied\.",
                log.read_bytes(),
            )
            print("启动诊断", markers)
            raise
        finally:
            if app.poll() is None:
                app.kill()
