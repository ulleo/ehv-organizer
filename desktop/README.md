# EHV Organizer 桌面版

## 选择整理库

- **只读打开** 适合查看旧版 `paths.database` 对应的 SQLite 整理库。关闭其他使用该库的程序后再选择文件。此操作不会升级、扫描或覆盖上次工作库的设置。
- **新建工作库** 时，选择现有目录下未占用的新文件名。可以先选现有目录，再编辑建议的 `workspace.db` 文件名。在设置中指定下载源、可选的 EhViewer 导出库、书库和标签翻译文件。下载源与导出库只读，书库留空表示尚未设置。
- **从旧库导入** 时，先停止旧版写入，备份同一时点的配置和完整书库。可直接选旧版整理库，或选择旧 YAML 回填路径。相对路径按应用工作目录解析，`~` 表示用户目录。试用时请核对绝对路径，将书库改为隔离的完整副本。导入只复制整理数据库，不复制 CBZ。
- 为副本选一个新文件名，如 `work.db`。程序先保留 `work.db.backup`，从备份恢复并校验，随后在副本上升级。扩展名 `.backup` 保留给只读备份。整理库如有多个硬链接，程序无法确认其他文件名对应的 SQLite 日志，需改用独立且已合并日志的副本。失败时保留原库及已生成的备份，请检查错误后换一个未占用的文件名重试。
- **打开工作库** 只接受桌面版创建或导入的副本。应用重启会打开上次保存的工作库。设置文件在 macOS 的 `~/Library/Application Support/EHV Organizer/desktop.yaml` 或 Windows 的 `%AppData%\EHV Organizer\desktop.yaml`。旧版网络配置随导入保存在本机，可能含 Cookie，请勿分享该文件。桌面设置同时保存已知的下载源及历史源目录路径，切换库后仍会阻止写入这些目录。

## 构建

准备 Node.js 22、npm 和 Go 1.26 以上版本。macOS 需要 Xcode 命令行工具，Windows 运行时需要 WebView2。先在仓库根目录执行以下命令。

```sh
npm ci
npm run test:desktop
npm run build:desktop
cd desktop
go test ./...
```

在 `desktop/` 中按平台构建并启动独立窗口。

| 平台 | 构建 | 启动 |
| --- | --- | --- |
| macOS | `go build -tags production -o build/EHV-Organizer .` | `./build/EHV-Organizer` |
| Windows（PowerShell） | `go build -tags production -ldflags="-H windowsgui" -o build/EHV-Organizer.exe .` | `.\build\EHV-Organizer.exe` |

桌面版把 `desktop/frontend/dist/` 嵌入可执行文件，无需启动 Python 服务或浏览器。修改 Vue 后先从根目录再次执行 `npm run build:desktop`，再构建 Go 程序。原网页版继续使用 `npm run build`，输出到 `src/ehv_organizer/static/`。
