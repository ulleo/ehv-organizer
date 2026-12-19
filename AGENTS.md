# AGENTS.md

项目用于在本地整理 EhViewer 下载的漫画，编辑元数据、标签和系列，向 Kavita 书库写入 CBZ。界面和项目文档以中文为主。AI 对话和分类建议暂缓。

## 安装与验证

从仓库根目录执行，依赖 Go 1.26+、Node.js 22 和 npm。平台要求、工作库设置和启动验收见 [README.md](README.md)。

```sh
npm ci
npm run build
npm test
go test ./...
go vet ./...
```

- Go 在编译时嵌入 `frontend/dist/`，首次编译或修改前端后先执行 `npm run build`。在目标平台运行 `npm run package`，产物写入 `build/`。
- 在根目录管理 Go 和 npm 依赖，同步维护 `go.mod`、`go.sum`、`package.json` 和 `package-lock.json`。请勿提交 `data/`、本地配置、凭据或构建产物。

## 代码入口

- `main.go` 注册 Wails 服务和任务事件。服务包路径与 `frontend/src/bridge.ts` 的绑定名称必须一致。Vue 入口是 `frontend/src/App.vue`。
- `internal/library/` 负责工作库、扫描、编辑、分组、标签、系列和打包流程。`internal/cbz/` 生成目标路径和 ComicInfo，核验已有包。`internal/safepath/` 保护路径边界。
- `internal/tasks/` 管理后台任务，`frontend/src/tasks.ts` 接收事件和快照。
- [工作库验收测试](acceptance/workflow_test.go)使用隔离的合成数据验证导入、整理、打包与备份恢复。设置 `EHV_TEST_LAUNCH=1` 后还会验证应用启动和重开。

## 入库约束

- 数据库升级前先备份并验证可恢复，只在副本上升级。按 `gid` 逐条核对升级前后的 `source_path` 与 `packed_path`，保留源漫画与目标 CBZ 的对应关系。测试只用隔离的临时目录，严禁写入真实数据。
- 所有源漫画目录及其内容永久只读，严禁新建、改名、修改或删除。写入或清理前解析路径别名和符号链接，拒绝与任一源目录相同或互相包含的目标目录。
- 打包只读取源目录顶层非隐藏文件，按自然顺序写入 CBZ。根级 `ComicInfo.xml` 忽略大小写，由系统生成且仅有一份。
- 已入库须与当前路径和元数据一致。破坏一致性的编辑通过 `library.MarkStale` 回退到已整理，保留原 `packed_path`，等待用户重打。
- 现阶段可按需重新生成目标 CBZ，禁止覆盖其他作品。源目录缺失时可从旧 CBZ 重建，须保留唯一存本。新 CBZ 写入且数据库提交成功后才能清理旧件。
- 普通章节与范围均按字符串存储在 `manga_series.chapter`，例如 `1`、`2-3`。相关规则与验证入口见 [领域文档](docs/agents/domain.md)。

## Agent skills

### Issue tracker

新任务和规格使用 `ulleo/ehv-organizer` 的 GitHub Issues。详见 `docs/agents/issue-tracker.md`。

### Triage labels

使用五个默认分诊标签。详见 `docs/agents/triage-labels.md`。

### Domain docs

项目采用单一领域上下文。常用术语、入库规则和验证入口见 [领域文档](docs/agents/domain.md)。
