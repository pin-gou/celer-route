---
name: cr-plan-execute
description: 读取指定目录/文件中的计划，串行执行其中「未完成」的阶段；每个阶段交给独立 sub agent 实现并提交（直接在当前分支），全部完成后统一推送；任一阶段失败即停且不推送。
trigger: slash
---

按 `.opencode/workflows/cr-execute-plan/workflow.md` 执行计划编排。

## 用法

```
/cr-plan-execute <计划文件或目录>          # 文件：解析该文件；目录：读取全部 *.md，只执行未完成的阶段
/cr-plan-execute <路径> --dry-run          # 只解析并打印阶段清单与完成度，不派发
/cr-plan-execute <路径> --yes              # 跳过「阶段清单确认」，直接开始派发
```

路径为必填；缺参时用 `question` 工具问，不要让用户记参数形态。

## 0. 参数采集（缺参时才问，不要猜）

| 参数 | 必填 | 缺失时的提问 |
|---|---|---|
| 计划路径 | 是 | header `计划位置`；question `要执行哪个计划？`；options：`.pg/changes/<change>/plan.md`（若存在则作为推荐项）/ `temp/roadmap.md`（若存在）/ `输入文件或目录路径`（自定义回答）。用户自定义回答里的路径必须存在，否则原样复述并重新提问 |
| `--dry-run` | 否 | 不主动问；用户没提就默认真实执行 |
| `--yes` | 否 | 不主动问；首次执行前默认要确认一次阶段清单 |

参数齐了**直接进入 workflow**，不要反复确认。

## 执行要求

1. **先读全文**：`.opencode/workflows/cr-execute-plan/workflow.md`，重点 §0 前置校验、§1 阶段解析与完成度判定、§2 串行派发契约、§3 收尾推送、§4 失败处理、§5 硬性约束。
2. **§0 前置校验不通过就停**：先解析 `WORKSPACE_ROOT="${CR_WORKSPACE_ROOT:-$(git rev-parse --show-toplevel)}"` 并 `cd` 过去（**不要硬编码仓库路径**）；`git status --porcelain` 必须为空，**不要**自动 stash / reset / clean。
3. **§1 解析**：文件模式解析该文件；目录模式读取全部 `*.md`（按文件名排序）合并解析。按完成度启发式筛出「未完成」条目，产出 `temp/execute-plan-<date>/phases.tsv`。`--dry-run` 到此为止。
4. **配置面准入检查**（§1.6，派发前必做）：确认计划包含「配置面增量」一节；缺节或出现被禁止的开关类型 → 停止执行并指出缺项（详见 workflow §1.6），不要自行补一个配置/变量继续。
5. **确认队列**（非 `--yes` 时）：用 `question` 把阶段清单（序号 / 标题 / 来源）给用户确认一次，确认后进入派发。
6. **§2 串行派发**：每个阶段一个 sub agent，使用 `subagent` 工具派发，**等前一个返回完成后再派下一个，禁止并行**（共享工作区，并行必冲突；若工具支持 `background=false` 则显式前台执行）。prompt 只给最小上下文，要求 worker 先 `cd` 到 `WORKSPACE_ROOT`、只实现本阶段、按 SSOT 跑验证、在当前分支提交并回写完成标记、返回 `RESULT` 块。
7. **§3 收尾**：全部阶段 `status=ok` 后，确认工作区干净（都已提交）→ `git push --dry-run` 校验凭据 → `git push origin <当前分支>` → 产出 `temp/execute-plan-<date>/report.md`。
8. **§4 失败处理**：任一阶段 `failed` → 立即停止、不派发后续、**不 push**；报告已完成阶段的 commit 与失败原因，工作区保留现场。

## 硬性约束

- **直接在当前分支**逐阶段提交与推送（用户选择），不切新分支、不 merge。
- **每阶段独立提交**（默认 1 个 commit，计划要求拆分如 DDL / 迁移可多个），并回写计划完成标记，使重复运行可幂等跳过。
- **全部阶段成功后才 push**；失败即停，不推送；禁止 `--force-push`、`--no-verify`。
- **串行、不并行**；worker 不得 push / merge / 改动其它阶段。
- **提交规范**：中文 commit message（`<type>: <描述>`）；UI 改动提交前 `cd ui && npm run format`；`core/` 可观测变更需带 provider-harness 用例（计划豁免须显式写明）。

## 产物

```
temp/execute-plan-<date>/       # gitignored，不污染工作区
├── phases.tsv                  # 阶段清单与完成度
└── report.md                   # 每阶段结论、commit、推送结果
```
