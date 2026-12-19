# 领域文档

本仓库采用单一领域上下文。

## 领域规则与验证入口

- **工作库**是保存整理记录的 SQLite 数据库，按 `gid` 关联源漫画目录和目标 CBZ。导入时先备份原库，从备份恢复到新文件，核对路径对应关系后只升级副本。见 [工作库测试](../../internal/library/setup_test.go) 和 [导入与恢复验收](../../acceptance/workflow_test.go)。
- **下载源**是 EhViewer 的只读目录，文件夹开头的数字转换为 `ehv:<数字>`。有导出库时读取其中的元数据，缺少导出库时仍可从文件夹名建档。见 `internal/library/scan_test.go` 和 `internal/library/protection_test.go`。
- **分组和系列**决定目标目录。未分组或 `_unknown` 的漫画不能打包。系列目录以现有成员为准，空系列使用保存的目录。跨目录系列可保留，不参与自动匹配。同目录有多个候选时必须选择具体系列或改名新建。普通章节、章节范围和特典（SP）分别处理，改章不改变排序。见 `internal/library/series_test.go` 和 `internal/cbz/book_test.go`。
- **状态**包括待整理（`pending`）、已整理（`organized`）、已入库（`packed`）和有错误（`error`）。待重打使用 `organized` 并保留旧路径。仅打包成功或扫描核验通过能授予已入库状态。见 `internal/library/edit_test.go` 和 `internal/library/scan_test.go`。
- **书库**中每部漫画对应一份 CBZ，根目录内含一份 `ComicInfo.xml`。路径冲突时尝试带 GID 的文件名。即使文件暂缺，数据库记录也占用原路径。重打失败应保留旧件供重试。扫描时，源已消失但旧 CBZ 仍在的作品继续保留。见 `internal/library/pack_test.go`、`internal/library/pack_rebuild_test.go` 和 `acceptance/workflow_test.go`。

## 术语与决策

任务标题、方案、假设和测试名称沿用本文和[使用说明](../../README.md)中的用词。遇到未收录的概念，先核对项目已有表达，再将确有必要补充的术语留给 `/domain-modeling`。

若建议与现行规则或架构决策冲突，注明对应的[项目约定](../../AGENTS.md)、领域规则或决策编号，说明冲突点和重新讨论的理由。
