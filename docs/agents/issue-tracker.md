# GitHub Issues

新任务和规格发布到 `ulleo/ehv-organizer` 的 GitHub Issues，统一使用 `gh`。
仓库公开，发布前移除凭据和本地数据。保留 `.scratch/` 中的历史任务，按路径查阅。

## 任务操作

- 每次会话首次创建任务前，用 `gh repo view --json nameWithOwner` 核对目标。若与上述仓库不符，先向用户确认。
- 发布用 `gh issue create --title "标题" --body-file -`，多行正文通过 heredoc 传入。
- 读取用 `gh issue view <编号> --json number,title,body,labels,comments`。
- 检索用 `gh issue list --state open`，按需添加 `--label` 或调整 `--state`。
- 子任务用 `gh issue create --parent <父编号>`，已有任务用 `gh issue edit <父编号> --add-sub-issue <子编号>`。
- 依赖用 `gh issue edit <任务编号> --add-blocked-by <阻塞项编号>`。通过 `gh issue view <编号> --json blockedBy` 检查，所有阻塞项关闭后才能开始。
- 若原生关联不可用，在子任务正文顶部记录 `Part of #<父编号>` 和 `Blocked by: #<编号>`。
- 评论用 `gh issue comment <编号> --body "说明"`。关闭前先发表评论说明原因，再执行 `gh issue close <编号>`。
- 标签用 `gh issue edit <编号> --add-label <标签>` 或 `--remove-label <标签>`。

## PR 分诊

**PRs as a request surface: no.**

外部 PR 不进入需求分诊队列。遇到不明确的编号，先用 `gh pr view` 判断是否为 PR。

## Wayfinder

用带 `wayfinder:map` 标签的任务记录笔记、决策和待解问题。子任务按类型标记
`wayfinder:research`、`wayfinder:prototype`、`wayfinder:grilling` 或 `wayfinder:task`。
按地图顺序选择首个未关闭、无人认领且无开放阻塞项的子任务。若无法使用子任务，按地图正文的任务清单查找。
先用 `gh issue edit <编号> --add-assignee @me` 认领。解决后评论并关闭，在地图的 `## Decisions so far` 下补充结论和链接。
