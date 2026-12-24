---
name: cr-plan-proceed
description: 直接执行既定计划：串行派发每个阶段到独立 sub agent、提交到当前分支，全部完成后推送远程；执行前做配置面准入检查。
trigger: slash
---

依次串行执行所有阶段（或批次），每个阶段（或批次）在单独的 sub agent 里执行，提交到当前分支，所有阶段（或批次）完成后推送到远程 git 仓库。

编排细节按 `.opencode/workflows/cr-execute-plan/workflow.md` 执行；与 `/cr-plan-execute` 的区别是**跳过阶段清单确认**（等同 `--yes`），适合计划刚在对话中讨论/生成完、直接落地的场景。

## 用法

```
/cr-plan-proceed <计划文件或目录>          # 直接执行未完成阶段，不确认阶段清单
/cr-plan-proceed <计划文件或目录> --dry-run  # 只解析并打印阶段清单，不派发
```

- 计划路径：优先取 `$1`；否则若刚在对话中产出计划且已落盘，直接使用该路径；都没有时用 `question` 询问（不要猜）。
- 开始前先读 `.opencode/workflows/cr-execute-plan/workflow.md` 全文，再按它执行。

## 执行前检查（配置面准入，强制）

每个阶段派发前，必须先拦截检查计划是否写清「配置面增量」：

- 新增系统配置项 / 环境变量的**名称、类型、默认值、修改场景、不配的后果、与现有项的关系、生命周期**；无增量时必须显式写「本次不新增配置项 / 环境变量」。
- **兼容 / 回退开关、产品行为 / 商业策略**不得做成环境变量或配置开关（应走 `*Policy` 常量或「归一 + WARN」）；能用协议 / 环境 / 数据自动推导的不要做成开关。
- 新增 `config.json` 字段必须以 `transports/config.schema.json` 为唯一事实来源：**先 schema → handlers → docs**；涉及 UI 时同步 `ui/lib/constants/config.ts` 等（见 `AGENTS.md` ›「Adding a New Provider — Full Checklist」相关条目）。
- 计划缺少「配置面增量」这一节、或出现被禁止的开关类型，**停止执行并指出缺项**，不要自行补一个变量继续。

## 其他要求

1. **兼容性变更**：如果涉及到兼容性变更需要使用 `question` 工具与用户讨论如何处理兼容性，用户有时并不想为了兼容历史版本付出昂贵的复杂性代价。
2. **增加配置字段**：如果涉及到增加配置字段，需要参考 `AGENTS.md` 中定义的相关原则进行判定，拿不准时使用 `question` 工具与用户讨论。
3. **实例与验证**：若计划要求启动实例验证，走 hooks 协议（`pg-invoke-hook.py`，`--caller pg-agent --session <iso-date-keyword>`，禁止直接 `bash .pg/hooks/*.sh`）；改完代码必须 `restart`/`stop+start` 后 `health_check`，不得跳过。
4. **提交规范**：中文 commit message；UI 改动提交前 `cd ui && npm run format`；每阶段独立提交并回写计划完成标记；全部成功才 `git push origin <当前分支>`，失败即停不推送。
