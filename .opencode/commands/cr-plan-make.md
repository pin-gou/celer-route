---
name: cr-plan-make
description: 制定计划（写入指定目录，可被 /cr-plan-execute 串行执行）
trigger: slash
---

将已经讨论的方案制定为**可执行的分阶段计划**，写入到 `$1` 目录中（默认文件名为 `plan.md`；未提供 `$1` 时用 `question` 工具询问，可推荐 `.pg/changes/<change>/` 或 `temp/roadmap.md`）。计划必须能被 `/cr-plan-execute` 解析并串行执行。

需要注意如下几个问题：

1. **兼容性变更**：如果涉及协议 / API / 配置 / 存储 / provider 行为的兼容性变更，使用 `question` 工具与用户讨论是否兼容、如何兼容——用户有时并不想为了兼容历史版本付出昂贵的复杂性代价。
2. **新增配置字段 / 环境变量**：参考 `AGENTS.md` 中的原则判定，拿不准时使用 `question` 工具与用户讨论：
   - `transports/config.schema.json` 是 `config.json` 的唯一事实来源：**先 schema → handlers → docs**。
   - 计划里必须有「配置面增量」一节，逐项写清：**字段名 + 类型 + 默认值**、谁会去改、不配会怎样、与现有字段的关系；环境变量另用一张表（变量名、默认值、修改场景、不配的后果、与现有项的关系、生命周期）。没有任何增量时必须显式写「本次不新增配置项 / 环境变量」。
   - 兼容 / 回退 / A-B 开关与产品行为策略不得做成环境变量或配置开关；能用协议 / 环境 / 数据自动推导的不要做成开关。
   - 涉及 `NetworkConfig` 等 `time.Duration` 字段遵循「Go 纳秒 / JSON 毫秒」定制序列化；新增 map 字段做防御性深拷贝（见 `AGENTS.md` Gotchas 3、4）。
   - 新增 provider 相关配置/字段时按 `AGENTS.md` ›「Adding a New Provider — Full Checklist」同步 UI constants、`config.schema.json`（2 处）、文档、CI。
3. **新增 / 修改页面（UI）**：应遵循 `AGENTS.md` ›「Frontend Code Guidelines & Patterns」：
   - 代码只写进 `ui/`；路由目录结构 `ui/app/<route>/{layout.tsx,page.tsx,views/}`；组件复用优先，共享组件放 `ui/components`，路由私有放 `views/`。
   - 实体选择器必须用 `ui/components/entitySelectors/`，不要手写 picker。
   - 状态优先级：query params（nuqs）→ local state → Redux；API 调用用 RTK Query + 细粒度 tags。
   - 表单用 react-hook-form + zod v4，schema 放 `ui/lib/types/schemas.ts`，错误用行内提示。
   - 不随意加依赖；必须加时精确版本（不用 `^`/`~`）。
   - i18n 同时补 `en/` 与 `zh-CN/`；LLM token 译「词元」，auth token 译「令牌」；提交前跑 `npm run i18n:check`。
   - 新增/修改交互元素带 `data-testid`，不要重命名或删除已有 `data-testid`（E2E 依赖）并检查 `tests/e2e/` 引用。
   - 提交前在 `ui/` 执行 `npm run format`（oxfmt）。

## 项目专属计划要求

1. **分阶段、可独立执行与验证**：
   - 阶段标题使用可识别形式：`## Phase 1：...` / `## 阶段一：...` / `## Step 1 ...` / `### Phase P0-A ...`。
   - 每个阶段写清：**涉及文件**、**实现要点**、**验证命令**、**验收标准（DoD）**；阶段之间尽量保持依赖清晰，每阶段可以独立提交。
   - 每个阶段用 Markdown 任务列表 `- [ ]` 记录任务（worker 完成后会改为 `- [x]` 并写上 commit），使 `/cr-plan-execute` 可幂等跳过已完成阶段。
   - 计划开头写「全局约定」章节：分支/提交规范、验证命令来源、环境与 hooks 约定。
2. **提交规范**（`AGENTS.md` ›「Git Commit 规范」）：
   - commit message 用中文，格式 `<type>: <简短描述>`（可选正文说明原因）。
   - 每阶段默认 1 个 commit；禁止 `--force-push`、`--no-verify`、交互式 `-i`。
   - 涉及 UI 的改动提交前在 `ui/` 执行 `npm run format`。
3. **验证与测试**：
   - 验证命令以 `.pg/project.yaml` 为 SSOT，用 `pg-parse-config.py --resolve-module-build/-test` 查询（如 `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test core unit`），不要写可能过期的命令。
   - bug fix 遵循 **red before green**：先加/改能复现 bug 的测试，确认按预期原因失败，再实现修复并确认通过。
   - `core/` 下任何客户端可在线上观测到的变更（新功能或重构）必须同时带 `tests/e2e/api/collections/provider-harness.json` 的回归用例（参考 `.claude/skills/harness-test-writer/SKILL.md`）；若免于 harness，计划中必须显式写明理由。
   - provider 级测试优先 `make test-core PROVIDER=<name> TESTCASE=<...>`（或 `PATTERN=<...>`），不要只跑裸 `go test`。
   - 修改 OpenAI 兼容 provider 的转换逻辑会影响 Groq / Cerebras / Ollama / Perplexity / OpenRouter / Parasail / Nebius / xAI / SGL，计划要覆盖广泛的回归验证。
   - framework 测试需要先 `docker compose -f tests/docker-compose.yml up -d`（不要用 `framework/docker-compose.yml`）。
4. **实例启动与运行时验证**（如果方案需要启动实例验证）：
   - 计划中必须包含「启动/重启实例 → `health_check` → 验证编码结果达到预期」的步骤；即使实例已在运行，改完代码也必须 `restart`（或 stop + start），不能跳过；适用于本项目的 `pg-auto-pilot` 约定。
   - 实例生命周期走 hooks 协议唯一入口 `pg-invoke-hook.py`（`--caller pg-agent --session <iso-date-keyword>`，一次任务复用同一 session；禁止直接 `bash .pg/hooks/*.sh`）；环境/角色/实例名通过 `pg-parse-config.py pg-agent` 查询。
   - 当前可用环境：`local`、`local-pg`（`celer-route-api` + `ui-dev`）；执行前让用户选定环境并确认是否需要 `prepare_env`。
5. **配置面增量**：计划必须有一节明确写出「配置面增量」（无增量也要显式写「本次不新增配置项 / 环境变量」），见上文第 2 条。

## 建议的计划结构

```markdown
# <计划标题>
**关联 issue / 草案**：...
**变更类型**：feature / fix / refactor
**计划位置**：...

## 背景与目标 / 非目标
## 配置面增量          # 必填；无增量显式写明
## 范围（包含 / 不包含）
## 全局约定            # 分支、提交、验证 SSOT、hooks 环境约定
## 阶段计划
### Phase 1：<标题>
- [ ] 1.1 ...
- 涉及文件：...
- 验证命令：...
- 验收标准：...
### Phase 2：<标题>
...
```

## 其他要求

1. $2
2. $3
