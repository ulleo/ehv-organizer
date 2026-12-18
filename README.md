# EHV Organizer

在浏览器中整理 EhViewer 下载的漫画，编辑标签和系列信息，将作品打包为 CBZ 写入 Kavita 书库。下载目录只读，请保留原文件，并把书库设在下载目录之外。
macOS 和 Windows 也可使用独立桌面版，先只读查看，再导入工作副本。参见[桌面版构建、切换与回退](desktop/README.md)。


## 首次安装

准备 Python 3.11、uv 和 Node.js 22（含 npm）。以下命令都在仓库根目录执行。

```sh
npm ci && npm run build
uv sync --frozen
```

本地使用 `--frozen` 直接安装 `uv.lock` 中的版本，避免因本机镜像设置而改写仓库锁文件。持续集成使用 `--locked` 检查依赖声明。

如果直连 PyPI 超时且本机已配置可用的 uv 镜像，可以通过镜像安装相同版本，按锁文件校验包的哈希。

```sh
test -d .venv || uv venv
uv export --frozen --no-emit-project | uv pip install --require-hashes -r -
uv sync --frozen
```

后端和部分测试启动时会加载 `src/ehv_organizer/static/`。该目录由构建生成，未纳入版本控制。修改前端后，重新执行 `npm run build` 即可更新后端提供的页面。

## 配置与启动

首次使用时复制配置示例。已有配置会保留。

```sh
mkdir -p data
cp -n config.example.yaml data/config.yaml
```

编辑 `data/config.yaml` 中的 `paths`，按本机情况设置路径。

| 配置项 | 用途 |
| --- | --- |
| `ehviewer_download` | 只读的 EhViewer 下载目录 |
| `kavita_library` | 可写且支持硬链接的 CBZ 输出目录 |
| `database` | 整理系统自己的 SQLite 文件，可设为 `data/organizer.db` |
| `ehviewer_database` | EhViewer 导出的数据库，没有时填 `""`，扫描时按文件名建档 |

程序使用硬链接发布 CBZ，以免覆盖打包期间出现的同名作品。书库所在卷不支持硬链接时，打包会停止并提示错误。

不要让两个数据库指向同一文件。请勿提交本地配置、Cookie 或密钥。

```sh
uv run --frozen ehv-organizer
```

打开 [本地页面](http://127.0.0.1:8000)。开发前端时可在另一终端执行 `npm run dev`，访问 [Vite 开发页面](http://127.0.0.1:3000)。Vite 将 `/api` 请求转发到后端。

也可用 `./test-run.sh start` 一起构建并启动两个服务，用 `./test-run.sh stop` 停止。**脚本沿用本地配置、数据库和书库**，试用时请先配置独立的测试路径。不同工作副本共享脚本在 `/tmp` 中的进程记录，请勿混用。

## 验证

完成安装和前端构建后，运行两组测试，无需手动启动服务。

```sh
uv run --frozen pytest -q
node --test tests/frontend/*.mjs
```

## 许可证

EHV Organizer 的项目代码采用 [GNU 通用公共许可证第 3 版](LICENSE)，仅限第 3 版（`GPL-3.0-only`）。
