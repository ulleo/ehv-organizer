# AGENTS.md

项目用于在本地整理 EhViewer 下载的漫画，编辑元数据、标签和系列，向 Kavita 书库写入 CBZ。界面和项目文档以中文为主。AI 对话和分类建议暂缓。

## 安装与验证

从仓库根目录执行。首次配置参见 [README.md](README.md)，依赖 Python 3.11+、uv、Node.js 和 npm。

```sh
npm ci
npm run build
uv sync --frozen
uv run --frozen pytest -q
node --test tests/frontend/*.mjs
```

- 启动前先构建前端，后端会直接挂载生成的 `src/ehv_organizer/static/`。
- `uv run --frozen ehv-organizer` 启动本地服务。开发前端可另开终端执行 `npm run dev`。
- 通过 `uv add` 或 `uv add --dev` 管理 Python 依赖。只在根目录管理 npm 依赖，保持两个锁文件与各自的依赖声明一致。
- 配置模板为 `config.example.yaml`。测试使用临时配置、下载目录、SQLite 数据库和 CBZ 书库。请勿提交 `data/`、本地配置、凭据或构建产物。

## 代码入口

代码位于 `src/ehv_organizer/`。

- `app.py` 组装 FastAPI 应用，`routers/` 提供漫画、目录树、标签和系列接口。SQLAlchemy 模型见 `models.py`。
- `scanner.py` 与 `ehviewer_source.py` 读取只读下载目录及可选的 EhViewer 导出库。标签翻译同步见 `tag_sync.py`。
- `organizer.py` 处理分组，`series_detector.py` 识别系列，`packer.py` 生成 CBZ 和 ComicInfo。
- `scan_task.py` 管理单进程后台任务。进度快照和 SSE 终态使用相同的 `result` 数据。
- `frontend/index.html` 和 `frontend/src/app.js` 是 Alpine.js 界面，使用 Tailwind CSS、SortableJS 和 Vite。

### 常用接口

| 路径 | 方法 | 用途 |
|---|---|---|
| `/api/manga` | GET | 漫画列表 |
| `/api/manga/{gid}` | GET/PUT | 查看和更新详情 |
| `/api/scan` | POST | 后台扫描下载目录 |
| `/api/series` | GET/POST | 列出或创建系列 |
| `/api/tree` | GET | 查看目录树 |
| `/api/manga/{gid}/pack` | POST | 同步打包单本 |
| `/api/manga/batch-pack` | POST | 后台打包多本 |
| `/api/pack` | POST | 后台打包全库 |
| `/api/scan/progress` | GET | 当前任务快照 |
| `/api/progress/stream` | GET | 当前任务的 SSE 进度和结果 |

## 入库约束

- 升级前先备份数据库并验证可恢复，只在副本上迁移。按 `gid` 逐条核对迁移前后的 `source_path` 与 `packed_path`，保留源漫画与目标 CBZ 的对应关系。测试只用隔离的临时目录，严禁写入真实数据。
- 所有源漫画目录及其内容永久只读，严禁新建、改名、修改或删除。写入或清理前解析路径别名和符号链接，拒绝与任一源目录相同或互相包含的目标目录。
- 打包只读取源目录顶层非隐藏文件，按自然顺序写入 CBZ。根级 `ComicInfo.xml` 忽略大小写，由系统生成且仅有一份。
- 已入库须与当前路径和元数据一致。破坏一致性的编辑通过 `packer.mark_stale` 回退到已整理，保留原 `packed_path`，等待用户重打。
- 现阶段可按需重新生成目标 CBZ，禁止覆盖其他作品。源目录缺失时可从旧 CBZ 重建，须保留唯一存本。新 CBZ 写入且数据库提交成功后才能清理旧件。
- 普通章节与范围均按字符串存储在 `manga_series.chapter`，例如 `1`、`2-3`。相关规则与验证入口见 [领域文档](docs/agents/domain.md)。

## Agent skills

### Issue tracker

新任务和规格使用 `ulleo/ehv-organizer` 的 GitHub Issues。详见 `docs/agents/issue-tracker.md`。

### Triage labels

使用五个默认分诊标签。详见 `docs/agents/triage-labels.md`。

### Domain docs

项目采用单一领域上下文。常用术语、现行规则与历史决策入口见 `docs/agents/domain.md`。
