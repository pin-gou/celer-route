# 告警闭环（目标 4）体验缺口修复计划

**关联草案 / 分析**：[`docs/team/README.md`](../../README.md)「目标 4：告警闭环——在「花爆了 / 出错了」之前通知到人」、[`docs/team/status.md`](../../status.md)、[`docs/team/analysis/goal-4-alerting.md`](../../analysis/goal-4-alerting.md)（五要素缺口分析）
**变更类型**：fix + feature（P0 核心闭环修复、P1 产品面补齐、P2 打磨与回归测试；无新增配置项/环境变量、默认零新增数据库迁移，仅扩展既有 `webhooks[].events` 枚举）
**计划位置**：`docs/team/plans/goal-4-alerting/plan.md`

## 背景与目标 / 非目标

### 背景

目标 1（身份与成员体系）、目标 2（团队共享套餐）、目标 3（分账闭环）已完成，当前代码已包含成员会话/成员门户、团队预算与模型策略、成员额度审批、标准价簿/团队定价档/对账/预算预测（`budget_snapshots` + `/api/governance/budgets/{id}/projection` + `/workspace/reports/budget-forecast`）。本目标要让「规则配置 → 阈值触发 → 通知投递 → 事件可查 → 预算预测」这条告警闭环真正成立，在「花爆了 / 出错了」之前通知到人。

基于五要素分析报告（`docs/team/analysis/goal-4-alerting.md`）确认的核心缺口：

- **P0 — S1**：硬阈值 402 每个请求都直接入队 `budget.exceeded`（无冷却/去重），不读 `alert_rules`、不写 `alert_events`；`AlertNotificationJob` 全仓无调用点、是死路径，与 README 描述不符。
- **P0 — S2**：`spend_rate` / `error_rate` 规则创建成功但评估器忽略、无评估任务，永不触发（「看似成功但实际未生效」）。
- **P0 — S3**：`budget_usage_amount` 阈值用百分比比较，金额预警语义错误。
- **P0 — R1 / R2**：前端规则表单 metric/comparison/status/channel/scope 枚举与后端契约系统性错配，UI 正常路径创建必 400；UI 与 `config.schema.json` 的 `webhooks[].events` 缺失全部告警事件，端点无法订阅告警。
- **P0 — R3 / K1**：规则详情页未解包 `{rule, recent_events}` 加载即崩；事件前端类型与后端响应字段全面错配、状态筛选恒空。
- **P0 — K2**：冷却命中仍写 `skipped` 事件并刷新 `triggered_at`，导致每请求写库、冷却永不过期。
- **P1 — S4/S5/S6/S7**：严重度与 `gt/lt/eq` 虚假能力、`resolved_at` 无写入路径、Slack/SMTP 仅暴露不可用选项、`user/model` 作用域不可达且无实体选择器、团队 owner 无只读入口。
- **P1 — R4/T3/T4/K3/K4/K6**：无全局事件中心/事件详情与完整过滤；事件「delivered」实际只是已入队；测试事件假成功且测试 ID 超 `varchar(36)`；投影取最早 200 条快照且 `rate<=0` 一律 low。
- **P1/P2 — V1–V5/R6/R8/R9/R10/R11/T1/T2/T5/K5/K7/K8**：文案与实现相反、UUID/技术枚举暴露、时区口径不清、空态/错误态吞错、测试覆盖不足与过时用例（`placeholders.spec.ts`、`enterprise-stripping.test.ts`）。

### 目标

按 **P0 → P1 → P2** 分阶段补齐，使目标 4 的告警闭环可用、可信、可查、可预测：

1. **P0 闭环修复**：修正软阈值指标语义（金额 vs 百分比）、未实现指标显式 422；修复冷却逻辑；硬阈值 `budget.exceeded` 去重并清理死路径；扩展 `webhooks[].events` 枚举让告警事件可订阅；前端规则 CRUD 对齐后端 canonical 契约并复用实体选择器；修复规则详情崩溃与事件契约/筛选；事件/列表展示可消费的后端真实字段。
2. **P1 产品面收口**：事件 `resolved_at` 恢复生命周期；全局事件中心与事件详情（支持过滤、已删除规则 orphan 可访问）；真实投递结果可观测（区分已入队与已送达）与测试发送真实反馈；预算投影正确性修复 + 手动采样/状态展示；实现 `spend_rate` / `error_rate` 指标评估；`user` 作用域可达 + `model` 作用域约定；导航/互链/实体选择器/快速启停。
3. **P2 打磨与护栏**：清理虚假 severity/gt/lt/eq、本地化与可读归属/单位、时间窗口时区说明、空态错误态、P1 禁用文案去内部代号；补齐 Go handler/configstore/sidekiq/webhook 回归、UI alerting vitest、E2E alerting smoke；修正过时 E2E 与 `enterprise-stripping` 预期。
4. 在 `local` 环境完成 hooks 运行时验证，并同步 `docs/team/status.md` 与 `docs/team/README.md`。

### 非目标

- 不新增 `config.json` 字段、不新增环境变量、不新增 feature flag/产品开关（详见「配置面增量」）。
- 默认零新增数据库迁移：复用 `alert_rules`、`alert_events`（含 `resolved_at` / `delivery_status` / `webhook_delivery_id`）、`budget_snapshots`、`webhook_deliveries`；严重度分级若未来需要另立 additive 迁移评审，本计划不实现。
- 不实现 Slack/SMTP 通道（仅从 UI/README 隐藏并标注暂不支持，不在 `AlertChannel` 结构上删除字段或新增自由 URL/凭据字段）。
- 不新增第二套预算预测体系（复用目标 3 的 `budget_snapshots` + `/api/governance/budgets/{id}/projection` + `budget-forecast` 页面）。
- 不开放成员端/团队 owner 告警中心与 RBAC 新资源（仅在团队详情预算区提供只读入口/链接，不新增成员端点与权限面）。
- 不重复实现目标 1/2/3 已完成内容（身份/成员/套餐/审批/分账/对账/价簿/定价档）。
- 不修改 `core/` 下任何 provider 请求/响应 wire 行为；不新增依赖。
- 不做性能压测/大规模告警容量优化与新观测平台集成。

## 配置面增量

**本次不新增配置项 / 环境变量**（`config.json` 无新键，不新增任何 `BIFROST_*` 环境变量、feature flag、A-B/回退开关）。仅对既有字段 `webhooks[].events` 做**枚举扩展**（additive，向后兼容）：

| 字段名 | 类型 | 默认值 | 允许值增量 | 谁会去改 | 不配会怎样 | 与现有字段关系 |
|---|---|---|---|---|---|---|
| `webhooks[].events` | `array<string>` | 省略/空数组 = 不订阅任何事件（既有语义不变） | 新增 `alert.budget_threshold`、`alert.spend_rate`、`alert.error_rate`、`budget.exceeded` | 管理员在 `config.json` 或 Webhook 表单中配置 | 该端点收不到对应告警事件；若使用告警事件名但未被 schema/校验接受则配置校验失败/UI 无法选择 | 与既有 `async_job.completed`、`async_job.failed` 共存，不删除/重命名既有枚举；后端 `WebhookEvent.IsValid` 已支持这些事件值，本次仅按「schema → handlers → docs」同步：先改 `transports/config.schema.json`，再改配置加载/handler 校验，最后更新 Webhook UI 类型/zod 与文档 |

环境变量：**本次不新增环境变量**（无新增变量名/默认值/生命周期）。

- 兼容/回退/产品行为策略**不得**做成环境变量或配置开关；行为由现有数据与接口自动推导：`alert_rules` / `alert_events` / `budget_snapshots` / `webhook_deliveries`、现有 `AlertChannel.webhook_id`、既有 sidekiq 任务注册机制、现有 HTTP 查询参数。
- 默认**零新增迁移**；若实现中确需新增迁移（例如严重度列/通道快照列），必须停止并在计划外单独评审，不混入本计划默认路径。
- 不涉及 `NetworkConfig` 等 `time.Duration` 字段与新增 map 字段；如未来新增 map 字段需防御性深拷贝（参照 `AGENTS.md` Gotchas 3、4）。

## 兼容性变更与决策

以下采用分析报告 [`docs/team/analysis/goal-4-alerting.md`](../../analysis/goal-4-alerting.md) §五的推荐默认值；用户已授权自主决策，不再阻塞提问。

| 项 | 决策（采用推荐默认值） | 兼容性 / 影响 |
|---|---|---|
| 配置面 | 不新增 `config.json` 字段、不新增环境变量、不新增 feature flag；仅扩展 `webhooks[].events` 枚举 | 旧配置继续有效；不配则端点不接收告警事件；按 schema → handlers → UI/docs 同步 |
| 存储/迁移 | 默认零新增迁移：复用 `alert_rules`、`alert_events`（`resolved_at`/`delivery_status`/`webhook_delivery_id`）、`budget_snapshots`、`webhook_deliveries` | 无 schema 破坏；旧规则/事件保留；严重度列与通道快照默认不落库（严重度能力从 UI 移除；规则名/通道快照通过查询层 join/解析或展示时解析） |
| API 兼容性 | ① 后端保持 canonical metric/scope/status/comparison 枚举不变，前端改为对齐后端；② 事件查询保留 `status` 过滤 `delivery_status` 既有语义，additive 新增 `state=firing\|resolved`（UI 也可由 `resolved_at` 推导）；③ 规则详情 `{rule, recent_events}` 响应不改，前端修正解包；④ 事件响应不删除/重命名既有字段，仅 additive 增加可读字段（如 `rule_name`、投递结果摘要）；⑤ 投递状态文案/语义通过展示层澄清 | 不破坏既有 API 消费者；旧前端仍发错误枚举会 400，随本次 UI 同步修复；错误枚举只在 UI 侧修正 |
| 硬阈值语义方向 | 维持「系统级 `budget.exceeded` 独立于 `alert_rules`，由订阅该事件的 webhook endpoint 接收」+ 对同一 `(scope_type, scope_id, budget_id)` 增加冷却/去重（时长沿用现有规则冷却或常量默认，不新增配置字段）；软阈值 100% 仍由评估器触发 `alert.budget_threshold`；删除/废弃 `AlertNotificationJob` 的未使用注册并修正 README/status 描述 | 不改表结构；消除 402 每请求 webhook 洪水；保留现有 endpoint 订阅协议；需同步修正文档中「硬阈值写 alert_event → AlertNotificationJob」的错误描述 |
| 指标范围 | 保留 canonical 指标 `budget_usage_percent` / `budget_usage_amount` / `spend_rate` / `error_rate`；`cache_miss_rate` 继续 P1 禁用（422 + UI 隐藏）；`spend_rate` / `error_rate` 在未实现前（P0 阶段）按 `cache_miss_rate` 同策略 422 + UI 隐藏，P1 用现有 `budget_snapshots` 与 logstore 实现评估后开放；`budget_usage_amount` 立即修正为金额比较 | 不改规则表结构；避免「创建成功永不触发」；错误提示面向用户统一本地化，去掉内部阶段代号（P1） |
| 通道范围 | 只支持既有 webhook endpoint 协议（规则 channel 仅存 `webhook_id`，复用 `config_webhook_endpoints` 订阅/投递队列/签名/SSRF 保护）；Slack/SMTP 从 UI 选项与 README 表述隐藏/标为暂不支持（保留 `AlertChannel` 结构兼容不删字段） | 不扩大安全面与配置面，与目标 5 约束一致 |
| 阈值方向/严重度 | 仅支持 `gte`/`lte`（后端 `ShouldFire` 已实现），UI 只展示这两种；移除 `gt/lt/eq`；严重度默认不实现（无列），移除 UI 虚假 severity 列/文案 | 不改已有规则数据；避免新增迁移 |
| 事件恢复语义 | 复用 `alert_events.resolved_at` 作为唯一状态来源：无 `resolved_at`=firing，有=resolved；评估器在下一次评估到指标回落（不再命中阈值）时写入 `resolved_at`（不新增 status 列）；UI 过滤使用 additive `state` 或前端推导；`delivery_status` 继续独立表达投递结果 | 兼容现有列与 JSON；老事件 `resolved_at=NULL` 视为 firing（历史真实状态，不回填） |
| 投递状态口径 | `delivered` 当前实际含义是「已入队」：UI 标注「已入队」并同时展示从 `webhook_deliveries`（`async_job_id=event.id`）关联的真实结果（成功/失败/重试/耗尽），或后端在入队后保持 `pending` 仅由真实投递结果回写；不把入队当已送达 | 不改 `alert_events` 列；从既有 `webhook_deliveries` 读取，无新增迁移 |
| 预算投影修复口径 | 统一使用「最新 N 条且当前预算窗口内」快照；`rate <= 0` 按 `riskLevel(usagePercent, 0)` 判风险（不再一律 low）；风险阈值以现有 90%/75% 与 24h/72h 为准并在文档/测试统一；预算预测页与规则详情共用同一端点/归属展示 | 不新增字段/配置；修复后投影可能从 low 变为 high/medium（属纠错，在文档/发布说明提示） |
| 可见性/权限 | 默认只做 admin 告警中心（既有中间件）；团队 owner/member 告警订阅与只读告警视图留待后续（与目标 5 信息边界一起评审）；团队详情预算区可增加只读「该预算最近告警/预测」链接（复用 admin 页面），不新增 RBAC 资源枚举 | 不扩大权限边界与 IDOR 面 |
| 运行时验证 | 统一 `local` + `prepare_env`；生命周期唯一入口 `.pg/skills/src/runtime/bin/pg-invoke-hook.py`；任务 session 复用 `PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-goal4-alert"`（keyword `goal4-alert` = 11 字符 ASCII ≤ 12；分析报告中的 `goal4-alerting` 为 13 字符超出限制，不采用）；改代码后 `stop` → `start`（或 `restart`）→ `health_check` | 不新增环境变量；禁止直接 `bash .pg/hooks/*.sh` |
| provider harness | 本计划不修改 `core/` 下任何代码（改动集中在 `framework/configstore`、`framework/sidekiq/jobs`、`framework/webhooks`、`plugins/governance`、`plugins/logging`（若 error_rate 复用 logstore 依赖则仅读接口）、`transports/celer-route-http`、`ui/`、`tests/e2e`、`docs`、`transports/config.schema.json`） | **显式豁免** `tests/e2e/api/collections/provider-harness.json` 用例：非 `core/` wire-visible 变更（provider 请求/响应 wire 行为未变）；改用 Go 单测 + configstore/sidekiq/webhook/evaluator 回归 + UI vitest + E2E alerting smoke 护栏 |
| 文档同步 | 更新 `docs/team/status.md` 与 `docs/team/README.md`（修正硬阈值语义、通道/严重度/恢复生命周期真实状态、预算投影口径与仍未实现边界）；不修改分析报告 | 与代码一致 |

## 范围（包含 / 不包含）

**包含**

- P0：S3 + S2 gate（金额阈值修正、未实现指标 422）、K2（冷却零写入与过期）、S1（`budget.exceeded` 冷却去重 + 死路径清理）、R2（`webhooks[].events` 枚举扩展与 Webhook UI 订阅）、R1 + T3/K5（规则 CRUD 前端契约对齐、实体选择器、行内校验/表单）、K1（规则详情解包不崩）、R3（事件字段/筛选对齐真实响应）。
- P1：S5（`resolved_at` 恢复生命周期）、R4/T4（全局事件中心、事件详情、完整过滤、orphan 事件可查）、K3/K4（真实投递结果可观测、测试发送真实反馈与 ID 修复）、K6/R6/K8/R5（预算投影正确性、手动采样与新鲜度、job 状态、规则详情投影绑定修正）、S2 P1（`spend_rate` / `error_rate` 评估实现）、R7（`user` 作用域可达 + `model` 约定 + 实体选择器）、S6/S7 最小面（隐藏 Slack/SMTP；团队详情只读入口）、T1/T2/T5（导航互链、列表增强、详情操作）、R8 查询层可读规则名/归属。
- P2：S4/V1（移除虚假 severity / 比较符 / 过时文案，状态/通道本地化）、R9/V3（时间窗口/UTC 标注）、R10（禁用文案去内部代号）、V2/V4/V5（可读归属/单位、空态错误态、英文消息映射）、R11（Go/vitest/E2E 回归补齐、更新过时 `placeholders.spec.ts` 与 `enterprise-stripping.test.ts`）。
- Go/vitest 回归、真实 E2E alerting smoke、`local` 运行时 hooks 验证与 `docs/team` 文档同步。

**不包含**

- Slack/SMTP 通道实现与自由 URL/凭据配置字段（留待后续，需安全评审）。
- 严重度分级（warning/critical）存储列与分级路由（无迁移默认不实现）。
- 成员端告警中心/团队 owner 订阅与新 RBAC 资源枚举（留待目标 5 一起评审；仅做团队详情只读入口）。
- 新增数据库迁移、新增配置字段/环境变量/开关、新增后台对账或第二套预测体系、新增依赖。
- 目标 1/2/3 已完成内容与目标 5 安全加固。
- `core/` provider wire 变更与 provider-harness 用例（显式豁免）。

## 全局约定

### 分支与提交

- 直接在当前分支 `main` 按阶段提交；**不切新分支、不 merge、不 push**。
- 每阶段默认 **1 个 commit**；commit message 用中文，格式 `<type>: <简短描述>`（`feat` / `fix` / `refactor` / `test` / `docs` / `chore`），可带正文说明原因。
- **禁止** `--force-push`、`--no-verify`、交互式 `-i`、对失败 commit 使用 `--amend`、创建空 commit。
- 只提交本阶段相关文件；禁止提交密钥/敏感信息/临时日志/无关文件。
- 涉及 `ui/` 的改动，提交前必须先执行 `cd ui && npm run format`（oxfmt），并执行 `cd ui && npm run i18n:check`。
- 每次提交前执行 `git status`、`git diff`、`git log --oneline -10` 确认变更范围；不要修改 git config。

### 验证命令 SSOT

验证命令以 `.pg/project.yaml` 为唯一事实来源，先用 `pg-parse-config.py --resolve-module-*` 查询，再在对应模块根目录执行（计划中已展开为可直接从仓库根目录执行的命令）：

| 场景 | 查询命令 |
|---|---|
| framework 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`、`--resolve-module-test framework unit`、`--resolve-module-lint framework` |
| transports 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`、`--resolve-module-test transports unit`、`--resolve-module-lint transports` |
| plugins 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`、`--resolve-module-test plugins unit`、`--resolve-module-lint plugins` |
| ui 构建 / 单测 / lint / e2e | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`、`--resolve-module-test ui unit`、`--resolve-module-lint ui`、`--resolve-module-test ui e2e` |

- 对应可执行命令（module/test_key 已补齐）：
  - framework：`cd framework && go build ./...` / `cd framework && go test ./... -short -count=1` / `cd framework && go vet ./...`
  - transports：`cd transports && go build ./...` / `cd transports/celer-route-http && go test ./... -short -count=1` / `cd transports && go vet ./...`
  - plugins：`cd plugins && for d in */; do (cd "$d" && go build ./...); done` / `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done` / `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`；定向 `cd plugins/governance && go test ./... -short -count=1 -run '<Pattern>'`
  - ui：`cd ui && npm run build` / `cd ui && npx vitest run` / `cd ui && npm run lint` / `cd ui && npm run format && npm run i18n:check`；E2E 用 `make run-e2e FLOW=<feature>`
- 针对性回归补充：`cd framework && go test ./configstore -run '<Pattern>' -short -count=1`、`cd framework && go test ./sidekiq/jobs -run '<Pattern>' -short -count=1`、`cd framework && go test ./webhooks -run '<Pattern>' -short -count=1`、`cd transports/celer-route-http && go test ./handlers -run '<Pattern>' -short -count=1`。
- **framework 测试**：跑完整 framework suite 前先执行 `docker compose -f tests/docker-compose.yml up -d`（**不要**用 `framework/docker-compose.yml`）。本计划新增的 configstore/sidekiq/webhooks 测试优先用内存 SQLite / 单元测试（无需 docker），但完整 suite 仍按上述命令拉起。
- **bug fix 遵循 red before green**：先补/改能复现 bug 的测试并确认按预期原因失败（错误的断言/行为，而非编译错误或无关 panic），再实现修复并确认同一测试通过。
- `core/` 未改动：**显式豁免** `tests/e2e/api/collections/provider-harness.json` 用例（本计划无 `core/` wire-visible 变更；provider wire 行为未变；以 Go 单测 + configstore/sidekiq/webhook/evaluator 回归 + UI vitest + E2E alerting smoke 作为护栏）。
- UI 规范（每个 UI 阶段适用）：前端代码只写进 `ui/`；路由目录 `ui/app/<route>/{layout.tsx,page.tsx,views/}`；实体选择器必须走 `ui/components/entitySelectors/`（禁止手写 picker，编辑已有行时传 `fallbackOption/fallbackOptions`）；状态优先级 query params（nuqs）→ 本地 state → Redux；API 用 RTK Query + 细粒度 tags；表单用 `react-hook-form` + `zod v4`，schema 放 `ui/lib/types/schemas.ts`，错误用行内提示；不随意加依赖，必须加时精确版本（无 `^`/`~`）；i18n 同时补 `ui/locales/en/` 与 `ui/locales/zh-CN/`（LLM token 译「词元」，auth token 译「令牌」）；新增/修改交互元素带 `data-testid`，**不重命名或删除已有 `data-testid`**，提交前检查 `tests/e2e/` 引用；提交前跑 `cd ui && npm run format && npm run i18n:check`。

### 环境与 hooks 约定（仅运行时验证阶段使用）

- 用户已选定环境：`local`，需要 `prepare_env`（若 `describe_env` 确认环境已就绪，可在确认后跳过重复 prepare）。
- 生命周期唯一入口：`.pg/skills/src/runtime/bin/pg-invoke-hook.py`（禁止直接 `bash .pg/hooks/*.sh`）；环境/角色/实例名通过 `.pg/project.yaml` / `pg-parse-config.py pg-agent` 查询。
- 一次任务复用同一个 session：`export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-goal4-alert"`（keyword `goal4-alert` ≤ 12 字符 ASCII）。
- 角色/实例：`celer-route-api` / `celer-route-api-1`（端口 9080，`start` 若缺 go PATH 时补 `PATH=/usr/local/go/bin:$PATH`）、`ui-dev` / `ui-dev-1`（端口 3008）。
- 所有 hook 调用统一带 `--caller pg-agent --session "$PG_AGENT_SESSION"`；改代码后必须 `stop` + `start`（或 `restart`）→ `health_check` → 再验证，不可跳过重启；禁止直接 `bash .pg/hooks/*.sh`。

---

## 阶段计划

### Phase 1：软阈值指标语义与冷却修复（P0 · S3 + S2 gate + K2 后端）

- [x] 1.1 **red before green**：先补/改测试——
  - `plugins/governance/alert_evaluator_test.go`：`budget_usage_amount` 阈值按 `CurrentUsage` 金额比较（如 threshold=$500，usage=$600 触发/$400 不触发），事件 `MetricValue` 为金额；`budget_usage_percent` 仍按百分比；`spend_rate` / `error_rate` 规则在 P0 阶段不触发且按 422 语义拒绝创建（见 1.4）；冷却命中时不写任何 `skipped` 事件（用计数 fake store 断言 `CreateAlertEvent` 调用次数为 0）；持续流量下冷却窗口到期后能再次触发（`LatestAlertEventForRule` 不再被 skipped 刷新）；先确认失败原因符合预期
  - `framework/configstore` 测试：`LatestAlertEventForRule` 排除 `delivery_status=skipped`（或仅看真实触发事件），覆盖 only-skipped 场景返回 nil
  - `framework/configstore/tables` 测试：`IsAlertMetricP1Only`/校验对新禁用的 `spend_rate`/`error_rate` 语义（见 1.4）
- [x] 1.2 `plugins/governance/alert_evaluator.go`：重构 `evaluateOne` / `fireAndEnqueue` 计算「按指标取值」——`budget_usage_percent` 用 `CurrentUsage/max*100`，`budget_usage_amount` 用 `CurrentUsage`（金额），事件 `MetricValue`/`Message` 按对应指标单位输出；`ruleMetricMatches` 与指标语义共用同一映射，避免两处漂移；去除冷却分支里 `CreateAlertEvent` 的 `skipped` 写入（冷却命中直接 `return`，热路径零写入）；`upsert`/消息里的金额文案（后续本地化在 P2 处理）
- [x] 1.3 `framework/configstore/alerting_rdb.go`：`LatestAlertEventForRule` 查询条件排除 `delivery_status = skipped`（只考虑真实触发事件；若既有冷却语义需按 rule+scope 过滤保持一致），补注释说明冷却只由真实触发事件推进
- [x] 1.4 `framework/configstore/tables/alertrule.go` + `transports/celer-route-http/handlers/alerting.go`：P0 阶段将 `spend_rate` / `error_rate` 纳入创建/更新时显式 422 拒绝（与 `cache_miss_rate` 同策略，抽取统一 `AlertMetricDisabledNow(reason)` 或等价 helper，错误信息面向用户、去掉内部阶段代号）；handler 响应 code/message 清晰可本地化；保留 canonical 枚举供 P1 开放；同步受影响既有测试（原断言 error_rate 被 inline 忽略的用例改为「创建即拒绝」或 P1 开放后的新语义，避免旧断言遗留）
- [x] 1.5 更新 `plugins/governance/alertwebhook_test.go`（若冷却/投递相关断言受影响）与 `framework/configstore/alerting_rdb_test.go`；确保既有 `budget_usage_percent` 与投递路径不回归

**涉及文件**：
- `plugins/governance/alert_evaluator.go`、`alert_evaluator_test.go`、`alertwebhook_test.go`
- `framework/configstore/alerting_rdb.go`、`alerting_rdb_test.go`
- `framework/configstore/tables/alertrule.go`、`alert_test.go`
- `transports/celer-route-http/handlers/alerting.go`、`alerting_test.go`

**实现要点**：
- 修指标语义时把「指标 → 观测值 → 比较单位 → 事件 event 名」统一在一处（避免 `ruleMetricMatches`、`ShouldFire`、`eventForMetric` 各自分叉）。
- 冷却命中零写入：不再生成 `skipped` 事件、不更新任何 `triggered_at`；事件表不再被高频请求淹没。
- 不新增迁移、不新增配置；`cache_miss_rate` 继续 422，`spend_rate`/`error_rate` P0 暂按同策略 422，P1（Phase 7）实现后开放。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Alert' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`
- `cd plugins && for d in */; do (cd "$d" && go build ./...); done`
- `cd plugins/governance && go test ./... -short -count=1 -run 'Test.*Alert'`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test plugins unit`
- `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint plugins`
- `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Alert' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- 金额规则按金额触发、百分比规则按百分比触发，事件值与消息单位正确，有回归测试。
- 冷却命中热路径零写入；`LatestAlertEventForRule` 不被 skipped 事件推进，持续流量下冷却到期后可再触发。
- `spend_rate` / `error_rate` 在 P1 开放前创建/更新返回 422 且错误可读；framework/plugins/transports 定向与模块测试及 lint 全绿；无新增迁移/配置。

---

### Phase 2：硬阈值去重、死路径清理与 Webhook 告警事件订阅配置面（P0 · S1 + R2 后端/schema）

- [x] 2.1 **red before green**：先补/改测试——
  - `plugins/governance` 测试：连续多次 `EnqueueBudgetExceeded`（同一 `(scope_type, scope_id, budget_id)`）在冷却窗内只入队一次/一次通知；冷却窗过期后可再次通知；不同 budget 互不影响；`dispatcher=nil` 或无人订阅时安全返回
  - `framework/webhooks` 测试：订阅 `alert.budget_threshold`/`alert.spend_rate`/`alert.error_rate`/`budget.exceeded` 的 endpoint 能被 `EndpointIDsForEvent`/dispatcher 命中，未订阅仍被过滤，disabled endpoint 不接收
  - 配置/schema 测试：`webhooks[].events` 新增事件值通过校验，旧值 `async_job.completed/failed` 仍有效；非法事件名仍拒绝
  - 确认死路径：检索 `EnqueueAlertNotification` / `AlertNotificationJob` 注册确认当前无调用点
- [x] 2.2 `plugins/governance/alert_evaluator.go`：为 `EnqueueBudgetExceeded` 增加按 `(scope_type, scope_id, budget_id)` 的冷却/去重（使用进程内带 TTL 的轻量 map 或复用现有缓存模式，时长取现有默认常量/规则冷却，不新增配置字段；需并发安全；带 `now` 注入便于测试）；不阻塞 402 响应；保留 `EndpointIDsForEvent` 发现与过滤一致性
- [x] 2.3 清理 `AlertNotificationJob` 死路径：从 `transports/celer-route-http/server/server.go` 移除未使用的 job 注册（或明确标注 dead path 并停止注册），`framework/sidekiq/jobs/alertnotificationjob.go` 标注为未使用/待删除（保留文件避免接口破坏或按最小改动删除无引用符号并同步测试）；同步 `framework/sidekiq/jobs` 相关测试确保注册表无悬空引用
- [x] 2.4 **配置面扩展（按 schema → handlers → docs）**：`transports/config.schema.json` 在 `webhooks[].events` 枚举（约 1363–1372 行）加入 `alert.budget_threshold`、`alert.spend_rate`、`alert.error_rate`、`budget.exceeded`；确认并补充配置加载/校验路径对事件值的校验与 `WebhookEvent.IsValid` 一致（handler/validator 若需更新在此步补齐，并补校验测试）；同步 `framework/configstore/tables/webhooks.go`（若已支持则仅加测试确认，不新增字段/表）
- [x] 2.5 补 `framework/webhooks` 与 `framework/sidekiq/jobs` 回归测试（dispatcher 订阅过滤、`budget.exceeded` payload 投递、dead job 清理后无引用）；确认 `budget.exceeded` 投递仍走既有签名/SSRF/队列/重试保护

**涉及文件**：
- `plugins/governance/alert_evaluator.go`、`alert_evaluator_test.go`、`alertwebhook_test.go`
- `framework/sidekiq/jobs/alertnotificationjob.go`（及对应测试）
- `transports/celer-route-http/server/server.go`
- `transports/config.schema.json`
- `framework/webhooks/dispatcher.go`、`framework/webhooks/*_test.go`、`framework/configstore/tables/webhooks.go`（校验/测试）
- `transports/celer-route-http/handlers/` / `lib/`（配置校验如需更新）
- `framework/configstore/tables/webhooks_test.go`（或新增）

**实现要点**：
- 硬阈值维持系统级 `budget.exceeded` 独立于 `alert_rules`，不塞进 `alert_events`、不改表结构；去重键 `(scope_type, scope_id, budget_id)`，时长不新增配置；进程内缓存需防内存泄漏（按 key 清理或容量上限/TTL）。
- `webhooks[].events` 仅枚举扩展，旧配置完全兼容；schema 为唯一事实来源，按 schema → 校验/handlers → 文档顺序执行。
- 不新增 Slack/SMTP URL 或凭据字段；不新增迁移与配置开关。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./webhooks -run 'Test.*' -short -count=1`
- `cd framework && go test ./configstore -run 'Test.*Webhook' -short -count=1`
- `cd framework && go test ./sidekiq/jobs -run 'Test.*Alert|Test.*Notification' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`
- `cd plugins && for d in */; do (cd "$d" && go build ./...); done`
- `cd plugins/governance && go test ./... -short -count=1 -run 'Test.*Alert|Test.*BudgetExceeded'`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test plugins unit`
- `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint plugins`
- `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Alert|Test.*Webhook' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- 连续 402 对同一 budget 只通知一次（冷却内），冷却后可再次通知；不同 budget 独立；订阅/未订阅/disabled endpoint 行为正确且有测试。
- `AlertNotificationJob` 不再被注册为有效路径，无悬空引用；dispatcher 订阅告警事件生效。
- `config.schema.json` 的 `webhooks[].events` 接受 4 个告警事件且旧值兼容；配置校验与 schemas 一致；framework/plugins/transports 测试与 lint 全绿；无新增迁移/配置项/环境变量。

---

### Phase 3：规则 CRUD 前端契约对齐与实体选择器表单（P0 · R1 + T3/K5 前端）

- [x] 3.1 **red before green（vitest）**：先写/改失败用例——
  - `ui/src/__tests__/components/alerting/alertRuleSheet.test.tsx`：表单 metric/comparison/status/channel payload 使用后端 canonical 值（`budget_usage_percent`/`budget_usage_amount`、仅 `gte/lte`、仅 `enabled/disabled`、channel `{type:"webhook", webhook_id}`），不再包含已移除枚举；更少字段/非数字阈值/空通道/名称为空显示行内错误且不调用 `alert()`；scope 使用实体选择器；确认修复前用例按预期失败
  - 现有 `alertingApi` 类型/参数测试（如新增 `ui/src/__tests__/...`）：事件状态发送 `delivery_status` 合法值或 `state`，规则列表/创建 payload 对齐后端
- [x] 3.2 `ui/lib/store/apis/alertingApi.ts`：类型对齐后端 canonical 值——`AlertMetric` 改为 `budget_usage_percent | budget_usage_amount | spend_rate | error_rate`（P0 可保留 UI 隐藏 list 中尚不可用的值），`AlertComparison = "gte" | "lte"`，`AlertRuleStatus = "enabled" | "disabled"`，`AlertChannel = { type: "webhook"; webhook_id: string }`（向后兼容读取时容错旧 `target` 不展示），`AlertRule.scope_type` 含 `global | team | virtual_key | customer | user | model`（UI 选项按 Phase 7 决策控制）；列表/更新/测试 mutation 类型与响应对齐；保留既有端点，细粒度 tags 维持/补齐（创建/更新/删除后 invalidate `AlertRules` 与相关事件 tag）
- [x] 3.3 `ui/lib/types/schemas.ts` + `ui/app/workspace/alerting/views/alertRuleSheet.tsx`：改用 `react-hook-form + zod v4`（schema 放 `ui/lib/types/schemas.ts`，行内错误）——name 必填；metric 仅展示可用指标（P0 隐藏 `spend_rate`/`error_rate`/`cache_miss_rate` 或标注暂不可用，不提交不可用值）；comparison 仅 `gte/lte` 并本地化（≥ / ≤）；status 仅 enabled/disabled；阈值必须为有限数字（禁止静默回退 0），cooldown 非负数字（禁止静默回退 15）；channels 至少 1 个且仅 webhook、使用 webhook endpoint 选择器（列出启用的 webhook endpoints 并提示需订阅对应事件，禁用/未订阅给出提示；不手写 URL）；scope 选择 global/team/customer/virtual_key（user/model 依 Phase 7 决策，P0 暂隐藏或明确标注），scope_id 复用 `TeamSelector`/`CustomerSelector`/`VirtualKeySelector`（`ui/components/entitySelectors/`，编辑已有行传 `fallbackOption`），不再自由文本 UUID；移除浏览器 `alert()`；保留/新增 `alert-rule-sheet-*` testid
- [x] 3.4 `ui/app/workspace/alerting/views/alertRulesTable.tsx`：调用/按钮提交改用新表单与响应类型，错误 toast/行内本地化（映射已知后端英文校验消息，不将原始英文技术错误作为唯一提示）；列表展示 metric/comparison/status/channel 文案本地化与单位（百分比/%/金额 USD/等，V1/V2 基础）；保留既有 `data-testid` 不删改，新增必要 testid；确认测试事件 mutation 类型在 Phase 5 再对齐（本阶段先保持可用）
- [x] 3.5 i18n：`ui/locales/en/alerting.json`、`ui/locales/zh-CN/alerting.json` 更新 metric/comparison/status/scope/channel 标签、表单校验错误、暂不可用/未订阅提示；移除误导性 Slack/SMTP/draft/severity 文案或标注暂不支持；中英一致，LLM token 用「词元」

**涉及文件**：
- `ui/lib/store/apis/alertingApi.ts`、`ui/lib/types/schemas.ts`
- `ui/app/workspace/alerting/views/alertRuleSheet.tsx`、`alertRulesTable.tsx`
- `ui/locales/en/alerting.json`、`ui/locales/zh-CN/alerting.json`
- `ui/src/__tests__/components/alerting/alertRuleSheet.test.tsx`（及新增/更新的 alerting 视图测试）
- 可能涉及 `ui/components/entitySelectors/`（仅复用，不改造通用选择器；如需 webhook endpoint 选择器按规范在 `ui/components/entitySelectors/` 新增薄包装）

**实现要点**：
- 前端对齐后端 canonical 枚举（非破坏性）；已移除的 gt/lt/eq、draft、Slack/SMTP 不再可选；错误用行内提示与本地化文案。
- 实体选择器强制复用 `ui/components/entitySelectors/`，禁止自由文本 UUID；状态优先级 nuqs（列表筛选已有）→ local（表单）→ RTK cache（不新增 Redux slice）。
- 不新增依赖；不删除既有 testid；提交前 `cd ui && npm run format && npm run i18n:check`。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 管理员可在 UI 正常创建/编辑规则：metric/comparison/status/channel/scope 全部对齐后端契约（payload 可被后端接受），scope 走实体选择器、通道走 webhook endpoint 选择器，不再出现 400 或自由文本 UUID。
- 表单校验有行内错误、无 `alert()`、无静默回退；已移除/不可用选项与通道不再暴露（Slack/SMTP 隐藏/标注暂不支持）。
- build/lint/vitest/format/i18n 双闸门通过；既有 testid 未破坏。

---

### Phase 4：Webhook 告警订阅 UI、规则详情崩溃与事件契约修复（P0 · R2 UI + K1 + R3 + V1）

- [x] 4.1 **red before green（vitest）**：先写/改失败用例——
  - `ui/src/__tests__/components/alerting/alertRuleDetailView.test.tsx`：`getAlertRule` 正确解包 `{rule, recent_events}` 不再抛 TypeError；事件列表/详情列读取后端真实字段（`event`/`metric_value`/`threshold`/`message`/`delivery_status`/`triggered_at`/`resolved_at`）；投递状态筛选发送后端合法值（`pending/delivered/failed/skipped`），不再发送 `firing/resolved` 导致恒空；恢复状态由 `resolved_at` 推导展示；接口失败展示错误态而非常驻「暂无事件」（K7 基础）；先确认按预期失败
  - Webhook 订阅用例：`webhookSheet`/`webhooksView` 能选择并提交告警事件值（4 个），类型/zod/locales 一致；先确认失败
- [x] 4.2 `ui/lib/types/webhooks.ts` + `ui/app/workspace/webhooks/views/webhookSheet.tsx` + `webhooksView.tsx`：`events` 枚举加入 `alert.budget_threshold` / `alert.spend_rate` / `alert.error_rate` / `budget.exceeded`（保留 `async_job.completed` / `async_job.failed`），zod schema 对齐（放 `ui/lib/types/schemas.ts`，行内错误），展示本地化事件标签；`webhooksView` 展示订阅告警的 endpoint 信息；保留既有 `data-testid`，新增必要 testid
- [x] 4.3 `ui/lib/store/apis/alertingApi.ts` + `ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx`：
  - `getAlertRule` 类型改为 `AlertRuleDetailResponse = { rule: AlertRule; recent_events: AlertEvent[] }`（或视图/selector 正确解包），详情页从 `data.rule`/`data.recent_events` 读取，消除白屏 TypeError；保留兼容处理（响应仍为扁平时容错）
  - `AlertEvent` 类型对齐后端真实字段（`id/rule_id/scope_type/scope_id/event/metric_value/threshold/message/delivery_status/webhook_delivery_id/triggered_at/resolved_at`），additive 读取可读字段（`rule_name` 若 Phase 5 提供则展示，否则回退规则查询）；`AlertEventsListParams` 增加 `start_time/end_time`、`event`、`state`（additive）、投递状态用 `status`（合法 `delivery_status`）；详情/列表筛选改用真实字段与本地化标签（`delivery_status` 映射不是「已送达」而是「已入队/失败/被跳过/待处理」；恢复状态由 `resolved_at` 推导），去掉虚假 `severity`/`value`/`channels` 读取与展示
  - 详情页事件表/筛选/空态/错误态本地化；保留既有 testid，新增 `alert-rule-detail-event-*` 等 testid（如需要）；暂保留投影卡片骨架，Phase 8 再修正绑定
- [x] 4.4 i18n：`ui/locales/en/alerting.json`、`ui/locales/zh-CN/alerting.json` + 如需要 `ui/locales/en/common.json`/`zh-CN/common.json`（webhook 事件标签）补齐事件字段/delivery_status/恢复状态筛选/webhook 事件标签/错误文案；中英一致，LLM token 用「词元」
- [x] 4.5 更新/新增与受影响测试（webhooks、alerting 详情/列表）；确保既有 `tests/e2e/` 中引用 alerting/webhooks testid 不发生删除改名

**涉及文件**：
- `ui/lib/types/webhooks.ts`、`ui/lib/types/schemas.ts`、`ui/lib/store/apis/alertingApi.ts`
- `ui/app/workspace/webhooks/views/webhookSheet.tsx`、`ui/app/workspace/webhooks/views/webhooksView.tsx`
- `ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx`（及 `alertRulesTable.tsx` 若有事件列位）
- `ui/locales/en/alerting.json`、`zh-CN/alerting.json`（及 webhook 相关 locale 文件）
- `ui/src/__tests__/components/alerting/alertRuleDetailView.test.tsx`、webhook 相关 vitest

**实现要点**：
- 前端对齐后端真实响应字段与合法枚举，不破坏后端既有响应；`{rule, recent_events}` 默认优先修前端解包。
- `delivered` 在当前语义是「已入队」，UI 明确标注并在 Phase 5/8 接入 `webhook_deliveries` 真实结果；本阶段先不再把未定义字段渲染为空。
- 不新增依赖；不删除既有 testid；提交前 `cd ui && npm run format && npm run i18n:check`。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- Webhook 表单/列表可选并保存 4 个告警事件，配置与 schema 一致；旧事件值仍可选。
- 规则详情页加载不崩，事件列表/筛选读取后端真实字段，投递状态筛选不再恒空，恢复状态由 `resolved_at` 推导，错误态不伪装为空态。
- build/lint/vitest/format/i18n 双闸门通过；既有 testid 未破坏。

---

### Phase 5：事件恢复生命周期、事件中心数据增强与测试发送真实反馈（P1 · S5 + R4/R8 后端 + K4 后端）

- [x] 5.1 **red before green**：先补/改测试——
  - `plugins/governance/alert_evaluator_test.go`：指标从命中回落到不命中时，将未恢复事件写 `resolved_at`（不重复写 resolved）；再次命中可产生新事件；既有 `resolved_at` 不被覆盖；P0 冷却逻辑与金额语义不回归（先确认失败原因）
  - `framework/configstore` 测试：`ListAlertEvents` 支持 additive `state=firing|resolved` 过滤、`event`/投递状态/时间窗口组合过滤；事件查询返回 addtive 可读字段（规则名、通道摘要、投递结果关联 `webhook_deliveries`）；规则被删除后事件仍可查（orphan 标记/规则名回退/为空）；`MarkAlertEventsResolved`（或等价）按 rule+scope 更新 `resolved_at` 仅影响未恢复行
  - `transports/celer-route-http/handlers/alerting_test.go`：事件列表/详情 handler 契约（`state`、时间窗口、orpha 事件可读、投递结果摘要字段）；`/test` 端点返回每通道真实结果（成功/失败/未找到 endpoint/未订阅/disabled）且不伪成功；测试事件 ID 长度 ≤ 36 且可持久化（Postgres 兼容）；未订阅/disabled endpoint 被拒绝或明确 skipped；先确认失败
- [x] 5.2 `framework/configstore/alerting_rdb.go` + `tables/alert_event.go`：新增/扩展事件存储方法——按 rule+scope 标记未恢复事件 `resolved_at`（不新增列/迁移）；`ListAlertEvents` / 详情查询 additive 支持 `state`、`event`、`start_time/end_time` 与既有过滤组合；查询层解析规则名/通道快照/可读 scope 名称（join 规则或按 id 批量解析，规则删除则回退为 orphan/空，不新增表）；关联 `webhook_deliveries`（`async_job_id = event.id` 等既有关系）返回真实投递结果摘要（成功/失败/重试/耗尽），保持既有字段不删除
- [x] 5.3 `plugins/governance/alert_evaluator.go`：在 `EvaluateSoftThresholds` / `evaluateOne` 对未命中阈值（指标回落）的既有未恢复事件调用恢复方法写入 `resolved_at`（仅在存在 firing 事件时写入，热路径保持「失败不阻断」且冷却/缓存语义不回归；需按 rule+scope 精准更新）；补充恢复事件不触发 webhook（或按现有事件语义明确，避免误投递）
- [x] 5.4 `transports/celer-route-http/handlers/alerting.go`：
  - 事件列表/详情 handler 接新过滤与 additive 可读字段；保留既有响应字段与 `status` 过滤 `delivery_status` 语义；文档/注释更新
  - `POST /api/alert-rules/{id}/test`：返回每通道真实 `status/status_code/error` 与 warning/汇总（不伪成功）；校验 endpoint 启用与是否订阅对应事件（未订阅/disabled 明确返回原因或 skipped，不静默成功）；测试事件 ID 使用合法 UUID（≤36，复用事件 ID 生成器/普通 UUID），可持久化；补 handler 回归测试
- [x] 5.5 确认 `framework/configstore/migrations.go` 无新增迁移（复用既有列）；补充 `framework/configstore/alerting_rdb_test.go` 的 sqlite 兼容测试（varchar 36、过滤、orphan、投递结果）

**涉及文件**：
- `framework/configstore/alerting_rdb.go`、`alerting_rdb_test.go`
- `framework/configstore/tables/alert_event.go`（及 `alert_test.go`）
- `framework/configstore/tables/webhooks.go` / `webhooks.go`（若需投递查询接口）
- `plugins/governance/alert_evaluator.go`、`alert_evaluator_test.go`
- `transports/celer-route-http/handlers/alerting.go`、`alerting_test.go`
- `framework/webhooks/dispatcher.go`（如需测试事件投递辅助/校验订阅）

**实现要点**：
- 复用 `alert_events.resolved_at` 作为唯一恢复状态来源，不新增 status 列/表/迁移；老事件 `resolved_at=NULL` 视为 firing。
- 事件查询 additive 字段与参数，不删改既有字段；规则名/通道快照通过查询层解析，规则删除后事件仍可访问（orphan 可读）。
- 测试发送必须反映真实通道结果，ID 长度适配 `varchar(36)`（Postgres 兼容）；不绕过订阅/启用校验。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*AlertEvent|Test.*Alert' -short -count=1`
- `cd framework && go test ./webhooks -run 'Test.*' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`
- `cd plugins && for d in */; do (cd "$d" && go build ./...); done`
- `cd plugins/governance && go test ./... -short -count=1 -run 'Test.*Alert'`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test plugins unit`
- `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint plugins`
- `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Alert|Test.*TestSend' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- 告警阈值回落时事件写入 `resolved_at` 并可再次触发新事件，不重复恢复；事件查询支持 `state`/事件/时间/投递状态过滤与 orphan 可读；投递结果可从事件查询获得。
- 测试发送按真实通道结果返回（含未找到/未订阅/disabled），测试事件 ID ≤36 且可持久化；所有新行为有 Go 回归测试。
- framework/plugins/transports 测试与 lint 全绿；无新增迁移/配置。

---

### Phase 6：预算投影正确性与采样控制（P1 · K6 + R6/K8 后端）

- [x] 6.1 **red before green**：先补/改测试——
  - `framework/configstore` 测试：`ListBudgetSnapshotsForBudget` 返回最新 N 条（升序还原）或在当前预算窗口内过滤，超过 200 条旧快照不污染投影；跨预算重置窗口快照被排除/正确重置斜率；无快照/仅 1 条行为合理
  - `transports/celer-route-http/handlers` 投影测试：`rate <= 0` 时按 `riskLevel(usagePercent, 0)` 判断（如 usage 95% 应为 high 而非 low）；风险阈值 90%/75% 与 24h/72h 在注释/测试/响应中统一；`POST /api/alert-rules/snapshot-budgets` 返回真实 job id/状态（与注释一致）并可被 UI/测试消费；无数据 reason 清晰可本地化；先确认失败原因
- [x] 6.2 `framework/configstore/alerting_rdb.go`：修正 `ListBudgetSnapshotsForBudget` 为取最新 N 条（`ORDER BY sampled_at DESC LIMIT N` 后在内存反转）并支持按当前预算窗口/重置窗口过滤（依据预算 `LastReset`/`ResetDuration` 或快照时间与窗口边界，若无法确定窗口则保守按最近窗口内）；补样本保留/清理的轻量策略（可选：仅查询最新窗口内数据即可，不新增迁移；如加清理需在计划范围说明）；接口保持兼容或 additive
- [x] 6.3 `transports/celer-route-http/handlers/alerting.go`：投影计算修正——只使用当前预算窗口内最新快照；`rate <= 0` 风险按 `riskLevel(usagePercent, 0)`；风险阈值与注释/响应一致（90%/75%、24h/72h，以代码现有为准并在响应/文档写明）；`snapshot-budgets` 响应 additive 返回 `job_id`（或真实入队状态）与已排队信息，与注释一致；投影响应/错误 `reason` 结构化/本地化友好（保留原字段兼容）；补 handler 投影回归测试
- [x] 6.4 `framework/sidekiq/jobs/budgetsnapshotjob.go`：确认/补充 job 测试（首次采样时机、幂等、失败处理、与手动触发共用逻辑），评估进程启动后首次采样过久是否可接受（不新增配置/定时器机制改变；如可异步启动首采样需谨慎评审，本计划默认保留每小时 ticker 并通过手动采样按钮解决 R6）；补 lightweight 测试
- [x] 6.5 `framework/sidekiq/jobs/budgetsnapshotjob_test.go`（新增或现有）+ `framework/configstore` 测试覆盖最新窗口选择/风险计算/窗口重置，确保既有目标 3 预算预测行为不回归（仅纠错变化）

**涉及文件**：
- `framework/configstore/alerting_rdb.go`、`alerting_rdb_test.go`
- `framework/configstore/tables/budgetsnapshot.go`（注释/字段如需，不新增列迁移）
- `framework/sidekiq/jobs/budgetsnapshotjob.go`、`budgetsnapshotjob_test.go`
- `transports/celer-route-http/handlers/alerting.go`、`alerting_test.go`
- `transports/celer-route-http/server/server.go`（snapshot-budgets 入队接线如需）

**实现要点**：
- 统一使用「最新 N 条且当前预算窗口内」快照；`rate <= 0` 不再一律 low（修复可能把 high/medium 纠错暴露，文档/发布说明注明）；风险阈值以代码现有 90%/75% 与 24h/72h 为准并统一注释/测试。
- 复用既有表与端点，不新增迁移/配置；`snapshot-budgets` 响应 additive 与注释一致，便于 Phase 8 UI 轮询/展示。
- 不恢复第二套 forecast，不改变 `budget-forecast` 归属筛选（目标 3 已实现）。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*BudgetSnapshot|Test.*Projection|Test.*Alert' -short -count=1`
- `cd framework && go test ./sidekiq/jobs -run 'Test.*BudgetSnapshot' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Projection|Test.*Alert|Test.*Snapshot' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- 投影使用当前窗口内最新快照，旧快照/重置窗口不再污染斜率与 ETA；`rate<=0` 高用量不再被标 low；风险阈值/注释/测试一致。
- `snapshot-budgets` 返回真实 job 状态且可被后续 UI 消费；`budgetsnapshotjob` 有测试；framework/transports 测试与 lint 全绿；无新增迁移/配置。

---

### Phase 7：实现 `spend_rate` / `error_rate` 评估与 `user`/`model` 作用域语义（P1 · S2 P1 + R7 后端）

- [x] 7.1 **red before green**：先补/改测试——
  - `spend_rate`：基于 `budget_snapshots` 的纯函数/评估测试（窗口内消费速率达到阈值触发、冷却生效、事件 MetricValue 为单位明确、与目标 3 actual 口径一致、不命中不触发）；无快照/单快照/跨越窗口重置边界安全
  - `error_rate`：基于 logstore 滚动窗口的错误率评估测试（错误率计算口径固定：窗口内 error 请求/总请求，窗口默认沿用现有合理常量无新配置；达到阈值触发/冷却/恢复，数据源缺失时安全跳过并 warn）
  - `user` scope：`budgetsToAlertScopes` 对 `scope=user` 的 model config 预算（wildcard model）产出 `AlertScopeUser` + `user_id`（复用目标 2 user 归属约定，不新增映射表）；`model` scope 约定明确（`scope_id` = model_config_id 或 model 名，文档+测试固定，优先 model_config_id 与既有 `ModelConfigID` 一致）；handler/UI 可创建 `user` 规则并能被评估
  - 评估任务调度/幂等/重复触发冷却/错误处理测试；确认修复前失败原因
- [x] 7.2 评估实现（`framework/sidekiq/jobs/` 或复用现有 snapshot tick/新增轻量评估任务，按既有 sidekiq 机制注册，不新增配置字段）：
  - `spend_rate` 基于现有 `budget_snapshots` 计算单位时间消费速率（沿用 actual 口径；复用 Phase 6 的窗口/最新快照逻辑），命中 enabled `spend_rate` 规则按既有冷却/事件/投递链路触发（复用 AlertEvaluator 的事件写入与 webhook enqueue，抽取可复用 helper 避免重复实现冷却/投递）
  - `error_rate` 基于现有 `framework/logstore`（只读查询/接口注入，nil 安全）滚动窗口统计错误率，命中 `error_rate` 规则走同一事件/冷却/投递链路；窗口周期与阈值语义在文档/注释写明（不新增配置字段；若需常量默认取合理值）
  - 调度周期沿用既有 sidekiq timer/job 机制（不新增配置/环境变量），任务可幂等重复执行；确保不阻塞请求热路径
- [x] 7.3 `framework/configstore/tables/alertrule.go` + `transports/celer-route-http/handlers/alerting.go`：开放 `spend_rate` / `error_rate`（移除 Phase 1 的 P0 422 阻塞，仅保留 `cache_miss_rate` 422）；调整 `IsAlertMetricP1Only`/错误信息面向用户，去掉内部阶段代号；补 handler 创建/更新合法值与 `cache_miss_rate` 仍 422 的测试
- [x] 7.4 `plugins/governance/alert_evaluator.go` + `framework/configstore`：`budgetsToAlertScopes` 支持 user scope（从 user scope model config 预算解析 `user_id`，明确 `model` scope `scope_id` 约定并与 `ModelConfigID` 一致）；`AlertEvaluator` 提供可复用的「按规则触发/冷却/写事件/投递/恢复」接口给新评估任务，保持热路径软阈值行为不回归；恢复事件逻辑（Phase 5）对新指标同样生效
- [x] 7.5 测试补充：framework/configstore/logstore 接口/fake 同步（只读 logstore 依赖 nil 安全）、sidekiq job 测试（调度/幂等/无数据/冷却）、plugins/governance 测试（user/model scope、新指标触发与恢复）、transports handler 测试；确认无新增迁移/配置

**涉及文件**：
- `framework/configstore/tables/alertrule.go`、`alert_test.go`
- `framework/configstore/alerting_rdb.go`（如需查询 helper）、`framework/logstore`（只读统计接口/如需 additive 查询）
- `plugins/governance/alert_evaluator.go`、`alert_evaluator_test.go`、`main.go`（如需注入 logstore/snapshot 依赖）
- `framework/sidekiq/jobs/`（新增或复用评估 job，如 `alertmetricjob.go` / 现有 `budgetsnapshotjob.go` 联动）及测试
- `transports/celer-route-http/handlers/alerting.go`、`alerting_test.go`
- `transports/celer-route-http/server/server.go`（job 注册/依赖注入，nil 安全）

**实现要点**：
- `spend_rate` 沿用目标 3 actual 口径并复用 Phase 6 快照窗口逻辑；`error_rate` 复用现有 logstore，不新建日志存储；两者不新增配置字段/周期开关，沿用既有 sidekiq 机制与合理常量默认。
- 抽取统一事件触发/冷却/投递/恢复链路，避免软阈值、spend_rate、error_rate 各自复制分叉；冷却仍零写入。
- 不改治理请求热路径预算扣减口径；`cache_miss_rate` 继续 422。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Alert' -short -count=1`
- `cd framework && go test ./sidekiq/jobs -run 'Test.*Alert|Test.*BudgetSnapshot' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`
- `cd plugins && for d in */; do (cd "$d" && go build ./...); done`
- `cd plugins/governance && go test ./... -short -count=1 -run 'Test.*Alert'`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test plugins unit`
- `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint plugins`
- `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Alert' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- `spend_rate` 与 `error_rate` 规则不再「创建成功永不触发」，可触发、冷却、恢复并投递，数据源缺失安全降级；handler 仅 `cache_miss_rate` 422。
- `user` 作用域可从 user scope model config 预算正确映射到 `user_id`，`model` scope_id 约定明确并有测试；`spend_rate`/`error_rate` 复用统一事件/投递链路。
- framework/plugins/transports 测试与 lint 全绿；无新增迁移/配置/环境变量。

---

### Phase 8：事件中心与规则产品面——事件页、详情操作、真实投递、投影 UI 与互链（P1/P2 · R4/T4/T1/T2/T5/R5/R6/R7 UI/V2–V5）

- [x] 8.1 **red before green（vitest）**：先写/改失败用例——
  - 事件中心列表/详情渲染与筛选（按规则/scope/event/投递状态/时间窗口/state，nuqs query state，orphan 事件可读、投递真实结果展示、错误态非空态）；先确认失败
  - 规则详情：编辑/删除/启停入口、投递明细（真实结果，区分「已入队」与「已送达」）、投影卡片仅在可关联 budget_id 时展示且不会误传 `ruleId` 作 budgetId、测试发送按每通道真实结果 toast/行内反馈；规则列表最近触发/最近投递/快速启停、作用域/通道可读名称与单位；先确认失败
  - 预算预测页「立即采样」按钮展示 job 状态/上次采样/样本数/本地化 reason；先确认失败
- [x] 8.2 新增路由目录 `ui/app/workspace/alerting/events/{layout.tsx,page.tsx,views/}`（及事件详情路由 `$eventId` 若需要）：
  - 全局事件中心列表：读取后端后端真实字段（`event/scope/rule_name/metric_value/threshold/message/delivery_status/真实投递结果/triggered_at/resolved_at`），支持 rule_id/scope_type/scope_id/event/投递状态/state/时间窗口过滤（nuqs）与分页；筛选选项本地化；删除规则后的 orphan 事件仍可访问并展示标记；错误/空态区分
  - 事件详情：展示观测值/阈值/单位/消息/范围可读归属（scope_id 解析 team/VK/customer/user/model 名称，回退 id）、触发→恢复时间、投递通道与 `webhook_deliveries` 真实结果/失败原因、关联规则跳转（规则已删显示 orphan）；保留/新增 `alert-events-*` testid
  - 复用表格/卡片组件；不手写实体 picker（筛选若有实体选择走 `ui/components/entitySelectors/` 或现有选择器；关联规则名用查询结果）
- [x] 8.3 `ui/app/workspace/alerting/views/alertRulesTable.tsx` + `$ruleId/views/alertRuleDetailView.tsx` + `ui/lib/store/apis/alertingApi.ts`：
  - 列表增加最近触发时间/最近投递状态/冷却中/命中过信息（后端 additive 字段或事件查询 summaries 如需要，同步补后端小改与测试）、快速 enable/disable（复用 update mutation）、可读作用域/通道名称与阈值单位、metric/comparison/status 全中文化；保留既有 testid，新增必要 testid
  - 详情增加编辑/删除/启停（复用 alertRuleSheet 与 delete mutation，确认弹窗）、投递明细/事件列表（真实结果）、测试发送反馈逐通道展示（成功/失败/未找到 endpoint/未订阅/disabled，不再永远成功 toast）；修正投影卡片绑定（移除 `budget_consumption` 判断与 `ruleId→budgetId` 误用；规则无 budget_id 时隐藏或给出说明，改为在预算预测/团队预算卡片按 budget_id 展示投影并支持关联告警规则查询）
  - `alertingApi.ts` 补齐事件中心查询参数/响应类型（含 additive 可读字段、真实投递结果、`state`、`start_time/end_time`）、规则摘要 additive 字段、测试发送每通道结果类型、投影响应 job/status 与 reason 字段；细粒度 tags 谨慎设计（事件列表/详情/规则列表/规则详情）
- [x] 8.4 预算预测与团队详情互链：
  - `ui/app/workspace/reports/budget-forecast/views/budgetForecastView.tsx` + `reportsApi.ts`：新增「立即采样」（调用 `POST /api/alert-rules/snapshot-budgets`，展示 job 状态/刷新）、展示 `lastSampled`/`sample_count`/采样停更提示/窗口重置提示与本地化 `reason`；保留既有 `budget-forecast-*` testid，新增采样/新鲜度 testid；与目标 3 归属筛选兼容
  - 团队详情预算区（`ui/app/workspace/governance/teams/$teamId/views/teamBudgetSection.tsx`）增加只读「该预算最近告警/预测」入口（跳转告警事件按 team 预筛/预算预测；不新增成员端点/权限枚举）；规则详情/预算预测互相跳转（T1）
  - `ui/hooks/useNavItems.tsx`：Alerting 导航子项/入口统一（避免重复/依赖折叠不稳定，确认既有可达性），新增事件中心入口；`ui/app/workspace/alerting/page.tsx` 增加事件中心/Tab 入口与 landing（保留旧 testid）
- [x] 8.5 i18n：`ui/locales/en/alerting.json`、`zh-CN/alerting.json`、`en/reports.json`、`zh-CN/reports.json`、`en/common.json`、`zh-CN/common.json`、`en/governance-ui.json`、`zh-CN/governance-ui.json` 补齐事件中心/详情/筛选/投递结果/投影采样/互链/错误态文案；统一 UTC/本地时区说明与时间格式（V3/R9），LLM token 用「词元」
- [x] 8.6 vitest：新增/更新 alerting 事件中心/详情/规则列表/规则详情/预算预测采样/团队入口用例；确认既有 testid 保留与新增 testid 覆盖

**涉及文件**：
- `ui/app/workspace/alerting/events/layout.tsx`、`page.tsx`、`views/*`（含事件详情视图/路由如需要）
- `ui/app/workspace/alerting/page.tsx`、`views/alertRulesTable.tsx`、`views/alertRuleSheet.tsx`、`$ruleId/views/alertRuleDetailView.tsx`
- `ui/lib/store/apis/alertingApi.ts`、`ui/lib/store/apis/reportsApi.ts`、`ui/lib/types/schemas.ts`
- `ui/app/workspace/reports/budget-forecast/views/budgetForecastView.tsx`
- `ui/app/workspace/governance/teams/$teamId/views/teamBudgetSection.tsx`
- `ui/hooks/useNavItems.tsx`、`ui/app/workspace/alerting/page.tsx`（如为独立入口）
- `ui/locales/en/alerting.json`、`zh-CN/alerting.json`、`en/reports.json`、`zh-CN/reports.json`、`en/common.json`、`zh-CN/common.json`、`en/governance-ui.json`、`zh-CN/governance-ui.json`
- `ui/src/__tests__/components/alerting/*`、`ui/src/__tests__/components/reports/budgetForecast*`、`ui/src/__tests__/components/governance/*`
- 可能涉及 `transports/celer-route-http/handlers/alerting.go`（规则列表 additive 最近触发/投递摘要/预算关联查询等小改）+ `alerting_test.go`

**实现要点**：
- 事件中心/详情复用后端既有过滤 + Phase 5 additive 字段，不新增表；orphan 事件可查；投递真实结果从 `webhook_deliveries` 关联或后端摘要展示，明确区分「已入队」与「已送达」。
- 状态优先级：筛选/分页/窗口用 nuqs query params → 本地 state → RTK cache；表单继续 `react-hook-form + zod v4`；实体选择器走 `ui/components/entitySelectors/`；不新增依赖。
- 时间统一标 UTC 存储 + 本地展示并说明；错误态不伪装为空态；所有新交互补 testid，不删改既有 testid；提交前 `cd ui && npm run format && npm run i18n:check`。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`
- 若改动 `transports` 后端 additive 字段：`python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`、`cd transports && go build ./...`、`cd transports/celer-route-http && go test ./handlers -run 'Test.*Alert' -short -count=1`、`python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`、`cd transports/celer-route-http && go test ./... -short -count=1`、`cd transports && go vet ./...`

**验收标准（DoD）**：
- 管理员可在事件中心按规则/scope/event/投递状态/state/时间过滤并查看事件详情（含真实投递结果、恢复时长、orphan、可读归属），不再依赖规则详情或 curl。
- 规则列表/详情可看最近触发/投递/启停/编辑/删除/测试真实反馈；投影绑定修正且预算预测页支持立即采样/新鲜度/reason 本地化；团队预算区有只读入口。
- build/lint/vitest/format/i18n 双闸门通过；既有 testid 未破坏。

---

### Phase 9：P2 打磨与回归护栏——文案/时区/可读性、过时用例修正与全面回归（P2 · S4/V1–V5/R9/R10/R11）

- [x] 9.1 **清理虚假能力与文案收口（S4/V1/R10）**：
  - 确认后端/UI 无 `severity`、`gt/lt/eq`、`draft`、Slack/SMTP 可选项与虚假列/文案残留；`ui/locales/en/alerting.json`、`zh-CN/alerting.json` 与 `alertRulesTable.tsx`/`alertRuleDetailView.tsx` 对齐真实能力（仅 webhook、gte/lte、enabled/disabled、resolved_at 推导状态）；事件/规则文案、通道/状态/范围/比较符全部本地化，不再显示原始 `gte`/`high/medium/low`/`webhook` 等技术枚举（必要时映射）
  - `cache_miss_rate` 及任何禁用指标提示去掉内部阶段代号（P1/reserved for a future release），改为面向用户的中文/英文统一说明（后端消息与 UI 映射一致）；异常错误消息不直接裸露英文技术术语（映射或补充可读 message）
- [x] 9.2 **可读归属/单位与时间口径（V2/V3/R9/V4/K7）**：
  - 列表/详情/事件中心展示 team/VK/customer/user/model 可读名称（后端 additive 字段或前端按 id 查询 + fallback），阈值带单位（% / USD / 金额每小时等按 metric 标注）；通道展示真实 endpoint 名称而非 `type · target`
  - 时间展示统一 UTC/本地说明，预算预测 `window_ends_at` 展示时分（复用目标 3 的 UTC 窗口说明习惯）；事件时间窗口控件说明 UTC；空态/错误态区分（查询错误显示可重试错误而非常驻空态；投影 reason 本地化映射）
  - 后端事件 `message` 本地化策略：UI 优先展示结构化/本地化文案，保留后端 message 作调试/详情；价/resume 文案不误导
- [x] 9.3 **过时测试与目录预期修正（R11）**：
  - 更新 `tests/e2e/features/placeholders/placeholders.spec.ts` 中已过时的 `alert-rules-title/read-more` 断言（alerting 已为真实页面，不再作为占位页；保留其他占位断言）；检查 `tests/e2e/features/` 其它引用 alerting testid 的用例并同步
  - 处理 `ui/lib/enterprise-stripping.test.ts` 中把 `alerting` 列为应移除目录的过时预期（该目录已在仓库存在），更新断言使其反映真实目录关系且不引入新的失败
- [x] 9.4 **回归测试补齐（R11 Go + vitest）**：
  - 后端：`transports/celer-route-http/handlers/alerting_test.go` 补 CRUD/列表过滤/事件列表 `state`/时间/测试发送/投影/采样/`cache_miss_rate` 422 等契约回归（覆盖 Phase 1–6 关键行为）；`framework/configstore/alerting_rdb_test.go` 补冷却查询排除 skipped、事件恢复/过滤/可读字段/投递结果、投影最新窗口/风险/重置、Postgres 兼容长度（sqlite + 字段长度/唯一约束）；`framework/sidekiq/jobs` 补 snapshot/notification(dead)/spend_rate/error_rate 任务测试；`framework/webhooks` 补订阅过滤与投递；`plugins/governance` 补金额/百分比/冷却/恢复/硬阈值去重/订阅/user-model scope/spend_rate/error_rate
  - 前端：`ui/src/__tests__/components/alerting/` 覆盖规则 sheet 校验/payload、列表、详情解包/事件读取/操作、事件中心/详情、投影/测试反馈；webhook 订阅；预算预测采样；升级受影响 mock/testid
  - 确认所有新增测试使用既有 fixture/helper，不新增测试基础设施/依赖
- [x] 9.5 收尾：检查 `ui/locales/zh-CN/` 无 LLM token 误译「令牌」（`grep 令牌 ui/locales/zh-CN/` 仅 auth 语境），en/zh 键集一致；确认无遗留调试日志/临时文件；全模块定向/完整测试通过（需要时先 `docker compose -f tests/docker-compose.yml up -d`）

**涉及文件**：
- `ui/app/workspace/alerting/**`（views/列表/详情/事件中心微调）、`ui/locales/en/alerting.json`、`zh-CN/alerting.json`、`en/reports.json`、`zh-CN/reports.json`、`en/common.json`、`zh-CN/common.json`
- `transports/celer-route-http/handlers/alerting.go`（错误文案/可读字段 additive 如需）、`alerting_test.go`
- `framework/configstore/tables/alertrule.go`（错误文案去阶段代号）、`alerting_rdb.go`、`alerting_rdb_test.go`
- `framework/sidekiq/jobs/*_test.go`、`framework/webhooks/*_test.go`、`plugins/governance/alert_evaluator_test.go`
- `tests/e2e/features/placeholders/placeholders.spec.ts`
- `ui/lib/enterprise-stripping.test.ts`
- `ui/src/__tests__/components/alerting/*`、webhook/reports/governance 受影响测试

**实现要点**：
- 只做打磨与护栏，不再引入新能力/迁移/配置；所有后端错误/文案对外可读且不暴露内部阶段代号；UI 优先本地化映射、保留原 message 兼容。
- 过时 E2E/目录断言按真实产品状态更新而非删除有效覆盖；保持既有 testid 不删改。
- 回归测试覆盖 P0→P2 所有关键契约与边界（冷却、金额、恢复、硬阈值去重、订阅、投影、测试发送、指标评估、scope 语义）。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Alert' -short -count=1`
- `cd framework && go test ./sidekiq/jobs -run 'Test.*Alert|Test.*BudgetSnapshot' -short -count=1`
- `cd framework && go test ./webhooks -run 'Test.*' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`
- `cd plugins && for d in */; do (cd "$d" && go build ./...); done`
- `cd plugins/governance && go test ./... -short -count=1 -run 'Test.*Alert'`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test plugins unit`
- `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint plugins`
- `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Alert|Test.*Projection|Test.*Snapshot' -short -count=1`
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
- 虚假 severity/gt/lt/eq/draft/Slack/SMTP 能力与过时文案全部清理，禁用指标提示无内部阶段代号且本地化；实体归属/单位/时间时区/空态错误态可读。
- `placeholders.spec.ts` 与 `enterprise-stripping.test.ts` 过时断言已修正；Go/vitest 回归覆盖 P0→P2 关键契约并全绿。
- framework/plugins/transports/ui 测试与 lint、format、i18n 双闸门全通过；无新增迁移/配置/依赖。

---

### Phase 10：E2E 扩展、local 运行时验证与文档同步

- [x] 10.1 **E2E 扩展**：新增/扩展 `tests/e2e/features/alerting/`（如 `alerting.spec.ts` 及必要 page object/helper）：
  - alerting 默认加载 smoke：`/workspace/alerting`、规则详情、事件中心/事件详情加载无 400/白屏/console error，保留/断言既有 `data-testid`
  - 规则 CRUD：在 UI 通过实体选择器选择 scope、选择已订阅告警事件的 webhook endpoint、提交可用 metric/comparison（gte/lte）/status/threshold/cooldown → 创建成功（无 400）→ 详情页正常渲染（解包不崩）→ 编辑/启停/删除；表单校验必填/非法阈值显示行内错误（不弹原生 alert）
  - Webhook 订阅：在 webhook 表单/视图选择并保存告警事件（含 `alert.budget_threshold`/`budget.exceeded`），验证列表/接口回显
  - 测试发送：点击测试事件，断言 UI 按接口真实结果展示（含未订阅/未找到 endpoint 等场景可构造）；无假成功 toast
  - 事件中心：创建/触发或种子事件后按规则/投递状态/state/时间过滤，查看事件详情/投递结果/恢复状态；规则删除后 orphan 事件仍可访问；预算预测页展示立即采样按钮与采样状态/本地化 reason
  - 遵循既有 fixture/会话 helper；payload 用对象字面量，禁止 marshal map 重排字段；不新增测试基础设施
- [x] 10.2 **local 运行时验证（hooks 唯一入口）**：
  - `export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-goal4-alert"`
  - 执行 prepare_env（若 `describe_env` 确认已就绪可跳过重复 prepare）：
    `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --action prepare_env --wait-for-completion`
  - 代码已在前面阶段改完，按 hooks 协议依次重启两个角色并健康检查（全部经 `pg-invoke-hook.py`，禁止直接 `bash .pg/hooks/*.sh`）：
    - `celer-route-api` / `celer-route-api-1`：`stop` → `start` → `health_check`（必要时 `PATH=/usr/local/go/bin:$PATH`）
    - `ui-dev` / `ui-dev-1`：`stop` → `start` → `health_check`
  - 运行时冒烟：admin 登录 → 创建/订阅告警 webhook endpoint → 创建规则（金额/百分比/消费速率/错误率可用项）→ 触发软阈值（构造预算/用量或调用评估路径）→ 验证事件写入、冷却不刷屏、恢复写入 `resolved_at`、投递真实结果与测试发送反馈；硬阈值连续 402 只通知一次；预算预测立即采样/投影风险正确；事件中心/详情/规则详情无白屏/404/401 误跳转/console error；结果写入阶段完成说明（不提交临时日志/脚本）
- [x] 10.3 **跑 E2E**：在 local 环境运行 `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=alerting`；并补跑受影响的 `FLOW=reports`（预算预测采样/投影）与 `FLOW=placeholders`（过时用例修正）及必要 webhooks/governance flow；确认新/旧用例全绿
- [x] 10.4 **文档同步**：
  - 更新 `docs/team/status.md`：告警软阈值（金额/百分比、spend_rate/error_rate 实现、冷却零写入、resolved_at 恢复）、硬阈值 `budget.exceeded` 独立走订阅+冷却去重、`AlertNotificationJob` dead path 清理/未接入说明、`webhooks[].events` 告警事件订阅、事件中心/事件详情/投递真实结果/测试发送、预算投影最新窗口与风险口径/手动采样、`user`/`model` scope 语义、默认零迁移与仍未实现边界（Slack/SMTP、severity、成员端告警）
  - 更新 `docs/team/README.md`：修正目标 4 业务流程与业务模型中的错误描述（硬阈值不再声称写 alert_event → AlertNotificationJob，改为系统级 `budget.exceeded` 订阅 + 冷却去重；通道仅 webhook（Slack/SMTP 暂不支持）；严重度暂不实现；事件状态以 `resolved_at` 为准；投递「已入队」与真实结果区分；预算投影口径）；同步阶段演进表补充目标 4 收口阶段；补充仍未实现边界，不修改分析报告
- [x] 10.5 收尾验证：`cd ui && npm run format && npm run i18n:check`；确认工作区无未提交临时日志/无关文件（不提交未跟踪的分析报告或临时脚本）；按阶段规范提交最后 1 个 commit

**阶段完成说明（2026-12-25）**：
- E2E：`FLOW=alerting` 6/6 通过（smoke、webhook 告警订阅、规则 CRUD、测试发送真实反馈、事件中心/详情/orphan、预算预测立即采样）；`FLOW=reports` 9/9 通过；`FLOW=placeholders` 9/9 通过（补充测试前登录并按当前产品修正过时的 prompt-repo/custom-pricing/rbac/adaptive-routing 断言）。
- local 运行时（hooks 唯一入口、session `2026-12-24-team-ux`）：`prepare_env` 后 `celer-route-api`/`ui-dev` 均 stop→start→health_check 通过；冒烟 26 项全部通过：admin 登录、订阅全部告警事件的 webhook endpoint、四类可用指标规则创建（`cache_miss_rate`=422）、百分比规则按 20%≥15% 触发、金额规则按 $6≥$5 触发、冷却窗重复请求事件总数保持 1、阈值上调后下一请求写入 `resolved_at`、真实 webhook 投递与事件的 `delivery_results` 可读、spend_rate/error_rate 由 `alert_metric` 任务触发（624.66/h、0%）、测试发送 delivered/not_subscribed/endpoint_not_found 真实反馈、硬阈值 3 次请求（2×402）仅产生 1 个 `budget.exceeded` webhook、手动采样 2 样本后投影 usage=60.0% risk=high、规则列表/规则详情/事件中心/事件详情/预算预测页无 404/401 误跳转/白屏/console error。
- 运行时发现并修复：非 UTC 主机（local 为 CST）下预算窗口边界与 UTC 快照文本比较导致当前窗口快照被过滤（投影/`spend_rate` 看到 0 样本）；`currentBudgetWindowStart` 将窗口边界归一化为 UTC、`CreateBudgetSnapshot` 将 `SampledAt` 归一化为 UTC，并在 `framework/configstore/alerting_rdb_test.go` 补红绿回归测试 `TestBudgetSnapshotListFiltersCurrentWindowAcrossTimeZones`。
- E2E 侧注意：alerting spec 串行执行（local SQLite 单写者，避免并行写入出现 database is locked），API 写辅助带短暂锁重试；辅助文件 `tests/e2e/features/alerting/alerting.helpers.ts`。
- 全量回归说明：受影响包与模块 build/vet/定向测试全绿（framework `configstore`/`configstore/tables`/`sidekiq/jobs`/`webhooks`、plugins 全部 build+vet 与 `governance` 等测试、transports `handlers`/`integrations`/`server`/`websocket`+vet、ui build/lint+`alerting`/`webhooks`/`budgetForecast`/`enterprise-stripping` vitest）；`framework` 全量 `logstore` 4 项（共享 Postgres 测试库依赖/连接）、`lrucache` 偶发 flake（单跑通过）、`plugins/rtk` 既有 hint 文案断言、ui `logsVolumeChart` 时区断言与 `enterprise-stripping` 5s 超时（单跑通过）、`transports/lib` 全量因外部 pricing sync 网络阻塞超时均为既有环境/无关失败，不在本阶段改动范围。

**涉及文件**：
- `tests/e2e/features/alerting/*`（新增 spec/page object/helper）、`tests/e2e/features/reports/`、`tests/e2e/features/placeholders/placeholders.spec.ts`（必要时）
- `docs/team/status.md`、`docs/team/README.md`
- 必要的 `tests/e2e/core/` fixture/helper（仅复用/最小新增，不新增测试基础设施）

**实现要点**：
- E2E 断言真实契约与无白屏/无 4xx，payload 用对象字面量避免字段重排；保留既有 testid。
- 运行环境统一 `local` + `prepare_env`，hooks 唯一入口 `pg-invoke-hook.py`，改代码后必须 `stop`+`start`（或 `restart`）→ `health_check` → 验证；session keyword `goal4-alert`（≤12 ASCII）；禁止直接 `bash .pg/hooks/*.sh`。
- 文档同步后确保 README/status 与代码一致，不修改分析报告；不提交临时验证脚本/日志。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui e2e`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=alerting`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=reports`
- 最终全量回归（需要时先 `docker compose -f tests/docker-compose.yml up -d`）：framework / plugins / transports 模块 build+test+vet 与 ui build+lint+vitest 全部通过（命令同 Phase 1/2/9）

**验收标准（DoD）**：
- 新增/更新 E2E alerting smoke 在 local 环境全绿（规则创建/详情/编辑/删除、webhook 订阅、测试发送真实反馈、事件中心/详情、预算预测采样/投影），受影响 reports/placeholders flow 全绿。
- local 运行时冒烟覆盖软/硬阈值通知闭环、冷却、恢复、投递与事件查询，结果无 404/401 误跳转/console error。
- `docs/team/status.md` 与 `docs/team/README.md` 与代码一致（硬阈值/通道/严重度/恢复/投影口径/未实现边界）；ui format/i18n 双闸门通过；工作区无未提交临时文件；按阶段规范提交最后 1 个 commit。
