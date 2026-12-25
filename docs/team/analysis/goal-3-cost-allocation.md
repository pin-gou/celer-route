# 目标 3：分账闭环 — 用户体验五要素缺口分析

- **分析对象**：`docs/team/README.md`「目标 3：分账闭环——算清「网关成本 vs 团队账单」这笔账」
- **分析基线**：`4af3d1b65c3c5d98a76e82c5a9715d2429a5d85b`（`test: 补齐目标2成员 E2E 与本地冒烟及文档同步`，2026-12-25）
- **分析方式**：只读代码走查（以当前代码为准；`status.md` / `README.md` 仅作业务对照，不沿用其「已实现」结论）
- **主要覆盖范围**：
  - 后端：`transports/celer-route-http/handlers/reports_{cost,gateway_delta,standard_prices,reconciliation,cache,idle_keys}.go`、`framework/configstore/reports_rdb.go`、`framework/configstore/tables/{standard_price,team_pricing_profile,billing_reconciliation,modelpricing}.go`、`framework/sidekiq/jobs/{reconciliationjob,budgetsnapshotjob,idlevkjob}.go`、`framework/modelcatalog/{main.go,datasheet/{standard_cost,cost_accuracy,fx,sync,cost}.go}`、`plugins/governance/main.go`、`plugins/logging/main.go`
  - 前端：`ui/app/workspace/reports/**`、`ui/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection.tsx`、`ui/app/member/usage/views/myUsageView.tsx`、`ui/lib/store/apis/reportsApi.ts`、`ui/hooks/useNavItems.tsx`、`ui/locales/{en,zh-CN}/{reports,common,governance-ui}.json`
  - 测试：`transports/celer-route-http/handlers/{reports_test.go,reportsphase5_test.go,reportsCostTeamScope_test.go}`、`framework/configstore/{reports_rdb_test.go,reconciliationtx_test.go}`、`framework/sidekiq/jobs/reconciliationjob_test.go`、`framework/modelcatalog/datasheet/{standard_cost_test.go,fx_test.go}`
- **严重度定义**：
  - **P0**：核心闭环断裂，用户按正常路径操作会得到「看似成功但实际未生效」「页面不可用」或「账本口径错误」。
  - **P1**：主流程存在明显断点/需要绕过产品（curl、人工重载）或核心能力缺失，影响「算清账、校准价、查异常」。
  - **P2**：局部体验、文案、一致性、可理解性、边缘场景或验证缺口。

> 说明：本报告区分「已文档化的设计取舍」（标注「取舍」）与「实现 bug / 缺口」；即使取舍本身成立，若 UI/接口没有把它表达出来，仍计入体验缺口。

---

## 一、五要素逐层缺口表

### 1. 战略层（Strategy）— 产品目标与用户心智是否对齐

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| S1 | **「网关实际成本 vs 团队标准账单」两张账没有真正分开**：`/api/reports/cost/*` 的 `summary/trend/details/cost-by-member` 直接把日志 `entry.TotalCost`（网关 actual 成本）当 `cost` 返回；`price_mode=actual` 只被回显不参与计算；`standard_prices` 仅被 `gateway-delta` 使用；`team_pricing_profiles` 的 `mode=actual` / `margin_multiplier` 在任何报表计算中都没有读取点，`datasheet.StandardCost/StandardCostWithFallback` 也没有生产调用方。LLM 文案仍宣称「成本按标准价簿重新定价计算」。 | `transports/celer-route-http/handlers/reports_cost.go:79-82,338-371`（`"cost": entry.TotalCost` 在 366）；`grep GetTeamPricingProfile/UsesActual/MarginMultiplier` 仅命中 CRUD 与测试，报表 handler 无调用；`framework/modelcatalog/datasheet/standard_cost.go:27-70` 无生产调用点；`ui/locales/en/reports.json:60`、`zh-CN/reports.json:60` | 目标 3 的核心命题「算清网关成本 vs 团队账单」没有闭环：团队账单实际等于网关成本，改价簿/设团队加价都不改变任何「团队账」数字；管理员无法据此向团队收费或解释毛利。 | P0 |
| S2 | **对账校准方向与业务口径相反，且 apply 后运行时/账本都不生效**：`README.md` 流程写「对账校准 → … → 价簿修正后，下一窗口的报表自动用新价」；代码明确只改 cost 侧 datasheet、**永不改 `standard_prices`**。同时 `apply` 仅把缩放后的 `governance_model_pricing` 行写入 DB，未刷新 `ModelCatalog` 的内存 pricing cache（热路径 `CalculateCost` 与 cost-recalc 都读内存缓存），且 24h 上游 datasheet sync 的 `pricingSyncUpdateColumns` 包含 `input_cost_per_token/output_cost_per_token`，会把校准结果再次覆盖。 | `docs/team/README.md:142-172`；`transports/celer-route-http/handlers/reports_reconciliation.go:15-22,464-561,881-884`；`framework/configstore/reports_rdb.go:412-465`；`transports/celer-route-http/server/server.go:2761-2767`（reconciliation handler 无 ModelCatalog 依赖）；`framework/modelcatalog/datasheet/sync.go:31-100`、`main.go:284`；`framework/configstore/rdb.go:2819-2831` | 管理员看到「applied N rows」却看不到下一窗口成本/报表变化；校准结果最长在下次重启/同步前不生效，且可能被同步静默回滚。对账闭环形式上存在、实际上不可信。 | P0 |
| S3 | **成员/团队侧的「成本」心智与「账单」未定义边界**：成员门户 `/member/usage` 展示的 total cost、团队详情「成员用量」卡片、团队共享预算水位文案都明确按**网关实际成本**统计；治理热路径预算扣减也使用 `CalculateCost`（datasheet actual）。目标 3 没有定义「预算/额度是否改按标准价计费」，也没有任何团队/成员可见的标准账单口径。 | `transports/celer-route-http/handlers/memberportal.go:257-284`；`ui/app/member/usage/views/myUsageView.tsx`（total_cost 卡片）；`ui/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection.tsx:49`（调用实际成本的 cost-by-member）；`ui/locales/en/governance-ui.json:603,621`（`teamBudgetSubtitle` 明写 “actual cost”）；`plugins/governance/main.go:1735,1746`；`docs/team/analysis/goal-2-team-quota.md:85-86` 已把边界留给目标 3 | 成员看到的是 $A（actual），管理员按 README 理解的团队账单应是 $B（standard），同一团队出现两个无法解释的金额；预算耗尽与标准账单也可能对不上，引发信任问题。 | P1 |
| S4 | **价簿币种/FX 心智冲突**：后端 D11 固定 USD，`BeforeSave` 拒绝非 USD；但 UI 表单提供 EUR/CNY/JPY 选项、`fx_rate` 必填且列表展示为有效字段；`standard_prices` 注释称 `fx_rate` 仅为历史兼容占位、写路径为 no-op。 | `framework/configstore/tables/standard_price.go:14-21,68-78`；`ui/app/workspace/reports/standard-prices/views/standardPricesTable.tsx:307,424-447`；`ui/locales/en/reports.json:5,107` | 管理员可选择非 USD 后收到 400；或误以为修改 FX 会换算成本，导致价簿数字被误解。 | P2 |
| S5 | **「团队账单」没有面向团队的可达视图**：文档/注释提到 team_owner/member 视图不暴露 `cost_actual/delta`，暗示存在团队侧标准账本接口；实际 reports 路由全部挂在管理端中间件，成员门户与团队详情均无标准账单入口。 | `transports/celer-route-http/handlers/reports_cost.go:8-11,46-53`；`ui/app/workspace/reports/page.tsx:8-45`（仅 6 个管理端页面）；`transports/celer-route-http/handlers/memberportal.go` 无 standard_prices 读取 | 目标用户「团队」看不到自己的账单，只有 admin 能看；「分账」仍是单向管理员视图。 | P1 |

### 2. 范围层（Scope）— 功能是否覆盖「价簿维护 → 团队账单 / 网关盈亏 → 对账校准」

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| R1 | **对账校准完全没有前端入口**：后端有 list/upload/run/detail/preview/apply 6 个端点，但 UI 无任何 page/route/layout/nav、RTK API client 也没有 reconciliation 方法；reports landing 6 张卡片不含对账，侧栏只有标准价与网关损益两个子项。 | `transports/celer-route-http/handlers/reports_reconciliation.go:120-127`；`ui/app/workspace/reports/page.tsx:7-45`；全量 UI grep `reconciliation` 仅命中 logs 注释；`ui/lib/store/apis/reportsApi.ts` 无 reconciliation endpoints；`ui/hooks/useNavItems.tsx:173-194,380-400` | 管理员只能靠 curl 上传 CSV、触发 run/preview/apply，无法在 UI 浏览批次/查看影响/确认 apply；「run → preview → apply」业务闭环在产品内不可达。 | P1 |
| R2 | **第一期 usage API 与手工录入均未实现**：server 构造 reconciliation handler 时 `usage` 固定传 `nil`，仓库无任何 `UsageAPIClient` 生产实现；openai/anthropic/deepseek 调用 `/run` 只会落 `pending` 批次（gateway 半边有值、provider 半边为 0）。表/README 声明的 `manual` 来源也没有任何创建端点。 | `transports/celer-route-http/server/server.go:2761-2767`；`framework/sidekiq/jobs/reconciliationjob.go:57-64,124-136`（`usageClient == nil` → pending 注释）；`framework/configstore/tables/billing_reconciliation.go:10-25` 定义 first-wave 与 manual，但 routes `reports_reconciliation.go:120-127` 无 manual 创建接口 | README 承诺的「供应商 usage API 自动拉取」和「手工录入」都不可用，只剩上传 CSV 一条路；按正常预期点 run 得到 pending 且不能 apply，容易误解为系统故障。 | P1 |
| R3 | **发票上传无法补齐已有 pending/unsupported 批次**：run 生成的 degraded/pending 批次已保存 gateway side 和 items，但 `POST /api/reports/reconciliations`（发票上传）总是新建一个 batch，不查找/复用同期 pending 批次；job 注释却承诺「a later invoice upload lands on a batch that already carries Σgateway」。同期可能产生多个重复批次。 | `transports/celer-route-http/handlers/reports_reconciliation.go:356-361,370-410`（`CreateReconciliation` 新 row）；`framework/sidekiq/jobs/reconciliationjob.go` `persistDegraded` 注释（“so a later invoice upload lands on a batch that already carries Σgateway”）；`framework/configstore/tables/billing_reconciliation.go` 无 `(provider, period)` 唯一约束 | 管理员先 run 后上传发票会得到两个批次：一个 pending 无 provider cost、一个 matched 新批次；对账历史重复且容易对错批次 apply。 | P2 |
| R4 | **标准价簿维护链路多处断裂**：① 编辑表单把原 `row.id` 发回 `PUT`，后端走 `CreateStandardPrice`（主键 Create）→ 编辑已存在行会 400（“改价只新增不覆盖”应在 UI 体现为“新建版本”，不是复用镜像 id）；② 表单字段名 `cache_read_cost_per_mil` 拼写漏 `lion`，后端期望 `cache_read_cost_per_million` → cache read 价永远丢失；③ 表单无 `effective_from`，无法预约未来生效/补录历史；④ Sync 固定 `multiplier=1.0`、无预览、每次全量 `BulkCreateStandardPrices`，重复点击或在多 mode datasheet 上会生成同 `(provider,model,effective_from)` 的重复行；⑤ `preview` 只是返回 proposed vs active 的 stub（注释明说未接日志聚合），且 UI/API client 未接；⑥ 删除按钮文案称历史报表使用“固定快照”，实际报表按查询时窗口末 `GetActiveStandardPrice` 取价格，硬删历史行会改变历史查询结果。 | `ui/app/workspace/reports/standard-prices/views/standardPricesTable.tsx:92-99,307-343,353-448`；`transports/celer-route-http/handlers/reports_standard_prices.go:124-146,174-240,242-282`；`framework/configstore/reports_rdb.go:92-141`；`transports/celer-route-http/handlers/reports_gateway_delta.go:250,458-461,508-518`；`ui/locales/en/reports.json:107`、`zh-CN/reports.json:107` | 管理员无法正常编辑/升级价格、无法预约调价、cache-read 价无法录入、Sync 产生脏重复版本、删除会悄悄改写历史口径；价簿作为「可版本化、可审计」的台账不可信。 | P1 |
| R5 | **团队定价档只完成 CRUD，无管理 UI、无消费路径**：`GET/PUT/DELETE /api/reports/team-pricing-profiles` 存在，但前端无任何调用/页面，团队详情也没有「定价档」区域；后端除 CRUD 外没有任何报表读取 profile（见 S1）。 | `transports/celer-route-http/handlers/reports_standard_prices.go:56-58,284-351`；UI grep `team-pricing|pricing-profile` 无命中；`ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx:150-167` 仅预算/成员用量/共享密钥/模型策略 | `mode=standard|actual`、`margin_multiplier≥1` 的业务承诺无法通过产品配置，即使配了也不生效；管理员完全无从表达「自备账号团队按 actual 计费」。 | P1 |
| R6 | **时间窗口能力缺失 + 参数名错配**：多数报表 UI（cost / gateway-delta / cache-savings）没有任何日期范围控件，只能看默认 30 天滚动窗口；文案却写「Monthly team / member split」「for any window」。API client 对 summary/trend/details/forecast/gateway-delta/cache-savings 发送 `start`/`end`，而后端 `parseReportWindow` 只读 `start_time`/`end_time`（仅 cost-by-member/by-vk 客户端用了正确参数名，且代码注释自己指出了差异）；gateway-delta 导出 URL 也用 `start`/`end`。口径不统一：cost 默认 trailing 30d，团队成员用量卡片用 UTC 自然月起点，成员用量用 UTC 自然月。后端口径按 RFC3339/`YYYY-MM-DD` 一律解析为 UTC，UI 用本地时区展示，页面未标注时区。 | `transports/celer-route-http/handlers/reports_cost.go:470-508`；`ui/lib/store/apis/reportsApi.ts:293-343,349-366,376-378,409-415`；`ui/app/workspace/reports/gateway-delta/views/gatewayDeltaView.tsx:47-49`；`ui/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection.tsx:33-39,49`；`transports/celer-route-http/handlers/memberportal.go:255-261`；`ui/locales/en/reports.json:16-17` | 哪怕调用方传了窗口参数也被后端忽略，报表永远是最近 30 天；「本月」与「最近 30 天」在不同页面混用，财务对账/月结无法按自然月或自定义区间复核。 | P1 |
| R7 | **成本分配报表维度与口径存在多处错误/不完整**：① `costView` 下拉包含 `virtual_key_id`，但后端 `rankingFromHistogram`/`ValidHistogramDimensions` 不支持该维度（只到 provider/team/customer/user/business_unit/app/user_agent）→ 选「By virtual key」必 400；② `provider` 维度被 `rankingFromHistogram` 直接映射成 `RankingDimensionApp`（注释承认只是“fall back to app”）→ 选「By provider」却展示 app 排行；③ `summary?include_actual=true` 时 `buildTotal` 从 rows 读 `cost_actual`，但 `dimensionTotals` 从不写 `cost_actual`，于是 `cost_actual=0`、`delta=0-cost`（伪造全额亏损）；④ `cost/details` 返回日志 `log.Cost`（actual）且无 standard/accuracy；⑤ `cost/forecast` 是固定 1.4× 与绝对 $1000/$10000 风险阈值，与预算/耗尽时间无关；`risk` 在前端取 forecast 失败时默认 `low`，给出虚假安心；⑥ `cost-by-vk` 查询 `RankingDimensionTeam` 再筛 `r.id == teamID`，返回的是「团队这一行」而非 VK 列表（现有测试只锁了「不加 TeamIDs 过滤」，没断言内容）。 | `ui/app/workspace/reports/cost/views/costView.tsx:30-45,132-139`；`transports/celer-route-http/handlers/reports_cost.go:78-103,264-291,313-336,347-371,373-390,448-468`；`framework/logstore/tables.go:1968-1976`；`transports/celer-route-http/handlers/reportsCostTeamScope_test.go:TestReportsCostByVKKeepsGatewayWideQuery`；`ui/locales/en/reports.json:55-56` | 成本页最常用的维度切换三分之一不可用、三分之一串维度；admin-only 对账字段被填成 0/负值；团队详情未来的 VK 拆分接口语义错误；成本预测数字无业务依据，易误导预算决策。 | P1 |
| R8 | **cost_accuracy 只有列/过滤器，从未写入**：`logs.cost_accuracy` 默认 `unknown`；全仓库仅有 migration、logstore schema/filter、handler 校验与测试，`plugins/logging` 与 `core` 无任何赋值点（`datasheet.ClassifyCostAccuracy` 也仅测试调用）。gateway-delta 的 accuracy 筛选因此即使修好前端传值，`provider_reported` / `gateway_estimated` 也永远是空集。 | `framework/logstore/tables.go:336-347`；`framework/logstore/rdb.go:396-409`；`framework/modelcatalog/datasheet/cost_accuracy.go:36-44` 无生产调用；grep `CostAccuracy:` 无生产写入点；`transports/celer-route-http/handlers/reports_gateway_delta.go:355-389` | 无法区分“供应商上报 token 的精确成本”与“网关估算成本”，对账/审计缺少可信度维度；精度筛选成为摆设。 | P1 |
| R9 | **团队/成员权限报表缺失，成员侧成本不可读成「账单」**：所有 `/api/reports/*` 均为 admin-only，成员/团队 owner 无法查看标准账单；成员用量页显示 actual 成本且明确写“admin governance reports 才能看明细”，与目标 3「团队账单」不自洽；台账也未导出。 | `transports/celer-route-http/handlers/reports_cost.go:44-53`；`transports/celer-route-http/handlers/memberportal.go:231-286`；`ui/locales/en/governance-ui.json:603`；`ui/app/workspace/reports` 仅 admin routes | 团队无法自查账单，减少自助排障与对账能力；管理员成为唯一“账单出口”，规模化运营成本高。 | P2 |
| R10 | **导出/审计能力不完整**：仅 gateway-delta 提供 CSV 导出，成本分配/团队成员账单/价簿/对账批次均无导出；价簿无创建人/修改人/变更原因审计字段，编辑历史只能靠 `created_at` 平铺行推断；对账 apply 的 before 快照塞进 `notes` 自由文本 JSON，不可结构化查询。 | `transports/celer-route-http/handlers/reports_gateway_delta.go:154-207`；`reports_cost.go:46-53` 无 export；`framework/configstore/tables/standard_price.go:23-33`（无 actor/reason）；`reports_reconciliation.go:528-540` | 财务落账/申诉/审计难以导数据与追责；出问题只能查 DB。 | P2 |
| R11 | **闲置 key 与预算预测的运营可用性不足**：idle-keys 后端返回 `total/limit/offset`，UI 却只取默认 100 条并 `slice(0,100)`、无分页，搜索只在当前页过滤；列表包含 disabled/expired key（只打 badge），且不展示 `team_id/user_id/customer_id` 归属，管理员无法判断该找谁清理；预算预测页只用 `budgetId` 作为标题、无范围/名称/归属筛选，全部预算混排。 | `transports/celer-route-http/handlers/reports_idle_keys.go:48-96`；`framework/configstore/rdb.go:10115-10139`（不加 is_active 条件）；`ui/app/workspace/reports/idle-keys/views/idleKeysView.tsx:29-35,92-105`；`ui/app/workspace/reports/budget-forecast/views/budgetForecastView.tsx:54-56,185-193` | 闲置 key 超过 100 个时被静默截断；发现闲置 key 后仍要回 VK 列表逐个找 owner；预算预测卡片无法对应到团队/成员/VK，可用性弱。 | P2 |
| R12 | **测试与验证覆盖严重不足**：后端 reports 测试仅覆盖窗口/维度校验、accuracy 解析、pricer 假数据、reconciliation 纯函数；无「cost summary 是否按标准价重算」「team profile 是否生效」「cost-by-vk 返回 VK 行」「include_actual 数值」等回归测试；`TestReportsCostForecastRiskLevels` 注释自己说因 logStore=nil 只能测 total=0，未真正测阈值；前端无 reports 的 vitest 或 E2E（`tests/e2e/features` 无 reports 目录），所以 gateway-delta 400、cache-savings 崩页都未被发现。 | `transports/celer-route-http/handlers/reports_test.go:56-96`；`reportsphase5_test.go`；`tests/e2e/features` 无 reports；`ui/src/__tests__` 仅 i18n 命中 reports | 后续修复缺少红绿护栏，同类契约错配会继续上线。 | P2 |

### 3. 结构层（Structure）— 信息架构、导航与流程组织

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| T1 | **报表导航与页面集合不一致**：侧栏「报表」下只挂了 Standard Prices / Gateway Delta 两个子项，而 landing 有 6 个页面（cost/cache-savings/budget-forecast/idle-keys 只能先点报表首页再进）；对账与团队定价档没有任何导航位置。 | `ui/hooks/useNavItems.tsx:173-194,380-400`；`ui/app/workspace/reports/page.tsx:7-45` | 管理员找不到成本分配/缓存节省/预算预测；对账入口完全不可发现。 | P2 |
| T2 | **价簿页面缺少版本时间轴/当前生效分组**：列表把所有 `(provider, model)` 行按 `effective_from` 平铺，无「当前生效 / 历史版本 / 已过期」标记，无按 provider/model 分组，无变更前后的对比/影响预览；Subtitle 宣称历史窗口自动选快照，但界面无法看出哪个版本在哪个窗口生效。 | `ui/app/workspace/reports/standard-prices/views/standardPricesTable.tsx:174-247`；`transports/celer-route-http/handlers/reports_standard_prices.go:96-122` | 无法回答“上个月按哪个价算的、这次改价影响多少”，价簿的可审计性只停留在数据模型层。 | P2 |
| T3 | **页面间口径/跳转不连贯**：cost 页说明“Click into the team pages for member / virtual-key breakdown”，但 Top 行是不可点击的 div，团队详情也无返回报表/网关损益/价簿的入口；cost 页把 budget-forecast 链接出去后，两页口径（1.4× 模拟 vs 快照投影）不一致。 | `ui/app/workspace/reports/cost/views/costView.tsx:172-188`；`ui/locales/en/reports.json:47`；`ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx:150-167` | 管理员在“发现异常团队 → 查成员 → 看账单/预测”之间反复手动搜索，动线断裂。 | P2 |
| T4 | **团队详情缺少定价档区域**：团队详情已有预算、成员用量、共享密钥、模型策略四块，但 `team_pricing_profiles`（standard/actual + margin）没有位置，团队列表/详情也无当前定价档徽标。 | `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx:150-167`；`ui/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection.tsx` 无 profile 读取 | 管理员无法从团队视角确认“这个团队怎么计费”，即使未来接上 profile 也不易发现。 | P2 |
| T5 | **对账批次列表/详情/证据链缺 UI 结构**：无批次列表、无 gateway vs provider per-model 对比表、无 preview 前后差异表、无 apply 后历史快照展示；invoice 上传入口也不存在。 | `reports_reconciliation.go:285-289` 返回 items 但无 UI；`ui/app/workspace/reports` 无 reconciliation 目录 | 对账工作的“看差异 → 看影响 → 执行 → 留痕”没有页面承载。 | P2 |

### 4. 骨架层（Skeleton）— 交互、状态与错误处理

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| K1 | **网关损益页首屏必报错**：前端 accuracy 状态初始 `"auto"`，下拉值为 `auto/exact/snapshot`，原样发给后端；后端只接受 `all/provider_reported/gateway_estimated/unknown`，其余 400。页面初始请求即 400，整个 gateway-delta 不可用；导出 URL 也带同样非法 `accuracy` 且时间参数用 `start/end`（后端只认 `start_time/end_time`）。 | `ui/app/workspace/reports/gateway-delta/views/gatewayDeltaView.tsx:39,42,47-49,72-81`；`transports/celer-route-http/handlers/reports_gateway_delta.go:372-389`；`ui/locales/en/reports.json:139-141` | 目标 3 的核心“盈亏”页面完全打不开，只能看到 loadFailed 卡片。 | P0 |
| K2 | **缓存节省页返回形状与后端不匹配，数据加载后运行时报错**：后端返回扁平字段 `hits/direct_hits/semantic_hits/saved_input_tokens/estimated_saved_cost/tracker/...`；前端接口类型和视图却访问 `data.window.cache_hit_requests...` 与 `data.process...`，`window` 不存在 → 渲染崩溃（TypeError），无 ErrorBoundary/空态兜底。 | `transports/celer-route-http/handlers/reports_cache.go:54-75,82-121`；`ui/lib/store/apis/reportsApi.ts:180-196`；`ui/app/workspace/reports/cache-savings/views/cacheSavingsView.tsx:87,101,115,122,136,142,148,159` | 缓存节省页面加载成功即白屏/报错；无法评估缓存收益。 | P0 |
| K3 | **标准价表单错误处理与字段可用性问题**：编辑保存失败只 toast 原始错误，无行内错误；`cache_read` 字段名错拼导致静默不保存；币种可选非 USD 触发后端 400；无 `effective_from` 控件；Sync 无确认/无忙碌后结果刷新（mutation 后只 invalidates list，未 refetch? invalidates LIST 会刷新，但无预览），重复点击会叠加重复版本；Sync 失败/成功都只 toast，不展示生成了哪些模型/是否已存在。 | `ui/app/workspace/reports/standard-prices/views/standardPricesTable.tsx:71-99,327-343,424-447`；`transports/celer-route-http/handlers/reports_standard_prices.go:174-240` | 管理员以为修改了价格/录入了 cache 价，实际未保存或报错；批量同步不可撤销且污染价簿。 | P1 |
| K4 | **时间窗口/筛选交互缺失或无效**：cost/gateway-delta/cache-savings 无日期选择器；gateway-delta 无“窗口”控件且 accuracy 筛选项本身非法；cost 切维度时错误只显示原始后端 string；cost forecast 失败时 projected 显示 "—" 但 risk 仍显示绿色 low；idle-keys 阈值输入无防抖（每次按键触发请求），搜索仅过滤当前返回的 100 行。 | `ui/app/workspace/reports/cost/views/costView.tsx:38-47,126-131`；`ui/app/workspace/reports/idle-keys/views/idleKeysView.tsx:29-35`；`reportsApi.ts:303-344`；`reports_cost.go:473-508` | 管理员无法改变统计窗口；查询失败时出现误导性绿色状态；输入抖动与客户端搜索造成结果不完整。 | P1 |
| K5 | **对账 apply 的成功反馈缺少影响可见性**：apply 响应只给 `datasheet_rows_written` 与一段英文 note；没有 UI 展示 affected logs、没有“需要重新加载定价缓存/运行 cost-recalc”的动作或提示；`logs_affected` 仅 preview 估算（且按请求数统计而非实际更新行）；apply 后历史日志仍保留旧 cost，当前请求成本也不变（见 S2）。 | `transports/celer-route-http/handlers/reports_reconciliation.go:552-560,676-697`；`framework/sidekiq/jobs/reconciliationjob.go` 无 apply 后重载/触发 recalc；`framework/modelcatalog/main.go:284` | 管理员看到一个成功响应却不知道影响是否扩散、何时生效、是否需要额外动作；最容易产生“对账 done 但报表没变”的不信任。 | P1 |
| K6 | **空态/加载态基本可用，但关键页面缺少错误边界与局部失败降级**：cost 页 forecast 失败静默；cache 页崩溃；gateway 页将 400 渲染为整页 loadFailed；reports landing 无任何“已配置/未配置 log store”提示；标准价表在 log store 未配置时也不会提示“网关盈亏/成本页将为空”。 | `ui/app/workspace/reports/cost/views/costView.tsx:90-98,118-140`；`ui/app/workspace/reports/gateway-delta/views/gatewayDeltaView.tsx:88-98`；`ui/app/workspace/reports/cache-savings/views/cacheSavingsView.tsx:55-65` | 局部接口失败导致整页不可用或假装健康；缺少环境前置说明。 | P2 |
| K7 | **删除价簿使用确认框，但确认语义与后端行为不符**：确认文案承诺“历史报表仍按固定快照计算”，实际删除后历史窗口重新查询会找不到该价或回退 wildcard；确认框按钮 `MoreHorizontal` 图标而非删除图标，危险操作 affordance 弱。 | `ui/app/workspace/reports/standard-prices/views/standardPricesTable.tsx:233-240,264-282`；`ui/locales/en/reports.json:107`；`framework/configstore/reports_rdb.go:111-126`；`reports_gateway_delta.go:487-518` | 管理员误信删除不影响历史，实际会改变历史口径；误触风险高。 | P2 |

### 5. 表现层（Surface）— 文案、i18n、视觉与数字呈现

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| V1 | **多处文案与实际行为相反**：① cost 页 note2 写「成本按标准价簿重新定价，与网关实际成本无关」，实际返回 actual；② standardPricesDesc/Subtitle 写“叠加内部加价 / mark-ups”，但同步固定 multiplier=1.0、无批量加价入口；③ 删除确认写“历史报表固定快照”，实际按查询时点取价；④ README 写对账后“下一窗口报表自动用新价”，实际不改 standard_prices；⑤ gatewayDelta accuracy 文案 Auto/Exact/Snapshot 与后端 bands 不对应。 | `ui/locales/en/reports.json:5,60,107,139-141`、`zh-CN/reports.json:5,60,107,139-141`；`docs/team/README.md:160-172`；`transports/celer-route-http/handlers/reports_cost.go:347-371` | 管理员基于错误文案做判断（以为账单已按标准价、以为改价有加价、以为对账生效），直接损害账本可信度。 | P1 |
| V2 | **中英文术语不一致**：导航 `zh-CN/common.json` 用「网关偏差」，reports 页面标题用「网关损益」；导航「标准价格」vs 页面「标准价」；`gatewayDelta.accuracy_*` 中英文均不对应实际枚举含义。 | `ui/locales/zh-CN/common.json:69-71`；`ui/locales/zh-CN/reports.json:99,111,139-141`；`ui/locales/en/reports.json:99,111,139-141` | 同一功能多个名字，用户在不同入口难以建立一致心智。 | P2 |
| V3 | **后端英文提示直接暴露在中文 UI**：reconciliation 响应 message/notes、gateway-delta note、cache-savings note、report handler 错误（如 `invalid accuracy "auto"; want ...`、`invalid dimension ...`）均为英文原始字符串，前端用 `getErrorMessage` 直接展示；对账结果/说明无本地化 key。 | `transports/celer-route-http/handlers/reports_gateway_delta.go:343-347,380-385`；`reports_reconciliation.go:224-226,881-884`；`reports_cost.go:75,489`；`ui/app/workspace/reports/cache-savings/views/cacheSavingsView.tsx:61` 等 | 中文管理员看到英文技术错误/长句说明，可读性与产品质感下降；错误排查成本高。 | P2 |
| V4 | **金额/币种/FX 展示误导**：成本页 `formatCost` 硬编码 `$`，但 reads `data.currency` 仅作为副标题；价簿 FX 列显示 4 位小数，仿佛参与计算；成员页「总成本」文案未标 actual，团队预算文案标 actual 但成员页总成本不标；4 位/2 位小数精度不统一（member `$x.xxxx`，reports `$x.xx`），对账金额精度在报表被截断。 | `ui/app/workspace/reports/cost/views/costView.tsx:15-18,111-115`；`standardPricesTable.tsx:213-220`；`ui/app/member/usage/views/myUsageView.tsx:15-18`；`gatewayDeltaView.tsx:18-28` | 管理员/成员容易把不同精度、不同币种/口径的金额当成同一账；FX 展示诱发误解。 | P2 |
| V5 | **无归属/无状态提示的卡片**：预算预测页只显示 budget ID，无“哪个团队/成员/VK 的预算”标签；成本 Top 行只显示 `name ?? id`（日志 user_name 故意为空，成员行可能直接显示 UUID），需要管理员自行映射；价簿行无“当前生效”徽标。 | `budgetForecastView.tsx:54-56`；`reports_cost.go:361-367`；`ui/app/workspace/reports/cost/views/costView.tsx:174-186`；`docs/team/status.md:151-152` | 报表可读性差，运营需要人工查 UUID；无法一眼判断哪些预算/价格当前生效。 | P2 |

---

## 二、严重度汇总

| 严重度 | 数量 | 条目 |
|---|---|---|
| P0 | 4 | S1（团队账本未按标准价/定价档计算）、S2（对账 apply 不生效且与口径矛盾）、K1（gateway-delta 首屏必 400）、K2（cache-savings 视图崩溃） |
| P1 | 13 | S3、S5、R1、R2、R4、R5、R6、R7、R8、K3、K4、K5、V1 |
| P2 | 17 | S4、R3、R9、R10、R11、R12、T1、T2、T3、T4、T5、K6、K7、V2、V3、V4、V5 |

---

## 三、与其它目标的依赖 / 重叠提示

- **目标 1（身份与成员体系）**：
  - 成员会话、`/member/*` 门户、 `/member/usage`、团队详情「成员用量」、审批队列都已就绪；日志已有 `user_id` / `team_id` 归属，成本归因维度（`cost-by-member` 按 team 过滤）可直接复用，无需新增身份体系。
  - 已经软删的移除成员历史花费由 `teamMemberUsageSection` 的 former 分区承接；标准账本归因应复用同一 `user_id` + `team_id` 口径，不要额外造人名列。
- **目标 2（团队共享套餐）**：
  - 成员额度/团队预算当前按 actual 成本扣减（`plugins/governance/main.go` 的 `CalculateCost`），成员/团队预算水位也按 actual 展示；这正好是 `goal-2` 分析里留给目标 3 的边界（`docs/team/analysis/goal-2-team-quota.md:85-86`）。本目标必须先明确「预算水位口径」与「团队账单口径」的关系，否则会出现「额度按 $A 耗尽、报表按 $B 开票」。
  - 团队定价档与团队模型策略/共享密钥同属团队详情信息架构，建议把定价档放在团队详情/配置入口，与目标 2 已有区域保持一致。
- **目标 4（告警闭环）**：
  - `budget_snapshots` 与 `/api/governance/budgets/{id}/projection` 已经由目标 4 提供；`budget-forecast` 页面已复用该投影，但 `cost/forecast` 仍是独立的 1.4× 固定倍数模拟，造成同一产品两套预测。建议本目标删除/降级 `cost/forecast` 的展示，统一指向目标 4 的预算投影，不新建第二套快照/预测体系。
  - 告警阈值（预算消耗率、消费速率）基于 actual 预算水位；若未来要按标准价预警，会与目标 4 共享同一口径决策，避免重复实现。
- **目标 5（安全与资产防护）**：
  - 对账上传已有 10MB/50k 行限制、apply 有事务与重复 apply 保护；报表路由 admin-only。若将 standard 账单开放给团队/成员，需要复用成员会话鉴权并确保不泄露 `cost_actual`/`delta`/provider key 元数据（与目标 5 信息边界相关）。
  - provider key 轮换/`allow_all_keys` 排查与分账无直接重叠；本目标不重复做。
- **与 `core/` provider-harness 的关系**：
  - 本目标修复集中在 `framework/configstore`、`framework/modelcatalog` 缓存/同步、`framework/sidekiq`、`transports/celer-route-http`、`ui/`；**不改 provider 请求/响应 wire 行为**，可显式声明豁免新增 harness 用例（但若改动 logging 写 `cost_accuracy` 字段，需要评估日志落库行为是否需要补非 provider 测试；harness 面向 provider wire，仍可豁免并说明）。

---

## 四、建议的本目标范围

### P0（必须完成，否则目标 3 核心闭环不成立）

1. **S1 让「标准账单」真正参与报表计算**
   - 为 cost 报表（summary / trend / details / cost-by-member / cost-by-vk）接入 `standard_prices` 与 `team_pricing_profiles`：`standard` 模式按标准价（`margin_multiplier` 生效）+ `actual` 模式按实际成本；按 `effective_from ≤ 请求时间` 或用统一的窗口价约定（需在 UI 明示）重新定价，补 `cost_standard` / `cost_actual` / `delta` 明确字段与 `price_mode` 实际行为。
   - 保留 `datasheet.StandardCost` 可复用逻辑，避免再次出现「只有 gateway-delta 用价簿、团队报表不用」的割裂；同时在报表 UI 明示口径。
   - 决定并显式标注成员/团队现有「成本」是 actual 还是 standard（见 P1 S3），避免文案继续误导。
2. **S2 让对账 apply 真正生效且可追溯**
   - 明确产品决策：对账是校准 **actual 侧 datasheet**（当前实现，建议保持，避免静默改客户标准价）还是改 `standard_prices`（README 字面承诺）。无论选哪个，apply 后必须让运行时 pricing cache 生效（通过 server 注入 ModelCatalog 的 reload/刷新能力，或统一走 `ModelCatalog.ReloadPricing` 回调），并防止下一次 24h datasheet sync 覆盖已校准值（或在 UI 明示“校准会被上游同步覆盖”）。
   - apply 成功响应/页面必须展示「影响多少历史日志（需另行触发/已触发 cost recalc）、价本是否已切换、哪些行被改」，不要只返回 `datasheet_rows_written` 与英文 note。
3. **K1 修复 gateway-delta 契约**
   - 前端 accuracy 选项改为后端合法值（`all/provider_reported/gateway_estimated/unknown`；若保留 Auto 语义则后端把 `auto` 映射为 `all`，并为旧值提供兼容映射）；导出 URL 使用 `start_time/end_time`；补首屏 smoke 测试，确保默认加载 200。
4. **K2 修复 cache-savings 响应契约**
   - 前端类型与视图对齐后端现有扁平字段（`hits/direct_hits/semantic_hits/saved_input_tokens/estimated_saved_cost/actual_cost/prompt_tokens/tracker`）；如确需 `window/process` 分组，后端仅做 additive 包装并保留旧字段，避免破坏兼容。补渲染测试。

### P1（主流程可用性与体验闭环）

5. **R1 + R2 + R3 + K5 对账产品面收口**
   - 新增 `/workspace/reports/reconciliation`（列表/详情/run 表单/发票 CSV 上传/preview 差异表/apply 确认与结果/历史快照），挂入 reports landing 与侧栏；补齐 RTK API client 与本地化文案。
   - server 必须给出明确的能力状态：没有 usage API 凭据时 UI 只显示「上传发票/手工」路径而非让用户点 run 得到 pending；实现至少一条真实 usage API client（或把 README 改为 invoice-only 并把 run 入口隐藏/标注），补 manual 录入端点（若保留 README 的 manual）。
   - 上传发票时按 `(provider, period)` 查找并补齐已有 pending/error 批次，或明确返回“新建批次”并展示与旧批次关系，避免重复批次。
6. **R4 + K3 价簿维护可用与可版本化**
   - “编辑”改为创建新版本（不传旧 id；后端明确 `effective_from` 与重复冲突校验），表单增加 `effective_from`；修 `cache_read_cost_per_mil` → `cache_read_cost_per_million`；币种按 D11 仅保留 USD（或后端先支持多币种并真正换算，不建议本目标扩大）；FX 字段若为历史兼容则隐藏或标注 no-op。
   - Sync 增加 multiplier 输入/预览、按 `(provider, model)` 去重并跳过已存在版本（或 UI 明确「每次同步新建全量快照」并显示新增行数差异）；删除确认文案与实际查询语义一致，或改为软删/版本失效标记。
7. **R6 + K4 统一时间窗口与参数**
   - 后端 `parseReportWindow` 兼容 `start`/`end` 别名或前端修正全部参数名；给 reports 页面加统一日期范围控件（含 UTC/本地时区说明与快捷“本月/最近 30 天”），明确每个页面的默认窗口口径；idle-keys 加防抖。
8. **R7 修复成本分配维度/口径**
   - 支持 `virtual_key` 维度（logstore 已有 `RankingDimensionVirtualKey`，只需 handler/histogram 映射补齐）或先移除 `By virtual key` 选项；`provider` 维度改用真实 provider ranking（不要 fallback 到 app）；修复 `include_actual` 的 `cost_actual/delta` 计算；`cost-by-vk` 改为真实 VK 排名并按 team 过滤；`cost/details` 增加 standard/actual/accuracy 与可读归属；`cost/forecast` 明确降级或改接 budget projection，风险不得默认为 low。
9. **R8 写入 cost_accuracy**
   - 在 logging 落库时按 `has provider usage` / `estimated tokens` 调用 `ClassifyCostAccuracy` 写入 `logs.cost_accuracy`；补回填/兼容旧默认值说明；补准确性筛选测试。
10. **S3 + S5 明确账单边界与最小可见性**
    - 在成员/团队用量与预算卡片明确标注「网关实际成本（actual）」；若决定将预算改按标准价，需连同治理热路径预算扣减一起设计（建议不在本目标偷偷改热路径，先以口径澄清为准）。团队 owner 可见标准账单可作为本目标 P1 的只读成员端点（复用成员会话，不含 actual/delta），或显式记录为后续范围。
11. **R5 团队定价档 UI**
    - 在团队详情/列表提供标准/actual + margin_multiplier 配置（复用现有 API），展示当前定价档徽标；与团队删除级联已存在的测试保持一致。

### P2（打磨项，可并行或独立小 PR）

- S4/V4 币种/FX 展示修正与金额精度统一（明确 USD、统一小数位）。
- R9/R10 报表导出（成本分配/团队成员账单/对账批次 CSV）与价簿/对账审计字段/展示；对账 apply 快照结构化查询。
- R11 闲置 key：分页接后端 total/limit/offset、服务端搜索或提示当前页、显示 team/user 归属、可选“仅 active”筛选与阈值输入防抖；预算预测卡片展示预算归属/团队名/范围并支持筛选。
- R12 测试补齐：Go handler 回归（标准价重算、profile 生效、param 别名、cost-by-vk 内容、include_actual、accuracy 写入）、configstore 迁移/热加载测试、vitest 渲染测试、E2E reports smoke（默认加载 6 页不报错、价簿新建/新版本/同步、gateway-delta 导出）。
- T1/T2/T3/T4/T5 导航子菜单补齐、成本行可点击跳团队/VK、团队详情互链、价簿按 provider/model 分组与生效标识、对账批次对比表。
- K6/K7 错误边界、局部失败降级、删除 affordance/语义修正。
- V1/V2/V3/V5 文案与中英术语统一、后端英文 note/错误本地化、成本/成员行显示可读名称、预算卡片展示归属。

---

## 五、自主决策记录（含待用户决策清单默认值）

> 以下为「待用户决策清单」的推荐默认值；实现计划可直接采用，无需再次阻塞提问。

| 决策项 | 推荐默认值 | 兼容性 / 影响 |
|---|---|---|
| **配置面增量** | 不新增 `config.json` 字段、不新增 `BIFROST_*` 环境变量、不新增 feature flag/开关；全部行为由现有表/列/协议推导（`standard_prices`、`team_pricing_profiles`、`billing_reconciliations`、`logs.cost_accuracy`、`ModelCatalog` 现有 reload 接口）。 | 不触碰 `transports/config.schema.json`；符合「尽量不新增配置面」原则。若需要 apply 后刷新缓存，只做 server→ModelCatalog 的现有方法注入，不新增配置。 |
| **存储变更** | 默认**零新增迁移**：复用 `logs.cost_accuracy` 现有列（补写入逻辑）、`team_pricing_profiles` 现有列、`standard_prices` 现有列；对账 apply 快照沿用现有 `notes` 或后续再做结构化表（本目标 P2）。 | 无 schema 破坏；旧数据 `cost_accuracy=unknown` 保留为历史真实状态。若后续要加价簿审计 actor/reason 或对账结构化快照，单独增量迁移并在计划中标注。 |
| **API 兼容性** | ① cost 报表采用 **additive**：新增 `cost_standard`（以及明确存在的 `cost_actual/delta`），保留现有 `cost` 字段语义避免破坏既有客户端，前端改读显式字段并在 UI 标注口径；② 时间参数后端兼容 `start`/`end` 别名（additive），不改现有 `start_time/end_time`；③ gateway-delta accuracy 后端兼容旧 `auto/exact/snapshot` 映射到合法值，同时前端改用合法值；④ cache-savings 前端对齐现有响应，不做破坏性后端重命名；⑤ 不删除既有路由/字段。 | `cost` 从「文档声称 standard、实际 actual」改为显式区分属于**语义澄清 + additive**，需在计划中如实说明对依赖 `cost` 的旧调用方的影响；若必须让 `cost` 直接变 standard 则是行为破坏性，不推荐，除非确认无外部消费者。 |
| **对账 apply 的方向** | 默认维持代码不变量：对账只校准 **cost 侧 datasheet（actual）**，不静默修改 `standard_prices`（保护客户账单不被供应商账单直接重写）；同时修正 README/文案为「校准实际成本」，并让 apply 刷新运行时 pricing cache、明确提示上游 24h sync 覆盖风险。若产品坚持「供应商账单要直接改价簿」，另行决策为写 `standard_prices` 新增 `effective_from` 版本，不在默认范围。 | 不改 `standard_prices` 语义，避免对客户收费产生隐式变更；但必须如实修正 README 与 UI 文案，否则口径矛盾保留。 |
| **预算/额度计费口径** | 本目标保持治理热路径预算/额度按 **actual** 成本扣减（不改请求热路径与 `governance_model_configs` 单预算模型）；团队账单报表按 standard 展示，并在成员/团队 UI 明确标注「预算按实际成本、账单按标准价」的边界。若后续要求预算按标准价，需要独立设计热路径标准成本计算与存量预算迁移。 | 避免高风险热路径改动；口徑差异在 UI 明确后不会误导；与 `goal-2` 留白一致。 |
| **团队/成员可见性** | 本目标默认只做 admin 端标准账单与口径修正；成员/团队侧保持只读 actual 并显式标注。团队 owner 标准账单视图若需要，作为 P1 末尾 additive 成员端点（复用现有 member session，绝不暴露 `cost_actual/delta/provider key`）另行排期。 | 不改变权限边界与敏感数字暴露面；若后续开放，需与目标 5 一起评审。 |
| **团队定价档** | 保留 `standard/actual` + `margin_multiplier ≥ 1` 现有 schema/API；纳入报表计算并在团队详情提供 UI；`actual` 模式账单取 actual 成本，`standard` 模式取标准价 × multiplier；无 profile 默认 standard×1.0。 | 纯 additive 在报表数值层生效，不新增表/迁移；老团队无 profile 行为与默认一致（但账单数值从 actual 变为 standard 是目标要求的预期变化，需在发布说明写清）。 |
| **对账 UI 范围** | 本目标 P1 新建对账页面与 API client；使用现有 6 个端点；usage API 未接凭据时页面显式降级为 invoice/manual 模式；不新增后台定时对账 ticker（README 声称 sidekiq reconciliationjob，但当前只在 POST 内联执行，默认先不新增定时任务以免隐式批量拉账单；若需要定时对账，单独决策）。 | 不新增环境变量/配置，不扩大副作用；README 的 sidekiq 描述需在文档/计划中校正（当前只有 on-demand inline run + 可注册的 job 代码）。 |
| **运行时验证环境** | 统一 `local` + `prepare_env`；生命周期只走 `.pg/skills/src/runtime/bin/pg-invoke-hook.py`；任务 session 复用同一 ID（建议 keyword `cost-allocation`），改代码后 `stop`/`start` → `health_check`。 | 不新增环境变量；不直接执行 `.pg/hooks/*.sh`。 |
| **测试与 provider harness** | 改动集中 `framework/configstore`、`framework/modelcatalog`、`framework/sidekiq`、`transports/celer-route-http`、`ui/`；不改 `core/` provider wire，按规则**显式豁免** provider-harness 用例并写入计划。验证覆盖：Go handler 回归（标准价重算/profile/维度/include_actual/gateway-delta accuracy/cache-savings shape/对账 apply reload）、configstore 测试（sqlite，无需 docker）、vitest（reports 各页渲染/字段契约）、E2E 扩展 `tests/e2e/features/reports/` 覆盖默认加载 6 页、价簿新建/新版本/同步、gateway-delta 导出、对账上传预览 apply 流程。 | 复用现有 fixture/CI 入口；不新增测试基础设施；对账/价簿改动若不触 `core/`，harness 豁免理由明确。 |
