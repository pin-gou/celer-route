---
name: cr-execute-plan
description: 读取指定目录/文件中的计划，串行执行其中「未完成」的阶段；每个阶段交给独立 sub agent 实现并提交（直接在当前分支），全部完成后统一推送；任一阶段失败即停且不推送。
license: MIT
metadata:
  author: celer-route
  version: "1.0"
---

# cr-execute-plan（计划串行执行编排）

把一份或一组**计划文档**中的**未完成阶段**逐个推进：每个阶段由**独立 sub agent**实现并提交，
**全部阶段成功后才在当前分支统一推送**。任一阶段失败即停、不推送。

**主 agent = 编排器**，自己不写业务代码；它只做「解析 → 确认 → 派发 → 汇总 → 推送」。

```
主 agent：校验 → 解析阶段 → 配置面准入检查 → 确认队列 → ┬─ sub agent#1（阶段 A，提交）→
                                                           ├─ sub agent#2（阶段 B，提交）← 前一个结束后才派发
                                                           └─ ... → 全部成功 → push 当前分支
```

---

## 0. 前置校验（**不通过就停，不要硬跑**）

| 项 | 检查 | 不通过时 |
|---|---|---|
| 仓库根目录 | `WORKSPACE_ROOT="${CR_WORKSPACE_ROOT:-$(git rev-parse --show-toplevel)}"` | **停下**，提示 `export CR_WORKSPACE_ROOT=<本仓库绝对路径>` |
| 计划路径存在 | 用户给的路径（文件或目录）存在 | **停下**，把解析后的绝对路径报给用户 |
| 工作区干净 | `git status --porcelain` **为空**（含未跟踪文件） | **停下**，把 `git status` 原文报给用户；**不要**自动 stash / reset / clean |
| 当前分支 | `git branch --show-current`（记为 `BRANCH`） | 分离头指针（空）时**停下**，要求先切到分支 |
| 基线提交 | `git rev-parse HEAD`（记为 `BASE_SHA`） | — |

```bash
WORKSPACE_ROOT="${CR_WORKSPACE_ROOT:-$(git rev-parse --show-toplevel)}"
[[ -d "$WORKSPACE_ROOT/.opencode" ]] || { echo "CR_WORKSPACE_ROOT 不是本仓库：$WORKSPACE_ROOT"; exit 1; }
export CR_WORKSPACE_ROOT="$WORKSPACE_ROOT"
cd "$WORKSPACE_ROOT" || exit 1
echo "WORKSPACE_ROOT=$WORKSPACE_ROOT"

PLAN_PATH="<用户给的路径>"          # 文件或目录，转成绝对路径
[[ -e "$PLAN_PATH" ]] || { echo "计划路径不存在：$PLAN_PATH"; exit 1; }

DIRTY=$(git status --porcelain)
[[ -z "$DIRTY" ]] || { echo "工作区不干净，停止："; printf '%s\n' "$DIRTY"; exit 1; }

BRANCH=$(git branch --show-current)
[[ -n "$BRANCH" ]] || { echo "当前处于分离头指针（detached HEAD），请先切到分支"; exit 1; }
BASE_SHA=$(git rev-parse HEAD)
echo "BRANCH=$BRANCH"; echo "BASE_SHA=$BASE_SHA"

RUN_DIR="temp/execute-plan-$(date -u +%Y%m%d-%H%M%S)"
mkdir -p "$RUN_DIR"
```

> ⚠️ **为什么必须干净**：后续 worker 会在当前分支直接提交。启动时若已有未提交改动，
> 无法区分哪些是本阶段产物。这是唯一的安全闸门，**不可跳过**。

Session（主 agent 自己的 hook 日志，若本流程需要拉起实例/验证）：

```bash
# 一次任务复用同一个 session-id；格式 <iso-date>-<keyword>（keyword ≤ 12 字符 ASCII）
PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-exec-plan"
export PG_AGENT_SESSION
```

---

## 1. 解析计划 → 阶段清单 + 完成度判定

### 1.1 输入形态

| 输入 | 解析方式 |
|---|---|
| **文件** | 解析该文件，识别其中的阶段章节 |
| **目录** | 读取目录下**全部 `*.md`**，按文件名排序合并解析；只执行其中「未完成」的阶段/计划 |

### 1.2 阶段识别

按标题层级识别阶段章节，典型形式：

- `## Phase P0-A：...` / `### Phase 1 ...`
- `## 阶段一：...` / `### 第一阶段 ...`
- `## 第一步 ...` / `## Step 3 ...`
- 计划模板里的 `P0-A` / `P1-B` 这类编号标题

识别口径：标题需能独立对应一个「可交付、可提交」的工作单元；纯背景说明、约束、附录（如「全局约定」「配置面增量」「非目标」）不算阶段。

### 1.3 完成度判定（按优先级，命中即止）

| 优先级 | 标记 | 判定 |
|---|---|---|
| 1 | Markdown 任务列表 `- [x]` / `- [X]` | **已完成**；`- [ ]` → **未完成** |
| 2 | 显式状态行 `状态：已完成 / 已落地 / Done` | **已完成**；`状态：待做 / 未完成 / TODO / 待评审` → **未完成** |
| 3 | 标题删除线 `~~...~~` | **已完成** |
| 4 | 阶段正文含 `✅ 已完成` / `完成标记：<commit>` | **已完成** |
| 5 | **无任何标记** | 记为「未知」，**不要默认执行**；用 `question` 让用户确认是否纳入 |

> 目录模式下完成度基本依赖文件内标记：有标记的按标记筛；整份文件**所有阶段都已完成**则整份跳过；
> 若整批都无任何标记，视为「未知」，必须让用户确认执行范围，避免把所有内容重跑一遍。

### 1.4 产出

把队列写进 `$RUN_DIR/phases.tsv`（制表符分隔，供后续派发与报告引用）：

```
phase_id	标题	来源文件	锚点	状态
1	Phase 1：网关配置 schema 增字段	.pg/changes/xxx/plan.md	#phase-1-网关配置-schema-增字段	todo
2	Phase 2：handler 读取字段	.pg/changes/xxx/plan.md	#phase-2-handler-读取字段	todo
```

- `phase_id`：在本次运行内的顺序号（1 起）。
- `锚点`：阶段标题行的原文或行号，供 worker 精确定位（worker 拿到「文件 + 锚点」自己读该节）。
- `状态`：`todo`（要执行）/ `done`（跳过）/ `unknown`（待用户确认）。

### 1.5 dry-run 与确认

- `--dry-run`：打印 `phases.tsv` 全部内容后**结束**，不派发、不提交、不推送。
- 非 `--dry-run`：先做 §1.6 配置面准入检查；通过后，非 `--yes` 时用 `question` 把**将要执行的 `todo` 阶段清单（顺序 + 标题 + 来源）**给用户确认一次；
  `unknown` 条目一并列出并询问是否纳入。确认后进入 §2。
- 队列为空（全部 `done` 或无阶段）：**不提交、不推送**，报告「无未完成计划」后结束。

### 1.6 配置面准入检查（派发前强制，不通过就停）

检查计划（尤其「全局约定」/「配置面增量」章节）是否按 `AGENTS.md` 写清「配置面增量」：

- **系统配置项**：拟新增的 `config.json` 字段名 + 类型 + 默认值、谁在什么场景改它、不配会怎样、与现有字段的关系；
- **环境变量**：变量名 + 类型 + 默认值、谁会改、不配会怎样、与现有配置的关系、生命周期；
- 没有任何增量时，必须显式写「本次不新增配置项 / 环境变量」；
- **禁止类型**：兼容 / 回退 / A-B 开关，以及产品行为 / 商业策略开关不得做成环境变量或配置项
  （应走 `*Policy` 常量或「归一 + WARN」）；能用协议 / 环境 / 数据自动推导的不要做成开关；
- 新增 `config.json` 字段必须遵守 `transports/config.schema.json` 是唯一事实来源（**先 schema → handlers → docs**）；
  涉及 provider 配置/字段同步 UI `ui/lib/constants/config.ts`、schema（2 处）、docs、CI（见 `AGENTS.md` Checklist）。

计划缺少「配置面增量」这一节、或出现被禁止的开关类型 → **停止执行并指出缺项**，不要自行补一个变量继续。
把检查结果写入 `$RUN_DIR/report.md` 的「配置面准入」小节。

---

## 2. 串行派发（核心）

对 `phases.tsv` 中每个 `todo` 阶段，**依次**派发一个 sub agent，**等它返回后才派下一个**。
**禁止并行** —— 共享同一工作区与当前分支，并行必冲突。

> 使用 `subagent` 工具派发；若工具支持前台/`background=false` 选项，必须显式前台执行。
> 每次只派一个 worker；前一个结果返回并确认提交产物后才派下一个。

### 2.1 派发前记录基线（信息性）

```bash
echo "派发阶段 <phase_id> 于 $(date -u +%H:%M:%S)；当前 HEAD=$(git rev-parse --short HEAD)"
```

### 2.2 派发内容（给 sub agent 的最小上下文）

sub agent **不继承**主 agent 上下文，必须把关键信息写进 prompt：

```text
你是 cr-execute-plan 的 worker，只实现一个计划阶段。

- 仓库根目录: <WORKSPACE_ROOT>            # 绝对路径，逐机不同，不要硬编码
- 计划文件: <计划文件绝对路径>
- 本阶段锚点: <标题原文或行号>            # 你只读该节 + 全局约定/配置面增量章节
- 当前分支: <BRANCH>                       # 直接在其上提交，不要切分支
- base SHA: <BASE_SHA>                     # 批次起点（下界）
- 验证命令来源: 计划内 DoD / .pg/project.yaml 的 SSOT 命令
- Hook 会话: <PG_AGENT_SESSION>            # 需要启停实例时走 pg-invoke-hook.py

步骤：
0. 先 `cd "<WORKSPACE_ROOT>"`，之后所有命令都在该目录执行。
1. 读取计划文件中的「全局约定」「配置面增量」章节与「本阶段锚点」章节，只实现本阶段范围。
2. 按计划要求实现并跑验证：
   - SSOT：`pg-parse-config.py --resolve-module-build/-test`（见 .pg/context/agent-protocol.md）
   - provider 级测试优先 `make test-core PROVIDER=<name> ...`；
     framework 测试先 `docker compose -f tests/docker-compose.yml up -d`（不要用 framework/docker-compose.yml）
   - bug fix 遵循 red before green（先确认复现测试红，再修绿）
   - `core/` wire-visible 变更需按计划带 tests/e2e/api/collections/provider-harness.json 用例
     （参考 .claude/skills/harness-test-writer/SKILL.md）；计划明确豁免的按豁免理由执行
   - UI 改动：`cd ui && npm run build`，i18n 补 en/zh-CN 并跑 `npm run i18n:check`
   - 需要启停实例验证时：仅用 `pg-invoke-hook.py`（--caller pg-agent --session <PG_AGENT_SESSION>），
     禁止直接 `bash .pg/hooks/*.sh`；改完代码必须 restart（或 stop+start）→ health_check → 验证结果
   验证不通过 → 修复后重验，直到通过或判定失败。
3. 在当前分支提交本阶段改动：
   - 默认 1 个 commit，信息用中文：`<type>: <阶段标题/描述>`（类型如 feat/fix/refactor/test/docs/chore）。
   - 计划要求拆分（如迁移/DDL 单独提交）时允许多个 commit，但都属本阶段。
   - 涉及 ui/ 改动的提交前必须执行 `cd ui && npm run format`。
   - 禁止 `--force-push`、`--no-verify`、改动其它阶段文件；禁止提交密钥/敏感信息/无关文件。
4. 回写完成标记：把计划文件中本阶段条目改为已完成（`- [ ]`→`- [x]`，或加 `✅ 已完成 (commit <sha>)`），
   该计划改动并入本阶段最后一个提交，保证重复运行可幂等跳过。
5. 不 push、不 merge、不切换分支、不改动其它阶段的标记。
6. 结束时用下面格式回报（纯文本，不要额外解释）：

RESULT
status: ok | failed
phase: <phase_id> <阶段标题>
commits: <逗号分隔的短 sha，或 ->
verification: <跑过的验证命令 + 结论一句话>
note: <一句话结论 / 失败原因>
```

> 只给「文件 + 锚点」，**不要把整段计划贴进 prompt** —— worker 自己读，避免主 agent 上下文放大。

### 2.3 收集结果

逐个解析 worker 的 `RESULT` 段，追加到 `$RUN_DIR/report.md` 的「阶段结果」表。

---

## 3. 收尾推送（全部成功后）

前置条件：`phases.tsv` 里所有 `todo` 阶段的 `RESULT.status` 均为 `ok`。

```bash
# 1) 确认所有产物都已提交（工作区干净），否则不允许推送
DIRTY=$(git status --porcelain)
[[ -z "$DIRTY" ]] || { echo "仍有未提交改动，停止推送："; printf '%s\n' "$DIRTY"; exit 1; }

# 2) 校验推送凭据（不真正推送）
git push --dry-run origin "$BRANCH" || { echo "push --dry-run 失败，检查远程凭据"; exit 1; }

# 3) 真正推送当前分支
git push origin "$BRANCH"
```

- 推送目标固定为**当前分支**（用户选择），不切新分支、不 push 到其它分支、不 merge。
- 推送成功后，把推送结果（分支名、起始 `BASE_SHA`、结束 HEAD）写入 `$RUN_DIR/report.md`。

---

## 4. 失败处理

- 任一阶段 `RESULT.status = failed` → **立即停止**：不再派发后续阶段、**不执行 push**。
- 已成功阶段的 commit 保留在当前分支（不回滚），报告里列出这些 commit 与失败阶段的原因。
- 系统性失败（如测试环境起不来、hook 失败、`git` 操作失败）同样中止，如实写入 `report.md`，**不静默**。
- 失败现场保留，由用户决定：修复后重跑（已完成阶段因完成标记被跳过）、或手动回滚。

---

## 5. 硬性约束

1. **工作区不干净不启动**（§0 是唯一安全闸门）。
2. **直接在当前分支**逐阶段提交与推送，**不切新分支、不 merge**。
3. **同一时间只有一个 worker**：串行派发，禁止并行。
4. **每阶段独立提交**，并回写计划完成标记，保证重复运行幂等跳过已完成阶段。
5. **全部阶段成功后才 push**；任一失败即停、不推送；禁止 `--force-push`、`--no-verify`。
6. **worker 边界**：只实现本阶段，不 push / 不 merge / 不动其它阶段标记。
7. **失败不静默**：任何 skip / fail 都必须进 `report.md`。
8. **配置面准入**：派发前检查计划是否按 `AGENTS.md` 写清「配置面增量」
   （系统配置 + 环境变量）。新增环境变量必须说明默认值、修改场景、不配的后果、与现有项的关系、生命周期；
   兼容 / 回退开关与产品行为策略**不得**做成环境变量或配置项。计划缺这一节或出现被禁止的类型 → 停止，不派发。
9. **提交规范**：中文 commit message；UI 改动提交前 `cd ui && npm run format`；
   `core/` wire-visible 变更需带 provider-harness 用例（计划豁免须显式写明理由）。

---

## 6. 产物

```
temp/execute-plan-<date>/         # temp/ 已 gitignored，不污染工作区
├── phases.tsv                    # 阶段清单与完成度（todo / done / unknown）
└── report.md                     # 每阶段结论 + commit + 推送结果 + 失败明细
```

`report.md` 模板：

```markdown
## cr-execute-plan 执行报告（<date>）

- 计划来源: <文件或目录>
- 分支: <BRANCH>  起始 BASE_SHA: <...>  结束 HEAD: <...>
- 队列: N 个（执行 M / 跳过 K / 未知 U / 失败 F）
- 配置面准入: 通过 | 缺项（<原因>）
- 推送: 成功 <分支名> | 未推送（失败于阶段 X）

## 阶段结果

| # | 阶段 | 状态 | commits | 验证 | 备注 |
|---|---|---|---|---|---|
| 1 | Phase 1 | ok | a1b2c3d4 | 单测通过 | — |
| 2 | Phase 2 | failed | - | 构建失败 | 见下 |

## 跳过明细
- <阶段>：<原因（已完成 / 用户排除）>

## 失败明细
- <阶段>：<原因 + 已尝试的动作>
```
