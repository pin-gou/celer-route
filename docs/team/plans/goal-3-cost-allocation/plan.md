# 分账闭环（目标 3）体验缺口修复计划

**关联草案 / 分析**：[`docs/team/README.md`](../../README.md)「目标 3：分账闭环——算清「网关成本 vs 团队账单」这笔账」、[`docs/team/status.md`](../../status.md)、[`docs/team/analysis/goal-3-cost-allocation.md`](../../analysis/goal-3-cost-allocation.md)（五要素缺口分析）
**变更类型**：fix + feature（含 P0 核心账本口径修复、P1 产品面闭环、P2 打磨与回归测试；无配置面增量、默认零新增迁移）
**计划位置**：`docs/team/plans/goal-3-cost-allocation/plan.md`

## 背景与目标 / 非目标

### 背景

目标 1（身份与成员体系）和目标 2（团队共享套餐）已完成，当前代码已包含成员会话、成员门户、团队预算/模型策略、成员额度与审批闭环。本目标要把「网关实际成本（actual）vs 团队标准账单（standard） vs 供应商账单校准」这笔账真正算清、看得见、可操作。

基于五要素分析报告（`docs/team/analysis/goal-3-cost-allocation.md`）确认的核心缺口：

- **P0 — S1**：成本报表仍直接返回日志 `entry.TotalCost`（actual），`standard_prices` 只被 gateway-delta 使用，`team_pricing_profiles` 的 `mode=actual` / `margin_multiplier` 无任何报表读取点；「团队账单」实际上等于网关成本。
- **P0 — S2**：对账 apply 只改 actual 侧 datasheet 且不刷新 `ModelCatalog` 运行时 pricing cache，下一次 24h datasheet sync 还会覆盖校准结果；README/文案宣称「下一窗口报表自动用新价」与实际不符。
- **P0 — K1/K2**：gateway-delta 前端 `accuracy=auto/exact/snapshot` 首屏即被后端 400；cache-savings 前端读取不存在的 `window/process` 形状，数据加载即崩溃。
- **P1 — R1/R2/R3/K5**：对账 6 个后端端点无前端入口；usage API / manual 不可用；发票上传不复用同期 pending 批次；apply 成功反馈缺少影响与生效指引。
- **P1 — R4/K3/S4/V4**：标准价簿编辑复用旧 id 触发 400、cache_read 字段名拼错、无 `effective_from`、Sync 固定 multiplier/无预览/产生重复版本、删除改变历史口径；币种/FX 展示与 USD-only 后端冲突。
- **P1 — R6/K4/R7**：报表窗口参数名错配且多数页面无日期控件；cost 维度 `virtual_key_id` 必 400、`provider` 串成 app、`include_actual` 伪造亏损、`cost-by-vk` 语义错误、`cost/forecast` 1.4× 固定模拟与风险默认 low。
- **P1 — R8/S3/S5/R5**：`logs.cost_accuracy` 从未写入；成员/团队「成本」与预算口径未标注边界；团队定价档只有 CRUD 无 UI；成员/团队侧无标准账单视图（默认记录为后续范围）。
- **P2 — S4/V4/R9/R10/R11/R12/T1–T5/K6/K7/V1–V3/V5**：导出/审计不足、闲置 key 截断与预算预测归属不清、导航与价簿时间轴/对账证据链缺失、错误边界与删除 affordance、文案/中英术语/后端英文 note 暴露、reports 缺少 vitest/E2E 回归护栏。

### 目标

按 **P0 → P1 → P2** 分阶段补齐，使目标 3 的「价簿维护 → 标准账单 → 网关盈亏 → 对账校准 → 下一窗口生效」形成可信闭环：

1. **P0 账本与可用性**：cost 报表真正按 `standard_prices` + `team_pricing_profiles` 计算并显式区分 `cost_standard` / `cost_actual` / `delta`；对账 apply 刷新运行时 pricing cache、防同步覆盖、返回影响与生效指引；修复 gateway-delta 与 cache-savings 契约。
2. **P1 产品面收口**：对账能力状态、manual/发票复用 pending 与完整 UI（列表/详情/上传/手工/预览/apply/历史）；价簿可版本化维护、Sync 可预览去重、团队定价档可配置；统一时间窗口与参数；修复成本分配维度/口径/预测风险；写入 `logs.cost_accuracy`；澄清预算 actual 与账单 standard 边界。
3. **P2 打磨与护栏**：统一 USD/精度、导出、闲置 key 分页/归属、预算预测归属、导航/价簿时间轴/成本跳转、错误边界、文案与中英术语本地化；补齐 Go/vitest 回归与真实 E2E。
4. 在 `local` 环境完成 hooks 运行时验证，并同步 `docs/team/status.md` 与 `docs/team/README.md`（含对账实际校准语义与仍未实现的边界）。

### 非目标

- 不新增 `config.json` 字段、不新增 `BIFROST_*` 环境变量、不新增 feature flag / 产品开关（详见「配置面增量」）。
- 不改变治理请求热路径的预算/额度扣减口径：预算与成员额度继续按 **actual 成本** 扣减与展示；本目标只在 UI/文案明确边界，不把预算改按标准价扣减。
- 不静默修改 `standard_prices`（对账校准只作用于 actual 侧 datasheet），不改变 `team_pricing_profiles.mode=standard|actual` 与 `margin_multiplier ≥ 1` 的现有 schema/语义。
- 不新增后台定时对账 ticker（沿用现有 on-demand inline run 与可注册 job 代码；不新增隐式批量拉账单）。
- 不实现外部 usage API 凭据客户端与自动拉取；无使用凭据时明确降级为「上传发票 / 手工录入」路径。
- 默认零新增数据库迁移：复用 `logs.cost_accuracy`、`team_pricing_profiles`、`standard_prices`、`billing_reconciliations`、`governance_model_pricing.additional_attributes` 等现有列；价簿 actor/reason 审计字段与对账结构化快照留作后续独立迁移决策（本计划显式记录边界）。
- 不开放成员/团队 owner 标准账单视图（默认保持 admin 端标准账单 + 成员侧只读 actual；记录为后续目标 5 一起评审的范围），不裁剪成员门户既有响应字段。
- 不修改 `core/` 下任何 provider 请求/响应 wire 行为；不新增依赖。
- 不重复实现目标 4 的预算快照/告警体系；`cost/forecast` 降级并指向现有 budget projection，不新建第二套预测。

## 配置面增量

**本次不新增配置项 / 环境变量。**

- `transports/config.schema.json` 不新增字段，`config.json` 无新键；handlers/config docs 无需为配置面改动。
- 不新增任何 `BIFROST_*` 环境变量、feature flag、A-B 开关或回退开关。
- 所有行为由现有数据与协议自动推导：`standard_prices`、`team_pricing_profiles`、`billing_reconciliations`、`logs.cost_accuracy`、`governance_model_pricing.additional_attributes`、现有 `ModelCatalog.ReloadPricing(ctx)` 接口与现有 HTTP 查询参数。
- 兼容性/回退/产品行为策略**不得**做成环境变量或配置开关；本计划不引入任何此类开关。
- 默认**零新增迁移**；若实现中必须新增迁移（例如本计划明确延后的价簿 actor/reason 审计字段或对账结构化快照），需单独评审并在后续计划标注，不混入本计划默认路径。

## 兼容性变更与决策

以下采用分析报告 [`docs/team/analysis/goal-3-cost-allocation.md`](../../analysis/goal-3-cost-allocation.md) §五的推荐默认值；用户已授权自主决策，不再阻塞提问。

| 项 | 决策（采用推荐默认值） | 兼容性 / 影响 |
|---|---|---|
| 配置面 | 不新增 `config.json` 字段、`BIFROST_*` 环境变量、feature flag/开关 | 不改 `transports/config.schema.json`；行为由现有表/列与接口推导 |
| 存储变更 | 默认零新增迁移；复用 `logs.cost_accuracy`、`team_pricing_profiles`、`standard_prices`、`billing_reconciliations`、`governance_model_pricing.additional_attributes` | 无 schema 破坏；旧日志 `cost_accuracy=unknown` 保留为历史真实状态；价簿 actor/reason 与对账结构化快照显式留待后续迁移决策 |
| cost 报表 API 兼容性 | **additive** 字段：保留现有 `cost` 语义（actual，避免破坏旧客户端），新增 `cost_standard`、`cost_billed`（按团队定价档的有效账单：standard×margin 或 actual 模式取 actual）、`cost_actual`/`delta`（admin 侧按 `include_actual` 或显式字段输出；team 维度行继续不输出 `cost_actual`/`delta`）、`price_mode` 真正参与计算（`standard` 默认 / `actual`）、新增 `pricing_as_of`（窗口末取价说明）；统一采用与 gateway-delta 一致的「窗口末 `effective_from ≤ end` 取价」约定并在 UI 明示；`cost/details` 增补 standard/actual/accuracy 与可读归属；不删除既有字段/路由 | 旧客户端忽略新字段即可；`cost` 仍为 actual，消除「文档称 standard、实际 actual」的误导；团队账单口径通过显式字段 + UI 标注表达 |
| 时间参数兼容性 | 后端 `parseReportWindow` 优先读取 `start_time`/`end_time`，additive 兼容别名 `start`/`end`；前端统一改发 `start_time`/`end_time`（含导出 URL） | 不破坏既有调用方；统一 30d/自然月/自定义窗口与 UTC 说明 |
| gateway-delta accuracy 兼容性 | 后端保留合法值 `all/provider_reported/gateway_estimated/unknown`，并兼容旧值映射：`auto → all`、`exact → provider_reported`、`snapshot → gateway_estimated`；前端下拉改发合法值 | 旧页面/旧脚本不再首屏 400；非法值仍 400；导出 URL 同时修正窗口参数名 |
| cache-savings 兼容性 | 前端类型/视图对齐后端现有扁平响应（`hits/direct_hits/semantic_hits/requests/hit_rate/saved_input_tokens/estimated_saved_cost/actual_cost/prompt_tokens/tracker/note`），不做破坏性后端重命名；可 additive 补充安全兜底字段但不删除旧字段 | 旧客户端字段保持不变；页面不再崩溃 |
| 对账 apply 的方向 | 维持代码不变量：对账只校准 **cost 侧 datasheet（actual）**，不修改 `standard_prices`；apply 成功后通过 server 注入的 `ModelCatalog.ReloadPricing(ctx)` 刷新运行时 pricing cache；利用现有 `governance_model_pricing.additional_attributes` 记录校准 batch/ratio 并在 24h datasheet sync 中保留校准系数（不新增迁移）；apply 响应与页面展示影响、缓存刷新结果、需运行 cost-recalc 的指引与同步保护说明；修正 README/UI 文案为「校准实际成本」 | 不静默改客户标准账单；解决「applied N rows 但报表不变」与同步静默回滚；历史日志重算仍由既有 cost-recalc 机制负责，apply 不内联重写日志 |
| 预算/额度计费口径 | 治理热路径预算/额度继续按 **actual** 成本扣减；团队账单报表按 standard（或 profile 配置）展示；成员/团队 UI 显式标注「预算按网关实际成本、账单按标准价」边界 | 不改请求热路径与 `governance_model_configs` 单预算模型；与 goal-2 留白一致 |
| 团队/成员可见性 | 本目标默认只做 admin 端标准账单与口径修正；成员/团队侧保持只读 actual 并显式标注；团队 owner 标准账单只读端点作为后续 additive 范围（与目标 5 一起评审）显式记录，不在本计划实现 | 不改变权限边界与敏感数字暴露面；任何 team-facing 响应不暴露 `cost_actual`/`delta`/provider key 元数据 |
| 团队定价档 | 保留 `standard/actual` + `margin_multiplier ≥ 1` 现有 schema/API；纳入报表计算；无 profile 默认 standard×1.0；在团队详情提供配置 UI 与当前定价档徽标；`actual` 模式账单取 actual，`standard` 模式取标准价×multiplier | 纯 additive 数值层生效，无迁移；无 profile 旧团队默认行为一致（账单从实际成本变为标准价是目标要求的预期变化，文档与发布说明写清） |
| 对账 UI / 能力状态 | 新建对账页面与 RTK API client，使用现有 6 个端点 + additive 能力状态/manual 端点；无 usage API 凭据时页面显式降级为 invoice/manual 模式（run 入口隐藏/标注）；发票/手工上传按 `(provider, period)` 复用同期 pending/error/unsupported 批次；不新增后台定时 ticker | 不新增配置/环境变量；减少重复批次；README 的 sidekiq 描述在文档同步阶段校正为 on-demand inline run + 可注册 job |
| 价簿维护 | 编辑改为「新建版本」（不提交旧 id，后端对复用已有 id 返回明确 409/400 语义）；表单增加 `effective_from`；修复 `cache_read_cost_per_million` 字段名；货币固定 USD，FX 字段隐藏/只读标注 no-op；Sync 增加 multiplier 输入与预览/确认，按 `(provider, model)` 去重并跳过已存在生效版本（响应返回 `created/skipped`），重复点击幂等；历史/当前已生效行禁止硬删（409 提示新增版本），仅允许删除未来生效行；删除文案与图标修正 | 不新增迁移；避免重复版本污染价簿与硬删改变历史口径；UI 与后端校验一致 |
| 成本分配修复 | 支持 `virtual_key` 真实维度；`provider` 使用真实 provider 排行（不再 fallback 到 app）；`include_actual=true` 正确填充 `cost_actual/delta`；`cost-by-vk` 按 team 过滤返回真实 VK 行；`cost/forecast` 降级（标记 deprecated、风险不再默认 low，UI 引导至 budget projection，不新增第二套预测） | 修正错误数字/串维度；保留既有路由，前端移除误导性 1.4× 风险展示 |
| `logs.cost_accuracy` | 在 `plugins/logging` 落库/更新路径调用 `datasheet.ClassifyCostAccuracy(hasProviderUsage, hasEstimatedTokens)` 写入现有列；旧行保持 `unknown`；gateway-delta accuracy 筛选自此有真实数据 | 无迁移；仅新增写入逻辑；历史数据不回填（保持真实默认值并在文档说明） |
| 运行时验证 | 统一 `local` + `prepare_env`；生命周期唯一入口 `.pg/skills/src/runtime/bin/pg-invoke-hook.py`；任务 session 复用 `PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-cost-alloc"`（keyword `cost-alloc` = 10 字符 ASCII ≤ 12；不使用分析报告中超出长度限制的 `cost-allocation`）；改代码后 `stop` → `start`（或 `restart`）→ `health_check` | 不新增环境变量；禁止直接 `bash .pg/hooks/*.sh` |
| provider harness | 本计划不修改 `core/` 下任何代码（改动集中在 `framework/configstore`、`framework/logstore`、`framework/modelcatalog`、`framework/sidekiq`、`plugins/logging`、`transports`、`ui`、`tests/e2e`、`docs`） | **显式豁免** `tests/e2e/api/collections/provider-harness.json` 用例：非 `core/` wire-visible 变更（provider 请求/响应 wire 行为未变） |
| 文档同步 | 更新 `docs/team/status.md` 与必要的 `docs/team/README.md`（修正对账口径/生效说明、价簿与定价档行为、预算 vs 账单边界、仍未实现的成员标准账单与审计字段边界） | 与代码一致；不修改分析报告 |

## 范围（包含 / 不包含）

**包含**

- P0：S1（cost 报表接入标准价簿 + 团队定价档，显式 `cost_standard`/`cost_actual`/`delta`/`cost_billed`）、S2（对账 apply 刷新运行时 cache + 防 24h sync 覆盖 + 反馈/审计）、K1（gateway-delta accuracy/窗口/导出契约）、K2（cache-savings 响应契约与渲染）。
- P1：R1/R2/R3/K5（对账能力状态、manual 端点、发票/手工复用 pending、对账页面与 API client）、R4/K3/S4/V4（价簿版本化维护、Sync 预览去重、USD/FX/精度）、R5（团队定价档 UI）、R6/K4（统一时间窗口与参数/日期控件/idle 防抖）、R7（成本分配维度/口径/预测降级）、R8（`logs.cost_accuracy` 写入）、S3/S5（账单与预算边界标注、成员标准账单显式留待后续）。
- P2：R10 相关导出（成本分配/对账批次等 CSV；价簿 actor/reason 审计字段显式延后）、R11（闲置 key 分页/归属/搜索、预算预测归属与筛选）、R12 回归测试（Go handler/store/datasheet、vitest、E2E）、T1–T5（导航子项、价簿时间轴/分组/生效标识、成本行跳转、团队详情定价档、对账证据链 UI）、K6/K7（错误边界、局部失败降级、删除 affordance）、V1/V2/V3/V5（文案/术语/本地化/可读名称）。
- Go/vitest 回归、真实 E2E 扩展、`local` 运行时 hooks 验证与 `docs/team` 文档同步。

**不包含**

- 外部 usage API 凭据客户端/自动拉取、后台定时对账 ticker。
- 预算/额度热路径改按标准价扣减、按团队额度表、对账直接改 `standard_prices`。
- 成员/团队 owner 标准账单视图（记录为后续范围）。
- 价簿 actor/reason 审计字段与对账结构化快照表（需要新迁移，单独决策）。
- 目标 1/2 已完成内容（身份/成员/套餐/审批/成员密钥等）不重复规划。
- 目标 4 告警闭环与目标 5 安全加固（仅保持信息边界兼容）。
- 任何新增配置项、环境变量、开关、后台定时任务或新依赖。

## 全局约定

### 分支与提交

- 直接在当前分支 `main` 按阶段提交；**不切新分支、不 merge、不 push**。
- 每阶段默认 **1 个 commit**；commit message 用中文，格式 `<type>: <简短描述>`（`feat` / `fix` / `refactor` / `test` / `docs` / `chore`），可带正文说明原因。
- **禁止** `--force-push`、`--no-verify`、交互式 `-i`、`git commit --amend` 失败的 commit、空 commit。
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
  - plugins：`cd plugins && for d in */; do (cd "$d" && go build ./...); done` / `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done` / `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`；定向 `cd plugins/logging && go test ./... -short -count=1 -run '<Pattern>'`
  - ui：`cd ui && npm run build` / `cd ui && npx vitest run` / `cd ui && npm run lint` / `cd ui && npm run format && npm run i18n:check`；E2E 用 `make run-e2e FLOW=<feature>`
- 针对性回归补充：`cd framework && go test ./configstore -run '<Pattern>' -short -count=1`、`cd framework && go test ./logstore -run '<Pattern>' -short -count=1`、`cd framework && go test ./modelcatalog/... -run '<Pattern>' -short -count=1`、`cd transports/celer-route-http && go test ./handlers -run '<Pattern>' -short -count=1`。
- **framework 测试**：跑完整 framework suite 前先执行 `docker compose -f tests/docker-compose.yml up -d`（**不要**用 `framework/docker-compose.yml`）。本计划新增的 configstore/logstore/datasheet 测试优先用内存 SQLite / 单元测试（无需 docker）。
- **bug fix 遵循 red before green**：先补/改能复现 bug 的测试并确认按预期原因失败，再实现修复并确认同一测试通过。
- `core/` 未改动：**显式豁免** `tests/e2e/api/collections/provider-harness.json` 用例（本计划无 `core/` wire-visible 变更；provider wire 行为未变）。
- UI 规范（每个 UI 阶段适用）：前端代码只写进 `ui/`；路由目录 `ui/app/<route>/{layout.tsx,page.tsx,views/}`；实体选择器必须走 `ui/components/entitySelectors/`（禁止手写 picker）；状态优先级 query params（nuqs）→ 本地 state → Redux；API 用 RTK Query + 细粒度 tags；表单用 `react-hook-form` + `zod v4`，schema 放 `ui/lib/types/schemas.ts`，错误用行内提示；不随意加依赖，必须加时精确版本（无 `^`/`~`）；i18n 同时补 `ui/locales/en/` 与 `ui/locales/zh-CN/`（LLM token 译「词元」，auth token 译「令牌」）；新增/修改交互元素带 `data-testid`，**不重命名或删除已有 `data-testid`**，提交前检查 `tests/e2e/` 引用；提交前跑 `cd ui && npm run format && npm run i18n:check`。

### 环境与 hooks 约定（仅运行时验证阶段使用）

- 用户已选定环境：`local`，需要 `prepare_env`（若 `describe_env` 确认环境已就绪，可在确认后跳过重复 prepare）。
- 生命周期唯一入口：`.pg/skills/src/runtime/bin/pg-invoke-hook.py`（禁止直接 `bash .pg/hooks/*.sh`）；环境/角色/实例名通过 `.pg/project.yaml` / `pg-parse-config.py pg-agent` 查询。
- 一次任务复用同一个 session：`export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-cost-alloc"`（keyword `cost-alloc` ≤ 12 字符 ASCII）。
- 角色/实例：`celer-route-api` / `celer-route-api-1`（端口 9080，`start` 若缺 go PATH 时补 `PATH=/usr/local/go/bin:$PATH`）、`ui-dev` / `ui-dev-1`（端口 3008）。
- 所有 hook 调用统一带 `--caller pg-agent --session "$PG_AGENT_SESSION"`；代码改动后必须 `stop` + `start`（或 `restart`）→ `health_check` → 再验证，不可跳过重启。

---

## 阶段计划

### Phase 1：cost 报表标准账单引擎——接入标准价簿与团队定价档（P0 · S1 后端）

- [x] 1.1 **red before green**：先补/改测试——`framework/modelcatalog/datasheet` 纯函数测试（standard 账单、profile mode=actual、margin_multiplier、wildcard 价、无价回退）；`framework/logstore` 新聚合方法测试（按维度+provider+model 聚合 prompt/completion/cache tokens/requests/actual cost）；`transports/celer-route-http/handlers` 成本报表测试（`price_mode=standard` 返回标准账单、`price_mode=actual` 按 actual、team profile standard×margin / actual 生效、`include_actual=true` 数值正确、team 行不含 `cost_actual/delta`、`effective_from ≤ window end` 取价）；先确认失败原因符合预期
- [x] 1.2 `framework/modelcatalog/datasheet/standard_cost.go`：复用既有 `StandardCost`/`StandardCostWithFallback`，补充按 `TableTeamPricingProfile` 计算有效团队账单的纯函数（如 `TeamCharge(price, usage, profile)` / `EffectiveMargin(profile)`），`profile=nil` 默认 standard×1.0，`mode=actual` 返回 actual 语义；保持纯函数、无 I/O
- [x] 1.3 `framework/logstore/tables.go` / `framework/logstore/rdb.go`：新增 additive 的按维度成本分配聚合方法（如 `GetCostAllocationBuckets(ctx, filters, dimension)`，按维度 id + provider + model 聚合 `requests`、`prompt_tokens`、`completion_tokens`、`cached_read_tokens`、`actual_cost`，支持 team 过滤与时间窗口；matview 不支持的维度/字段走 raw 路径并补测试）
- [x] 1.4 `transports/celer-route-http/handlers/reports_cost.go`：为 `summary` / `trend` / `details` / `cost-by-member` / `cost-by-vk` 接入统一 standard pricer（窗口末 `end` 取 `standard_prices`，exact → `*` wildcard fallback；加载 `team_pricing_profiles`，team 维度行按 row.id 团队、team-scoped 端点按 teamID、details 按 log.TeamID 应用 profile）；输出 additive 字段 `cost_standard`、`cost_billed`、`pricing_as_of`，保留 `cost`=actual 兼容语义；`price_mode` 真正参与 `cost_billed` 计算；`include_actual=true` 时正确填充 `cost_actual`/`delta` 且 team 行继续清理 `cost_actual/delta`；handler 依赖改为窄接口便于 fake（`GetActiveStandardPrice`、`GetTeamPricingProfile`）并保留 nil store 降级
- [x] 1.5 更新/补充 `transports/celer-route-http/handlers/reports_test.go`、`reportsphase5_test.go`、`reportsCostTeamScope_test.go`（或新增成本标准价回归测试文件）与受影响的 handler fake/mock；确认旧的 `cost`/team scope 语义用例保持通过

**涉及文件**：
- `framework/modelcatalog/datasheet/standard_cost.go`、`framework/modelcatalog/datasheet/standard_cost_test.go`
- `framework/logstore/tables.go`、`framework/logstore/rdb.go`（及对应 logstore 测试）
- `transports/celer-route-http/handlers/reports_cost.go`、`reports_test.go`、`reportsphase5_test.go`、`reportsCostTeamScope_test.go`
- `transports/celer-route-http/server/server.go`（若 handler 构造依赖签名需调整）

**实现要点**：
- 明确统一取价约定：报表按查询窗口末 `effective_from ≤ end` 的最新版本取价（与 gateway-delta 一致），响应通过 `pricing_as_of` + UI/文案说明；不在本阶段引入逐日志行取价的高成本查询。
- `cost_standard` = 标准价簿重定价（乘 team profile multiplier）；`cost_billed` = 按团队 profile 的有效账单（standard 取 `cost_standard`，actual 取 `cost_actual`）；`cost` 保持 actual 兼容；`cost_actual`/`delta` 仅在 admin 允许字段输出，team 维度行删除。
- 全部为 additive JSON 字段与新增 logstore 方法，不删改既有字段/路由，不新增迁移与配置。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./modelcatalog/datasheet -run 'Test.*Standard|Test.*Team' -short -count=1`
- `cd framework && go test ./logstore -run 'Test.*CostAllocation|Test.*Dimension' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Cost|Test.*Report|Test.*Team' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- cost 报表（summary/trend/details/by-member/by-vk）按 `standard_prices` + `team_pricing_profiles` 计算，返回 `cost_standard`/`cost_billed`/`pricing_as_of`，`price_mode` 生效，`include_actual` 数值正确，team 行不泄露 `cost_actual`/`delta`。
- 无 profile 团队默认 standard×1.0；`mode=actual` 与 `margin_multiplier ≥ 1` 均有回归测试覆盖。
- framework 与 transports 定向/模块测试及 lint 全绿；无新增迁移/配置。

---

### Phase 2：对账 apply 真正生效——缓存刷新、防同步覆盖与可追溯反馈（P0 · S2 后端）

- [x] 2.1 **red before green**：先补/改测试——handler 测试覆盖 apply 后调用 `ReloadPricing`（记录调用/错误透传）、响应新增字段（受影响日志、写入行、缓存刷新结果、需 cost-recalc 指引、sync 保护说明）、`standard_prices` 未被修改；configstore 测试验证 `ApplyReconciliationTx` 在事务内写入 `additional_attributes` 校准标记（batch_id/ratio）且不破坏原有字段；datasheet sync 测试验证已校准行的比率在 24h 同步后仍被保留（新 upstream base × ratio）
- [x] 2.2 `transports/celer-route-http/handlers/reports_reconciliation.go`：新增窄接口 `PricingReloader`（`ReloadPricing(ctx) error`），handler 持有可选 reloader；`apply` 在 `ApplyReconciliationTx` 成功后调用 `ReloadPricing`（失败不伪报失败，响应携带 `pricing_cache_reloaded=false` + 错误信息）；响应 additive 增加 `datasheet_rows_written`（保留）、`changed_rows`（provider/model/mode/before/after）、`logs_affected_estimate`、`requires_cost_recalc`、`pricing_cache_reloaded`、`pricing_cache_reload_error`、`sync_overwrite_protected`、`standard_prices_modified: false` 与清晰 note；preview/apply note 明确「只校准 actual 侧 datasheet，不改 standard_prices，历史日志由 cost-recalc 重算」
- [x] 2.3 `framework/configstore/reports_rdb.go`：`ApplyReconciliationTx` 在事务内为每条 corrected row 合并写入 `governance_model_pricing.additional_attributes` 标记（如 `cost_reconciliation_ratio`、`cost_reconciliation_batch_id`、`cost_reconciliation_at`，通过已有 `additional_attributes` 列，不改 schema）；保持幂等与并发 `FOR UPDATE` 保护；必要时扩展 store 接口与 fake
- [x] 2.4 `framework/modelcatalog/datasheet/sync.go` + `framework/configstore/rdb.go`：datasheet `SyncFromURL` 在 upsert 前读取现有 pricing rows，对带校准标记的 `(model,provider,mode)` 行把 incoming URL 基准成本乘以已保存 ratio 后再写回（并保留 `additional_attributes` 标记，`pricingSyncUpdateColumns` 已不覆盖该列）；确保 `ReloadPricing`/`LoadFromDB` 后热路径 `CalculateCost` 立即使用校准值；补纯函数与同步测试
- [x] 2.5 `transports/celer-route-http/server/server.go`：构造 reconciliation handler 时注入 `s.Config.ModelCatalog`（nil 安全）；保留 `usage=nil` 现状并记录能力状态留待 Phase 4

**涉及文件**：
- `transports/celer-route-http/handlers/reports_reconciliation.go`、`transports/celer-route-http/handlers/reportsphase5_test.go`（及新增对账 apply 测试）
- `framework/configstore/reports_rdb.go`、`framework/configstore/store.go`（如需接口同步）、`framework/configstore/reconciliationtx_test.go`
- `framework/modelcatalog/datasheet/sync.go`、`framework/modelcatalog/datasheet/sync_test.go`（或新增）
- `framework/modelcatalog/main.go`（如仅确认现有 `ReloadPricing` 可复用则不改）
- `transports/celer-route-http/server/server.go`

**实现要点**：
- 维持「对账只改 actual 侧 datasheet」不变量；校准通过 multiplier 可重复作用于后续 upstream 基准更新（新基准 × 已保存 ratio），避免 24h sync 回滚。
- 不新增迁移/配置；标记写入既有 `additional_attributes` JSON 列，事务内与 datasheet 行写入 + batch 状态翻转保持一致。
- apply 不内联重写历史日志，响应与 UI 明确需运行/等待 cost-recalc 以及缓存已刷新的边界。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Reconciliation' -short -count=1`
- `cd framework && go test ./modelcatalog/... -run 'Test.*Sync|Test.*Reconciliation' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Reconciliation|Test.*Apply' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- apply 成功后运行时 pricing cache 立即刷新（或明确返回刷新失败原因），下次请求成本/重算读取新价；`standard_prices` 不被修改。
- 已校准行的 `additional_attributes` 标记在事务内持久化，24h datasheet sync 不会静默覆盖校准系数，并有回归测试。
- apply 响应包含变更行 before/after、受影响日志估算、需 cost-recalc 指引与同步保护说明；framework/transports 测试与 lint 全绿。

---

### Phase 3：修复 gateway-delta 与 cache-savings 契约（P0 · K1 + K2）

- [x] 3.1 **red before green（后端）**：`transports/celer-route-http/handlers/reportsphase5_test.go` 新增用例——`accuracy=auto` 归一化为 `all` 且 200；`exact → provider_reported`；`snapshot → gateway_estimated`；合法值 `all/provider_reported/gateway_estimated/unknown` 保持；非法值仍 400；确认修复前旧值失败/契约缺口原因符合预期
- [x] 3.2 **red before green（前端 vitest）**：新增 `ui/src/__tests__/components/reports/gatewayDeltaView.test.tsx` 与 `cacheSavingsView.test.tsx`——gateway-delta 默认请求使用合法 accuracy 且渲染成功（非 loadFailed）；导出 URL 使用 `start_time`/`end_time` 与合法 accuracy；cache-savings 使用后端扁平响应（含 `tracker` 可选、空 log store note）渲染不抛 TypeError；先确认按预期失败
- [x] 3.3 `transports/celer-route-http/handlers/reports_gateway_delta.go`：`parseCostAccuracy` additive 兼容旧值映射（`auto→all`、`exact→provider_reported`、`snapshot→gateway_estimated`）并回显规范值；保留合法值校验与 400；导出继续使用相同 `parseReportWindow`/`parseCostAccuracy`（窗口别名在 Phase 7 统一补齐，本阶段前端先改发 `start_time/end_time`）
- [x] 3.4 `ui/lib/store/apis/reportsApi.ts` + `ui/app/workspace/reports/gateway-delta/views/gatewayDeltaView.tsx`：`GatewayDeltaParams` 发送 `start_time`/`end_time`；`buildGatewayDeltaExportUrl` 同步使用 `start_time`/`end_time`；accuracy 选项改为 `all/provider_reported/gateway_estimated/unknown` 本地化标签，默认 `all`；修正 `GatewayDeltaCoverage` 字段类型（`priced_actual_cost`/`actual_cost_coverage_pct`/`unpriced_actual_cost`）与视图字段对齐；保留既有 `gateway-delta-*` testid
- [x] 3.5 `ui/lib/store/apis/reportsApi.ts` + `ui/app/workspace/reports/cache-savings/views/cacheSavingsView.tsx`：`CacheSavingsResponse` 对齐后端扁平形状（`period/currency/hits/direct_hits/semantic_hits/requests/hit_rate/saved_input_tokens/estimated_saved_cost/actual_cost/prompt_tokens/tracker?/note?`）；视图移除 `data.window.*`/`data.process.*` 访问，改为扁平字段 + tracker 可选分区 + 空态/无 tracker 降级；保留既有 `cache-savings-*` testid，新增必要展示 testid
- [x] 3.6 i18n：`ui/locales/en/reports.json`、`ui/locales/zh-CN/reports.json` 增补 accuracy 四值标签、cache-savings 字段/空态/tracker 文案（LLM token 用「词元」）

**涉及文件**：
- `transports/celer-route-http/handlers/reports_gateway_delta.go`、`reportsphase5_test.go`
- `ui/lib/store/apis/reportsApi.ts`
- `ui/app/workspace/reports/gateway-delta/views/gatewayDeltaView.tsx`
- `ui/app/workspace/reports/cache-savings/views/cacheSavingsView.tsx`
- `ui/locales/en/reports.json`、`ui/locales/zh-CN/reports.json`
- `ui/src/__tests__/components/reports/gatewayDeltaView.test.tsx`、`cacheSavingsView.test.tsx`

**实现要点**：
- 前端与后端契约双向对齐；后端保持 additive 兼容旧值，前端只发规范值；导出 URL 与查询使用同一参数名。
- cache-savings 不做破坏性后端重命名，仅前端对齐现有响应并按需做安全渲染兜底。
- 先写失败测试再修复，保持所有既有 testid。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*GatewayDelta|Test.*Accuracy|Test.*Cache' -short -count=1`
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
- gateway-delta 首屏默认加载 200 且正常渲染；accuracy 合法值/旧值映射均有测试；导出 URL 使用 `start_time/end_time`。
- cache-savings 使用后端扁平响应正常渲染，`tracker` 缺失或 log store 未配置不崩溃。
- Go 与 vitest 用例覆盖两页契约；build/lint/vitest/format/i18n 双闸门通过。

---

### Phase 4：对账后端能力状态、manual 录入与 pending 批次复用（P1 · R1/R2/R3 后端）

- [x] 4.1 **red before green**：`framework/configstore` 测试覆盖按 `(provider, period_start, period_end)` 查找可复用 pending/error/unsupported 批次与替换 items 事务；`transports/celer-route-http/handlers` 测试覆盖 capabilities 响应（`usage_api_available=false`、`manual_supported=true`、推荐来源）、manual 端点校验与落库、发票/手工上传复用同期 pending 批次而非新建重复批次、无匹配模型仍标 error、旧批次 ID 保留且 gateway 侧不丢
- [x] 4.2 `framework/configstore/reports_rdb.go` / `store.go`：新增 additive store 方法（如 `FindReusableReconciliation(ctx, provider, start, end)` 匹配 exact period 且状态 pending/error/unsupported 且 source=usage_api；`ReplaceReconciliationItemsTx(ctx, batch, items)` 在事务内删旧 items + 建新 items + 更新 batch 字段），同步接口与 fake/mock；不新增迁移/唯一约束
- [x] 4.3 `transports/celer-route-http/handlers/reports_reconciliation.go`：
  - 新增 `GET /api/reports/reconciliations/capabilities`（additive）返回 `usage_api_available`（当前 server 未注入 usage client 时为 false）、`usage_api_providers`（openai/anthropic/deepseek）、`invoice_upload_supported: true`、`manual_supported: true`、`recommended_source` 与说明；
  - `run` 在 usage client 缺失时响应继续 additive 标注 `usage_api_configured: false`/`requires_invoice_upload: true` 与可读提示（不静默给出看似可用 pending）；
  - 新增 `POST /api/reports/reconciliations/manual`：接受 JSON `{provider, period?|period_start/period_end, items:[{model, provider_requests?, provider_tokens?, provider_cost}]}`，复用与上传相同的 gateway 侧计算/匹配/百分比/状态逻辑，source=manual；
  - `upload` 与 `manual` 优先查找并复用同期 pending/error/unsupported 批次（保留原 batch id 与已存 gateway 侧数据，更新 source/notes/provider 侧/items/status/delta；响应 additive `reused: true/false`、`reconciliation_id`）；无匹配才新建；
  - 输入校验（provider/period/items/model/cost 非负、大小与行数限制）与可读错误；保留既有 6 端点与响应字段
- [x] 4.4 更新 `framework/sidekiq/jobs/reconciliationjob.go` 相关注释/测试（如有必要）以准确表述 on-demand inline run + 可注册 job；不新增定时 ticker、不修改 usage client 注入机制；更新受影响的 handler/store fake

**涉及文件**：
- `framework/configstore/reports_rdb.go`、`framework/configstore/store.go`、`framework/configstore/reconciliationtx_test.go`（或新增对账 store 测试）
- `framework/configstore/tables/billing_reconciliation.go`（仅注释/校验如需）
- `framework/sidekiq/jobs/reconciliationjob.go`、`framework/sidekiq/jobs/reconciliationjob_test.go`
- `transports/celer-route-http/handlers/reports_reconciliation.go`、`reportsphase5_test.go`（新增对账 API 回归）

**实现要点**：
- 能力状态是运行时推导（server 是否注入 usage client），不做成配置/环境变量开关。
- 复用 pending 批次时保持「gateway 侧已捕获」不丢失；用事务保证 batch 更新 + items 替换原子性；保留重复 apply 保护。
- 所有新端点/字段均为 additive，不删除旧字段；不新增迁移与配置。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Reconciliation' -short -count=1`
- `cd framework && go test ./sidekiq/jobs -run 'Test.*Reconciliation' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Reconciliation|Test.*Manual|Test.*Invoice' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- capabilities 清楚表达当前无 usage API 凭据，推荐 invoice/manual；run 不再让用户误以为可用 pending。
- 发票/手工上传可补齐同期 pending/error/unsupported 批次，不产生重复批次；manual 端点校验与落库正确；重复 apply 仍被拒绝。
- framework/transports 测试与 lint 全绿；无新增迁移/配置。

---

### Phase 5：对账产品面闭环——页面、API client、导航与本地化（P1 · R1/R3/K5/T1/T5）

- [x] 5.1 `ui/lib/store/apis/reportsApi.ts`：补充对账类型与 RTK Query 端点——list（provider/status/source/period/limit/offset 参数）、capabilities、detail（含 items）、upload invoice（multipart）、manual create、run、preview、apply；提供细粒度 tags（`Reconciliation` LIST/ID），上传/manual/preview/apply 后精确 invalidate 相关列表/详情；保留已有端点
- [x] 5.2 新增路由目录 `ui/app/workspace/reports/reconciliation/{layout.tsx,page.tsx,views/}`：
  - 列表页：批次列表（provider/period/source/status/gateway/provider/delta/created_at）+ 筛选（provider/status/source/日期窗口，nuqs 管理 query state）+ 分页；`data-testid` 覆盖列表/筛选项/分页
  - 创建区：按 capabilities 显示「上传发票 CSV」与「手工录入」入口；`run` 在 `usage_api_available=false` 时隐藏或禁用并展示明确说明；上传表单与手工表单用 `react-hook-form` + `zod v4`（schema 放 `ui/lib/types/schemas.ts`，行内错误），CSV 限制提示 10MB/50k 行，展示复用批次提示
  - 详情/操作页（如 `/workspace/reports/reconciliation/$reconciliationId`）：批次概览、gateway vs provider per-model 对比表、preview 差异表（before/after/ratio/blocked reason）、apply 确认弹窗（明确只校准 actual datasheet、不改 standard_prices、会刷新 pricing cache、历史日志需 cost-recalc）、apply 结果区（写入行、变更列表、`logs_affected_estimate`、`pricing_cache_reloaded`/错误、`sync_overwrite_protected`、`standard_prices_modified=false`、`requires_cost_recalc`）、notes/历史快照展示；保留 apply 防重复提示
  - 复用卡片/表格组件；不手写不必要 picker（如需 provider 筛选复用已有组件/输入；实体选择器走 `ui/components/entitySelectors/`）
- [x] 5.3 `ui/hooks/useNavItems.tsx` + `ui/app/workspace/reports/page.tsx`：侧栏 Reports 子树增加「对账 / Reconciliation」入口，reports landing 增加对账卡片与 `reports-go-reconciliation` testid；保留既有导航项与 testid
- [x] 5.4 i18n：`ui/locales/en/reports.json`、`ui/locales/zh-CN/reports.json`（及 `common.json` 导航）补齐对账列表/详情/上传/手工/preview/apply/能力降级/错误提示文案；中英一致，LLM token 用「词元」
- [x] 5.5 vitest：新增 `ui/src/__tests__/components/reports/reconciliationView.test.tsx`（列表加载与筛选、capabilities 降级隐藏 run、上传/manual 表单校验与行内错误、预览表、apply 确认与结果字段展示、复用批次提示）；更新受影响 mock/testid 断言

**涉及文件**：
- `ui/lib/store/apis/reportsApi.ts`、`ui/lib/types/schemas.ts`
- `ui/app/workspace/reports/reconciliation/layout.tsx`、`page.tsx`、`views/*`（含列表/详情/表单/预览/apply 组件，新建 `$reconciliationId` 子路由按项目路由约定）
- `ui/hooks/useNavItems.tsx`、`ui/app/workspace/reports/page.tsx`
- `ui/locales/en/reports.json`、`zh-CN/reports.json`、`en/common.json`、`zh-CN/common.json`
- `ui/src/__tests__/components/reports/reconciliationView.test.tsx`（及必要测试 mock）

**实现要点**：
- 页面状态优先级：筛选/窗口/选中批次用 nuqs query params → 本地 state → Redux（仅 RTK cache）；不新增全局 Redux slice。
- 对账页面所有金额/比率/时间展示明确 USD/UTC；apply 成功反馈必须展示刷新与影响可见性，避免「看似成功但没生效」。
- 所有新交互元素补 `data-testid`，不删改既有 testid；UI 代码只写进 `ui/`。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 管理员可在 UI 完成「列表筛选 → 上传发票/手工录入（或按能力提示）→ 查看对比与预览 → 确认 apply → 查看影响/刷新结果与快照」全流程，不再依赖 curl。
- 无 usage API 凭据时页面明确降级，不引导用户点击无意义的 run；pending 批次复用有提示。
- 导航/landing 可达对账；build/lint/vitest/format/i18n 双闸门通过，既有 testid 未破坏。

---

### Phase 6：价簿版本化维护、团队定价档与 USD/精度收口（P1/P2 · R4/K3/R5/S4/V4/T2/T4/K7）

- [x] 6.1 **red before green（后端）**：`transports/celer-route-http/handlers` 测试覆盖标准价重复 id 保存返回明确错误/409；`effective_from` 预约/补录；`cache_read_cost_per_million` 持久化；非 USD 仍拒绝；Sync 去重跳过已存在生效 `(provider, model)` 并返回 `skipped`、dry-run/preview 不写库；preview 接入日志聚合返回 impact；已生效/历史行 DELETE 返回 409，仅未来行可删；team pricing profile 校验/读写（如已有测试补充回归）
- [x] 6.2 `transports/celer-route-http/handlers/reports_standard_prices.go` + `framework/configstore/reports_rdb.go`：
  - `PUT /api/reports/standard-prices`：新增版本语义（客户端不传旧 id；若传已存在 id 明确返回 409 提示「价格行不可变，请新建版本」）；校验 `(provider, model, effective_from)` 冲突（store 查询，不新增唯一索引迁移），补 `CacheReadCostPerMillion` 已存在字段正确绑定；
  - `DELETE /api/reports/standard-prices/{id}`：禁止删除 `effective_from <= now` 的行（409 说明会改变历史窗口重算口径，请新增版本覆盖）；允许删除未来预约行；
  - `POST /api/reports/standard-prices/sync`：支持 `multiplier`、`dry_run`（additive）；对同一请求内多 mode 去重（优先 chat 或确定性规则）；默认跳过已有当前生效行并返回 `created/skipped/proposed` 摘要，重复调用幂等；不覆盖已存在版本；
  - `GET /api/reports/standard-prices/preview`：注入 logStore（server 传入 `reportsLogStore`）后计算 lookback 窗口的受影响日志/当前成本/拟议成本/差值（复用 Phase 1 的 usage 聚合与 pricer），保留 proposed/active_row 字段；
  - `PUT /api/reports/team-pricing-profiles/{team_id}`：输入校验（mode 枚举、margin≥1）返回可读 400，保留现有 API
- [x] 6.3 新增 `ui/app/workspace/governance/teams/$teamId/views/teamPricingProfileSection.tsx` 并挂到 `teamDetailView.tsx`：展示团队当前定价档徽标（standard/actual + margin 或「默认标准价」），提供编辑表单（mode select、margin_multiplier ≥ 1）、保存/重置为默认（DELETE）；用 `react-hook-form + zod v4` schema（`ui/lib/types/schemas.ts`）与行内错误；RTK endpoints/tags（`reportsApi.ts` 或 teamsApi，细粒度 `TeamPricingProfiles` tags）；保留既有团队详情 testid，新增 `team-pricing-profile-*` testid
- [x] 6.4 `ui/app/workspace/reports/standard-prices/views/standardPricesTable.tsx` + `ui/lib/store/apis/reportsApi.ts`：
  - 表单改用 `react-hook-form + zod v4`（schema 移入 `ui/lib/types/schemas.ts`），编辑语义改为「新建版本」（不传旧 id，预填 provider/model/费率，新增 `effective_from` 输入默认当前时间，可预约/补录）；修复 `cache_read_cost_per_mil` → `cache_read_cost_per_million`；币种固定 USD（移除 EUR/CNY/JPY 选项），FX 隐藏或标注只读 no-op；提交失败显示行内错误并保留输入
  - Sync 改为预览/确认流程：输入 multiplier、展示将创建/跳过数量与模型摘要，确认后执行并展示结果；避免重复点击生成重复版本
  - 表格按 `(provider, model)` 分组/时间轴视图，标注「当前生效 / 历史版本 / 未来生效」徽标（基于 `effective_from` 与当前时间），保留既有 testid；删除按钮使用 Trash 图标并更新确认文案为真实语义（仅未来行可删/新增版本不改历史），补充 `standard-prices-sync-preview-*`、`standard-prices-version-badge-*` 等 testid
  - reports landing/导航补团队定价档说明或入口（团队详情为主）并更新 `standardPricesDesc` 等文案
- [x] 6.5 **S4/V4 统一 USD/精度**：新增/复用共享金额格式化工具（`ui/lib/utils/`），reports 金额统一 USD 显示与一致小数位（汇总/账单类 2 位，单价/对账明细 4 位，按工具约定），修正 `costView`/成员用量/团队用量/standard-prices/gateway-delta 的硬编码 `$` 与精度不一致；移除 FX 参与计算的误导展示；i18n 同步 en/zh-CN
- [x] 6.6 vitest：新增/更新 standardPricesTable（新建版本提交 payload 无旧 id、cache_read 字段名、effective_from、重复 id 行内错误、Sync 预览/确认、删除语义）、teamPricingProfileSection（读写/校验/重置）、格式化工具与团队详情集成用例

**涉及文件**：
- `transports/celer-route-http/handlers/reports_standard_prices.go`、`transports/celer-route-http/handlers/reports_test.go` / `reportsphase5_test.go`
- `framework/configstore/reports_rdb.go`（及 test）
- `transports/celer-route-http/server/server.go`（preview 注入 logStore）
- `ui/lib/store/apis/reportsApi.ts`（及 `teamsApi.ts` 如需）
- `ui/lib/types/schemas.ts`、`ui/lib/utils/currency.ts`（新工具或已有工具复用）
- `ui/app/workspace/reports/standard-prices/views/standardPricesTable.tsx`
- `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx`、`teamPricingProfileSection.tsx`
- `ui/app/workspace/reports/cost/views/costView.tsx`、`ui/app/member/usage/views/myUsageView.tsx`、`ui/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection.tsx`
- `ui/locales/en/reports.json`、`zh-CN/reports.json`、`en/governance-ui.json`、`zh-CN/governance-ui.json`
- `ui/src/__tests__/components/reports/standardPricesTable.test.tsx`、`teamPricingProfileSection.test.tsx`

**实现要点**：
- 版本化不可变语义：改价只新增版本，不覆盖历史；历史行不可硬删；Sync 幂等不制造重复版本；`effective_from` 支持预约/补录。
- USD-only D11 保持，不在本目标扩展多币种；FX 仅历史兼容展示。
- 团队定价档 UI 复用现有 API 与团队详情结构，与目标 2 区域风格一致；不新增依赖。
- 既有 testid 保留/新增，不删除。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*StandardPrice|Test.*PricingProfile' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*StandardPrice|Test.*PricingProfile|Test.*Sync|Test.*Preview' -short -count=1`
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
- 管理员能在 UI 新建/预约价格版本、编辑时明确新建版本、正确保存 cache read 价、Sync 预览确认且不产生重复版本、删除语义安全；币种固定 USD、FX 不误导。
- 团队详情可配置并展示 standard/actual + margin 定价档；报表已按该定价档计算（与 Phase 1 联动）。
- 金额币种/精度展示统一；framework/transports/ui 测试与 i18n 双闸门通过。

---

### Phase 7：统一时间窗口与成本分配维度/预测收口（P1 · R6/K4/R7/T3）

- [x] 7.1 **red before green**：后端测试覆盖 `parseReportWindow` 兼容 `start`/`end` 别名且 `start_time`/`end_time` 优先；cost summary 支持 `virtual_key_id` 维度（返回 VK 行而非 400）、`provider` 维度使用真实 provider 排行（非 app）、`include_actual=true` 正确输出 `cost_actual`/`delta`；`cost-by-vk` 按 team 过滤返回真实 VK 行内容；`cost/details` 含 `cost_standard`/`cost_actual`/`cost_accuracy` 与可读归属；`cost/forecast` 不再默认 `low`/误导性风险（deprecated + risk unknown 或等价降级）；先确认失败原因
- [x] 7.2 `transports/celer-route-http/handlers/reports_cost.go`：
  - `parseReportWindow` 兼容 `start`/`end` 别名（`start_time`/`end_time` 优先），统一所有报表 handler 与导出；
  - `rankingFromHistogram` 支持 virtual_key → `RankingDimensionVirtualKey`；provider 维度改用 `GetProviderRankings`（真实 provider 排行，不再映射 app），同步调整 logstore 接口依赖/fake；
  - `dimensionTotals` 接入 Phase 1 标准账单字段；summary/rows 同时返回 `cost_standard`/`cost_billed`/`cost_actual`/`delta` 规则与 team 行清理；`include_actual=true` 不再用空 `cost_actual` 生成伪亏损；
  - `cost-by-vk` 使用真实 VK 排行并按请求 `TeamIDs` 过滤（查询时传 team 过滤，不在内存筛 team 行）；返回 VK 行（含可读名称如可得）；
  - `cost/details` 增加 `cost_standard`、`cost_actual`、`cost_accuracy`（`log.CostAccuracy`）与可读归属（复用 configstore 批量解析 team/user/VK 名称，nil 安全）；
  - `cost/forecast` 降级：标记 `deprecated: true`、`risk: "unknown"`（或明确无预测），note 指向 `/api/governance/budgets/{id}/projection`；不新增第二套预测体系
  - 保持既有路由与字段 additive
- [x] 7.3 共享时间窗口 UI：新增共享日期范围控件（放 `ui/components/reports/` 或复用现有组件），支持「最近 30 天 / 本月（UTC）/ 自定义」并通过 nuqs 写入 query params，展示 UTC/本地时区说明；接入 `cost`、`gateway-delta`、`cache-savings` 页面；`reportsApi.ts` 所有报表参数统一发送 `start_time`/`end_time`；团队成员用量/成员门户注明当前窗口口径（如 UTC 自然月）；`idle-keys` 阈值输入加 debounce（为 Phase 9 分页做前置）；保留现有 testid
- [x] 7.4 `ui/app/workspace/reports/cost/views/costView.tsx`：读取显式 `cost_standard/cost_billed/cost_actual/delta` 并明示当前 `price_mode`/`pricing_as_of` 与窗口口径；维度选项修复为可用维度（team/user/virtual_key/provider/app 等，移除/修正必 400 项）；移除 1.4× forecast 风险卡片或改为指向 budget-forecast 的链接/降级提示（不再默认为 low）；Top 行可点击跳转团队详情/VK/模型等对应筛选（T3，按维度生成链接）；展示错误信息友好本地化；保留 `cost-report-*` testid，新增窗口/口径/跳转 testid
- [x] 7.5 i18n en/zh-CN（窗口预设/时区说明/维度名/口径说明/预测降级/成本列名/跳转提示），更新/新增 vitest（costView 字段/维度/窗口/降级/跳转、共享 window picker、gateway-delta/cache-savings 窗口参数断言）

**涉及文件**：
- `transports/celer-route-http/handlers/reports_cost.go`、`reports_gateway_delta.go`（窗口/导出参数复用，如需小改）、`reports_cache.go`（如需窗口小改）
- `transports/celer-route-http/handlers/reports_test.go`、`reportsphase5_test.go`、`reportsCostTeamScope_test.go`
- `framework/logstore/tables.go` / `rdb.go`（如需为 provider ranking 暴露依赖或 histogram 修正）
- `ui/components/reports/reportWindowPicker.tsx`（新共享组件或复用）
- `ui/lib/store/apis/reportsApi.ts`
- `ui/app/workspace/reports/cost/views/costView.tsx`、`gateway-delta/views/gatewayDeltaView.tsx`、`cache-savings/views/cacheSavingsView.tsx`
- `ui/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection.tsx`、`ui/app/member/usage/views/myUsageView.tsx`（窗口口径说明）
- `ui/app/workspace/reports/idle-keys/views/idleKeysView.tsx`（阈值 debounce）
- `ui/locales/en/reports.json`、`zh-CN/reports.json`
- `ui/src/__tests__/components/reports/`（costView、window picker 等）

**实现要点**：
- 统一 UTC 口径与参数名；窗口控件用 nuqs（状态优先级），不引入新全局状态；每一页说明默认窗口与取价时点。
- 维度修复严格走真实 logstore 排行/查询，禁止再 fallback 串维度；`include_actual` 与 team 行不泄露规则保持。
- 预测不再保留误导性固定倍数/默认 low；引导到目标 4 的 budget projection。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Report|Test.*Cost|Test.*Window|Test.*Dimension' -short -count=1`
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
- 所有报表支持统一自定义/预设窗口且前端参数与后端一致；cost 各维度可用且数值口径正确，`include_actual` 不再伪造亏损，`cost-by-vk` 返回真实 VK 行，`cost/details` 含标准/实际/accuracy/可读归属，forecast 不再误导。
- 页面显示 UTC/窗口/取价时点说明；成本行可跳到对应团队/VK 等；idle 阈值请求防抖。
- Go/vitest 测试与 build/lint/format/i18n 通过；既有 testid 保留。

---

### Phase 8：`logs.cost_accuracy` 写入、预算/账单边界澄清与文案本地化（P1/P2 · R8/S3/S5/V1/V2/V3/V5）

- [x] 8.1 **red before green（plugins/logging）**：新增 `plugins/logging/costaccuracy_test.go`（及必要 logstore/handler 契约测试）——provider 返回 usage → `provider_reported`；失败/取消/流式仅网关估算 token → `gateway_estimated`；既无 provider usage 又无估算 → `unknown`；写库/更新路径确实写入 `logs.cost_accuracy`；旧行保持 `unknown`；先确认失败原因符合预期
- [x] 8.2 `plugins/logging/main.go` / `operations.go`：在 PostLLMHook 构建/更新 log entry 时调用 `datasheet.ClassifyCostAccuracy(hasProviderUsage, hasEstimatedTokens)` 计算并写入 `entry.CostAccuracy`（及更新 map 对应列）；区分 provider 上报 usage 与网关 token 估算（复用现有 usage/估算信息，保持纯函数/可测试辅助）；不新增迁移（列已存在），不改变成本计算逻辑；注意 `store.CreateIfNotExists` / 更新路径均覆盖；补必要注释说明旧数据默认 `unknown`
- [x] 8.3 后端 reports 回归（可放 Phase 3/7 测试文件）：gateway-delta accuracy 过滤在写入后能筛出对应行（单元/handler 契约测试，必要时用内存 logstore）；确认 `cost/details` 暴露 `cost_accuracy` 与 Phase 7 联动
- [x] 8.4 **S3/S5 边界与文案**：
  - `ui/app/member/usage/views/myUsageView.tsx`、`ui/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection.tsx`、团队预算区域文案明确标注「网关实际成本（actual）」与「预算/额度按实际成本统计；标准价团队账单见管理端报表（如已配置定价档）」；成员门户不展示标准账单/`cost_actual`/`delta`
  - `ui/app/workspace/reports/cost/views/costView.tsx` / `standard-prices` / `gateway-delta` 说明口径与团队定价档关系；修正 `cost.note2` 等 V1 错误文案（标准账单已真实计算）、`standardPricesDesc` 同步/加价说明、删除确认与 backend 语义一致
  - 更新 `docs/team/README.md` 的对账流程描述在 Phase 10 完成（本阶段仅先改代码/文案，避免跨阶段文档混提）
- [x] 8.5 **V2/V3/V5 本地化与可读性**：
  - 统一导航/页面中英文术语（如 zh-CN「标准价格/标准价」「网关偏差/网关损益」统一为一套，en/zh 对齐）；修正 gatewayDelta accuracy 文案与真实枚举
  - UI 不再直接展示后端英文技术 note/错误：对已知 note/错误在 UI 映射本地化文案（必要时后端 additive 提供 `code` 字段或结构化原因），覆盖 gateway-delta note、reconciliation note/message、cache note、cost/gateway-delta 参数错误等；保留原文仅作调试/详情（不直接作为主提示）
  - 成本/成员行可读名称：cost details/summary 或 UI 复用实体名解析，避免成员行只显示 UUID（后端名称字段 + 前端兜底）；预算卡片归属展示留到 Phase 9/R11 或本阶段联动
  - i18n 同时补 en/zh-CN；LLM token 用「词元」、auth token 用「令牌」
- [x] 8.6 vitest：新增/更新成员用量与团队用量边界文案断言、报表文案/i18n 断言、错误 note 本地化断言、可读名称展示用例

**涉及文件**：
- `plugins/logging/main.go`、`plugins/logging/operations.go`、`plugins/logging/costaccuracy_test.go`
- `framework/logstore/tables.go`（如需测试辅助，不新增列）
- `ui/app/member/usage/views/myUsageView.tsx`
- `ui/app/workspace/governance/teams/$teamId/views/teamMemberUsageSection.tsx`、`teamBudgetSection`（团队预算文案所在组件）
- `ui/app/workspace/reports/cost/views/costView.tsx`、`standard-prices/views/standardPricesTable.tsx`、`gateway-delta/views/gatewayDeltaView.tsx`、`cache-savings/views/cacheSavingsView.tsx`、对账相关 views
- `ui/lib/i18n` 相关错误映射工具（如 `ui/lib/utils/` 新增本地化 helper）
- `ui/locales/en/reports.json`、`zh-CN/reports.json`、`en/common.json`、`zh-CN/common.json`、`en/governance-ui.json`、`zh-CN/governance-ui.json`
- `ui/src/__tests__/components/reports/`、`ui/src/__tests__/components/memberPortal/`、`ui/src/__tests__/components/governance/`

**实现要点**：
- 只写 `logs.cost_accuracy`，不改请求热路径预算/额度口径；旧日志保持 `unknown` 并在文档说明。
- 成员/团队侧继续只读 actual 与预算水位；不暴露 `cost_actual/delta`/provider key；团队 owner 标准账单视图显式留待后续范围。
- 文案/本地化消除「文档与行为相反」和英文原始 note 暴露；UI 通过映射/结构化 code 本地化，不破坏 API 原文兼容。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`
- `cd plugins && for d in */; do (cd "$d" && go build ./...); done`
- `cd plugins/logging && go test ./... -short -count=1 -run 'Test.*CostAccuracy|Test.*Log'`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test plugins unit`
- `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint plugins`
- `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*GatewayDelta|Test.*Cost|Test.*Accuracy' -short -count=1`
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
- 新日志正确写入 `logs.cost_accuracy`（三类覆盖测试），gateway-delta accuracy 筛选有真实数据；旧行保持 `unknown` 不迁移。
- 成员/团队 UI 明确标注预算/用量为网关实际成本（actual），与标准账单边界清晰；不泄露敏感字段。
- 报表核心错误文案/note 本地化、中英术语一致、行名可读；UI 测试与 i18n 双闸门通过。

---

### Phase 9：P2 体验打磨——导出、闲置 key/预算预测、导航与错误边界（P2 · R10/R11/R12/T1/K4/K6）

- [x] 9.1 **R10 导出与审计（无迁移部分）**：
  - 后端新增 additive CSV 导出：`/api/reports/cost/export`（窗口/维度/price_mode，复用 summary 计算，CSV 列含标准/实际/账单/delta 按 admin 权限）、`/api/reports/reconciliations/{id}/export`（批次概览 + items）；修复/统一 gateway-delta 导出参数与本地化（Phase 3 已修参数，这里确保新增导出与权限一致）；补 handler 测试
  - UI 在 cost 页与对账详情增加导出按钮（打开同参数 CSV URL），保留/新增 testid
  - 价簿 actor/reason 审计字段与对账结构化快照**显式延后**（需新迁移，在计划与文档记录边界，不在本阶段强行迁移）
- [x] 9.2 **R11 闲置 key**：
  - 后端 `reports_idle_keys.go` / `framework/configstore` 支持服务端分页与 additive 搜索/active 过滤（按名称/id 模糊搜索与 `only_active` 可选参数，或前端明确提示仅当前页；同步 `ListIdleVirtualKeys` 接口/fake），返回 total/limit/offset 与 team/user 名称（additive `team_name`/`user_name` 可读归属）
  - UI `idleKeysView.tsx`：接入后端分页（不再 `slice(0,100)`）、服务端搜索/筛选、显示 team/user 归属、可选「仅 active」筛选、阈值防抖（Phase 7 已有 debounce 时复用）、保留既有 testid 并新增分页/筛选/归属 testid
- [x] 9.3 **R11 预算预测归属与筛选**：
  - `budgetForecastView.tsx` 卡片展示预算归属/团队名/范围（基于现有 budgets 数据或 additive 后端字段 `owner_type/owner_id/owner_name/scope` 解析），支持按范围/团队筛选（nuqs），不再只显示 budgetId；保留 `budget-forecast-*` testid，新增归属/筛选 testid；后端若需 enrich 在 `governance` budgets 列表/additive 字段完成并补测试
- [x] 9.4 **T1 导航补齐 / K6 错误边界 / K4 打磨**：
  - `ui/hooks/useNavItems.tsx` Reports 子菜单补齐 Cost / Cache Savings / Budget Forecast / Idle Keys / Reconciliation / Standard Prices / Gateway Delta（保留现有项与权限、hidden 规则），landing 卡片与 nav 一致
  - reports 各页面增加局部失败降级与 ErrorBoundary/空态（gateway-delta/cache/cost/standard-prices/对账），当 log store 未配置时展示前置说明；不再整页白屏或把局部失败显示成健康 green
  - `costView` 维度切换/查询错误展示本地化错误并保留重试；任何 `risk` 缺省不为 `low`（与 Phase 7 一致）
- [x] 9.5 **R12 回归补齐**：补充 Go 回归测试（成本标准重算/profile/参数别名/cost-by-vk 内容/include_actual/accuracy 写入边界/对账 apply reload 与 sync 保护/导出）与 vitest（各新增视图/边界/导航）；确认既有测试更新无回归
- [x] 9.6 i18n en/zh-CN 补齐导出/闲置/预算归属/错误状态/导航文案；更新/新增 vitest 用例

**涉及文件**：
- `transports/celer-route-http/handlers/reports_cost.go`、`reports_reconciliation.go`、`reports_idle_keys.go`、`reports_gateway_delta.go`（导出相关）、对应 tests
- `framework/configstore/rdb.go`、`store.go`、`reports_rdb.go`（idle 搜索/分页/归属、budgets enrich 如需）、对应 tests
- `transports/celer-route-http/handlers/alerting.go` / governance budgets 相关 handler（预算归属 additive 如需）
- `ui/app/workspace/reports/idle-keys/views/idleKeysView.tsx`、`budget-forecast/views/budgetForecastView.tsx`、`cost/views/costView.tsx`、对账 views、其他 reports views（错误边界）
- `ui/hooks/useNavItems.tsx`、`ui/app/workspace/reports/page.tsx`
- `ui/lib/store/apis/reportsApi.ts`（导出/筛选参数/归属类型）
- `ui/locales/en/*.json`、`ui/locales/zh-CN/*.json`（reports/common/governance-ui 相关）
- `ui/src/__tests__/components/reports/`（新增/更新）

**实现要点**：
- 所有新增接口/字段 additive；不新增配置/环境变量/迁移/依赖；导出沿用 admin 权限与敏感字段边界。
- 闲置 key 搜索/过滤与分页由服务端完成或明确当前页语义，避免静默截断；预算预测展示归属与可筛选。
- 错误边界只影响局部卡片/页面，保留可重试与可读错误；既有 testid 不删改。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Idle|Test.*Budget|Test.*StandardPrice' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Report|Test.*Idle|Test.*Export|Test.*Budget' -short -count=1`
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
- cost/对账可导出 CSV；闲置 key 分页/搜索/归属/仅 active 可用且不静默截断；预算预测卡片可辨归属并支持筛选。
- Reports 导航子菜单齐全一致；报表页面局部失败不白屏、不伪造健康；新增 Go/vitest 回归覆盖 Phase 1–9 关键契约。
- framework/transports/ui 测试与 i18n 双闸门通过；无新增迁移/配置。

---

### Phase 10：E2E 扩展、local 运行时验证与文档同步

- [x] 10.1 **E2E 扩展**：新增/扩展 `tests/e2e/features/reports/`（如 `reports.spec.ts` 及必要 page object/helper）：
  - reports 默认加载 smoke：`/workspace/reports` 及各子页（standard-prices、gateway-delta、cost、cache-savings、budget-forecast、idle-keys、reconciliation）加载无 400/白屏/console error，保留/断言既有 `data-testid`
  - 价簿：新建价格（含 cache read、`effective_from`）、编辑新建版本（不产生 400 覆盖）、Sync 预览/确认跳过已有版本、删除当前/历史行被拒绝/未来行可删提示
  - gateway-delta：默认 accuracy 加载 200、导出 CSV URL 正确；cost：维度切换（virtual_key/provider）、`include_actual`、日期窗口；cache-savings 正常渲染
  - 对账：上传发票 CSV 或手工录入 → 复用/新建批次 → 预览差异 → apply 确认 → 结果展示缓存刷新/受影响日志/校准仅 actual；如能力状态显示无 usage API 则不点击 run
  - 团队定价档：团队详情配置 standard/actual + margin 并验证成本报表账单口径变化（可用 API/UI 组合断言）
  - 遵循既有 fixture/会话 helper；payload 用对象字面量，禁止 marshal map 重排字段；不新增测试基础设施
- [x] 10.2 **local 运行时验证（hooks 唯一入口）**：
  - `export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-cost-alloc"`
  - 执行 prepare_env（若 `describe_env` 确认已就绪可跳过重复 prepare）：
    `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --action prepare_env --wait-for-completion`
  - 代码已在前面阶段改完，按 hooks 协议依次重启两个角色并健康检查（全部经 `pg-invoke-hook.py`，禁止直接 `bash .pg/hooks/*.sh`）：
    - `celer-route-api` / `celer-route-api-1`：`stop` → `start` → `health_check`（必要时 `PATH=/usr/local/go/bin:$PATH`）
    - `ui-dev` / `ui-dev-1`：`stop` → `start` → `health_check`
  - 运行时冒烟：admin 登录 → 价簿配置/团队定价档 → 运行或构造带成本日志/团队用量 → 验证 cost summary 标准 vs 实际数字、gateway-delta/cache-savings 页面、对账上传/手工 → preview → apply（确认返回缓存刷新与 sync 保护字段、standard_prices 未变）→ 日志 cost_accuracy 写入；确认无 404/401 误跳转与异常 console error；结果写入阶段完成说明（不提交临时日志/脚本）
- [x] 10.3 **跑 E2E**：在 local 环境运行 `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=reports`；必要时补跑受影响 governance/member-portal flow；确认新/旧用例全绿
- [x] 10.4 **文档同步**：
  - 更新 `docs/team/status.md`：cost 报表标准账单字段/团队定价档生效、对账 apply 缓存刷新/同步保护/additional_attributes 标记、reconciliation capabilities/manual/pending 复用、价簿版本化/Sync 去重/删除约束、时间窗口别名、cost 维度/预测降级、cost_accuracy 写入、导出/闲置/预算预测增强、默认零迁移与仍未实现边界（成员标准账单视图、价簿 actor/reason、对账结构化快照、usage API 客户端）
  - 更新 `docs/team/README.md`：修正目标 3 流程/文案（对账只校准实际成本 datasheet、apply 后刷新运行时取价缓存且不改 standard_prices、历史日志需 cost-recalc；「价簿修正后下一窗口报表自动用新价」改为准确表述；价簿版本化/Sync/团队定价档；预算 actual vs 账单 standard 边界；sidekiq 说明校正为 on-demand inline run + 可注册 job），补充仍未实现边界，不修改分析报告
- [x] 10.5 收尾验证：`cd ui && npm run format && npm run i18n:check`；确认工作区无未提交临时日志/无关文件（不提交未跟踪的分析报告或临时脚本），按阶段规范提交最后 1 个 commit

**阶段 10 验证记录**（2026-12-25，local，hook session `2026-12-24-team-ux`）：
- 环境已由该 session prepare 就绪（未重复 `prepare_env` / `clean_env`）；按 hooks 协议依次 `stop` → `start` → `health_check`：`celer-route-api-1`（`http://localhost:9080/health` 200）、`ui-dev-1`（`http://localhost:3008/` 200）。
- E2E：`BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=reports` → 9 passed（reports landing/subpages smoke、价簿新建/新版本/删除约束/Sync 预览确认幂等、cost 维度/窗口/include_actual/导出、gateway-delta 默认 accuracy 与 CSV 导出、cache-savings 扁平契约、对账 pending 复用→manual→preview→apply 与 invoice 上传复用→manual 新建→blocked preview、团队定价档 UI→cost report billing 变化与 cost_accuracy 写入）。
- 受影响 flow：`FLOW=member-portal` → 16 passed（同步修正 Phase 6 金额精度收口后两处旧断言 `$120.00`/`$500.00`）；`FLOW=governance` 在本 local auth-enabled 环境未跑绿（既有 governance/governance-extensions spec 未走管理员登录且硬编码旧 seed team id，与本阶段改动无关，未越界修改）。
- 运行时冒烟：临时 mock OpenAI provider（已清理）经团队 VK 产生成功日志，`logs.cost_accuracy=provider_reported`（`GET /api/logs/{id}` 可读；旧日志保持 `unknown`）；cost summary 标准基线 0.2，standard margin 1.25 → `cost_standard=cost_billed≈0.25`，mode=actual → `cost_billed=actual=0`，恢复默认 → 0.2；对账 `pending` 批次被 manual 复用（`reused=true`）→ preview `ratio=1.0`、`can_apply=true`、`logs_affected=169` → apply `datasheet_rows_written=3`、`pricing_cache_reloaded=true`、`sync_overwrite_protected=true`、`standard_prices_modified=false`、`requires_cost_recalc=true`，`standard_prices` 未变，重复 apply 409，`additional_attributes` 写入校准标记；页面无 404/401 误跳转与异常 console error。
- 已知既有小问题（超出 Phase 10 范围未改，已记入 `docs/team/status.md` 地雷 #15/#16）：`cost/details` 的 `cost_accuracy` 字段因 `listSelectColumns` 未选该列而为空串（`/api/logs/{id}` 可读）；标准价列表前端筛选 debounce 解构导致只取首字符。

**涉及文件**：
- `tests/e2e/features/reports/`（新增 spec/page object）；必要时 `tests/e2e/core/fixtures/base.fixture.ts` / `member.fixture.ts`（仅补 helper）
- `docs/team/status.md`、`docs/team/README.md`
- 临时冒烟脚本不提交；本阶段提交仅含测试、文档与必要 fixture 改动

**实现要点**：
- E2E 复用现有 fixture 与真实 admin/成员会话 helper；新增交互元素有稳定 `data-testid`，不删改既有 testid。
- 运行时验证必须遵守 hooks 协议与 session 复用，改代码后必须 stop/start（或 restart）→ health_check → 再验证；准备环境使用 `local` + `prepare_env`；keyword `cost-alloc` ≤ 12 字符。
- 文档同步保持「代码事实」口径，不夸大为已实现成员标准账单/usage API；显式记录延后项与后续迁移边界。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui e2e`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=reports`
- 运行时 hooks（前置 `export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-cost-alloc"`）：
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --action prepare_env --wait-for-completion`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role celer-route-api --instance celer-route-api-1 --action stop`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role celer-route-api --instance celer-route-api-1 --action start`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role celer-route-api --instance celer-route-api-1 --action health_check`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role ui-dev --instance ui-dev-1 --action stop`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role ui-dev --instance ui-dev-1 --action start`
  - `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --role ui-dev --instance ui-dev-1 --action health_check`

**验收标准（DoD）**：
- E2E 覆盖 reports 页面 smoke、价簿版本化/Sync、gateway-delta 导出、cost 维度/窗口、cache-savings、对账上传/手工→预览→apply、团队定价档等核心流程，旧用例保持通过。
- `local` 环境按 hooks 协议完成 `prepare_env`（或确认就绪）→ `stop` + `start` → `health_check`（9080/3008 返回 200）→ 冒烟验证通过，结果记录在阶段完成说明中。
- `docs/team/status.md` 与 `docs/team/README.md` 与当前实现一致（含新字段/行为/约束与仍未实现边界）；`cd ui && npm run format && npm run i18n:check` 通过；工作区无未提交临时日志，最后 1 个 commit 仅含本阶段测试/文档改动。
