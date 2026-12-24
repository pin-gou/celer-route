# 团队共享套餐（目标 2）体验缺口修复计划

**关联草案 / 分析**：[`docs/team/README.md`](../../README.md)「目标 2：团队共享套餐——「团队买一份，成员各自用，管理员把关」」、[`docs/team/status.md`](../../status.md)、[`docs/team/analysis/goal-2-team-quota.md`](../../analysis/goal-2-team-quota.md)（五要素缺口分析）
**变更类型**：fix + feature（以体验闭环与缺陷修复为主，含少量增量 API 字段与一个可空列迁移；无配置面增量）
**计划位置**：`docs/team/plans/goal-2-team-quota/plan.md`

## 背景与目标 / 非目标

### 背景

目标 1（身份与成员体系）已完成，成员会话、邀请、成员门户 `/member/*`、自助密钥、成员申请与管理员审批队列均已就位。本目标是让「团队买一份套餐、成员各自用、管理员把关」真正闭环。

基于五要素分析报告（`docs/team/analysis/goal-2-team-quota.md`）确认的当前缺口：

- **P0 — R1**：`extend_quota` 申请—审批静默失效：成员表单 `reset_duration` 必填但提交时未发送、后端无存储列；管理员审批弹窗不预填申请值，直接批准会变成 `approved` 但额度未变；响应里的 `member_quota_applied:false` 被前端忽略；「increase」文案与「覆盖为新总额」语义不符。
- **P0 — R2**：`join_team` 对 `removed` 成员审批只标记 approved，不恢复 `team_members`，成员看到通过仍无法进入团队。
- **P1 — S1/S2/S3/R3/R4/R5**：团队共享模板 VK 配置动线断裂（默认 `key_ids:["*"]` 与后端团队 VK 禁止 `allow_all_keys` 冲突）；成员额度跨团队但界面表达成「本团队额度」；成员门户看不到团队共享预算水位与可用模型；`add_vk` 无引导/回填不可见；成员门户无退出团队入口；`leaveTeam` 缺少最后一名 active owner 守卫。
- **P2 — R6/R7/R8/R10/T1/T2/T3/K1/K2/K3/V1/V2/V3**：停用/过期密钥不可见、模型策略 provider 硬编码、`kind` 筛选未落库、团队模板预算语义未说明、团队导航/返回链路错误、`invited` 团队出现在可加入选择器、接入指南缺模型/动作、策略保存失败丢编辑态/删除无确认、legacy `allow_all_keys` 模板仍可创建出永不生效的成员 VK、以及多处文案/i18n 不一致。

### 目标

按 **P0 → P1 → P2** 分阶段补齐：

1. `extend_quota` 提交 `reset_duration` → 持久化 → 审批预填 → 批准回落预算 → 双方可见结果，形成完整往返。
2. `join_team` 审批可恢复 `removed` membership 为 active `member`；退出团队补齐最后 owner 守卫与成员门户入口。
3. 管理员侧团队套餐配置动线（共享 VK 预填 + 表单默认值/校验）、成员额度跨团队表达、成员门户只读可见性（团队预算水位 + 有效可用模型）。
4. `add_vk` 引导（`VirtualKeySelector` + 深链建 VK + 审批/申请记录展示关联 VK）与类型本地化。
5. P2 打磨项：模型策略编辑器、审批队列筛选、团队导航、成员密钥生命周期可读性、模板预检、文案/i18n 修正。
6. 扩展真实成员 E2E，并在 `local` 环境完成 hooks 运行时验证与 `docs/team` 文档同步。

### 非目标

- 不新增 `config.json` 字段、不新增 `BIFROST_*` 环境变量、不新增 feature flag / 产品开关（详见「配置面增量」）。
- 不新增「按团队额度」schema；成员额度继续保持 `scope=user` + wildcard model 的单预算模型。
- 不改变「`add_vk` 审批不自动创建 VK、管理员是 VK 生命周期唯一负责人」的既有取舍。
- 不自动重新启用成员退出/被移除后遗留的团队作用域 VK。
- 不裁剪 `POST /api/member/virtual-keys` 201 响应中的 provider key 元数据（R9 留作目标 5 安全项单独决策，避免本目标引入破坏性响应变更）。
- 不修改 `core/` 下任何代码；不涉及目标 3 分账标准价口径/目标 4 告警规则/目标 5 凭证轮换与存量 `allow_all_keys` 团队 VK 排查。
- 不新增邮件/通知能力、不新增依赖、不引入成员端 owner 管理团队权限。

## 配置面增量

**本次不新增配置项 / 环境变量。**

- `transports/config.schema.json` 不新增字段，`config.json` 无新键；现有 handlers/config docs 无需为配置面改动。
- 不新增任何 `BIFROST_*` 环境变量，也不新增 feature flag / A-B 开关 / 回退开关。
- 所有行为由现有数据与身份自动推导：`team_members.status` / `role_in_team`、`CountActiveTeamOwners`、VK 的 `user_id` / `team_id` / `scope_team_id`、`key_requests.kind/status/reset_duration`、成员会话身份（`BifrostContextKeyMemberUserID`）、审批响应 `member_quota_applied`。
- 唯一存储增量（非配置）：`key_requests` 表新增可空列 `reset_duration`（见下节兼容性决策）。
- 兼容性/回退/产品行为策略**不得**做成环境变量或配置开关；本计划也不引入任何此类开关。

## 兼容性变更与决策

以下采用分析报告 [`docs/team/analysis/goal-2-team-quota.md`](../../analysis/goal-2-team-quota.md) §五的推荐默认值；用户已授权自主决策，不再阻塞提问。

| 项 | 决策（采用推荐默认值） | 兼容性 / 影响 |
|---|---|---|
| 配置面 | 不新增 `config.json` 字段、`BIFROST_*` 环境变量、feature flag/开关；行为由现有数据推导 | 无需改 `transports/config.schema.json` |
| 存储变更 | 仅新增一个可空列：`key_requests.reset_duration`（字符串，复用现有 reset duration 枚举语义，迁移名 `add_key_request_reset_duration_column`，SQLite + Postgres 双路径） | 增量、自动迁移、向后兼容；既有行保持 `NULL`，审批弹窗按「未填写」处理 |
| API 兼容性 | 只做 additive：`POST /api/member/key-requests` 接受可选 `reset_duration`；`keyRequestView` 增加 `reset_duration`、`virtual_key_name`；`GET /api/governance/key-requests` 增加可选 `kind` 查询参数；`GET /api/member/quota` 增加 `team_scopes`；`GET /api/member/setup-guide` 增加 `team_access`；`GET /api/member/virtual-keys` 增加 `inactive_virtual_keys`。不删改现有字段/路由 | 旧客户端忽略新字段即可；`create member VK` 201 响应不裁剪（R9 留待目标 5）；`invited` 从 `GET /api/member/teams` 排除是过滤语义修正，未改变响应 shape |
| 行为修复 | 批准 `join_team` 时：`removed` membership 在事务内恢复为 `active`、角色固定 `member`、更新 `joined_at`（不自动重新启用旧团队作用域 VK）；`leaveTeam` 复用 `CountActiveTeamOwners`，最后一名 active owner 返回 409，与管理员移除一致 | 无响应 shape 变更；与 status #8 不变量一致 |
| 成员额度模型 | 保持 `scope=user` + wildcard model 单预算为个人额度；不新增按团队额度表；修正「覆盖为新总额」语义并文案标明跨团队生效 | 不改 `applyMemberQuota` 单预算假设（status 地雷 #6），仅修正展示/文案/表单提交 |
| `add_vk` 取舍 | 维持审批不自动建 VK；仅补 `VirtualKeySelector`、深链预填建 VK、审批/成员记录展示回填 VK | 不推翻 README 取舍 1，不扩大审批自动副作用 |
| 成员可见性 | 在成员门户展示只读团队共享预算水位与有效可用模型清单（additive 成员端点字段，无新开关、无新缓存/告警规则） | 纯展示、只读、复用 governance/configstore 现有数据；不触碰请求热路径 |
| 团队模板预算/限流语义（R10） | 保持「团队预算/限流只在 team 级生效，成员派生 VK 不继承模板 VK / ProviderConfig 的 budgets / rate_limit」；通过 UI 文案、注释与文档明确说明，不改变派生行为 | 避免复制预算造成重复/意外扣减；消除管理员误解 |
| 退出团队归属 | R4 门户入口 + R5 最后 owner 守卫纳入本目标 P1 一起收口（目标 1 残留） | 低成本、同一批文件，避免下一目标重复改 |
| 运行时验证 | 统一使用 `local` + `prepare_env`（沿用目标 1 约定）；生命周期只走 `.pg/skills/src/runtime/bin/pg-invoke-hook.py`；任务 session 复用 `PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-team-quota"`（keyword `team-quota` ≤ 12 字符 ASCII）；改代码后 `stop` → `start`（或 `restart`）→ `health_check` | 不新增环境变量；禁止直接 `bash .pg/hooks/*.sh` |
| provider harness | 本计划不修改 `core/` 下任何代码（改动集中在 `framework/configstore`、`transports`、`ui`、`tests/e2e`、`docs`） | **显式豁免** `tests/e2e/api/collections/provider-harness.json` 用例：非 `core/` wire-visible 变更 |
| 文档同步 | 更新 `docs/team/status.md` 与必要的 `docs/team/README.md` 流程/字段说明 | 与代码一致；不修改分析报告 |

## 范围（包含 / 不包含）

**包含**

- P0：R1（`extend_quota` 完整往返：迁移、API、成员表单、审批弹窗、反馈）、R2（`removed` 成员 `join_team` 恢复）。
- P1：S1（团队套餐配置动线与 VK 表单预填/默认值校验）、S2（成员额度作用域表达 + 已加入团队展示）、S3（成员门户团队预算水位 + 有效可用模型）、R3（`add_vk` 引导闭环）、R4（成员门户退出团队入口）、R5（`leaveTeam` 最后 owner 守卫）。
- P2：R6（停用/过期密钥只读展示）、R7（模型策略 provider 数据源）、R8（审批队列 `kind` 服务端过滤）、R10（团队模板预算/限流语义说明）、T1（团队返回目标与互链）、T2（`invited` 排除出可加入选择器）、T3（接入指南模型/动作/文档链接）、K1/K2/K3（策略保存/删除/模板预检）、V1/V2/V3（toast、文案、类型本地化）。
- 后端/前端回归测试、迁移测试、vitest、真实成员 E2E 扩展、`local` 运行时验证、`docs/team` 文档同步。

**不包含**

- R9（裁剪成员创建 VK 201 响应）——留作目标 5 安全项。
- 按团队额度模型、成员端 owner 管理团队授权端点、成员端重新启用/轮换停用密钥、审批自动建 VK。
- 目标 3 标准价账单口径、目标 4 告警规则/事件、目标 5 provider key 轮换/存量 `allow_all_keys` 批量迁移。
- 任何新增配置项、环境变量、开关或新依赖。

## 全局约定

### 分支与提交

- 直接在当前分支 `main` 按阶段提交；**不切新分支、不 merge、不 push**。
- 每阶段默认 **1 个 commit**；commit message 用中文，格式 `<type>: <简短描述>`（`feat` / `fix` / `refactor` / `test` / `docs` / `chore`），可带正文说明原因。
- **禁止** `--force-push`、`--no-verify`、交互式 `-i`、`git commit --amend` 失败的 commit、空 commit。
- 只提交本阶段相关文件；禁止提交密钥/敏感信息/临时日志/无关文件。
- 涉及 `ui/` 的改动，提交前必须先执行 `cd ui && npm run format`（oxfmt），并执行 `cd ui && npm run i18n:check`。

### 验证命令 SSOT

验证命令以 `.pg/project.yaml` 为唯一事实来源，先用 `pg-parse-config.py --resolve-module-*` 查询，再在对应模块根目录执行（计划中已展开为可直接从仓库根目录执行的命令）：

| 场景 | 查询命令 |
|---|---|
| framework 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`、`--resolve-module-test framework unit`、`--resolve-module-lint framework` |
| transports 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`、`--resolve-module-test transports unit`、`--resolve-module-lint transports` |
| ui 构建 / 单测 / lint / e2e | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`、`--resolve-module-test ui unit`、`--resolve-module-lint ui`、`--resolve-module-test ui e2e` |

- 对应可执行命令：`cd framework && go build ./...` / `cd framework && go test ./... -short -count=1` / `cd framework && go vet ./...`；`cd transports && go build ./...` / `cd transports/celer-route-http && go test ./... -short -count=1` / `cd transports && go vet ./...`；`cd ui && npm run build` / `cd ui && npx vitest run` / `cd ui && npm run lint`；E2E 用 `make run-e2e FLOW=<feature>`。
- 针对性回归补充：`cd framework && go test ./configstore -run '<Pattern>' -short -count=1`、`cd transports/celer-route-http && go test ./handlers -run '<Pattern>' -short -count=1`。
- **framework 测试**：跑完整 framework suite 前先执行 `docker compose -f tests/docker-compose.yml up -d`（**不要**用 `framework/docker-compose.yml`）。本计划新增的 configstore 迁移/存储测试优先用内存 SQLite（无需 docker）。
- **bug fix 遵循 red before green**：先补/改能复现 bug 的测试并确认按预期原因失败，再实现修复并确认同一测试通过。
- `core/` 未改动：**显式豁免** `tests/e2e/api/collections/provider-harness.json` 用例（本计划无 core wire-visible 变更）。
- 新增/修改交互元素带 `data-testid`；**不重命名或删除已有 `data-testid`**；提交前检查 `tests/e2e/` 引用。
- UI 规范（每个 UI 阶段适用）：前端代码只写进 `ui/`；路由目录 `ui/app/<route>/{layout.tsx,page.tsx,views/}`；实体选择器必须走 `ui/components/entitySelectors/`（禁止手写 picker）；状态优先级 query params（nuqs）→ 本地 state → Redux；API 用 RTK Query + 细粒度 tags；表单用 `react-hook-form` + `zod v4`，schema 放 `ui/lib/types/schemas.ts`，错误用行内提示；不随意加依赖，必须加时精确版本（无 `^`/`~`）；i18n 同时补 `ui/locales/en/` 与 `ui/locales/zh-CN/`（LLM token 译「词元」，auth token 译「令牌」）；提交前跑 `npm run i18n:check` 与 `npm run format`。

### 环境与 hooks 约定（仅运行时验证阶段使用）

- 用户已选定环境：`local`，需要 `prepare_env`（若 `describe_env` 确认环境已就绪，可在确认后跳过重复 prepare）。
- 生命周期唯一入口：`.pg/skills/src/runtime/bin/pg-invoke-hook.py`（禁止直接 `bash .pg/hooks/*.sh`）；环境/角色/实例名通过 `.pg/project.yaml` / `pg-parse-config.py pg-agent` 查询。
- 一次任务复用同一个 session：`export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-team-quota"`（keyword `team-quota` ≤ 12 字符 ASCII）。
- 角色/实例：`celer-route-api` / `celer-route-api-1`（端口 9080，`start` 若缺 go PATH 时补 `PATH=/usr/local/go/bin:$PATH`）、`ui-dev` / `ui-dev-1`（端口 3008）。
- 所有 hook 调用统一带 `--caller pg-agent --session "$PG_AGENT_SESSION"`；代码改动后必须 `stop` + `start`（或 `restart`）→ `health_check` → 再验证，不可跳过重启。

---

## 阶段计划

### Phase 1：extend_quota 后端——`reset_duration` 存储与 additive API（P0 · R1 后端）

- [x] 1.1 **red before green**：先补/改测试——`framework/configstore` 迁移测试验证 `key_requests` 可按 `add_key_request_reset_duration_column` 增加可空列且已有行保持 NULL；`transports/.../keyrequests_test.go` 覆盖提交 `extend_quota` 接受并持久化 `reset_duration`、列表/详情 `keyRequestView` 返回 `reset_duration`、非法值 400、未提供保持 null；先确认失败原因符合预期
- [x] 1.2 `framework/configstore/tables/keyrequest.go`：`TableKeyRequest` 增加可空字段 `ResetDuration *string`（`gorm:"type:varchar(50)" json:"reset_duration,omitempty"`）
- [x] 1.3 `framework/configstore/migrations.go`：新增迁移 `add_key_request_reset_duration_column`（复用 `addColumnIfNotExists` / `dropColumnIfExists`，SQLite + Postgres 双路径），注册进 `configstoreMigrationSteps`
- [x] 1.4 `transports/celer-route-http/handlers/keyrequests.go`：`submit` payload 接受可选 `reset_duration`（trim 后校验为正 duration，支持现有枚举如 `30s/5m/1h/1d/1w/1M/1Q`，非法 400）；`keyRequestView` 增加 `reset_duration`（additive）；`listMine` / `listAll` 返回值保持一致
- [x] 1.5 清理/更新因字段新增受影响的 fake store 与测试期望；确认既有 `member_quota_applied` 行为测试通过（无 grant 时返回 false）

**涉及文件**：
- `framework/configstore/tables/keyrequest.go`
- `framework/configstore/migrations.go`、`framework/configstore/migrations_test.go`
- `transports/celer-route-http/handlers/keyrequests.go`、`transports/celer-route-http/handlers/keyrequests_test.go`

**实现要点**：
- 仅新增可空列与 additive JSON 字段，不删改既有字段；既有 `key_requests` 行 `reset_duration` 为 NULL。
- `reset_duration` 校验与预算 `validateBudget` 的 duration 语义一致，不在 submit 时创建预算。
- 迁移需在 SQLite 与 Postgres 两条路径均可重复执行（幂等）。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Migration|Test.*KeyRequest' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*KeyRequest|Test.*Approve' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- `key_requests.reset_duration` 迁移在 SQLite/Postgres 测试路径通过，存量行保持 NULL。
- 成员提交 `extend_quota` 带 `reset_duration` 时持久化并在 `key-request` 视图（admin/member）返回；非法/不提供值行为符合预期（400 / NULL）。
- framework 与 transports 的定向/模块测试及 lint 全绿。

---

### Phase 2：extend_quota 前端闭环——当前额度、新总额语义、审批预填与生效反馈（P0 · R1 前端）

- [x] 2.1 `ui/lib/store/apis/keyRequestsApi.ts` / `ui/lib/types/schemas.ts`：`KeyRequest` 增加 `reset_duration?: string | null`；`KeyRequestSubmitRequest` 增加 `reset_duration?: string`；更新 `extendQuotaRequestSchema`（保留必填，提交 payload 必带）及必要类型
- [x] 2.2 `ui/app/member/requests/views/extendQuotaSheet.tsx`：接入 `useMemberQuotaQuery()`（优先 `scope=user` wildcard 预算）展示「当前额度」，根据输入展示「申请后的新总额」预览；明确文案说明管理员批准后为**覆盖为新总额**（非累加），并提交 `reset_duration`；保留既有 `member-extend-quota-*` / `extend-quota-*` testid，新增当前额度/新总额 testid
- [x] 2.3 `ui/app/workspace/governance/key-requests/views/keyRequestDecisionDialog.tsx`：`extend_quota` 弹窗打开时预填请求中的 `budget_limit` 与 `reset_duration`（`useEffect` 依赖 `request.id` 重置）；保留「不发放额度」选项，但当请求带 `budget_limit` 且管理员清空/选择 no grant 时在弹窗内显式警告「将批准但不会改变额度」；保留成对校验与既有 testid
- [x] 2.4 `ui/app/workspace/governance/key-requests/views/keyRequestsView.tsx` / `memberRequestsView.tsx` / `ui/lib/utils/keyRequestDisplay.ts`：审批成功后消费响应 `member_quota_applied`——为 false 且请求带预算时显示明确提示（而非普通成功 toast）；请求行展示 `budget_limit` 与 `reset_duration`（格式化窗口），成员可看到自己申请的额度/窗口
- [x] 2.5 i18n：`ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json` 补齐/修正文案（current quota、new total、覆盖语义、no-grant warning、approved-but-not-applied、reset duration 展示）；LLM token 保持「词元」
- [x] 2.6 vitest：更新/新增 `ui/src/__tests__/components/governance/keyRequestDecisionDialog.test.tsx`（预填、no-grant 警告、成对校验）与成员申请表单/审批视图用例（提交带 reset_duration、消费 `member_quota_applied`）；保留既有断言并补充新 testid

**涉及文件**：
- `ui/lib/store/apis/keyRequestsApi.ts`、`ui/lib/types/schemas.ts`、`ui/lib/utils/keyRequestDisplay.ts`
- `ui/app/member/requests/views/extendQuotaSheet.tsx`、`ui/app/member/requests/views/memberRequestsView.tsx`
- `ui/app/workspace/governance/key-requests/views/keyRequestDecisionDialog.tsx`、`ui/app/workspace/governance/key-requests/views/keyRequestsView.tsx`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/governance/keyRequestDecisionDialog.test.tsx`、相关成员申请 vitest 用例

**实现要点**：
- 成员表单与管理员弹窗语义统一：**覆盖为新总额**；申请表单展示当前额度与新总额，管理员可修改批准额度但仍明确提示语义。
- 「不发放额度」旧策略保留（向后兼容），但必须在请求带 `budget_limit` 时显式警告；前端消费 `member_quota_applied` 避免静默 approved。
- 依赖 Phase 1 的 `reset_duration` 字段；保持既有 `data-testid` 不删改。
- 使用 react-hook-form + zod v4（沿用现有 resolver/schema 位置），错误行内展示。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 成员提交 `extend_quota` 时 payload 包含 `reset_duration`，界面展示当前额度与新总额覆盖语义。
- 管理员打开待审批 `extend_quota` 时预算与窗口自动预填；直接批准会真实落额并显示已生效；仅状态翻转时出现明确警告且 toast 区分 `member_quota_applied:false`。
- 既有 testid 未删除；build/lint/vitest/format/i18n 双闸门全部通过。

---

### Phase 3：团队成员生命周期收口——removed 重新加入、最后 owner 守卫、成员退出团队（P0/P1 · R2/R5/R4）

- [x] 3.1 **red before green（后端）**：`keyrequests_test.go` 新增用例——`removed` membership 的 `join_team` 申请批准后恢复为 `active`、`role_in_team=member`、`joined_at` 更新；旧团队作用域 VK 不被自动重新启用；`invited` 状态审批行为明确（返回 409 或按定义处理，不静默 approved 却未生效）；`memberteams_test.go` 新增最后一名 active owner 调用 `leaveTeam` 返回 409 且不改状态/不停用 VK，多 owner/普通成员可正常退出
- [x] 3.2 ConfigStore：增加事务可用的 membership 恢复/创建支持（如 `RestoreTeamMemberForJoin` 或扩展 `CreateTeamMember` / `UpdateKeyRequest` 接受可选 `tx ...*gorm.DB`）；`RestoreTeamMemberForJoin` 将 `(team_id,user_id)` 行更新为 `status=active`、`role_in_team=member`、`joined_at=now`、`updated_at=now`，保留历史行
- [x] 3.3 `transports/celer-route-http/handlers/keyrequests.go`：`join_team` 审批在同一事务内完成 membership 创建/恢复与 key_request 状态更新；`existing` 为 `removed` 时恢复，`nil` 时创建，已 `active` 时不重复创建，`invited` 时不静默通过（返回可读 409）；不调用 re-enable VK
- [x] 3.4 `transports/celer-route-http/handlers/memberteams.go`：`leaveTeam` 在事务内先复用 `CountActiveTeamOwners(ctx, teamID, tx)`，当成员为 active owner 且 owners <= 1 返回 `configstore.ErrLastTeamOwner` → HTTP 409（文案与管理员移除一致）；随后执行软删与停用团队作用域 VK/reload 不变
- [x] 3.5 前端：`ui/lib/store/apis/sessionApi.ts` 增加 `leaveMemberTeam` mutation（`DELETE /member/teams/{team_id}`，细粒度 invalidates `MemberSession`、`MemberVirtualKeys` 等）；`ui/app/member/home/views/memberPortalView.tsx` 在成员团队列表提供「退出团队」按钮 + 确认弹窗（说明会停用其团队作用域 VK、不可在成员端恢复），成功后 toast 并刷新；新增 `member-team-leave-{teamID}` 等 testid，保留既有 `member-team-{teamID}` 等
- [x] 3.6 i18n en/zh-CN 新增退出团队相关文案；vitest 覆盖确认弹窗/409 错误提示；更新既有成员门户测试 mock

**涉及文件**：
- `framework/configstore/store.go`、`framework/configstore/rdb.go`、`framework/configstore/rdbmemberlifecycle_test.go`（补恢复/守卫存储测试）
- `transports/celer-route-http/handlers/keyrequests.go`、`keyrequests_test.go`
- `transports/celer-route-http/handlers/memberteams.go`、`memberteams_test.go`
- `ui/lib/store/apis/sessionApi.ts`、`ui/app/member/home/views/memberPortalView.tsx`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/memberPortal/`（新/改用例）

**实现要点**：
- 恢复 `removed` membership 时角色固定为 `member`（不走 owner 分配路径），且不自动恢复旧 VK（保守，成员可重新创建/管理员启用）。
- `join_team` 的事务内一致性：membership 变更与 key_request 状态不得出现「approved 但未恢复」的半状态。
- `leaveTeam` 守卫与管理员 `removeTeamMember` 同一错误语义（409 + `ErrLastTeamOwner`）。
- 前端退出入口走实体/团队数据已有 `useMemberMeQuery`，不手写新 picker；使用确认弹窗。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*TeamMember|Test.*KeyRequest' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*KeyRequest|Test.*Approve|Test.*MemberLeave|Test.*JoinTeam' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- `removed` 成员 `join_team` 批准后立即变为 active member（角色 member、joined_at 更新），旧团队 VK 保持停用；`invited` 不被静默通过。
- 最后一名 active owner 无法通过成员门户/API 退出团队（409），多 owner 正常；普通成员退出后其团队作用域 VK 停用并即时失效。
- 成员门户提供退出团队按钮与确认说明；框架/传输/UI 测试与 i18n 检查全绿。

---

### Phase 4：团队套餐配置动线与成员额度作用域表达（P1 · S1 + S2）

- [x] 4.1 `teamDetailView.tsx`：「Create shared key」深链改为带团队上下文到 `/workspace/config/api-keys`（query 参数如 `create=1&owner=team&team_id=<teamId>&scope_team_id=<teamId>` 或与现有预填约定一致），保留既有 `team-shared-keys-create` / `team-shared-key-{id}` testid
- [x] 4.2 `api-keys/page.tsx` + `virtualKeysTable.tsx` + `virtualKeySheet.tsx`：用 nuqs 增加建键预填 query 参数（`create` / `owner` / `user_id` / `team_id` / `scope_team_id`），满足时自动打开创建表单并预填 owner 类型/团队/作用域（为后续 R3 深链复用）；取消/保存后清理预填参数；保留 `create-vk-btn` 等既有 testid
- [x] 4.3 `virtualKeySheet.tsx`：当 owner=team 或 `scope_team_id` 生效时，`handleAddProvider` 不再默认 `key_ids: ["*"]`（默认空/待显式选择，或仅沿用用户显式输入），并在表单内联提示团队归属/团队作用域 VK 禁止 `allow_all_keys`、必须选择显式 provider keys；提交前校验（react-hook-form/zod 或提交前检查）对空的团队 VK key 列表给出行内错误并阻止提交，避免依赖后端 400；非团队场景保持原行为
- [x] 4.4 `memberQuotaSheet.tsx` + `teamMembersView.tsx`：保留 user 作用域单预算模型；在弹窗内展示跨团队说明「适用于该成员在所有团队的 LLM 推理」，并通过 `useGetUserQuery(member.user_id)` 的 `memberships` 展示该成员已加入的 active 团队（团队名/角色）；成员行 quota 按钮补充可读提示/aria 说明；不新增按团队额度表/配置
- [x] 4.5 i18n en/zh-CN 补齐/修正相关文案；vitest 新增/更新：VK 表单团队上下文默认值与校验（含深链预填）、memberQuotaSheet 跨团队说明与已加入团队展示；更新受影响既有用例

**涉及文件**：
- `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx`
- `ui/app/workspace/config/api-keys/page.tsx`
- `ui/app/workspace/virtual-keys/views/virtualKeysTable.tsx`、`ui/app/workspace/virtual-keys/views/virtualKeySheet.tsx`
- `ui/app/workspace/governance/teams/$teamId/members/views/teamMembersView.tsx`、`memberQuotaSheet.tsx`
- `ui/app/workspace/governance/teams/$teamId/members/views/`（如需抽取共享提示）
- `ui/components/entitySelectors/teamSelector.tsx` / `userSelector.tsx`（复用既有选择器，不手写 picker）
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/governance/`、`ui/src/__tests__/components/memberPortal/`（相关新/改用例）

**实现要点**：
- 预填 query 参数由 nuqs 管理（状态优先级：query params → local → Redux），不新增全局状态；同时服务后续 `add_vk` 深链预填。
- 团队 VK 默认 key_ids 不再 `["*"]`，与后端 `allow_all_keys` 校验一致；仅校验提交前防 400，不改变后端约束。
- S2 只改文案与展示（成员行/弹窗），保持 `applyMemberQuota` 单预算与跨团队全局语义不变。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 从团队详情点击「Create shared key」打开创建表单并预填 team owner / `team_id`（及 scope），无需手工再选；团队归属/作用域 VK 不再默认 `key_ids:["*"]`，无显式 key 时有内联提示与提交前校验。
- 成员额度弹窗明确说明跨所有团队生效并展示已加入团队；团队成员行入口可理解。
- 既有 testid 保留；build/lint/vitest/format/i18n 检查通过。

---

### Phase 5：成员门户套餐可见性——团队预算水位、有效可用模型与接入指南增强（P1/P2 · S3 + T3）

- [x] 5.1 **后端 additive（quota）**：`GET /api/member/quota` 增加 `team_scopes`（仅当前成员 active 团队；每项 `{team_id, team_name, budgets:[{id,max_limit,current_usage,reset_duration,last_reset}], rate_limit?}`，只读复用 `GetTeam` 预加载的 `Budgets`/`RateLimit`），不返回 provider key 元数据；补 handler 测试（非 active 团队不返回、无团队返回空数组）
- [x] 5.2 **后端 additive（setup-guide）**：`GET /api/member/setup-guide` 增加 `team_access`（每 active 团队 `{team_id, team_name, shared_config_ready, providers:[{provider, allowed_models, blacklisted_models}]}`）；用团队 template VK + `ListTeamModelPolicies` 复用既有派生/`TeamPolicyAllowsModel` 语义计算有效可用模型，仅输出 provider/模型约束与 `shared_config_ready`（不泄露 keys）；补 handler 测试（provider key 不泄露、策略交集/黑名单优先、legacy 无显式 key 时 `shared_config_ready=false`）
- [x] 5.3 **后端 docs 链接/接入指南字段**：`setupGuide` 的 `docs` 指向面向成员的公开文档站点（如 `https://pin-gou.github.io/celer-route/...`，不再指向 GitHub 仓库根）；保持字段名 additive 兼容，不新增配置
- [x] 5.4 前端类型与用量页：`sessionApi.ts` 补充 `team_scopes`/`team_access` 类型；`myUsageView.tsx` 在个人额度旁新增只读「团队共享预算」卡片/分组（按 active 团队展示预算水位、进度条与 reset window，`member-team-budget-*` testid），无团队/无预算时给出说明；补充 402/403 相关提示文案（团队预算耗尽/团队模型策略拦截），不改请求热路径
- [x] 5.5 前端接入指南：`setupGuideView.tsx` 展示每团队可用模型/provider 约束（空/全禁/通配符可读化，`member-setup-guide-models-*` testid），增加跳转 `/member/keys` 的创建/轮换动作按钮（`member-setup-guide-keys-link`），保留既有 `member-setup-guide-*` testid；inactive/未就绪模板给出明确提示（为 Phase 8 K3 预检提供数据）
- [x] 5.6 i18n en/zh-CN；vitest 更新/新增 member usage 与 setup guide 用例（覆盖团队预算展示、可用模型、跳转 keys、空态）；确保与目标 3 账单口径解耦（文案称「网关实际成本/预算水位」，不写死标准价账单口径）

**涉及文件**：
- `transports/celer-route-http/handlers/memberportal.go`、`memberportal_test.go`（或新增对应测试文件）
- `transports/celer-route-http/handlers/membervirtualkeys.go`（复用/导出派生辅助时）
- `ui/lib/store/apis/sessionApi.ts`
- `ui/app/member/usage/views/myUsageView.tsx`
- `ui/app/member/setup-guide/views/setupGuideView.tsx`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/memberPortal/`（新/改用例）

**实现要点**：
- 全部为 additive 字段：旧客户端忽略即可；不新建缓存、告警规则、预算表或配置开关。
- 只读复用现有 `GetTeam` 预算数据与团队模型策略/派生逻辑；严格不返回 provider key 凭证/元数据。
- `shared_config_ready` 基于「团队存在 active template 且派生后存在显式 provider keys」计算，与 Phase 8 的 409 预检保持同一判定来源。
- 文案口径避免写死目标 3 标准价账单，只描述当前预算/网关成本与团队模型约束。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Member|Test.*Quota|Test.*SetupGuide' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 成员 `/member/usage` 能看到只读的团队共享预算水位（当前/上限/窗口），并能理解 402/403 可能来自团队预算或模型策略。
- `/member/setup-guide` 能看到按团队的可用模型约束、跳转到 `/member/keys`、文档链接指向公开文档站点；不泄露任何 provider key 元数据。
- 新 additive 字段有 handler/vitest 覆盖；transports/ui 检查与 i18n 双闸门通过。

---

### Phase 6：`add_vk` 引导闭环与审批类型本地化（P1/P2 · R3 + V3）

- [x] 6.1 **后端 additive**：`keyRequestView` 增加 `virtual_key_name`（通过 `GetVirtualKey` 批量解析 distinct `virtual_key_id` 的名称/id，不返回密钥值/provider key 元数据），补 handler 测试；确认成员只能看到自己请求的关联 VK 名称
- [x] 6.2 `keyRequestDecisionDialog.tsx`：`add_vk` 审批不再用自由文本输入，改为使用 `ui/components/entitySelectors/virtualKeySelector`（受控 `value/onChange`，带 `fallbackOption` 展示已回填 id/name，必要时按申请人/团队过滤；保留 `key-request-virtual-key-id` testid 于选择器 wrapper）
- [x] 6.3 深链引导：在 `add_vk` 弹窗提供「去创建该成员/团队的 VK」入口，跳转到 `/workspace/config/api-keys?create=1&owner=user&user_id=<user_id>&team_id=<team_id>&scope_team_id=<team_id>`（复用 Phase 4 预填参数；可用新标签页/保留上下文方式避免丢失审批弹窗），文案说明批准不会自动建 VK、创建后回到审批回填
- [x] 6.4 审批记录与成员记录：`keyRequestsView.tsx` 对已决策 `add_vk`（及回填 VK 的请求）展示关联 VK 名称/ID（新增列或动作区展示，不破坏既有列/testid）；`memberRequestsView.tsx` 展示 `virtual_key_id`/`virtual_key_name` 与可读引导（如已签发链接到 `/member/keys`）
- [x] 6.5 **V3**：`keyRequestDecisionDialog.tsx` 的 `approveDesc`/`rejectDesc` 使用本地化 kind 标签（`t(keyRequestKindLabelKey(request.kind))` 或拆分文案占位符传本地化值），en/zh-CN 不再显示原始 `extend_quota`/`add_vk`；保留弹窗与按钮 testid
- [x] 6.6 i18n en/zh-CN 新增/修正文案；vitest 更新 `keyRequestDecisionDialog.test.tsx`（选择器、深链 query、本地化 kind）并补审批列表/成员申请记录展示用例

**涉及文件**：
- `transports/celer-route-http/handlers/keyrequests.go`、`keyrequests_test.go`
- `ui/lib/store/apis/keyRequestsApi.ts`（类型增加 `reset_duration`/`virtual_key_name`）
- `ui/app/workspace/governance/key-requests/views/keyRequestDecisionDialog.tsx`、`keyRequestsView.tsx`
- `ui/app/member/requests/views/memberRequestsView.tsx`
- `ui/components/entitySelectors/virtualKeySelector.tsx`（复用，必要时仅补兼容 props，不破坏其它调用方）
- `ui/lib/utils/keyRequestDisplay.ts`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/governance/keyRequestDecisionDialog.test.tsx`、`ui/src/__tests__/components/memberPortal/`（相关用例）

**实现要点**：
- 坚持「不自动建 VK」取舍：深链仅预填创建表单，不新增审批自动副作用。
- 类型选择器必须使用 `ui/components/entitySelectors/`；不手写 picker、不新增依赖。
- `virtual_key_name` / 成员展示为 additive，不裁剪既有响应字段。
- 弹窗描述 `kind` 在 en/zh-CN 均本地化，避免中英混杂原始值。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*KeyRequest|Test.*Approve' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 管理员在 `add_vk` 审批弹窗可用 `VirtualKeySelector` 选择/回填 VK，并有可用的预填建 VK 深链；审批后队列与成员「我的申请」均能看到关联 VK 名称/ID。
- 审批/拒绝弹窗描述中的类型为本地化标签（en/zh-CN）；既有 testid 保留。
- transports/ui 测试与 i18n 双闸门通过。

---

### Phase 7：团队模型策略与预算语义打磨（P2 · R7 / K1 / K2 / V1 / V2 / R10）

- [x] 7.1 **R7**：移除 `teamModelPoliciesSection.tsx` 硬编码 `ALL_PROVIDERS`；候选 provider 由 `useGetProvidersQuery()`（已配置/自定义 provider）与当前团队共享模板 VK 的 provider（`useGetVirtualKeysQuery({team_id})`）并集生成，支持自定义/未列出 provider 的自由输入入口；保留 `team-policy-add-provider` / `team-policy-add-submit` testid；更新 `teamModelPoliciesSection.test.tsx`
- [x] 7.2 **K1**：`onSave` 检查 `submit` 返回值，仅成功时清除 `editing[p.id]`；失败时保留编辑内容并展示行内错误（不丢输入），成功重试后清除；补充 testid 与 vitest 用例（422 失败保留编辑态）
- [x] 7.3 **K2**：删除策略前增加确认对话框，说明删除会放宽团队模型 ACL；确认后调用删除 mutation；保留 `team-policy-delete-{provider}` 触发按钮 testid 并新增确认弹窗 testid；补 vitest
- [x] 7.4 **V1**：修正 `d6Guard` 兜底 toast 本地化——将本地化函数（`t`）传入或在调用处使用 `t("teams.teamPolicies.d6AutoFillWarning")`，`toaster.warning` 不再输出原始 i18n key；更新导出函数签名与测试；确认 en/zh-CN 该 key 均存在
- [x] 7.5 **V2 / R10**：修正文案与注释——`teams.teamPolicies.subtitleDesc` 英文「union」改为「intersection」与中文/AI 实际交集语义一致；`teams.budget.description` 改为准确说明团队预算/限流在团队层级统一生效、成员密钥不覆盖；在团队共享密钥区域/说明中明确「模板 VK / ProviderConfig 的预算/限流不会复制到成员派生 VK」（同步 `membervirtualkeys.go` 注释），不改变派生行为；en/zh-CN 同步
- [x] 7.6 i18n en/zh-CN 补齐/修正；更新/新增 vitest（provider 数据源、K1/K2、d6Guard 本地化、文案断言）

**涉及文件**：
- `ui/app/workspace/governance/teams/$teamId/views/teamModelPoliciesSection.tsx`
- `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx`（共享密钥区提示）
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/governance/teamModelPoliciesSection.test.tsx`（及新用例）
- `transports/celer-route-http/handlers/membervirtualkeys.go`（仅注释澄清预算/限流不继承语义）

**实现要点**：
- provider 选项只从现有 provider API/团队模板数据生成，不再维护第二份硬编码清单；不新增接口/配置。
- K1/K2 只改交互与状态处理，不改变后端策略校验与交集规则。
- V2/R10 以文案、注释、文档澄清为主，不改「团队预算只在 team 级生效、派生 VK 不继承模板预算/限流」的行为，避免重复预算/限流副作用。
- 保留所有既有 `team-policy-*` testid；新增交互元素补 testid。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`

**验收标准（DoD）**：
- 模型策略新增下拉包含已配置/自定义 provider（含非原 20 个白名单的 provider），不再依赖硬编码数组。
- 保存失败保留编辑态并显示行内错误；删除策略有确认；d6 兜底 toast 为可读本地化文案。
- 文案准确表达交集规则与团队级预算/限流语义（en/zh-CN 一致），共享密钥区提示模板预算/限流不继承给成员派生 VK。
- UI 测试与 i18n 双闸门通过。

---

### Phase 8：成员密钥生命周期、加入选择器与模板预检打磨（P2 · R6 / T2 / K3）

- [x] 8.1 **R6 后端**：`GET /api/member/virtual-keys` 保持 `virtual_keys` 仅 active 且未过期（兼容现有 E2E/行为）；增加 additive `inactive_virtual_keys`（本人已停用/已过期 VK，字段 `id/name/team_id/scope_team_id/team_name/is_active/expires_at/updated_at/status`，`status` 为 `disabled`/`expired`；仍不返回密钥值与 provider key 元数据）；补 handler 测试（active 列表不变、inactive 分区正确、不越权返回他人 VK）
- [x] 8.2 **R6 前端**：`sessionApi.ts` 类型增加 `inactive_virtual_keys`；`myKeysView.tsx` 增加只读「已停用 / 已过期」分区或折叠说明（本地化状态、原因说明不可在成员端重新启用，可创建新 key），保留既有 `member-keys-*` active 行 testid 与行为（停用后仍从 active 列表消失）；补 vitest
- [x] 8.3 **T2 后端**：`GET /api/member/teams` 过滤掉 `invited` 状态的 membership（仅返回无 membership 或 `removed` 的团队，避免选择后 409）；更新注释与 `memberteams_test.go`（新增 invited 被排除用例；保留 active 被排除/removed 可申请/空数组契约）；`join_team` submit/approve 既有语义不变
- [x] 8.4 **K3 后端**：`membervirtualkeys.go` 在派生 provider configs 后过滤掉无显式 keys 的配置（例如 legacy `allow_all_keys=true` 模板派生出 `AllowAllKeys=false` 且 `Keys=[]` 的 deny-all 配置）；若过滤后为空或不含可用 keys，在创建前返回 409 和可读消息（提示管理员为团队共享密钥补显式 provider keys），不创建 VK；补 handler 测试（legacy 模板 409、无 VK 落库、正常显式 keys 仍 201、混合配置只保留可用 provider 或按定义处理）
- [x] 8.5 **K3 前端预检**：`createMemberKeySheet.tsx` 接入 `useMemberSetupGuideQuery()` 的 `team_access`（Phase 5 的 `shared_config_ready`），对所选/唯一团队为 false 时禁用提交并展示行内说明（管理员需先修复团队共享配置）；保留 409 映射兜底与既有 testid；补 vitest
- [x] 8.6 i18n en/zh-CN；更新/新增 vitest（myKeysView inactive 分区、createMemberKeySheet 预检/409 文案）

**涉及文件**：
- `transports/celer-route-http/handlers/memberportal.go`、`memberportal_test.go`
- `transports/celer-route-http/handlers/membervirtualkeys.go`、`membervirtualkeys_test.go`
- `transports/celer-route-http/handlers/memberteams.go`、`memberteams_test.go`
- `ui/lib/store/apis/sessionApi.ts`
- `ui/app/member/keys/views/myKeysView.tsx`、`createMemberKeySheet.tsx`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/memberPortal/myKeysView.test.tsx`（及相关新用例）

**实现要点**：
- 不提供成员端重新启用/轮换停用 key；inactive 仅只读展示，不改变既有 active 列表与 E2E 行为。
- `GET /api/member/teams` 仅过滤语义调整，响应 shape 保持 `{teams:[{id,name}]}`。
- K3 后端拒绝与前端预检共享 Phase 5 `shared_config_ready` 判定，防止创建出「201 成功但永远调不通」的 VK。
- 不裁剪已有成员端点字段；不新增配置/开关。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Member|Test.*VirtualKey|Test.*Derive' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 成员密钥页保留 active 列表并在只读分区展示已停用/已过期 key（状态与不可重启用说明）；原有停用后从 active 列表隐藏的行为不变。
- 可加入团队选择器不再展示 `invited` 团队。
- legacy `allow_all_keys` 模板无法创建出 deny-all 成员 VK（后端 409、前端预检提示）；显式 provider keys 的正常模板仍可创建。
- transports/ui 测试与 i18n 双闸门通过。

---

### Phase 9：审批队列 `kind` 服务端过滤与团队导航收尾（P2 · R8 + T1）

- [x] 9.1 **R8 后端**：`ConfigStore.ListKeyRequests` 增加可选 `kind` 参数（同步 `framework/configstore/store.go`、`rdb.go`、`rdb_phase2_test.go`、handler fake 及 `lib/config_test.go` mock 等所有实现/调用方）；`rdb.go` 中 `kind != ""` 时 `Where("kind = ?", kind)`，确保 `total` 与分页在过滤后准确；`keyrequests.go` 的 `listAll` 读取可选 `kind` 查询参数（非法值可 400 或忽略，需明确并在测试中固定行为）；`listMine` 保持兼容（可传空或同样支持）；补 handler + store 测试（kind + status/team/user 组合、total/offset 正确）
- [x] 9.2 **R8 前端**：`keyRequestsView.tsx` 移除对当前页结果的客户端 `.filter(kind)`，直接使用服务端返回列表（`kind` 已在请求参数中）；确认分页总数/offset 随筛选更新；保留 `key-requests-kind-filter` 等 testid；补 vitest/mock 或断言
- [x] 9.3 **T1 导航**：`teamDetailView.tsx` 的返回按钮与错误态返回目标从 `/workspace/config/api-keys` 改为 `/workspace/governance/teams`（保留 `team-detail-back` / `team-detail-back-redirect` testid）；新增团队详情到成员管理、模型策略、共享 key、成员用量、按团队预筛审批队列的互链（至少「查看该团队成员申请」→ `/workspace/governance/key-requests?team_id=<teamId>`）
- [x] 9.4 **T1 队列预筛**：`keyRequestsView.tsx` 使用 nuqs 读取 `team_id` 查询参数并参与 `params`（状态优先级 query params），显示可清除的团队筛选提示；保留既有筛选/分页 testid；必要时支持从审批队列跳转团队详情
- [x] 9.5 i18n en/zh-CN 新增导航/筛选文案；vitest 新增/更新（团队详情返回目标与互链、队列 `team_id` query 预筛、kind 过滤请求参数与分页）；更新受影响的既有测试

**涉及文件**：
- `framework/configstore/store.go`、`framework/configstore/rdb.go`、`framework/configstore/rdb_phase2_test.go`
- `transports/celer-route-http/handlers/keyrequests.go`、`keyrequests_test.go`
- `transports/celer-route-http/lib/config_test.go`（mock 签名同步）
- `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx`
- `ui/app/workspace/governance/key-requests/views/keyRequestsView.tsx`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/governance/`（新/改用例）

**实现要点**：
- `kind` 过滤必须在 SQL 层完成，修复「当前页客户端过滤导致假空/跨页遗漏」；接口签名内部调整需同步所有 fake/mock 实现，保持其他筛选语义不变。
- 队列团队预筛使用 nuqs query params（可分享/刷新保留），不引入新全局状态。
- 修复返回目标与补充互链，保留既有 testid；不删除已有路由。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*KeyRequest' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*KeyRequest' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 管理员按 `kind` 筛选审批队列由服务端过滤，分页 `total`/offset 与结果一致，不再出现整页假空或跨页遗漏。
- 团队详情返回箭头指向团队列表；团队详情可直达按团队预筛的审批队列与成员管理；审批队列支持 `team_id` 查询预筛并可清除。
- framework/transports/ui 测试与 i18n 双闸门通过。

---

### Phase 10：E2E 扩展、local 运行时验证与文档同步

- [x] 10.1 **E2E 扩展**：更新 `tests/e2e/features/member-portal/member-requests.spec.ts`（及必要的 `member-portal.spec.ts`、governance flow 用例）：
  - `extend_quota` 完整往返：成员查看当前额度/新总额并提交 `reset_duration` → 管理员审批弹窗预填预算与窗口 → 批准 → 成员 `/member/usage` 看到额度更新；覆盖「请求带预算但管理员 no-grant」的弹窗警告/`member_quota_applied:false` 感知（可 API/UI 组合断言）
  - `add_vk` 引导：成员提交 → 管理员弹窗展示 `VirtualKeySelector` 与预填建 VK 深链 query → 审批回填 → 成员申请记录展示关联 VK id/name
  - `removed` 重新加入：成员退出/被移除后提交 `join_team` → 管理员批准 → 成员团队恢复 active；成员门户退出团队按钮 + 确认流程（团队作用域 key 停用）
  - 成员可见性：`/member/usage` 团队预算卡片、`/member/setup-guide` 可用模型/跳转密钥/文档链接；必要时在 `tests/e2e/core/fixtures/member.fixture.ts` 补充团队预算/共享配置 helper 与清理（payload 用对象字面量，禁止 marshal map 重排字段）
- [x] 10.2 **local 运行时验证（hooks 唯一入口）**：
  - `export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-team-quota"`
  - 执行 prepare_env（若 `describe_env` 确认已就绪可跳过重复 prepare）：
    `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --action prepare_env --wait-for-completion`
  - 代码已在前面阶段改完，按 hooks 协议依次重启两个角色并健康检查（全部经 `pg-invoke-hook.py`，禁止直接 `bash .pg/hooks/*.sh`）：
    - `celer-route-api` / `celer-route-api-1`：`stop` → `start` → `health_check`（必要时 `PATH=/usr/local/go/bin:$PATH`）
    - `ui-dev` / `ui-dev-1`：`stop` → `start` → `health_check`
  - 运行时冒烟：admin 建团队 + 共享 VK + 邀请接受成员 → 成员提交 `extend_quota`（带 `reset_duration`）→ 管理员审批预填并批准 → 成员 `/member/quota`、`/member/usage`、`/member/setup-guide` 验证新字段；成员退出团队/removed rejoin；owner 最后守卫 409；add_vk 深链预填与回填展示；确认无 404/401 误跳转与异常 console 错误；结果写入阶段完成说明（不提交临时日志）
- [x] 10.3 **跑 E2E**：在 local 环境运行 `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=member-portal`；必要时补跑受影响 governance flow；确认新/旧用例全绿
- [x] 10.4 **文档同步**：更新 `docs/team/status.md`（`key_requests.reset_duration` 列/迁移、`join_team` 恢复 removed、`leaveTeam` 最后 owner 409、`GET /api/governance/key-requests` 的 `kind` 过滤、成员端点新增 `team_scopes`/`team_access`/`inactive_virtual_keys`/`virtual_key_name`、模板预算语义、`invited` 排除、R9 仍留目标 5）；同步 `docs/team/README.md` 中目标 2 业务流程/取舍说明（`extend_quota` 新总额语义、add_vk 引导仍不自动建 VK、成员退出团队与最后 owner 约束），保持与代码一致
- [x] 10.5 收尾验证：`cd ui && npm run format && npm run i18n:check`；确认工作区无未提交临时日志/无关文件，按阶段规范提交最后 1 个 commit

**涉及文件**：
- `tests/e2e/features/member-portal/member-requests.spec.ts`、`member-portal.spec.ts`（及如需要的 `tests/e2e/features/governance/*`）
- `tests/e2e/core/fixtures/member.fixture.ts`（必要时）
- `docs/team/status.md`、`docs/team/README.md`
- 临时冒烟脚本不提交；本阶段提交仅含测试、文档与必要 fixture 改动

**实现要点**：
- E2E 复用现有 `member.fixture.ts` 与真实成员登录/管理员会话 helper，不新增测试基础设施；所有新增交互元素有稳定 `data-testid`，不删改既有 testid。
- 运行时验证必须遵守 hooks 协议与 session 复用，改代码后必须 stop/start（或 restart）→ health_check → 再验证；准备环境使用 `local` + `prepare_env`。
- 文档同步记录新增字段/行为与仍保留的边界（R9、目标 3/4/5 范围），不夸大为已实现标准价账单/告警。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui e2e`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=member-portal`
- 运行时 hooks（前置 `export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-team-quota"`）：
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --action prepare_env --wait-for-completion`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role celer-route-api --instance celer-route-api-1 --action stop`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role celer-route-api --instance celer-route-api-1 --action start`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role celer-route-api --instance celer-route-api-1 --action health_check`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role ui-dev --instance ui-dev-1 --action stop`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role ui-dev --instance ui-dev-1 --action start`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role ui-dev --instance ui-dev-1 --action health_check`

**验收标准（DoD）**：
- E2E 以真实成员/管理员身份覆盖 `extend_quota` 完整往返、`add_vk` 引导、removed 重新加入/退出团队、成员可见性等新流程；旧未登录重定向与既有用例保持通过。
- `local` 环境按 hooks 协议完成 `prepare_env`（或确认就绪）→ `stop` + `start` → `health_check`（9080/3008 返回 200）→ 冒烟验证通过，结果记录在阶段完成说明中。
- `docs/team/status.md` 与 `docs/team/README.md` 与当前实现一致（含新字段/约束/仍未实现边界）；`cd ui && npm run format && npm run i18n:check` 通过；工作区无未提交临时日志，最后 1 个 commit 仅含本阶段测试/文档改动。

**Phase 10 完成说明**：
- **10.1 / 10.3**：扩展 `tests/e2e/core/fixtures/member.fixture.ts`（`createTeam` 支持团队 `budgets`、`provisionMember.teamBudgets`、`createMemberKeyViaApi`、`snoozeOnboardingWidget`）与 `tests/e2e/features/member-portal/member-requests.spec.ts`，覆盖：`extend_quota` 表单当前额度/新总额与 `reset_duration` 提交 → 管理端弹窗预填并直接批准生效 → 成员 `/member/usage` 与 `/api/member/quota` 看到新额度/`team_scopes`；带预算但 no-grant 的弹窗警告、`member_quota_applied:false` 与额度未变；`add_vk` 弹窗 `VirtualKeySelector` + `create=1&owner=user&user_id&team_id&scope_team_id` 深链 + 审批回填 VK id/name（管理端与成员申请记录均展示）；成员门户退出团队确认、团队作用域 key 停用（含 `inactive_virtual_keys`）、removed 重新 `join_team` 申请批准恢复 active member 且旧 key 保持停用；最后一名 active owner 退出返回 409；成员可见性（`/member/usage` 团队预算 `$500` + 402/403 提示、`/member/setup-guide` `team_access` 模型约束/密钥跳转/公开文档链接）。`BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=member-portal` → **16 passed**（含旧未登录重定向、邀请接受、成员 journey、原 join_team 用例）。
- **10.2**：session `2026-12-24-team-ux`；`pg-invoke-hook.py --env local --action prepare_env --wait-for-completion` 通过（provider/key/routing-rule/model-config 种子校验通过）；按 hooks 协议对 `celer-route-api`/`celer-route-api-1` 与 `ui-dev`/`ui-dev-1` 依次 `stop` → `start` → `health_check` 均通过（9080 `/health` 与 3008 `/` 均 HTTP 200）。运行临时 Playwright 冒烟脚本（`/tmp/opencode/smoke-team-quota.cjs`，未提交、未落库）：admin 登录建团队（预算 `500/1M`）+ 团队共享模板 VK + 生成/接受邀请 → 成员 UI 登录并创建 key → 成员 UI 提交 `extend_quota`（`budget_limit=120`、`reset_duration=1M`）→ 管理员 UI 弹窗确认预填 `120` 后批准（`member_quota_applied=true`）→ 成员 `/api/member/quota`（scopes + team_scopes）、`/member/usage`（个人 `$120.0000` + 团队 `$500.0000` + 402/403 提示）、`/member/setup-guide`（`team_access`、`shared_config_ready=true`、模型约束、密钥跳转、docs=`https://pin-gou.github.io/celer-route/`）全部通过 → 成员提交 `add_vk`，管理员弹窗深链 query 匹配、VK 选择器选中并回填、成员申请行显示 key 名称/ID → 成员门户退出团队（返回 `disabled_virtual_keys` 含该 key，旧 key 进入 `inactive_virtual_keys/disabled`）→ 成员选择器重新选择 removed 团队提交 `join_team`，管理员批准后恢复 active member 且旧 key 未自动恢复 → 另一团队唯一 owner 调用 `DELETE /api/member/teams/{id}` 返回 409 且消息含 `last active team owner`。冒烟结果 `SMOKE_OK`，`unexpected HTTP`、`pageerror`、console error 均为空；所有临时资源已清理，脚本与日志未提交。
- **10.4**：同步 `docs/team/status.md`（`key_requests.reset_duration` 列/迁移 `add_key_request_reset_duration_column`、`join_team` 恢复 removed/`invited` 409、`leaveTeam` 最后 owner 409、`GET /api/governance/key-requests` 的 `kind` 服务端过滤、成员端点 `team_scopes`/`team_access`/`inactive_virtual_keys`/`virtual_key_name`、模板预算/限流不继承、`invited` 排除、R9 仍留目标 5、地雷更新）与 `docs/team/README.md`（目标 2 流程：`extend_quota` 覆盖为新总额且跨团队、`add_vk` 引导仍不自动建 VK、成员退出团队/最后 owner 约束、成员门户可见性与预检路径、刻意取舍）。
- **10.5**：`cd ui && npm run format && npm run i18n:check` 通过；`npm run lint` 0 errors（既有 warnings）；`npm run build`（含 typecheck）通过。`npx vitest run`：1139 passed，2 failed 均为本阶段未改文件的既有环境/仓库问题（`ui/lib/enterprise-stripping.test.ts` 期望 `ui/app/workspace/alerting` 不存在但仓库存在该目录；`ui/app/workspace/logs/views/logsVolumeChart.test.tsx` 时区相关期望 `21:13` 实得 `05:13`）。工作区仅本阶段 4 个测试/文档文件改动，未提交临时日志，提交为 1 个中文 commit。
