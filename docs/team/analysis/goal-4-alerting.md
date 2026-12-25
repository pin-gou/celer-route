# 目标 4：告警闭环 — 用户体验五要素缺口分析

- **分析对象**：`docs/team/README.md`「目标 4：告警闭环——在「花爆了 / 出错了」之前通知到人」
- **分析基线**：`40e6cd45088f774cc3472513915bd97543a4a16d`（`test: 补齐目标3分账闭环 E2E、local 冒烟与文档同步`，2026-12-25）
- **分析方式**：只读代码走查（以当前代码为准；`docs/team/status.md`、`README.md` 仅作业务对照，不沿用其「已实现」结论）
- **主要覆盖范围**：
  - 后端：`transports/celer-route-http/handlers/alerting.go`、`framework/configstore/alerting_rdb.go`、`framework/configstore/tables/{alertrule,alert_event,budgetsnapshot}.go`、`framework/configstore/migrations.go`、`plugins/governance/{alert_evaluator,alertrulecache,main}.go`、`framework/sidekiq/jobs/{alertnotificationjob,budgetsnapshotjob}.go`、`framework/webhooks/{payload_alert,dispatcher}.go`、`framework/configstore/tables/webhooks.go`、`transports/config.schema.json`
  - 前端：`ui/app/workspace/alerting/**`、`ui/lib/store/apis/alertingApi.ts`、`ui/app/workspace/reports/budget-forecast/views/budgetForecastView.tsx`、`ui/lib/store/apis/reportsApi.ts`、`ui/app/workspace/webhooks/views/{webhookSheet,webhooksView}.tsx`、`ui/lib/types/webhooks.ts`、`ui/hooks/useNavItems.tsx`、`ui/locales/{en,zh-CN}/alerting.json`
  - 测试：`transports/celer-route-http/handlers/alerting_test.go`、`framework/configstore/alerting_rdb_test.go`、`framework/configstore/tables/alert_test.go`、`plugins/governance/{alert_evaluator_test,alertwebhook_test}.go`、`ui/src/__tests__`、`tests/e2e/features/{reports,placeholders}`
- **严重度定义**：
  - **P0**：核心闭环断裂，用户按正常路径操作会得到「看似成功但实际未生效」「页面不可用」或「告警丢失/刷屏」。
  - **P1**：主流程存在明显断点/需要绕过产品（curl、手工拼 UUID）或核心能力缺失，影响「提前预警、查到事件、判断是否送达」。
  - **P2**：局部体验、文案、一致性、可理解性、边缘场景或验证缺口。

> 说明：本报告区分「已文档化的设计取舍」（标注「取舍」）与「实现 bug / 缺口」；即使取舍本身成立，若 UI/接口没有把它表达出来，仍计入体验缺口。

---

## 一、五要素逐层缺口表

### 1. 战略层（Strategy）— 产品目标与用户心智是否对齐

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| S1 | **硬阈值 402 闭环与 README 承诺不一致，且会按请求刷屏**：README 说硬阈值「记录 alert_event → 交给 sidekiq AlertNotificationJob 异步重投」；代码实际在 `DecisionBudgetExceeded` 中直接对每个超限 budget 调用 `EnqueueBudgetExceeded`，**不读取 `alert_rules`、不写 `alert_events`、没有冷却**，只向订阅了 `budget.exceeded` 的 webhook endpoint 广播。`AlertNotificationJob` 仅被注册到 sidekiq，全仓库没有任何 `EnqueueAlertNotification` 调用点，是死路径。 | `docs/team/README.md:220-222`；`plugins/governance/main.go:1166-1181`；`plugins/governance/alert_evaluator.go:117-145`；`framework/sidekiq/jobs/alertnotificationjob.go:23-35,101-117`；`transports/celer-route-http/server/server.go:3299-3303`；grep `EnqueueAlertNotification` 仅命中定义处 | 每个 402 请求都会重复入队 `budget.exceeded`（无 cooldown/dedupe），持续超预算时变 webhook 洪水；硬阈值不会出现在事件历史中；管理员按规则配置的通道/范围对 402 完全不生效，和心智模型冲突。 | P0 |
| S2 | **`spend_rate` / `error_rate` 规则创建成功但永不触发**：README 把「消费速率、错误率」列为目标 4 指标；后端 `ValidAlertMetrics` 接受这两个值（不同于 `cache_miss_rate` 的 422 阻断），但 `AlertEvaluator.ruleMetricMatches` 只放行 `budget_usage_percent` 与 `budget_usage_amount`，且没有对应 sidekiq 评估任务。测试也显式断言 error_rate 被 inline 路径忽略。 | `docs/team/README.md:204-209`；`framework/configstore/tables/alertrule.go:44-61`；`plugins/governance/alert_evaluator.go:299-311`；`plugins/governance/alert_evaluator_test.go:228-263` | 管理员创建成功并看到 enabled 标签，却永远不会收到「错误飙升/消费过快」告警；这是「看似成功但实际未生效」，直接违背目标 4「出错之前通知到人」。 | P0 |
| S3 | **`budget_usage_amount` 阈值用百分比比较**：`evaluateOne` 只计算 `percent := CurrentUsage / max * 100`，对 `budget_usage_percent` 和 `budget_usage_amount` 都执行 `rule.ShouldFire(percent)`，事件 `MetricValue`/消息也写百分比；`budget_usage_amount` 的阈值语义（金额）从未使用 `CurrentUsage`。 | `plugins/governance/alert_evaluator.go:148-174,202-221`；`framework/configstore/tables/alertrule.go:45-46,148-158` | 按金额（如 $500）配的规则会用 0-100 的百分比去比较，结果要么永不触发、要么在错误水位触发；预算金额预警不可用。 | P0 |
| S4 | **「严重度」在数据模型与接口中不存在，阈值方向也残缺**：README 业务模型包含「阈值方向 × 严重度」；`TableAlertRule` 没有 `Severity` 字段（事件表也没有）；`Comparison` 常量与 `ShouldFire` 只支持 `gte/lte`，但 UI 提供 `gte/gt/lte/lt/eq` 五种。 | `docs/team/README.md:206-209`；`framework/configstore/tables/alertrule.go:70-76,115-129,148-158`；`framework/configstore/tables/alert_event.go:32-46`；`ui/app/workspace/alerting/views/alertRuleSheet.tsx:20`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:271` | 无法配置/区分 warning/critical，事件页的「严重度」列无真实数据；选 `gt/lt/eq` 会被后端拒绝（400）。「严重度分级通知」承诺落空。 | P1 |
| S5 | **事件「恢复（resolved）」生命周期只有列名/UI，没有实现**：README 定义事件为 `triggered / resolved`；表里有 `ResolvedAt` 列，但全仓库无任何写入 `ResolvedAt` 的路径，评估器也不会在指标回落时更新既有事件；UI 却展示 firing/resolved 状态与恢复时间，并据此做筛选。 | `docs/team/README.md:209`；`framework/configstore/tables/alert_event.go:43-44`；`plugins/governance/alert_evaluator.go:181-249`（仅 Create/UpdateDeliveryStatus，无 ResolvedAt）；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:45-53,232-235,266-276` | 告警只能「触发」不能「恢复」，管理员无法知道异常是否仍在持续；事件状态筛选与恢复时间列永远不成立。 | P1 |
| S6 | **通道承诺 Slack/SMTP，但只有 Webhook 可保存**：README 和 UI 副标题/表单提供 webhook / Slack / SMTP；后端 `BeforeSave` 明确拒绝非 webhook 通道（`not implemented in this release`）。这是已声明的 P0 取舍，但产品面仍暴露不可用选项且无说明。 | `docs/team/README.md:208`；`framework/configstore/tables/alertrule.go:85-106,211-220`；`ui/app/workspace/alerting/views/alertRuleSheet.tsx:23,232-237`；`ui/locales/zh-CN/alerting.json:3,70` | 管理员选择 Slack/SMTP 后保存直接 400，且提示为英文技术错误；对「通知到人」的多通道能力产生错误预期。 | P1 |
| S7 | **「通知到人」缺少收件人/团队视角**：告警规则与事件全部是 admin-only；通知目标是 webhook endpoint 而非团队成员/团队 owner；团队详情/成员/预算页没有任何订阅或查看告警的入口。成员/团队 owner 无法知道团队预算正在告警或已超限。 | `transports/celer-route-http/handlers/alerting.go:74-88`（admin 路由）；`ui/hooks/useNavItems.tsx:168-173,410-415`；`ui/app/workspace/governance/teams/$teamId/views/teamBudgetSection.tsx:80-103`；`docs/team/README.md:198-231` | 目标 4 的「提前通知到人」实际只到达管理员自建 webhook；团队 owner 没有自助可见性，规模化运营需要管理员人工转达。 | P1 |

### 2. 范围层（Scope）— 功能是否覆盖「配规则 → 触发 → 通知 → 查事件 → 预测」

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| R1 | **规则创建表单与后端契约系统性错配，UI 正常路径无法创建规则**：前端 metric 枚举为 `cost_per_minute / cost_per_request / request_error_rate / tokens_per_minute / budget_consumption`，后端只接受 `budget_usage_percent / budget_usage_amount / spend_rate / error_rate / cache_miss_rate`；comparison 含 `gt/lt/eq`；status 含 `draft`；channel 发送 `{type, target}` 而后端要求 `webhook_id`；scope 缺 `user/model`。除全局 + threshold 外几乎任意组合都会 400。 | `ui/lib/store/apis/alertingApi.ts:9-34,53-63`；`ui/app/workspace/alerting/views/alertRuleSheet.tsx:19-23,43,74-89,239-243`；`framework/configstore/tables/alertrule.go:20-38,44-61,70-76,80-83,180-220`；`ui/app/workspace/alerting/views/alertRulesTable.tsx:37-38` | 管理员在 UI 新建规则必然失败（raw English 400 toast）；目标 4 的入口完全不可用，只能 curl 绕过。 | P0 |
| R2 | **Webhook 端点无法在前端/配置文件中订阅告警事件**：后端支持 6 种事件（含 `alert.budget_threshold / alert.spend_rate / alert.error_rate / budget.exceeded`）且 dispatcher 按 endpoint 的 `events` 过滤；但 UI 类型、表单 zod schema、`config.schema.json` 的 `webhooks[].events` 枚举都只有 `async_job.completed / async_job.failed`。 | `framework/configstore/tables/webhooks.go:24-56`；`framework/webhooks/dispatcher.go:190-228,337-367,662-664`；`ui/lib/types/webhooks.ts:5-10`；`ui/app/workspace/webhooks/views/webhookSheet.tsx:33`；`transports/config.schema.json:1363-1372` | 即使通过 curl 建了规则并绑定 webhook_id，只要端点未订阅对应 alert 事件，投递会被 `subscribesTo` 静默跳过；`budget.exceeded` 通过 UI/配置文件完全无法订阅。通知闭环在产品内不可配置。 | P0 |
| R3 | **事件前端类型与后端响应字段全面错配，历史事件不可读/筛选恒空**：前端期望 `rule_name/metric/value/comparison/status(firing\|resolved)/severity/channels`；后端返回 `event/metric_value/threshold/message/delivery_status/webhook_delivery_id/triggered_at/resolved_at`。详情页把 `status=firing\|resolved` 传给后端，后端按 `delivery_status = ?` 过滤（合法值仅 pending/delivered/failed/skipped），因此选任何事件状态都返回 0 条；页面读取 `ev.status/ev.severity/ev.value` 均 undefined。 | `ui/lib/store/apis/alertingApi.ts:65-98,151-167`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:23-39,45-53,264-278`；`framework/configstore/tables/alert_event.go:16-45`；`framework/configstore/alerting_rdb.go:236-238` | 管理员看不到事件观测值、严重度、投递状态，也无法按状态筛选；事件历史等于不可用。 | P0 |
| R4 | **没有全局事件中心/事件详情/完整过滤**：后端有 `GET /api/alert-events`（支持 rule_id/scope/event/status/start_time/end_time 过滤）和 `GET /api/alert-events/{id}`；前端只有规则详情里的 `recent_events/rule_id` 嵌入表，没有事件列表页、事件详情页、时间/scope/event 过滤，`useGetAlertEventQuery` 定义了但无任何页面使用。 | `transports/celer-route-http/handlers/alerting.go:84-85,356-410`；`framework/configstore/alerting_rdb.go:218-260`；`ui/lib/store/apis/alertingApi.ts:169-185`；`ui/app/workspace/alerting` 仅 `page.tsx` 与 `$ruleId` | 管理员无法回答「最近哪些告警在触发/失败/被跳过」；删除规则后事件仍保留但 UI 完全无入口可查，审计价值丢失。 | P1 |
| R5 | **规则详情的预算投影卡片绑定错误**：前端仅在 `rule.metric === "budget_consumption"` 时展示投影，但这是不存在的前端旧枚举（后端是 `budget_usage_percent` 等）；查询又把 `ruleId` 当 `budgetId` 传给 `/api/governance/budgets/{id}/projection`。规则模型本身也没有「关联 budget_id」字段。 | `ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:54-61`；`ui/lib/store/apis/reportsApi.ts:739-742`；`framework/configstore/tables/alertrule.go:115-129` | 投影卡片永远不展示或查询错 budget（404）；管理员无法从规则页看到所监控预算的耗尽风险。 | P1 |
| R6 | **预算投影缺少采样控制与数据新鲜度说明**：后端 `POST /api/alert-rules/snapshot-budgets` 可手动触发采样，但 UI 无任何调用；每小时 ticker 在进程启动后等待 1 小时才首次采样；预算预测页仅展示 `lastSampled`，不展示 `sample_count`/采样是否停更/窗口重置；投影端点响应也没有 `job_id`（注释说返回 job id，实际只返回 `{"status":"queued"}`）。 | `transports/celer-route-http/handlers/alerting.go:468-482`；`transports/celer-route-http/server/server.go:3328-3345`；`ui/app/workspace/reports/budget-forecast/views/budgetForecastView.tsx` 无 snapshot-now；`ui/lib/store/apis/reportsApi.ts:338-349` | 本地/新部署要等 1-2 小时才有投影；看到「无预测」时无法判断是等待中、采样失败还是预算刚被重置；无法手动验证投影链路。 | P2 |
| R7 | **`user` / `model` 作用域不可达或语义含糊**：UI scope 选项只有 global/team/customer/virtual_key；后端接受 user/model；但评估器 `budgetsToAlertScopes` 只从 `TeamID/VirtualKeyID/CustomerID/ProviderConfigID/ModelConfigID` 产出 scope，从不产出 `AlertScopeUser`（成员额度是 `scope=user` 的 wildcard model config，最终被当成 `model` 且 `scope_id=model_config_id`）。 | `framework/configstore/alertrule.go:20-38`；`plugins/governance/alert_evaluator.go:265-297`；`framework/configstore/tables/budget.go:112-118`；`ui/app/workspace/alerting/views/alertRuleSheet.tsx:22`；`ui/lib/store/apis/alertingApi.ts:24` | admin 无法从 UI 为某个团队/成员配置额度预警；即便 API 建 user/model 规则，`scope_id` 究竟填 user_id、model_config_id 还是 model 名没有产品定义，容易配了不触发。 | P1 |
| R8 | **事件留痕不足以支撑审计**：规则硬删除只保留无 FK 的 `rule_id`，事件不保存规则名、通道快照、严重度；列表接口不 join 规则名；UI 期望 `rule_name/channels` 但后端没有。 | `framework/configstore/alerting_rdb.go:123-135`；`framework/configstore/tables/alert_event.go:32-45`；`ui/lib/store/apis/alertingApi.ts:65-81` | 规则改名/删通道/删除后，历史事件无法还原当时通知了谁；「按规则查看」与审计证据链不完整。 | P2 |
| R9 | **事件时间窗口/时区筛选缺失**：后端 `listAlertEvents` 支持 `start_time/end_time` RFC3339（但 UI client 未暴露这些参数），页面无窗口控件；时间用 `toLocaleString()/toLocaleDateString()` 本地展示且不标时区；预算预测 `window_ends_at` 只显示日期不显示时分。 | `transports/celer-route-http/handlers/alerting.go:371-380`；`ui/lib/store/apis/alertingApi.ts:83-91`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:205,266,275`；`ui/locales/en/reports.json:42`（reports 已有 UTC 口径说明） | 跨时区运营时触发时间/预计耗尽时间易误读；无法按值班窗口或自然日回放告警。 | P2 |
| R10 | **P1 指标禁用的可理解性（取舍成立，提示粗糙）**：`cache_miss_rate` 在 UI 隐藏、后端返回 422，设计取舍正确；但错误信息使用内部阶段代号 `"reserved for a future release"`（handler/table 均含 P1 字样），没有面向用户的中文说明/文档入口。 | `framework/configstore/tables/alertrule.go:40-68,192-194`；`transports/celer-route-http/handlers/alerting.go:132-135,165-168`；`docs/team/status.md:99` | 通过 API/旧客户端遇到该指标只看到英文技术术语，不知道何时可用、是否配置错误。 | P2 |
| R11 | **测试覆盖严重不足且既有用例过时**：`alerting_test.go` 只覆盖投影纯函数；没有 handler CRUD/事件列表/测试发送回归；`budgetsnapshotjob` / `alertnotificationjob` 没有测试；UI 没有 alerting 组件 vitest；`placeholders.spec.ts` 仍断言旧占位页 testid `alert-rules-title/read-more`；`enterprise-stripping.test.ts` 把 `alerting` 列为应移除目录而仓库已存在该目录（当前已知失败项）。 | `transports/celer-route-http/handlers/alerting_test.go:1-120`；`framework/sidekiq/jobs` 无 snapshot/notification 测试；`ui/src/__tests__` 无 alerting 用例；`tests/e2e/features/placeholders/placeholders.spec.ts:9-17`；`ui/lib/enterprise-stripping.test.ts:10-23` | 契约错配（metric/channel/event shape/详情 wrapper）上线前没有任何红绿护栏；后续修复容易再次回归。 | P2 |

### 3. 结构层（Structure）— 信息架构、导航与流程组织

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| T1 | **入口分散且缺少跨页动线**：Alerting 同时作为「Observability」子项和顶层项出现（依赖 `hidden`/折叠逻辑）；预算预测在 Reports 下；团队详情/预算卡片/成员用量/虚拟密钥详情都没有「为此预算建告警 / 查看投影 / 查看告警规则」链接，告警规则详情也没有跳转到预算预测/所属团队/VK 的入口。 | `ui/hooks/useNavItems.tsx:167-205,409-445`；`ui/app/workspace/governance/teams/$teamId/views/teamBudgetSection.tsx:80-103`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:101-120`；`ui/app/workspace/reports/budget-forecast/views/budgetForecastView.tsx` | 管理员发现「某团队预算快耗尽」后要手工跳 Alerting 再抄 UUID 配规则；告警触达后无法一键回看预算/成员归属，运营动线断裂。 | P2 |
| T2 | **规则列表信息不足，不能表达「规则是否真的在工作」**：列表只有名称/范围/指标/阈值/状态/通道数，没有最近触发时间、最近投递状态、冷却中状态、是否命中过；没有快捷 enable/disable（只能进编辑 sheet 保存）。 | `ui/app/workspace/alerting/views/alertRulesTable.tsx:215-300`；`ui/app/workspace/alerting/views/alertRuleSheet.tsx:42,154-166` | 管理员无法一眼识别「配了但从不触发」「投递失败」「冷却中」的规则，只能逐条打开详情（而详情当前会崩）。 | P2 |
| T3 | **作用域与通道配置依赖手工文本/UUID，未复用实体选择器**：scope_id 是自由文本 `placeholder="UUID"`；列表只截前 8 位 UUID；通道目标是 URL/地址自由文本而非现有 webhook endpoint 选择器；违反项目「实体选择器不得手写」规范。 | `ui/app/workspace/alerting/views/alertRuleSheet.tsx:121-133,239-243`；`ui/app/workspace/alerting/views/alertRulesTable.tsx:255-258`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:150-153` | 管理员需要去别处查 UUID 再复制，易填错 team/VK/customer；通道填 URL 也不会成为后端要求的 webhook_id，直接失败。 | P1 |
| T4 | **事件历史被折叠在规则详情里，没有独立事件中心/详情页**：无 `/workspace/alerting/events` 或事件详情路由；事件查询接口已支持多维过滤，但产品结构没有承载「告警事件列表 → 单条详情/关联规则/投递记录」。 | `ui/app/workspace/alerting` 目录（仅列表与 `$ruleId`）；`ui/lib/store/apis/alertingApi.ts:169-172` 未使用 | 巡检告警历史必须逐条规则点进去；已删除规则的事件逻辑上保留但无处可查；故障复盘缺入口。 | P1 |
| T5 | **规则详情缺少编辑/删除/启停与投递明细**：详情页只有返回、测试按钮；没有编辑入口、没有删除/启停、没有通道投递历史/失败原因；需要返回列表重找规则。 | `ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:99-158` | 告警处置时「查看规则 → 关掉它」路径绕远；无法在详情中确认通知是否真的送达。 | P2 |

### 4. 骨架层（Skeleton）— 交互、状态、错误处理与核心计算

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| K1 | **规则详情页加载即崩溃**：`GET /api/alert-rules/{id}` 返回 `{rule, recent_events}`，RTK `getAlertRule` 却声明/直接返回 `AlertRule`；详情视图拿到包装对象后 `rule.channels.length` 为 undefined，渲染直接抛 TypeError（页面白屏/错误边界缺失）。同时 `recent_events` 被忽略，仍单独发事件请求。 | `transports/celer-route-http/handlers/alerting.go:244-252`；`ui/lib/store/apis/alertingApi.ts:121-124`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:47,65-85,147-153` | 点开任何规则都不可用；测试按钮/事件历史/投影全部无法访问。 | P0 |
| K2 | **冷却逻辑在热路径写「skipped」事件，并让冷却在持续流量下永不过期**：命中规则后若在冷却窗内，仍 `CreateAlertEvent` 写一条 `skipped` 事件；该事件的 `triggered_at=now` 又会被下一次 `LatestAlertEventForRule` 查到，于是「每次请求都写一条 skipped 事件」，且只要流量持续，最新事件永远在冷却窗内，真实告警再也不会重发。注释说的「skip the write」与实际相反。 | `plugins/governance/alert_evaluator.go:190-212`；`framework/configstore/alerting_rdb.go:262-280`；`ui/lib/store/apis/alertingApi.ts:65-81`（事件列表会被 skipped 淹没） | 核心告警循环失效：高频请求下 DB 每请求多一条事件写入、冷却永不结束、一次告警后不再提醒；事件表/磁盘快速增长。 | P0 |
| K3 | **投递状态「已送达」实际只是「已入队」，真实结果不可见**：`EnqueueAlertEvent` 返回 `queued > 0`（至少一个 job 插入）后立刻把事件置为 `delivered`；真实成功/失败/重试结果只落在 `webhook_deliveries`，事件 API/UI 既不关联也不展示；UI 事件类型甚至没有 `delivery_status` 字段。 | `plugins/governance/alert_evaluator.go:239-248`；`framework/webhooks/dispatcher.go:190-228,545-610`；`framework/configstore/tables/alert_event.go:11-21`；`ui/lib/store/apis/alertingApi.ts:65-81` | 管理员以为通知已到达（其实可能被接收端拒绝/进入重试）；投递失败无法从告警事件定位，无法满足「通知是否到人」的可见性。 | P1 |
| K4 | **「发送测试事件」反馈假成功且跨 DB 存在隐患**：后端返回每通道 `status/status_code/error` 以及 `warning`，前端 mutation 类型写成 `{ok,message?}` 且完全忽略响应，永远 toast「Test event sent」；后端只有找到 endpoint 时才写 event（且不校验 endpoint 是否订阅该事件/是否 disabled）；测试事件 ID 为 `"test-"+uuid`（41 字符）写入 `varchar(36)` 的 `alert_events.id`，PostgreSQL 下会持久化失败只返回 warning。 | `transports/celer-route-http/handlers/alerting.go:274-330,352-354`；`framework/webhooks/dispatcher.go:281-322`；`framework/configstore/tables/alert_event.go:33`；`ui/lib/store/apis/alertingApi.ts:147-149`；`ui/app/workspace/alerting/views/alertRulesTable.tsx:116-123`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:90-97` | 测试通知实际失败/未持久化时 UI 仍提示成功，管理员误判通道可用；上线 Postgres 后测试事件在事件列表缺失。 | P1 |
| K5 | **规则表单校验与错误反馈粗糙**：仅校验 name 非空和至少一个通道；校验失败用浏览器 `alert()`；threshold 非数字静默回退为 0，cooldown 非数字静默回退 15；无行内错误；后端校验错误（英文）只 toast 原文；编辑时把旧 rule channels 原样回填，`target` 字段并非后端 shape。 | `ui/app/workspace/alerting/views/alertRuleSheet.tsx:69-90,45-67`；`ui/app/workspace/alerting/views/alertRulesTable.tsx:90-104`；`transports/celer-route-http/handlers/alerting.go:137-139,172-174` | 管理员不知道哪个字段不合法；阈值输入异常会被悄悄改成 0（可能造成「每条请求都告警」）；阻塞式 alert 与整体设计不一致。 | P2 |
| K6 | **投影计算存在陈旧/误判风险**：① `ListBudgetSnapshotsForBudget` 按 `sampled_at ASC LIMIT 200` 返回**最早** 200 条；超过约 200 小时（8.3 天）后投影只用最早的一批快照，与 `latest` 的当前用量/时间完全脱节；② `rate <= 0` 直接返回 `Risk: "low"`，即使当前用量已 95%（无流量/刚退款时给出绿色低风险）；③ 快照跨预算重置窗口未过滤，月度/日度重置会制造负斜率和错误 ETA；④ `riskLevel` 注释写「按剩余窗口 50%/80%」但实现是固定 24h/72h；⑤ 无保留清理策略。 | `framework/configstore/alerting_rdb.go:299-315`；`transports/celer-route-http/handlers/alerting.go:449,498-535,558-574`；`framework/configstore/tables/budgetsnapshot.go:17-20`；`framework/sidekiq/jobs/budgetsnapshotjob.go:72-81` | 运行数天后预测越来越失真；高用量+零斜率被标为 low 会误导决策；预算重置后 ETA 可能为负/乱跳。 | P1 |
| K7 | **事件查询错误被吞，失败伪装成空态**：规则详情解构 `useListAlertEventsQuery` 未取 `error/isError`，接口失败时仍显示「暂无事件」；`getBudgetProjectionQuery` 失败也仅按无数据展示英文 reason。 | `ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:47-61,251-262`；`ui/app/workspace/reports/budget-forecast/views/budgetForecastView.tsx:55-92` | 后端故障/参数非法会被误读为「没有告警发生」，失去故障信号。 | P2 |
| K8 | **预算投影接口注释/行为与前端预期有偏差**：`snapshotBudgetsNow` 注释说返回 job id、UI 可轮询，实际响应只有 `{"status":"queued"}`；`BudgetProjectionResponse` 无 `reason` 的本地化映射，`localizeBudgetForecastError` 只用于 HTTP error，不处理 `reason`。 | `transports/celer-route-http/handlers/alerting.go:468-482`；`ui/lib/store/apis/reportsApi.ts:338-349`；`ui/lib/utils/reportMessages.ts:185-189`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:207` | 无法确认手动采样何时完成；英文 reason 直接展示在中文 UI。 | P2 |

### 5. 表现层（Surface）— 文案、i18n、视觉与数字呈现

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| V1 | **多处文案与实现/后端枚举相反**：副标题与 sheet 描述承诺 Slack/SMTP；metric 文案对应前端错误枚举；`status_firing/status_resolved/severity_*` 文案对应不存在的后端字段；列表阈值直接显示 `gte/lte` 原始字符串；事件页把未定义字段渲染为空 Badge/空白值；详情风险徽标直接显示英文 `high/medium/low`；规则/通道名称 `webhook/slack/smtp` 未本地化。 | `ui/locales/en/alerting.json:3,18-26,70`；`ui/locales/zh-CN/alerting.json:3,18-26,70`；`ui/app/workspace/alerting/views/alertRulesTable.tsx:260-262`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:193-201,266-273` | 中文管理员看到未经本地化的技术枚举和空字段；对产品能力产生错误预期（以为 Slack/SMTP/严重度可用）。 | P1 |
| V2 | **技术标识直接暴露，缺少可读归属与单位**：范围列只显示截断 UUID，无团队/VK/成员名；规则阈值无单位（百分比/%/美元/每小时金额/错误率意义不明）；列表通道只有数量不显示目标；详情显示 rule UUID、通道 `type · target`（target 不是后端字段）。 | `ui/app/workspace/alerting/views/alertRulesTable.tsx:255-268`；`ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:108-112,128-155` | 管理员需要人工查 UUID 才知道规则监控谁；无法凭列表判断阈值单位是否合理，误配风险高。 | P2 |
| V3 | **时间呈现口径不清**：触发/恢复时间用浏览器本地时区 `toLocaleString` 且无时区标注；预计耗尽时间只显示日期；后端统一 UTC 存储，reports 页面已声明「UTC 窗口 + 本地展示」但 alerting 页未说明；时区差异可能导致对值班时间/重置窗口的误读。 | `ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:205,266,275`；`framework/configstore/tables/alert_event.go:43-44`；`ui/locales/en/reports.json:42`（对比） | 跨时区团队看告警时间容易偏差数小时；跨月/跨日重置边界不可解释。 | P2 |
| V4 | **空态/错误态与操作反馈不完整**：规则列表空态卡文案较完整，但事件错误=空态、规则详情错误显示 `getErrorMessage(ruleError)` 可能为空、测试事件成功 toast 与真实通道结果无关、表单校验使用原生 alert；预算预测无 snapshots 时只显示英文 reason（无窗口/采样时间说明）。 | `ui/app/workspace/alerting/$ruleId/views/alertRuleDetailView.tsx:73-77,251-262`；`ui/app/workspace/alerting/views/alertRuleSheet.tsx:73-78`；`ui/app/workspace/alerting/views/alertRulesTable.tsx:116-123`；`ui/app/workspace/reports/budget-forecast/views/budgetForecastView.tsx:174-181` | 失败被误认为没有数据，成功可能并非真实成功；用户无法判断下一步该检查什么。 | P2 |
| V5 | **后端英文消息直接进入中文 UI**：事件 `message` 由后端拼英文（`fired: ... % of $...`、`suppressed by cooldown`）；规则创建 400 错误（`alert rule metric "x" is not supported` 等）、测试事件 warning 均为英文原始字符串，前端直接 toast/展示。 | `plugins/governance/alert_evaluator.go:204,221`；`framework/configstore/tables/alertrule.go:178-218`；`transports/celer-route-http/handlers/alerting.go:133,138,166,173`；`ui/app/workspace/alerting/views/alertRulesTable.tsx:101-123` | 中文用户排查配置错误需要理解英文数据库校验信息；产品质感与可读性下降。 | P2 |

---

## 二、严重度汇总

| 严重度 | 数量 | 条目 |
|---|---|---|
| P0 | 8 | S1、S2、S3、R1、R2、R3、K1、K2 |
| P1 | 13 | S4、S5、S6、S7、R4、R5、R7、T3、T4、K3、K4、K6、V1 |
| P2 | 15 | R6、R8、R9、R10、R11、T1、T2、T5、K5、K7、K8、V2、V3、V4、V5 |

---

## 三、与其它目标的依赖 / 重叠提示

- **目标 1（身份与成员体系）**：
  - 告警路由全部走 admin 中间件，成员门户与团队 owner 没有告警/事件读取端点。若后续要「通知到团队 owner」，必须复用成员会话（`bf_member_session`）与成员归属（`user_id`/`team_id`），不要另造人名列。
  - 团队成员/团队角色可为后续「团队级告警收件人/严重度升级」提供身份基础；本轮默认不做成员端告警中心（见决策记录）。
- **目标 2（团队共享套餐）**：
  - `budgetsToAlertScopes` 与治理预算模型强耦合：成员额度是 `scope=user` + wildcard 的 `governance_model_configs` 预算，当前告警侧只看到 `ModelConfigID`，`user` scope 不可达（R7）。修复时需复用目标 2 的 `user` 归属约定，而不是新增独立告警 user 映射表。
  - 团队详情已有预算/成员用量/共享密钥/模型策略区域，目标 4 的「告警规则入口 / 投影入口」应作为团队详情的跨页链接（T1），避免再造团队级告警页面。
- **目标 3（分账闭环）**：
  - `budget_snapshots`、`/api/governance/budgets/{id}/projection`、`/workspace/reports/budget-forecast` 已由目标 3 挂入报表导航与预算归属筛选；目标 4 直接复用，**不新建第二套预测体系**。投影计算修复（K6）同时影响目标 3 的预算预测页，必须统一修在 `handlers/alerting.go` / `alerting_rdb.go`。
  - `goal-3-cost-allocation.md` 已指出 `cost/forecast` 降级指向预算投影；目标 4 不应恢复第二套 forecast。
  - 告警阈值基于治理热路径的 **actual 成本** 预算水位（与目标 3「预算/额度按 actual、账单按 standard」边界一致）；`spend_rate` 若后续实现，默认沿用 actual 口径并在文案标注，不改变目标 3 的标准账单口径。
- **目标 5（安全与资产防护）**：
  - 告警投递复用现有 webhook endpoint（签名、SSRF、header 保护、队列重试）。本目标不新增 Slack/SMTP URL 字段或自由 URL 通道，避免绕过 SSRF/凭证保护；若未来开放，必须复用 endpoint 安全策略。
  - 告警事件/详情页包含 scope_id 等实体标识，开放给成员端时需按目标 5 的信息边界裁剪（不暴露 provider key / 实际成本明细）。
- **与 `core/` provider-harness 的关系**：
  - 本目标改动集中在 `framework/configstore`、`framework/sidekiq/jobs`、`framework/webhooks`、`plugins/governance`、`transports/celer-route-http`、`ui/`，**不改 provider 请求/响应 wire 行为**；按规则可显式豁免新增 provider-harness 用例，但需要在计划中写明豁免理由。若改动 governance 热路径（冷却/金额阈值/硬阈值），需补 Go 单测与 configstore 测试，而非依赖 harness。

---

## 四、建议的本目标范围

### P0（必须完成，否则目标 4 核心闭环不成立）

1. **统一规则 CRUD 前后端契约（R1 + T3 的必选部分）**
   - 前端 `AlertMetric`/`AlertComparison`/`AlertRuleStatus`/`AlertChannel`/`AlertScope` 对齐后端 canonical 值：metric 用 `budget_usage_percent / budget_usage_amount / spend_rate / error_rate`；comparison 仅 `gte/lte`；status 仅 `enabled/disabled`；channel 用 `webhook_id` 并复用 webhook endpoint 选择器；scope 使用现有实体选择器（team/customer/virtual_key；user/model 视 R7 决策或暂隐藏）。
   - 移除/禁用不可用的 Slack/SMTP/draft/gt/lt/eq 选项；补充行内校验与本地化错误，代替 `alert()` 与静默回退 0。
   - 保留后端校验并补 handler CRUD 契约回归测试 + UI vitest + E2E 创建/编辑成功用例。
2. **让 Webhook 端点可订阅告警事件（R2）**
   - 在 `ui/lib/types/webhooks.ts`、`webhookSheet.tsx`、`webhooksView.tsx`、`ui/locales`、`transports/config.schema.json` 的既有 `webhooks[].events` 枚举中加入 `alert.budget_threshold / alert.spend_rate / alert.error_rate / budget.exceeded`；后端 `WebhookEvent.IsValid` 已支持，无需新增字段/环境变量。
   - 规则通道选择器只展示已启用且已订阅对应事件的 endpoint（或明确提示未订阅将跳过）。
3. **修正软阈值指标语义（S3 + S2 的 P0 gate）**
   - `budget_usage_amount` 用 `budget.CurrentUsage`（或等值金额）比较 `rule.Threshold`，事件 `MetricValue`/消息/payload 按金额输出；`budget_usage_percent` 保持百分比；补两者回归测试。
   - `spend_rate` / `error_rate` 在实现前不得静默接受：按 `cache_miss_rate` 同策略返回 422 并在 UI 隐藏/标注「暂不可用」（P1 再实现）。
4. **修复冷却实现（K2）**
   - 冷却命中时不写 `skipped` 事件（或只做异步限频统计，绝不更新 `triggered_at`）；`LatestAlertEventForRule` 查询只考虑真实触发事件（排除 skipped）；热路径在冷却期零写入；补「持续流量下冷却到期后能再次触发」的红绿测试。
5. **修复硬阈值通知闭环（S1）**
   - 默认语义建议保持「系统级 `budget.exceeded` 独立于规则，走现有 webhook endpoint 订阅 + 持久 queue」：对同一 `(scope_type, scope_id, budget_id)` 增加冷却/去重，避免每个 402 请求都入队；并在代码/README/status 中移除「硬阈值记录 alert_event → AlertNotificationJob」的错误描述（或将该 job 明确标为未使用并删除注册）。
   - 若产品要求硬阈值也必须落到 `alert_events` 并可查，则复用现有 `alert_events`（不新增表）为匹配规则生成事件/系统事件，并明确 `rule_id` 语义；不要保留当前「规则通道对 402 无效」的割裂。
   - 补「连续 402 只通知一次」「订阅/取消订阅 endpoint 生效」回归测试。
6. **修复规则详情崩溃与事件契约（K1 + R3）**
   - 前端 `getAlertRule` 正确解析 `{rule, recent_events}`（或后端追加兼容字段但默认优先修前端），详情页不再崩。
   - 前端 `AlertEvent` 类型、列表列、筛选对齐后端真实字段：`event/metric_value/threshold/message/delivery_status/triggered_at/resolved_at`；状态筛选改用后端合法 `delivery_status` 值；「触发中/已恢复」由 `resolved_at` 推导展示（若保留该视图）；补详情页渲染测试。
   - 详情/列表展示真实的投递状态（至少区分 pending/queued/failed/skipped），不再把 `delivered` 当成已送达（见 K3 决策）。

### P1（主流程可用性与体验闭环）

7. **补齐事件中心与恢复生命周期（S5 + R4 + T4）**
   - 增加全局事件列表/事件详情页或至少在告警页提供事件 tab：支持按规则/scope/事件/投递状态/时间过滤，展示规则名/归属可读名称/投递结果；已删除规则的事件仍可访问（显示 orphan）。
   - 实现 `resolved_at`：评估器在预算/指标回落时把未恢复事件标记 resolved（复用现有列，不新增迁移）；UI 展示触发→恢复时长与状态筛选。
8. **修正预算投影正确性与运营面（K6 + R5 + R6 + K8）**
   - `ListBudgetSnapshotsForBudget` 改为取最新 N 条（倒序取再反转）或按当前窗口过滤；投影只使用当前预算窗口内快照；`rate <= 0` 时风险按 `riskLevel(usagePercent, 0)` 而非一律 low；统一风险阈值文档与测试；可选加保留/清理策略。
   - 修正规则详情投影绑定：去掉不存在的 `budget_consumption` 判断和 `ruleId → budgetId` 误用；改为在预算预测/团队预算卡片按 budget_id 展示投影并支持「关联告警规则」，规则详情只在确有 budget_id 可关联时展示。
   - UI 暴露「立即采样」（复用 `POST /api/alert-rules/snapshot-budgets`）并展示采样状态/上次采样/样本数；handler 返回 job id 或真实状态，与注释一致；预算预测卡片复用本地化 reason。
9. **让作用域语义闭环（R7 + S7 的最小面）**
   - `budgetsToAlertScopes` 支持 `user` 作用域（从 user-scope model config 预算解析出 user_id）并明确 `model` 作用域 scope_id 约定；UI 增加实体选择器；若本轮不做成员端告警，至少在团队详情预算区展示「该预算的告警规则/最近事件」只读入口。
10. **补齐通知可观测性与测试发送反馈（K3 + K4）**
    - 事件/规则视图展示真实投递结果（可从现有 `webhook_deliveries` 按 event_id 关联或让 dispatcher 回写状态），明确区分「已入队」与「已送达」；
    - 「发送测试事件」按响应展示每通道成功/失败/未找到 endpoint，不能永远成功 toast；修复测试事件 ID 长度以适配 `varchar(36)`（如用普通 UUID 或复用 `alert_events.id` 生成器）并校验 endpoint 启用+订阅状态。
11. **指标实现补齐（S2 的 P1）**
    - 基于现有 `budget_snapshots` 实现 `spend_rate` 评估任务（侧车 sidekiq timer 或复用快照 tick），基于现有 logstore 实现 `error_rate` 滚动窗口评估；补冷却/事件/投递；不新增配置字段，任务周期沿用既有 sidekiq 机制或从现有数据推导。
12. **导航与实体选择器完善（T1 + T3 剩余 + T2 + T5）**
    - 规则列表增加最近触发/最近投递/快速启停；详情增加编辑/删除/启停与投递明细；告警与团队/VK/预算/报表页互链；统一实体选择器与可读名称展示。

### P2（打磨项，可并行或独立小 PR）

- S4/V1：严重度取舍落地（默认不新增迁移，移除 UI 虚假 severity 列/文案；若产品必须严重度分级，另立 additive 迁移 `alert_rules.severity`/事件快照字段并评审）；统一比较符/状态/通道本地化。
- R8/R6/R9：事件留痕（规则名/通道快照可在查询层 join 或展示时解析，不新增表）、时间窗口/时区标注与 UTC 说明、预算预测采样新鲜度与样本保留。
- R10：P1 指标禁用文案本地化（说明「计划未来版本提供」，去掉内部阶段代号）。
- R11：补 Go handler/configstore/sidekiq/webhook 回归、UI alerting vitest、E2E alerting smoke（创建/编辑/测试/事件列表/详情无白屏）；更新过时的 `placeholders.spec.ts` 用例并处理 `enterprise-stripping.test.ts` 中 alerting 目录预期。
- V2/V4/V5：可读归属/单位/空态错误态/英文消息本地化；`budget_forecast` 无快照原因本地化。

---

## 五、自主决策记录（含待用户决策清单默认值）

> 以下为「待用户决策清单」的推荐默认值；实现计划可直接采用，无需再次阻塞提问。

| 决策项 | 推荐默认值 | 兼容性 / 影响 |
|---|---|---|
| **配置面增量** | **不新增 `config.json` 字段、不新增环境变量、不新增 feature flag**。仅扩展既有字段 `webhooks[].events` 的枚举（路径 `webhooks[].events`，类型 `array<string>`，既有默认/省略 = 无订阅）允许值增加 `alert.budget_threshold`、`alert.spend_rate`、`alert.error_rate`、`budget.exceeded`；不配后果：该端点收不到对应告警，且配置文件校验会拒绝这些事件名；与现有 `async_job.completed/failed` 共存。必须按 AGENTS.md「`transports/config.schema.json` 是唯一事实来源」同步更新 schema、UI 类型/zod、文档与后端校验。 | 不触碰新配置面；仅枚举扩展，向后兼容（旧配置继续有效）。无需环境变量与开关。 |
| **存储/迁移变更** | 默认**零新增迁移**：复用 `alert_rules`、`alert_events`（含 `resolved_at`、`delivery_status`、`webhook_delivery_id`）、`budget_snapshots` 与现有 `webhook_deliveries`。严重度列不在本目标默认实现；若后续必须分级，另立 additive 迁移（`alert_rules.severity` 等）评审。事件按规则名/通道快照通过查询层解析或 additive 字段解决，不新增表。 | 无 schema 破坏；旧规则/事件保留兼容。风险：严重度/通道快照能力暂缺（已在 S4/R8 明示）。 |
| **API 兼容性** | ① 后端保持 canonical metric/scope/status/comparison 枚举不变，前端改为对齐后端（非破坏性修改）；② 事件查询兼容：保留 `status` 过滤 `delivery_status` 的既有语义，新增 additive 参数（如 `state=firing\|resolved`）供 UI 按恢复状态过滤，或 UI 直接由 `resolved_at` 推导；③ 规则详情 `{rule, recent_events}` 响应不改，前端修正解包；④ 事件响应不删除/重命名既有字段，UI 改读真实字段；⑤ 投递状态文案/语义通过展示层澄清，不破坏现有枚举校验。 | 避免破坏既有 API 消费者；错误枚举只改 UI 侧。旧版前端若仍发错误枚举仍会 400，但发布时 UI 同步修复。 |
| **硬阈值语义方向** | 默认维持「系统级 `budget.exceeded` 事件独立于 `alert_rules`，由订阅该事件的 webhook endpoint 接收」+ 按 `(scope_type, scope_id, budget_id)` 加冷却/去重（时长可用现有规则冷却或常量默认，避免新增配置字段）；规则阈值 100% 仍由软阈值评估正常触发 `alert.budget_threshold`。同时**删除/废弃** `AlertNotificationJob` 的 README 描述与未使用的注册（或明确标为 dead path，不假装已接入）。若产品坚持「硬阈值必须关联具体 rule 并写 alert_event」，需另做预算→规则反查设计，不默认塞进本轮。 | 不改表结构；消除 402 webhook 洪水；保留现有 endpoint 订阅协议。需同步修正 `docs/team/README.md` 与 `docs/team/status.md` 的硬阈值描述（当前与代码不符）。 |
| **指标范围** | Canonical 指标保留 `budget_usage_percent` / `budget_usage_amount` / `spend_rate` / `error_rate`；`cache_miss_rate` 继续 P1 禁用（422 + UI 隐藏）。默认：`spend_rate` 与 `error_rate` 在 P1 用现有 `budget_snapshots` 与 logstore 实现；在实现前（含 P0 阶段）不允许「创建成功永不触发」，按 `cache_miss_rate` 同策略 422 + UI 隐藏。`budget_usage_amount` 立即修正为金额比较。 | 不改规则表结构；错误提示改为面向用户的中文/英文统一说明。避免目标 4 核心指标虚假可用。 |
| **通道范围** | 本目标只支持既有 **webhook endpoint 协议**（规则 channel 仅存 `webhook_id`，复用 `config_webhook_endpoints` 事件订阅与投递队列/签名/SSRF 保护）；Slack/SMTP 在真正实现前从 UI 选项和 README 表述中隐藏/标为「暂不支持」（保留 `AlertChannel` 结构兼容不删字段），不新增自由 URL 字段或凭据字段。 | 不扩大安全面与配置面；与目标 5 约束一致。若未来实现 Slack/SMTP，另行设计加密凭证与 schema 字段（不在本目标）。 |
| **阈值方向/严重度** | 仅支持 `gte`/`lte`（后端 `ShouldFire` 已实现），UI 只展示这两种；`gt/lt/eq` 移除。严重度默认不实现（无列），移除 UI 虚假 severity 列/文案；若产品确需分级通知，单独做 additive 迁移与路由评审。 | 不改变已有规则数据；避免新增迁移。 |
| **事件恢复语义** | 复用 `alert_events.resolved_at` 作为唯一状态来源：无 `resolved_at` = firing，有 = resolved；评估器在下一次评估到指标回落时写入 `resolved_at`（不新增 status 列）。UI 过滤使用 additive `state` 或前端推导；delivery_status 继续独立表达投递结果。 | 兼容现有列与 JSON；老事件 `resolved_at=NULL` 视为 firing（历史真实状态，不回填）。 |
| **投递状态口径** | `delivered` 当前实际含义是「已入队」：默认在 UI 标注为「已入队」并同时展示从 `webhook_deliveries` 关联的真实结果（成功/失败/重试/耗尽），或后端在入队后保持 `pending` 仅由真实投递结果回写；不把入队当已送达。事件列表/详情需要可见投递通道结果。 | 不改 `alert_events` 列；可从既有 `webhook_deliveries`（`async_job_id=event.id`）读取，无新增迁移。 |
| **预算投影修复口径** | 统一使用「最新 N 条且当前预算窗口内」快照；`rate <= 0` 按 `riskLevel(usagePercent, 0)` 判风险（不再一律 low）；风险阈值以代码现有 90%/75% 与 24h/72h 为准并在文档/测试统一（若改为按剩余窗口比例需另立规格）；预算预测页与规则详情共用同一端点/归属展示。 | 不新增字段/配置；修复后投影可能从 low 变为 high/medium（属纠错，需在发布说明提示）。 |
| **可见性/权限** | 本目标默认只做 admin 告警中心（既有中间件）；团队 owner/member 告警订阅与只读告警视图留待后续（与目标 5 信息边界一起评审）。但可在团队详情预算区增加只读的「该预算最近告警/预测」链接，复用 admin 页面或后续成员端点；不新增 RBAC 资源枚举（OSS `useRbac` 为 no-op，导航沿用 `Settings` 可达性）。 | 不扩大权限边界；不产生成员端 IDOR 面。若开放成员视图，必须复用 member session 并裁剪 actual/敏感字段。 |
| **运行时验证环境** | 统一 `local` + `prepare_env`；环境生命周期只通过 `.pg/skills/src/runtime/bin/pg-invoke-hook.py`（`stop`/`start`/`health_check`），任务 session 复用同一 ID（建议 keyword `goal4-alerting`）；不新增环境变量，不直接执行 `.pg/hooks/*.sh`。 | 与 README/AGENTS 约定一致；不污染其他环境。 |
| **测试与 provider harness** | 改动集中在 `framework/configstore`、`framework/sidekiq/jobs`、`framework/webhooks`、`plugins/governance`、`transports/celer-route-http`、`ui/`；不动 provider wire，按规则**显式豁免** provider-harness 用例并在计划中说明。验证覆盖：Go handler CRUD/事件/测试发送/投影回归、configstore（sqlite）+ Postgres 兼容测试（varchar 长度/唯一索引）、evaluator 冷却/金额/恢复/硬阈值 cooldown 测试、webhook 事件订阅过滤测试、UI alerting vitest、E2E alerting smoke（列表/创建/详情/事件/预算预测无白屏且无 4xx）。 | 复用现有 fixture/CI；修复过时占位 E2E 与 enterprise-stripping 目录预期；不新增测试基础设施。 |
