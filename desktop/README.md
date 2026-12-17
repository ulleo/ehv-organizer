# EHV Organizer 桌面版

目前可只读浏览旧版整理库。关闭其他使用该库的应用，再选择旧版配置中 `paths.database` 指向的 SQLite 文件，例如 `organizer.db`。选错 EhViewer 导出库或遇到未合并的日志时会提示重新选择。浏览不会扫描下载源或写入 CBZ。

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
