# 团队共享 LLM 套餐 — 现状速查

> 本文件只记录**当前代码的实际情况**，不描述未来设计。改动相关代码后请顺手校正。
> 业务目标与端到端流程见 [`./README.md`](./README.md)。
>
> 用途：给后续实现者一份“哪里已经有什么、哪里还是空的”对照表。

## 1. 数据表一览

### 治理核心

| 表（`framework/configstore/tables/`） | 归属纬度 | 关键字段 | 写路径现状 |
| --- | --- | --- | --- |
| `governance_teams`（`team.go`） | 团队 | `customer_id`、`rate_limit_id`、`source_id`、`calendar_aligned`、`budgets` 关系 | 已实现：`/api/governance/teams` CRUD |
| `users`（`user.go`） | 全局成员账号 | `email` 唯一、`password_hash`（bcrypt，邀请接受前为 nil）、`status`=pending/active/disabled、`role`=admin/member | 已实现：邀请接受时创建（已有 active 账号须匹配 member 会话或校验当前密码，绝不覆盖密码/撤销会话）；`/api/governance/users` 管理（编辑资料/角色、重新启用、停用、重置密码令牌→独立 password_reset 用途且不依赖团队成员关系、删除级联）；成员自助 `PUT /api/member/me`、改密码、退出所有设备；新设置密码统一策略（12 位+大小写+数字+特殊字符，bcrypt）；重置接受/停用撤销 member 会话、disabled 用户拒绝重置令牌（409）且不静默激活 |
| `admin_users`（`adminuser.go`） | 管理端管理员账号（P5a） | `username` 唯一（规范化小写，可邮箱/用户名）、`password_hash`（bcrypt）、`role`=platform-admin/operator/finance/auditor、`status`=active/disabled、`totp_secret_encrypted`（存加密敏感列，启用 encryption key 时 BeforeSave/AfterFind 加解密并纳入 `sensitiveTables` 迁移）、`totp_enabled`、`totp_backup_codes_hash`（JSON 哈希数组，一次性）、`last_login_at`、`created_at`/`updated_at` | 已实现（P5a）：迁移 `add_admin_users_table`（幂等 + 可回滚）；平台管理员 `/api/admin-users` CRUD（创建密码策略、重复 409、重置密码（生成或设置）撤销该管理员会话、删除/禁用；事务内守卫最后一名 active platform-admin 409）；`admin_users` 登录写入 `sessions(kind=admin,user_id=admin_user.id)`；legacy AuthConfig 登录继续可用且视作 platform-admin |
| `team_members`（`teammember.go`） | 用户 × 团队 | `(team_id,user_id)` 唯一；`role_in_team`=owner/admin/member；`status`=invited/active/removed | 已实现：邀请接受 `AcceptInvitationTx`（可授予 owner/admin/member）、`join_team` 审批（新建 active member；对 `removed` 行同事务恢复为 active member，`invited` 返回 409）、角色修改（owner/admin/member）、移除（软删）、成员自助退出团队 `DELETE /api/member/teams/{team_id}`（软删 + 停用团队作用域 VK）；成员门户提供退出团队按钮与确认弹窗；**团队 owner/admin 工作台** `/api/member/teams/{team_id}/*` 启用 `role_in_team` 授权（非成员/跨团队 404 折叠、普通成员 403、admin 不可触碰 owner/不可授予 owner/仅可移除 member）；约束：最后一名 active owner 不可降级、移除或自助退出（409） |
| `invitations`（`invitation.go`） | 团队邀请 / 独立密码重置令牌（共用表） | `team_id`（password_reset 行为空串，不依赖团队成员关系）、`email`、`token` 唯一、`purpose`=team_invite/password_reset（迁移 `add_invitation_purpose_column`，默认 team_invite）、`role_in_team`（password_reset 行为空串，不写 member 语义）、`status`、`expires_at`(7d)、`created_by_user_id` | 已实现：团队邀请（`/api/governance/teams/{id}/invitations`、团队工作台）创建/列表/吊销/重发（同一团队+邮箱旧 pending 自动失效；重发轮换 token + 续期；有效状态计算 + `status=pending` 排除已过期、`status=expired` 包含过期 pending）+ 公开查询/接受/拒绝 `/api/invitations/{token}*`（仅 team_invite 用途；过期不落库但展示 expired，公开 GET 仍自动落库 expired；未知/用途不符折叠 404/410）；独立密码重置 `POST /api/governance/users/{id}/reset-password-token` → 链接 `/reset-password/{token}`，公开 `GET/POST /api/password-resets/{token}[/accept|/decline]`（仅 password_reset 用途；孤儿用户可用；不改 team_members/role；撤销 member 会话；disabled 409）；公开端点内存限流 429 + Retry-After（单节点边界） |
| `key_requests`（`keyrequest.go`） | 用户 × 团队请求 | `kind`=join_team/extend_quota/add_vk、`status`=pending/approved/rejected/cancelled、`virtual_key_id`、`approved_by_user_id`、`budget_limit`、`reset_duration`（可空，迁移 `add_key_request_reset_duration_column`）、`decision_note` | 已实现：提交/我的/全量/approve/reject + 成员撤回 `POST /api/member/key-requests/{id}/cancel`；提交校验团队存在（未知 404）且同一用户+团队仅允许一个 pending join_team（409）；接受团队邀请同事务自动取消该用户该团队 pending join_team；`GET /api/governance/key-requests`（及成员 `GET /api/member/key-requests`）支持 `kind` 服务端过滤，`keyRequestView` additive 返回 `reset_duration` / `team_name` / `virtual_key_name` |
| `governance_virtual_keys`（`virtualkey.go`） | VK（归属：team / customer / user，三者互斥；另可带 `scope_team_id` 继承团队治理） | `team_id`、`customer_id`、`user_id`、`scope_team_id`、`is_active`、`expires_at`、`last_used_at`、`budgets`、`provider_configs` | 已实现：管理面 CRUD（含 `user_id` / `scope_team_id`）＋成员自助 `POST /api/member/virtual-keys`、轮换 `POST /api/member/virtual-keys/{id}/rotate`、停用 `POST /api/member/virtual-keys/{id}/disable` |
| `sessions`（`sessions.go`） | admin / member 登录会话 | `token`、`kind`=admin/member、`user_id`（成员会话归属或 admin_users 管理员会话归属，可空，迁移 `add_session_user_id_column`；legacy admin 会话 `user_id=NULL`）、`expires_at` | 已实现：admin 登录（legacy 或 admin_users）+ member 登录；成员登录写入 `user_id`，改密码、退出所有设备、管理员重置密码令牌接受与停用用户均按 `kind=member AND user_id=?` 撤销（重新启用不复用旧会话；admin 会话不受影响）；admin_users 禁用/删除/重置密码/改密按 `kind=admin AND user_id=?` 撤销；P5a 会话管理 `GET /api/sessions`（列表仅掩码 token，platform-admin 全量、其他角色仅自己 admin 会话）、`DELETE /api/sessions/{id}` / `POST /api/sessions/{id}/revoke`、`POST /api/sessions/revoke-others`；中间件每请求查库并校验 admin_users status/role，撤销/禁用即时失效；cookie `Secure` 统一按 `X-Forwarded-Proto: https || ctx.IsTLS()` |
| `governance_budgets`（`budget.go`） | 可挂在 VK / Team / Customer / User 作用域模型配置 / ProviderConfig / ModelConfig 上 | `max_limit`、`current_usage`、`reset_duration`、`last_reset`、override 字段 | 已实现：CRUD、检查、用后回写 |
| `governance_model_configs`（`modelconfig.go`） | 全局 / VK / 用户 / 团队作用域 | `scope`、`scope_id`、`model_name`、`provider`、`budgets`、`rate_limit_id` | 已实现：scoped 预算/限流检查；成员额度落在 `scope=user` + wildcard `model_name` 上 |
| `team_model_policies`（`teammodelpolicy.go`） | 团队 × provider 模型策略 | `allowed_models`、`blacklisted_models`（黑名单优先；空白名单=全禁） | 已实现：管理面 CRUD + 请求门禁 + `/v1/models` 收窄；团队 owner/admin 工作台可读写本团队策略 |
| `team_member_quotas`（`teammemberquota.go`） | 团队 × 成员（`(team_id,user_id)` 唯一） | `max_limit`、`reset_duration`、自管 `current_usage`、`last_reset`、`created_by_user_id` | 已实现（P2a / D5）：团队 owner/admin 工作台 `/api/member/teams/{team_id}/quotas` GET/PUT/DELETE；仅对本团队 active 成员生效；治理热路径在 Team 预算后新增 Step 3.5 检查（仅 `request.Model != ""`），用量由 `UsageTracker` 计入并周期 reset/dump；写审计 `team_member_quota.upsert/delete` |
| `audit_logs`（`auditlog.go`） | 全局 / 团队安全审计（只追加） | `actor_type`/`actor_id`/`actor_email`/`action`/`target_type`/`target_id`/`team_id`/`summary`/`before_json`/`after_json`/`request_id`/`ip`/`created_at`；5 个查询索引 | 已实现（P1 + P5b）：迁移 `add_audit_logs_table`（幂等 + 可回滚）、白名单 diff/best-effort 写入 helper、admin `GET /api/audit-logs` + `GET /api/audit-logs/{id}` + `GET /api/audit-logs/export.csv`（沿用过滤参数、白名单列、公式注入防护、最多 10,000 行）、`/workspace/audit` UI（含导出按钮）；**团队只读** `GET /api/member/teams/{team_id}/audit-logs[/{id}]`（owner/admin；member 403；非成员/跨团队 404；强制 `team_id=path`）；团队工作台「审计」Tab；可选 config.json `audit.retention_days`（默认 0）与 `notifications.retention_days`（默认 0）驱动 sidekiq `audit_retention_cleanup` 分批删除；覆盖团队工作台写操作、provider rotate、用户与 VK 安全写、成员账号改密/退出全部设备、成员退出团队、邀请接受/拒绝、价簿/定价档/对账/告警/通知通道测试/预算相关写路径；不含密钥/令牌/密码/payload |
| `notifications`（`notification.go`） | 站内通知（成员 `audience=user` 按 `user_id`；管理员 `audience=admin`，`user_id` 为空） | `audience`/`user_id`/`team_id`/`kind`/`title`/`body`/`link`/`target_id`（去重句柄）/`read_at`/`created_at`；4 个查询索引 `(user_id, read_at, created_at)`、`(team_id, created_at)`、`(kind, created_at)`、`(audience, read_at, created_at)` | 已实现（P2b）：迁移 `add_notifications_table`（幂等 + 可回滚）；成员与管理员端点严格按 audience 隔离、仅可改本人/本 audience 已读（越权/不存在统一 404）；事件源接线覆盖 `key_requests` 提交/审批/拒绝/撤回、邀请接受/拒绝、团队成员角色变更/移除/退出、团队内成员额度 upsert/delete、`extend_quota` 落额、告警触发/测试事件；写入 best-effort（失败只告警不回滚业务），link 仅允许固定站内路径，标题/正文固定模板 + 防御性脱敏；**本表自身不做外部投递（告警事件可选 SMTP/Slack 见 `external_notification_deliveries`）与留存清理 job** |
| `external_notification_deliveries`（`external_notification_delivery.go`） | 外部通知投递队列/历史（SMTP/Slack） | `channel`、`event_type`、`event_id`、`team_id`、`recipient`、`subject`/`body`/`link`（安全模板）、`status`(queued/sent/failed/disabled)、`attempts`、`last_error`（脱敏）、`next_retry_at`、`sent_at`、`created_at`/`updated_at`；4 个查询索引 | 已实现（P4b2）：迁移 `add_external_notification_deliveries_table`（幂等 + 可回滚，注册到 `configstoreMigrationSteps`）；告警 firing 扇出写 queued 行（禁用通道零副作用），sidekiq `external_notification_delivery` 任务异步投递（有界重试/指数退避/超时，通道中途禁用转 disabled 不联网）；不存 token/密码/完整 webhook URL/payload |
| `config_keys`（`key.go`） | provider 密钥 | `provider`、`key_id`、`models`、`weight`、`budgets`、`config_hash` | 已实现；凭证轮换 `POST /api/providers/{provider}/keys/{key_id}/rotate`（原地替换 Value、保留 KeyID/Name，additive 返回 `refresh_status`/`warnings`；结构化 actor 日志，无审计表） |

### 分账 / 告警

| 表 | 作用 | 写路径现状 |
| --- | --- | --- |
| `standard_prices`（`standard_price.go`） | 版本化标准价簿，`(provider, model, effective_from)`，`model="*"` 为 provider 默认行，USD；`effective_from ≤ end` 取价（无精确行回退 wildcard） | 已实现：`/api/reports/standard-prices` list / 新建版本（PUT）/ 仅删未来行（DELETE）/ sync（`multiplier` + `dry_run` 预览，按 `(provider, model)` 去重、跳过已存在生效版本并返回 `created/skipped/proposed`）/ preview（日志聚合估算影响）；复用旧 id 或重复版本返回 409；USD-only，`fx_rate` 写路径 no-op；P5b 起新建/删除/sync 请求支持可选 `reason` 并写入 `audit_logs` summary/after 白名单（**不改表、不新增列**；actor 取审计 admin actor） |
| `team_pricing_profiles`（`team_pricing_profile.go`） | 团队定价档：`mode`=standard/actual，`margin_multiplier ≥ 1` | 已实现：`/api/reports/team-pricing-profiles` CRUD + 团队详情配置 UI；cost 报表按 profile 生效（standard×margin / actual 取 actual；无 profile 默认 standard×1.0） |
| `billing_reconciliations`（`billing_reconciliation.go`） | 对账批次：供应商 usage API / 发票 / 手工，对比 Σactual 与供应商账单 | 已实现：list/capabilities/upload CSV/manual/run/detail/export/preview/apply；capabilities 运行时推导（默认未配置 `reconciliation.usage_api` → `usage_api_available=false`，推荐 invoice/manual；配置后 additive 返回 `configured_usage_api_providers`/`usage_api_clients`/`schedule` 安全元数据，不含凭据）；发票/手工按 `(provider, period)` 复用同期 usage_api pending/error/unsupported 批次（保留 batch id 与网关侧，响应 `reused`）；apply 事务写 datasheet + `governance_model_pricing.additional_attributes` 校准标记（`cost_reconciliation_ratio/batch_id/at`）、刷新 `ModelCatalog.ReloadPricing`、不改 `standard_prices`，防重复 apply（409）与 24h sync 覆盖；历史日志需 cost-recalc；apply 快照仍存 `notes` 文本（结构化表留后续迁移）；run on-demand inline：配置可用时真实调用 provider usage API（openai/anthropic/deepseek，USD-only），失败写 status=error 可复用批次（脱敏错误摘要），已有 matched/applied 幂等跳过、pending/error/unsupported 复用；run/apply 支持可选 `reason` 并在 `reconciliation.run`/`reconciliation.apply` 审计中记录 actor/reason/provider/批次 id/period/source/ratio/count（不含凭据与发票明细）；定时 `reconciliation_schedule` sidekiq job 仅在 `reconciliation.schedule.enabled=true` 且至少一个可用 provider 时注册/运行（默认关闭，无 ticker、无启动同步网络调用），默认处理上一个完整 UTC 自然月，按 provider+period 幂等并写 system actor `reconciliation.schedule_run` 审计 |
| `alert_rules` / `alert_events`（`alertrule.go` / `alert_event.go`） | 告警规则与触发事件 | 已实现：`/api/alert-rules` CRUD/测试发送、`/api/alert-events` 列表/详情（支持 rule/scope/event/delivery status/`state=firing\|resolved`/`severity`/`acknowledged`/时间窗口过滤）与管理员 `POST /api/alert-events/{id}/ack`、`POST /api/alert-events/{id}/silence`；规则新增 additive `severity`（`info/warning/critical`，默认 `warning`，存储层与 HTTP 校验 400）与 `created_by_user_id`（admin 创建时记录 actor）；事件新增 additive `severity` 快照（旧行默认 `warning`）、`acknowledged_at/acknowledged_by_user_id/acknowledged_by_type(admin/member)`、`silenced_until`；迁移 `add_alert_event_operational_columns`（幂等 + 可回滚）；metric 扩展为 `budget_usage_percent` / `budget_usage_amount` / `spend_rate` / `error_rate` / `rate_limit_rate`（5 分钟窗口 429/完成请求百分比，复用 `GetStats` + `CountErrorStatusCode`）/ `latency_p95_ms`（5 分钟窗口原始延迟 p95 ms，`GetLatencyPercentile` 避开 dashboard bucket 只存平均值的限制），`cache_miss_rate` 仍 422；comparison 仅 `gte`/`lte`，status 仅 `enabled`/`disabled`，通道仅现有 webhook endpoint（`webhook_id`）；新增 webhook 事件枚举 `alert.rate_limit_rate` / `alert.latency_p95`；软阈值走 `AlertEvaluator`（百分比/金额在请求热路径内联评估，其余由 `alert_metric` sidekiq 任务从 `budget_snapshots`/logstore 计算），冷却命中零写入；指标回落时写 `resolved_at` 恢复事件；**静默语义**：事件级静默有效期内，同一 `(rule_id, scope_type, scope_id)` 的新触发仍按既有冷却逻辑写入事件（`delivery_status=skipped` 且继承 `silenced_until`，冷却仍前进），但跳过站内通知与 webhook 投递；不改变告警判定/恢复语义；ack 仅标记运营跟进且幂等保留首次 actor/时间；**硬阈值 402 走独立系统级 `budget.exceeded` 事件**：只投递给订阅该事件的已启用 webhook endpoint，按 `(scope_type, scope_id, budget_id)` 60 分钟冷却去重，不写 `alert_events`；**`AlertNotificationJob` 死路径已删除且不再注册**；规则删除后事件仍可读（orphan `rule_deleted`），事件可读取规则名/归属与真实投递结果（从 `webhook_deliveries` join）；测试发送真实返回每通道 delivered/failed/disabled/not_subscribed/endpoint_not_found；admin 告警页面展示 severity/ack/静默状态与操作；事件触发/恢复（system actor）与 ack/静默写 `audit_logs`；团队作用域触发向 admin 与团队 active owner/admin 写站内通知（静默期间不写） |
| `budget_snapshots`（`budgetsnapshot.go`） | 每小时预算采样（可手动触发），用于耗尽时间预测与 spend_rate 评估 | 已实现：`budgetsnapshotjob`（每小时 ticker + `POST /api/alert-rules/snapshot-budgets` 立即采样并返回真实 `job_id`）+ `/api/governance/budgets/{id}/projection`；投影取当前预算窗口内最新 N 条快照（UTC 归一化边界，SQLite/非 UTC 主机一致），风险阈值统一为 high ≥90% 或 ≤24h、medium ≥75% 或 ≤72h；`rate <= 0` 仍按当前用量百分比判风险；响应带 `reason_code`/`risk_thresholds` 供本地化；预算预测页与规则详情复用同一端点并互链 |

> 注意：任务描述里写的 `model_configs` 实际表名是 `governance_model_configs`。

## 2. 治理检查链（每个请求）

`plugins/governance/main.go` → `EvaluateGovernanceRequest`：

| 步骤 | 内容 |
| --- | --- |
| 解析 | 解析 VK；若 VK 有 `user_id`，写入 `EvaluationRequest.UserID`，并把 `BifrostContextKeyGovernanceUserID` 发布到上下文（供日志/遥测归因） |
| Step 1 | VK 身份（存在/active/过期/provider/model 过滤）＋ VK 级预算/限流层级 |
| Step 2 | Customer 预算（VK 直属 customer，或经 `EffectiveTeamID` 解析到团队所属 customer） |
| Step 3 | Team 预算（`EffectiveTeamID`：owned `team_id` 优先，其次 `scope_team_id`） |
| Step 3.5 | 团队内成员额度（`team_member_quotas`，按 `(EffectiveTeamID, UserID)`；仅 `request.Model != ""`；无配额行=跳过；与个人总额/团队预算 AND） |
| Step 4 | User 预算 / 限流 / user-scoped model config |

设计约束：**VK 身份检查先于层级状态**——否则一张已吊销的 key 若挂在超预算团队上会返回 429 而不是 403，会向攻击者泄露拓扑。

Step 1 内部用 `store.collectBudgetsFromHierarchy` 一次性把
**ProviderConfig → VK → Team → Customer** 整条预算链拿出来做检查（见下一节）。
`skipVKBudgetLimit` **只**响应只读元数据请求的 `skipBudgetsAndRateLimits` 标志；
用户归属不再是跳过 VK 层级的理由（回归护栏：`budgetUserAttribution_test.go`，`budgetguard` tag）。

## 3. 预算扣费/检查的收集顺序

`plugins/governance/store.go` `collectBudgetsFromHierarchy(vk, provider)`：

`ProviderConfig（仅当前 provider）→ VK 自身 budgets → Team budgets（经 effective team）→ Customer budgets（VK 直属或经 team）`

结果按 entity 分组成 `EntityWiseBudgets`（key 为 `provider名` / `"VK"` / `"Team"` / `"Customer"`），
交给 `CheckBudget` 逐条比较 `current_usage >= EffectiveMaxLimit()`。
PostLLMHook 之后的使用量回写用的是同一套顺序（`ProviderConfig → VK → Team → Customer`）。

## 4. 已实现 / 未实现

| 能力 | 状态 |
| --- | --- |
| Team / Customer / User / VK / ProviderConfig / ModelConfig 预算与限流的结构、CRUD、检查 | ✅ 已实现 |
| 团队 CRUD、成员列表与增删改（改角色 / 移除）、邀请（创建/重发/吊销/拒绝/完整链接复制）、成员登录（`/api/member/*`） | ✅ 已实现 |
| 成员门户路由与入口 | ✅ 已实现：成员登录 `/member`（已登录重定向 `/member/home`）；成员门户 `/member/home`、`/member/keys`、`/member/usage`、`/member/logs`、`/member/models`、`/member/setup-guide`、`/member/requests`、`/member/settings`；**团队 owner/admin 工作台 `/member/teams/$teamId`**（首页团队列表 owner/admin 可见「管理团队」入口，含「日志」「账单」Tab）；邀请/重置密码接受页 `/invite/$token`；管理员审批队列 `/workspace/governance/key-requests`；管理员审计中心 `/workspace/audit`；旧成员门户路径已移除（不做旧路径重定向） |
| `join_team` 审批自动建/恢复 membership | ✅ 已实现：新建时固定创建 active `member`；`removed` 成员批准后在同一事务恢复为 active `member` 并更新 `joined_at`（不自动重新启用旧团队作用域 VK）；`invited` 返回 409 引导走邀请接受；不提供 owner/admin 分配路径 |
| 团队 owner 角色（分配 / 约束 / 展示 / 团队作用域自治） | ✅ 已实现：邀请与成员角色更新可授予 owner，最后一名 active owner 不可降级/移除（409），成员自助退出团队复用同一 `CountActiveTeamOwners` 守卫（409），管理端与成员端角色本地化展示；**P1 团队 owner/admin 工作台**：`/api/member/teams/{team_id}/{overview,members,invitations,key-requests,model-policies}`，成员角色/移除、邀请创建/列表/重发/吊销、`join_team`/`add_vk` 审批拒绝、模型策略 CRUD 复用共享状态机；`extend_quota` 仍仅平台管理员（工作台 403）；团队预算/定价档/共享模板 VK 仅只读安全摘要 |
| 成员请求（`key_requests`）提交与审批 | ✅ 已实现：成员 `/member/requests` 支持 join_team / extend_quota / add_vk 提交与撤回 pending；管理员在 `/workspace/governance/key-requests` 审批（支持 `status`/`kind`/`team_id` 服务端过滤与分页，nuqs 团队预筛）；`extend_quota` 表单展示当前额度/新总额（**覆盖为新总额**，跨团队生效）并提交 `reset_duration`，审批弹窗按申请预填预算+窗口，直接批准会落用户作用域预算并热加载；请求带预算但选择不发放时弹窗显式警告、响应 `member_quota_applied:false` 且 UI 提示未生效；`add_vk` 审批用 `VirtualKeySelector` + 预填建 VK 深链（`create=1&owner=user&user_id&team_id&scope_team_id`），仍不自动建 VK，审批后回填并展示 `virtual_key_id`/`virtual_key_name` |
| 成员自助账户 | ✅ 已实现：改显示名 `PUT /api/member/me`、改密码 `POST /api/member/me/password`（旧会话失效需重新登录）、退出所有设备 `POST /api/member/me/logout-all`；`/member/settings` 提供表单 |
| 成员团队自助 | ✅ 已实现：`GET /api/member/teams` 仅返回可申请团队（排除 active/invited，保留 removed 供重新申请）；成员门户 `/member/home` 提供「退出团队」按钮 + 确认弹窗，调用 `DELETE /api/member/teams/{team_id}` 软删 membership 并停用本人该团队作用域 VK（即时失效）；最后一名 active owner 返回 409；`removed` 成员可重新提交 `join_team` 申请 |
| 成员自助虚拟密钥管理 | ✅ 已实现：`/member/keys` 自助创建（继承团队共享配置；创建前按 setup-guide `team_access.shared_config_ready` 预检，legacy/无显式 provider keys 团队返回 409）、轮换密钥值（仅返回一次新值、旧值立即失效）、停用；列表显示可读团队名；只读 `inactive_virtual_keys` 分区展示已停用/已过期 key（状态/原因说明，不可在成员端重新启用，不返回密钥值或 provider key 元数据）；密钥行提供「测试密钥」Sheet（见自测条目） |
| 成员/团队日志元数据投影（本轮 P3 / 计划 D6） | ✅ 已实现：`GET /api/member/logs`、`GET /api/member/logs/{log_id}`（仅 `user_id = session user`，SQL 级范围过滤，历史空 user_id 不返回）；`GET /api/member/teams/{team_id}/logs`、`/{log_id}`（P1 团队授权：owner/admin 可读、普通成员 403、非成员/跨团队 404；按 `SearchFilters.TeamIDs` 复用成本团队过滤语义）；安全白名单 DTO（`id/request_id/timestamp/created_at/provider/model/provider_display_name/alias/object/status/stop_reason/latency_ms/prompt/completion/total_tokens/cost(cost_basis=actual, USD)/cost_accuracy/stream/virtual_key_id+name/team_id+name/user_id+display_name/content_hidden/payload_stripped/error`）；错误摘要仅保留 status_code + 固定 category + 通用 message，**绝不返回 payload/raw body/selected_key/attempt_trail/metadata/tools 等**；查询仅允许 status/error/model/provider/request_id/virtual_key_id/start_time/end_time/pagination；`SearchFilters` additive `LogIDs` + `MemberProjection`（仅查询侧，不改表）。详情已在同一 SQL 中带 scope + log id 过滤，不存在/越权统一 404。前端 `/member/logs` 列表+过滤+详情 Sheet；团队工作台「日志」Tab 复用组件并带 7 天健康概览卡片 |
| 团队健康概览（本轮 P3） | ✅ 已实现：`GET /api/member/teams/{team_id}/overview` additive `health`（owner/admin）：7 天窗口请求量、success/error rate、平均延迟、token、actual cost 与按天趋势，全部通过 `SearchFilters.TeamIDs=[team_id]` 的既有 logstore stats/histogram 聚合；logStore 缺失/查询失败时降级 `available:false`，不阻塞请求热路径、不新增表/迁移 |
| 团队只读账单与周期对账单（本轮 P4a / 计划 P3 团队只读部分） | ✅ 已实现：`GET /api/member/teams/{team_id}/billing/{summary,trend,details,by-member,by-vk,by-provider,by-model,forecast,statement,statement.csv}`，全部走既有 D1/D2 owner/admin 授权（普通成员 403，非成员/跨团队/未知团队 404 折叠）；复用 `ReportsCostHandler` 的 `costPricer`/标准价簿/团队定价档与 `newCostNameResolver`，所有查询在 `SearchFilters.TeamIDs=[access.teamID]` 层强制过滤、query/body `team_id` 不读取；`summary` 返回 `cost_standard/cost_billed/cost_actual/delta/requests/tokens/prompt_tokens/completion_tokens` + `price_mode`/`pricing_profile`/`pricing_as_of`/`unpriced_requests`/`standard_price_fallback`/`billing_basis`（无标准价回退 actual 并保留团队定价档语义）；`details` 分页白名单投影含成员/虚拟密钥/供应商/模型可读归属，绝不返回 payload/provider key 元数据；`forecast` 复用 `budget_snapshots` 投影规则展示团队预算 + 成员额度水位，无数据/无快照/加载失败显式 `available`/`reason_code`/`degraded` 降级；`statement` 按 UTC 自然月（`month=YYYY-MM`，默认上月，end 为 `23:59:59Z`）返回口径/币种、汇总、按成员/供应商/模型拆分、定价档只读快照、预算水位、`generated_at`；`statement.csv` 支持月或 `start_time/end_time`，固定列顺序、`text/csv; charset=utf-8` + attachment 文件名，对 `= + - @`/tab/CR 开头单元格加 `'` 前缀防公式注入，不含凭证/payload；前端团队工作台新增「账单」Tab（共享 UTC 窗口控件、四卡片、recharts 趋势、拆分表、明细分页、周期月份 + CSV 下载、预算/额度水位、显式口径说明、中英文 locale 与 data-testid）；不新增表/迁移/配置/后台任务 |
| 成员模型目录与接入指引 v2（本轮 P3） | ✅ 已实现：`GET /api/member/models`（成员会话）按 active 团队的 shared config + `team_model_policies`（复用 `deriveMemberProviderConfigs` / `TeamPolicyAllowsModel` / blacklist）求出有效模型，跨团队去重并列出可用团队与 `shared_config_ready`；补充 modelcatalog `GetModelInfo` 的 context/max tokens/能力（tools/vision/tool_choice/modality/supported_parameters）与目录价（USD per token, `basis=catalog_per_token`；无则省略不编造）；不返回 provider key 元数据；通配符 provider 按 modelcatalog `GetModelsForProvider` 枚举以对齐 `/v1/models` 可用性；`GET /api/member/setup-guide` additive 返回 `models/teams/model_naming/error_codes/client_configs/pricing_note/models_note`（保留既有 base_url/available_keys/example_request/docs/team_access）；前端 `/member/models` 与 setup-guide 展示模型目录/价格/能力、错误码速查与可复制客户端片段（Python/TS/curl/Claude Code/Cursor，仅占位符不含真实 key） |
| 成员密钥自测（本轮 P3 / 计划 D7） | ✅ 已实现：复用 `framework/temptoken` + `temp_tokens` 表，新增 scope `member_self_test`（只允许 `POST /api/member/self-test/{id}`，`MaxTTL=5m`，mint TTL=60s，resource_id=vk_id）；签发 `POST /api/member/virtual-keys/{vk_id}/self-test-token`（成员会话，校验本人 active/未过期 VK；不存在/他人 404，停用/过期 409）；执行仅接受 `X-Bifrost-Temp-Token`（专用中间件校验 scope + path id + Validate 路由替换，不依赖 admin 会话或 MCP temp-token 开关），服务端从 configstore 读取 VK 值到内存发起固定最小 chat 请求（prompt 固定 "ping"、max_completion_tokens=8、`DisableContentLogging=true`），仍走完整网关/治理链（预算/额度/模型策略/限流生效），返回安全结果摘要（ok/status/status_code/model/provider/latency_ms/request_id/安全 error）；一次性（执行后删除 resource 绑定 token），VK rotate/disable/成员退出团队/被移除时联动撤销；签发/使用/失败写持久化审计（`virtual_key.self_test_token_issue`/`virtual_key.self_test`/`virtual_key.self_test_fail`）与进程日志，不含 token/VK 明文；前端密钥行「测试密钥」Sheet 不显示/不存储 token |
| 成员日志/模型/自测未实现边界 | ❌ 不做 playground 模型对比与自由 prompt 自测（固定最小请求）；不做多币种/FX、退款/信用额度（对账 apply 仍仅平台管理员；团队只读账单与周期对账单已在 P4a 落地，外部 usage API 客户端与默认关闭定时对账已在 P4c 落地，见上/地雷 #35）；不改 `framework/logstore` 表结构/索引（仅查询侧字段，无新迁移）；团队日志归属沿用日志 `team_id`/多值 `team_ids` 过滤（与团队成本报表一致），不能区分 scope_team 与日志原始归因之外的更细粒度；健康概览仅 7 天固定窗口、无自定义窗口/告警；自测不返回 token 明文到日志/审计/通知，但 `temp_tokens` 自身沿用既有加密策略（启用 encryption key 时加密存储，否则与其它敏感表一致为明文模式） |
| 管理端用户管理 | ✅ 已实现：用户列表/详情可编辑显示名与角色（admin/member）、重新启用 disabled 用户；停用 / 停用 VK / 删除差异有文案说明 |
| 成员门户套餐可见性 | ✅ 已实现：`GET /api/member/quota` additive 返回只读 `team_scopes`（active 团队的共享预算水位/窗口，不返回 provider key 元数据），`/member/usage` 展示团队共享预算卡片与 402/403 提示；`GET /api/member/setup-guide` additive 返回 `team_access`（按团队 `shared_config_ready` 与策略收窄后的有效可用模型），`/member/setup-guide` 展示模型约束、跳转 `/member/keys` 动作与公开文档站点链接 |
| 团队共享模板预算/限流语义 | ✅ 已明确：团队预算/限流只在 team 级生效；成员派生 VK 不继承模板 VK / ProviderConfig 的 budgets / rate_limit（不复制，避免重复扣减）；相关 UI 文案、注释与文档已说明 |
| 团队详情导航与互链 | ✅ 已实现：返回目标为 `/workspace/governance/teams`；团队详情可直达成员管理、模型策略、共享密钥、成员用量与按团队预筛的审批队列（`team_id` query，可清除） |
| 团队成本报表：summary/trend/details/forecast/cost-by-vk/cost-by-member | ✅ 已实现：接入标准价簿与团队定价档；additive `cost_standard` / `cost_billed` / `cost_actual` / `delta` / `pricing_as_of`（`cost` 保持 actual 兼容语义；`include_actual=true` 才输出 admin `cost_actual/delta`，team 维度行不输出）；`price_mode=standard|actual` 生效；`virtual_key_id` 与真实 `provider` 排行可用；`cost-by-vk` 按请求 team 过滤返回真实 VK 行；`details` 含标准/实际/可读归属（`cost_accuracy` 列投影见地雷 #15）；`cost/forecast` 降级 deprecated + risk unknown 指向 budget projection |
| 报表时间窗口 / 导出 | ✅ 已实现：`parseReportWindow` 优先 `start_time`/`end_time` 并兼容 `start`/`end` 别名；共享 UTC 窗口控件（最近 30 天 / 本月 UTC / 自定义）接入 cost、gateway-delta、cache-savings；cost 与对账批次提供 CSV 导出 |
| 标准价簿版本化 / 团队定价档 UI | ✅ 已实现：编辑语义为新建版本（不传旧 id）、支持 `effective_from` 预约/补录、修复 cache-read 字段名、USD-only/FX 只读 no-op；Sync 预览/确认按 `(provider, model)` 去重；仅未来生效行可硬删（已生效/历史行 409）；团队详情展示并编辑 standard/actual + margin 定价档 |
| 对账能力状态与产品面 | ✅ 已实现：capabilities/manual 端点；无 usage API 凭据时页面隐藏 run 并引导上传发票/手工录入（默认行为保持）；配置后页面展示 provider 客户端启用/未配置/禁用状态、凭据来源（config/env/vault，无明文）、自定义 base URL 标记、定时任务状态/账期/间隔/最近运行安全摘要与“仅 USD / 凭据走 config.json / 默认关闭”说明；真实 client 失败返回脱敏错误反馈（error batch 可重试/可复用）；列表筛选/上传 CSV/手工录入/复用批次提示/详情对比/preview/apply 确认与结果（缓存刷新、sync 保护、`standard_prices_modified=false`、需 cost-recalc）/历史快照展示 |
| 日志 `cost_accuracy` 写入 | ✅ 已实现：`plugins/logging` 落库/更新按 provider usage 是否上报与网关估算写入 `provider_reported/gateway_estimated/unknown`；旧行保持 `unknown` 不回填；gateway-delta accuracy 过滤直读该列 |
| 报表 P2 打磨（导出 / 闲置 key / 预算预测 / 导航 / 错误边界） | ✅ 已实现：cost/对账 CSV 导出；闲置 key 服务端分页/搜索/only_active/团队与成员归属；预算预测卡片展示归属并支持范围/团队筛选且风险不默认 low；Reports 导航子项补齐；各报表页局部失败降级与 ErrorBoundary |
| VK 的 `user_id` 注入到 `EvaluationRequest.UserID` | ✅ 已实现（`PreLLMHook` 从 VK 归属填充） |
| `main.go` 在 `UserID != ""` 时跳过 VK 预算层级 | ✅ 已修复，带回归测试 |
| 日志行携带成员归属 | ✅ 已实现（`user_id`；`user_name` 故意留空，报表按 `user_id` join） |
| 团队共享套餐的配额模型 / 结算 / UI | ✅ 已实现（成员额度 = user 作用域模型配置预算；标准价簿 + 团队定价档 + 报表；成员门户） |
| `governance_virtual_keys.user_id` 的创建/更新写路径 | ✅ 已实现（管理面 CRUD + `POST /api/member/virtual-keys`） |
| 成员自助创建 VK（继承团队套餐） | ✅ 已实现 |
| 团队模型策略（D6 ACL）与 `/v1/models` 同步收窄 | ✅ 已实现 |
| Provider key 凭证轮换 | ✅ 已实现：原地换 Value/保留 KeyID/Name，拒绝空/掩码/新旧相同；响应 additive `refresh_status`（refreshed/failed/skipped）+ `warnings`；UI 展示 plain/env/vault 来源、`config_hash` 同步提示与替换引用/旧值立即失效/不自动回滚后果；结构化 actor 日志（不新增审计表） |
| 存储加密姿态 | ✅ 已实现：`GET /api/config` additive 只读 `storage_encryption`（enabled / plaintext_storage_allowed / custom_salt_configured + best-effort 明文行计数，绝不返回 key/salt）；安全设置页只读「存储加密」卡片、明文模式/明文行警示、`re-encrypt --dry-run/--confirm` 命令与文档链接 |
| 加密语义护栏与 `re-encrypt` 流程 | ✅ 已实现：自定义 salt 设置后不可更换（旧 `salt_version=1` 密文不可解）；`rotate-key` 保持 reserved/不支持；16 bytes=128 bits 文案修正；`allow_plaintext_storage` env 覆盖 config 的优先级写入 schema/注释；配置 key 后重启自动加密存量明文，`--dry-run/--confirm` 用于离线/受控迁移；部署文档补齐必配字段 |
| 成员密码策略与会话撤销 | ✅ 已实现：邀请接受/重置接受/自助改密/管理员统一 `GetPasswordPolicyFailures`（12 位+大小写+数字+特殊字符，UI 同源行内错误）；重置接受事务撤销 member 会话；停用/更新 status=disabled 原子撤销 member 会话且重新启用不复活；disabled 用户拒绝重置令牌（409）且不接受重置激活；旧 `user_id IS NULL` 成员会话自然过期 |
| 存量 `allow_all_keys` 团队密钥修复闭环 | ✅ 已实现：只读端点 `GET /api/governance/virtual-keys/unsafe-team-keys`（`team_id/offset/limit/note`）；虚拟密钥横幅加载/错误态、按团队筛选、查看全部、直达编辑 Sheet；详情危险态警告徽标 + Edit 入口；团队详情共享密钥区只读风险提示；**仍无批量自动修复端点** |
| 成员创建 VK 的 201 响应裁剪（R9） | ✅ 已实现：`POST /api/member/virtual-keys` 201 `virtual_key` 收窄为一次性 `value` + 基础字段，移除 `provider_configs[].keys`/`mcp_configs`/`config_hash`；admin API 不变 |
| MCP/后台 goroutine panic 恢复 | ✅ 已实现：`core/mcp` 五个 goroutine、`providers/utils/stream.go` 与 `FetchAndStoreLiveForKey` goroutine 最外层 recover + 堆栈日志 + channel/waitgroup 收尾 |
| MCP 严格 SSRF 与运维路径 | ✅ 已实现（R5）：保持严格阻断（loopback/私有/CGNAT/link-local/元数据），无 `allow_private_network` 字段；连接错误与 UI/文档给出受控代理/allowlist/公网入口指引 |
| Cookie `Secure` 与结构化 actor 日志 | ✅ 已实现：admin/member cookie 统一 `X-Forwarded-Proto https || ctx.IsTLS()`；provider rotate、成员 VK rotate/disable、用户停用/重置令牌/角色变更/邀请治理等写操作统一结构化进程日志（无审计表/端点） |
| 分账闭环（价簿 / 网关盈亏 / 对账 / 缓存节省 / 闲置 key / 预算预测） | ✅ 已实现（默认零新增迁移/配置；边界见下方未实现项与地雷 #5/#14/#15） |
| 告警闭环（规则 / 事件 / 投递 / 投影） | ✅ 已实现：规则 CRUD 与实体选择器表单、Webhook `events` 订阅 `alert.budget_threshold`/`alert.spend_rate`/`alert.error_rate`/`budget.exceeded`、金额/百分比/消费速率/错误率评估、冷却零写入与 `resolved_at` 恢复、硬阈值 `budget.exceeded` 订阅+60m 去重、事件中心/详情（orphan 可查）、真实投递结果与测试发送反馈、预算投影窗口/风险/手动采样、`user`/`model` scope 语义、团队详情预算区只读告警/预测链接；`cache_miss_rate` 仍创建即 422；默认零新增迁移/配置（仅扩展既有 `webhooks[].events` 枚举） |
| 团队告警中心（P4b1） | ✅ 已实现：`GET /api/member/teams/{team_id}/alert-events`（仅 `scope_type=team AND scope_id=team_id`，支持 state/severity/acknowledged/event/status/时间窗过滤）、`GET .../alert-events/{id}`、`POST .../alert-events/{id}/ack`、`POST .../alert-events/{id}/silence`（body `duration_seconds` / `duration`（Go duration 或 `Nd`）/ `until` RFC3339，三选一，未来且 ≤7 天）、`GET .../alert-rules`（本团队 scope 只读）；沿用 D1/D2 授权（owner/admin 可读可操作；member 403；非成员/跨团队/未知团队 404 折叠，跨团队事件 id/规则 scope 均 404）；团队事件投影不返回 admin webhook 端点 channel/delivery 明细；ack/silence 写 `audit_logs`（team_id 绑定，不记录敏感值）；前端团队工作台新增「告警」Tab（事件列表/详情 Sheet、severity 徽标与过滤、ack/静默操作、只读规则表）；规则写操作（创建/阈值/通道）仍仅 admin |
| 外部通知通道（P4b2） | ✅ 已实现：`config.json` 顶层 `notifications.{smtp,slack,delivery}`（全部默认 disabled；SecretVar 密码/webhook URL 支持 env/vault 引用；启用时必填/邮箱/端口/https 公网 URL 校验失败拒绝启动且不回显凭据；无 `insecure_skip_verify`/`allow_private_network`）；SMTP 强制 TLS 证书校验（starttls 默认 / implicit），模板去控制字符/脱敏/头注入防护，正文 base64，仅站内相对链接；Slack 仅 https + `core/network.SSRFSafeDialContext` 严格 SSRF（loopback/private/CGNAT/link-local/元数据阻断）、拒绝重定向、错误不含 URL/token；告警 firing（非静默）异步扇出：SMTP 发给 `admin_recipients` + 团队作用域额外发给 active owner/admin 用户邮箱（去重、仅 active 用户），Slack 全局 webhook；既有 webhook 路径不变；新增管理员 `GET /api/notifications/channels/status`、`POST /api/notifications/channels/test`（真实结果 sent/failed/disabled/not_configured + 脱敏错误 + 无凭据审计）、`GET /api/notifications/deliveries`（分页/过滤/脱敏）；告警事件详情 additive `external_deliveries`；前端 `/workspace/config/notifications` 卡片/测试发送/历史 + 告警事件详情展示；Go 迁移/配置/凭据哨兵/SSRF/SMTP mock TLS/重试状态/扇出/静默/测试发送测试 + UI i18n/build 与文档同步；**仅 config.json 配置（不提供 API/UI 写配置或凭据回显）；P2b 站内通知不扇出外部** |
| 告警未实现边界（P4b1/P4b2） | ❌ 不做多管理员 RBAC（P5）；不新增通知留存清理；`provider_auth_error_rate` / `quota_error_rate` / `anomaly_spend` 指标未实现（仅保留 422 对未知指标的既有约定）；规则级静默默认不做（仅事件级 `silenced_until`）；事件投递失败重试/耗尽结果可查但不支持告警事件自动重投/手动重投界面；团队不可创建/修改/启停/删除告警规则；不新增告警事件/快照保留清理策略；`AlertChannel` 外部枚举仅为兼容保留，外部通道不替代 webhook 订阅协议，不新增任意自定义 webhook 协议；P2b 站内通知不扇出外部邮件；SMTP/Slack 不提供 API/UI 写配置；外部 usage API 对账与默认关闭的定时对账已由 P4c 落地（见 #35） |
| 存量 `allow_all_keys` 团队 VK 的批量迁移 | ❌ 未实现（刻意只提供只读排查端点 + UI 逐键修复闭环，不提供批量写端点） |
| 持久化审计底座与管理员审计中心（P1 + P5b） | ✅ 已实现：`audit_logs` 表 + 幂等迁移；`persistAuditEvent` 白名单裁剪/长度截断/best-effort（失败仅告警不回滚业务）；`GET /api/audit-logs` 支持 action/actor_type/actor_id/actor_email/target_type/target_id/team_id/时间窗/分页与总数，`GET /api/audit-logs/{id}`；**P5b**：`GET /api/audit-logs/export.csv`（复用过滤、14 列固定白名单、`text/csv; charset=utf-8` + attachment、`csvSafeCell` 公式注入防护、分页批量最多 10,000 行并在超限时返回 `X-Audit-Export-Truncated: true`；RBAC 归 `audit` 读，platform-admin/operator/finance/auditor 可读）；管理端 `/workspace/audit` 增加「导出 CSV」；审计写入覆盖补齐成员改密/退出全部设备（`member.password_change`/`member.logout_all`）、成员离队（`team_member.leave`）、用户停用 VK/删除（`user.disable_vks`/`user.delete`）、邀请接受/拒绝（`invitation.accept`/`invitation.decline`）、告警规则测试（`alert_rule.test`）、价簿 reason、对账 run/apply reason 与批次信息；**不记录密钥/令牌/密码/明文凭证/payload** |
| 审计未实现边界 | ❌ 不提供团队审计 CSV 导出（仅 admin 导出）；审计写入为同步 best-effort，无异步队列；未做启动期历史进程日志回填；不做不可变 WORM/外部 SIEM；OSS 无独立 `POST/PUT/DELETE /api/governance/budgets` 端点（预算写入通过 VK/团队/客户/模型配置与 override 端点发生，已覆盖审计） |
| 团队审计只读 / 审计导出 / 留存清理 / 轻量密钥治理（P5b） | ✅ 已实现：团队 owner/admin `GET /api/member/teams/{team_id}/audit-logs`（列表/过滤 action/actor/时间/分页）与 `/audit-logs/{id}`（跨团队/全局/不存在 404，member 403，非成员/跨团队/未知团队 404；强制 `team_id=path` 忽略 query `team_id`）；团队工作台新增「审计」Tab（列表/过滤/详情 Sheet/本地复制详情，只读无导出）；`config.json` 顶层 `audit.retention_days`（默认 0）与 `notifications.retention_days`（默认 0），仅显式 >0 时注册 sidekiq `audit_retention_cleanup` job + 24h ticker（首个 tick 在启动后 24h，不阻塞启动、默认零副作用；ConfigStore 新增 `DeleteAuditLogsBefore`/`DeleteNotificationsBeforeBatch` 先选 id 再按主键分批删除，兼容 SQLite/PG；清理本身不写审计，日志仅计数；失败告警不崩进程）；团队概览 additive `expiring_virtual_keys`（团队自有模板 + `scope_team_id` 成员密钥中 7 天内过期/已过期，只返回 `id/name/owner_type/status/expires_at`，不含 VK 值/provider key 元数据）+「即将过期/已过期密钥」只读卡片；团队工作台概览/日志/账单/告警/审计与权限矩阵同步文档 |
| P5b 显式边界 | ❌ 不做团队审计 CSV 导出（仅 admin）；不做强制密钥轮换策略 / API key scope / IP allowlist；不做审计结构化对账快照表或给 `standard_prices` 加 `reason` 列（reason 仅写审计白名单；需改表时另立迁移评审）；不做 OIDC/SSO/SAML/LDAP、member TOTP/2FA、多节点共享登录限流/TOTP challenge 持久化、多币种/FX；不改 `core/` |
| 团队内成员额度（P2a / D5） | ✅ 已实现：新表 `team_member_quotas`（幂等可回滚迁移 `add_team_member_quotas_table`，唯一索引 `(team_id,user_id)`）；自管 `current_usage/reset_duration/last_reset`（不复用 `governance_budgets` 行，避免污染预算列表/重置/删除与告警路径）；`LocalGovernanceStore` 启动加载仅安装 active 成员 + 存在团队的行，新增 `CheckTeamMemberQuota`（Step 3.5，402 预算超限语义）与 `UpdateTeamMemberQuotaUsageInMemory`（CAS 无丢增量）、`ResetExpiredTeamMemberQuotasInMemory` + `ResetExpiredTeamMemberQuotas` + `DumpTeamMemberQuotas`（接入 tracker 10s worker/启动/关闭）；团队额度 PUT/DELETE/成员移除/退出/接受邀请/join_team 审批后均通过 `ReloadTeamMemberQuota` 热刷新或驱逐；`GET /api/member/quota` additive 返回本人 active 团队的 `team_member_quotas` 水位与说明；前端团队工作台新增「成员额度」Tab、成员用量页新增团队内额度卡片；中英文 locale 同步 |
| 团队 owner 未实现边界（P1/P3/P4a/P5b 之外） | ❌ 外部 usage API/SMTP/Slack 均仅平台管理员 config.json 配置，团队不可配置（usage API 已由 P4c 落地、SMTP/Slack 已由 P4b2 落地）；团队对账 apply 仍仅平台管理员；团队审计只读已落地（P5b，无团队审计导出）；团队工作台不开放共享模板 VK/provider key/团队预算/定价档写入（账单/周期对账单为只读）；团队内成员额度仅约束 LLM 推理请求（MCP 工具调用不计入）；团队日志/健康概览、成员自测、团队只读账单/周期对账单、团队告警中心、团队审计只读与即将过期密钥只读卡片已落地（见上） |
| 站内通知中心（P2b / D4） | ✅ 已实现：`notifications` 表（迁移 `add_notifications_table`，幂等可回滚）；成员端点 `GET /api/member/notifications`（`items/total/unread_count` + `unread_only` + `limit/offset`）、`GET /api/member/notifications/unread-count`、`POST /api/member/notifications/{id}/read`、`POST /api/member/notifications/read-all`（SQL 硬编码 `audience='user' AND user_id=<session user>`）；管理员端点 `GET /api/notifications`、`GET /api/notifications/unread-count`、`POST /api/notifications/{id}/read`、`POST /api/notifications/read-all`（仅 `audience='admin'`）；事件源 best-effort 接线：`key_requests` 提交（`join_team`/`add_vk` -> 团队 active owner/admin；`extend_quota` -> 团队 owner/admin + admin audience）、审批/拒绝（admin 与团队工作台两条路径 -> 申请人）、撤回（-> 团队 owner/admin）、邀请接受（-> 团队 owner/admin）/拒绝（-> 创建者或团队 owner/admin，admin 创建通知 admin audience）、团队成员角色变更/移除（-> 被操作用户，仅用户仍存在）/自助退出（-> 团队 owner/admin）、`team_member_quota.upsert/delete`（-> 目标成员）、`extend_quota` 审批落额（额外 `quota.updated`）、告警事件/测试发送（admin audience）；**密钥到期提醒**子任务 `virtual_key_expiry_reminder`（sidekiq 注册 + 24h ticker，代码常量；扫描 active 且 `expires_at <= now+7d`（含已过期）的 VK，keyset 分页有界批处理，归属成员或团队 active owner/admin 收件，按 `kind+vk target_id+user_id` 去重，不读/不写密钥明文）；前端成员页头与管理员侧栏铃铛（未读徽标 + 30s tag 轮询 + `skipPollingIfUnfocused` + 列表/未读筛选/分页/单条与全部已读 + 站内 link 白名单 router 跳转），`data-testid` 齐备，中英文 locale 同步 |
| 通知未实现边界 | ❌ 不做 P2b 站内通知事件的外部投递（告警事件可选 SMTP/Slack 外部通道已由 P4b2 落地，见上）；不做通知留存清理 job（store 已预留 `DeleteNotificationsByTeamBefore` / `DeleteNotificationsBefore`，无 job 注册）；不做通知自动重发/重试；不做团队 owner 自定义通知订阅；`notifications` 刷新依赖前端轮询（无 WebSocket 推送）；管理员通知为单 admin `audience=admin`（无多管理员 per-recipient receipt）；到期提醒首 tick 在启动后 24h，无配置项/环境变量可调；告警通知仅写库、不替代既有 webhook/外部通道投递 |
| 多管理员账号 + RBAC + 登录防护 + 会话管理 + 管理员 TOTP 2FA（P5a） | ✅ 已实现：`admin_users` 表 + 幂等可回滚迁移；角色矩阵 `platform-admin/operator/finance/auditor` 集中式 method+path RBAC（`admin_rbac.go`，未知 admin 端点默认仅 platform-admin，auditor 仅日志/报表/审计/告警只读，所有写 POST/PUT/PATCH/DELETE 拒绝；self-service `/api/session/*` 与 handler 归属校验的 `/api/sessions*` 例外）；legacy AuthConfig 单管理员登录继续可用并视作 platform-admin；`POST /api/session/login` 先 legacy 再 admin_users（active + bcrypt + 可选 TOTP 挑战）、错误统一 401 不枚举账号；admin_users 禁用/删除/重置密码立即拒绝/撤销已有会话；登录失败限流（admin 与 member，账号标识+客户端 IP，内存 15m 窗口 5 次失败锁定 15m 起指数退避至 1h，成功清零，429 + Retry-After，单机内存边界）；管理员会话管理 API 与 `/workspace/sessions`（修改本人密码、TOTP 2FA setup/enable/disable 一次性备份码、会话列表/撤销/revoke-others；platform-admin 可强制撤销成员会话）；`/api/admin-users` 管理页（最后一名 active platform-admin 409 保护、审计不含密码）；TOTP RFC 6238 标准库 HMAC-SHA1/6 位/30s/±1 window，secret 加密存储不回显，备份码哈希单次消费；`GET /api/session/me` 与 `/api/config` additive `admin_access` 提供角色/permissions 供前端导航隐藏（后端强制）；`/workspace/admin-users` + `/workspace/sessions` 页面、登录页 TOTP 步骤、中英文 locale、data-testid；Go 迁移/CRUD/最后管理员/限流/枚举/TOTP RFC/备份码/会话/RBAC 矩阵/legacy 兼容测试 + UI format/build/i18n 与官网文档同步；**不改 `core/`** |
| 未实现安全边界 | ❌ key/salt 轮换工具（`rotate-key` reserved/unsupported）、MCP `allow_private_network` 字段、OIDC/SSO/SAML/LDAP（未实现）、member TOTP/2FA（未实现，仅管理员）、持久化登录失败计数/多节点共享限流（仅单节点内存，公网部署仍需网关/反代限流）、API key scope/IP allowlist、强制密钥轮换策略、团队审计 CSV 导出（均留后续/显式边界；多管理员 RBAC/2FA/登录限流/会话管理已于 P5a 落地；持久化审计底座与团队 owner 工作台、团队只读账单已于 P1/P4a 落地；团队审计只读/CSV 导出/留存清理/轻量密钥治理已于 P5b 落地，见 #37；外部通知通道安全边界见地雷 #34） |
| 团队 `cost-by-vk` 的 SQL 级 team 过滤 | ✅ 已实现：cost-by-vk 传入 `TeamIDs` 查询真实 VK 排行，不再先查全站再内存筛团队行 |
| 成员/团队 owner 标准账单只读视图 | ✅ 已实现（P4a）：团队 owner/admin 在 `/api/member/teams/{team_id}/billing/*` 与工作台「账单」Tab 查看本团队标准/实际/已计费/差额、趋势、拆分、分页明细、周期对账单与 CSV；普通成员仍 403（仅本人 `/member/usage` 只读 actual），非成员/跨团队 404；不改 admin cost 报表语义，不暴露 provider key 元数据/payload |
| 价簿 actor/reason 审计字段与对账结构化快照 | ⚠️ 部分实现（P5b）：`standard_price.create/delete/sync` 与 `reconciliation.run/apply` 请求新增可选 `reason` 并写入审计 summary/after 白名单（actor 来自审计 actor）；**未给 `standard_prices` 新增 `reason`/`created_by_user_id` 列、未新增对账结构化快照表**（需迁移，显式延后） |
| 外部 usage API 凭据客户端 / 自动拉取（P4c） | ✅ 已实现（默认关闭）：`config.json` 顶层 `reconciliation.usage_api`（全局+per-provider `enabled`/SecretVar `api_key`/可选 `base_url`）+ `reconciliation.schedule`；`framework/reconciliation` 提供 openai/anthropic/deepseek adapter（HTTP 超时/有限重试/4xx/5xx 分类/响应 1MiB 上限/仅 USD 拒绝非 USD/错误与日志脱敏/SSRF-safe dialer+拒绝重定向）；默认未配置仍 `usage_api_available=false`，run 保持 pending/unsupported 语义 |
| 后台定时对账 ticker（P4c） | ✅ 已实现（默认关闭）：仅 `reconciliation.schedule.enabled=true` 且至少一个可用 provider 时在 server 注册 `reconciliation_schedule` sidekiq job + 周期 ticker（默认 6h、可配 `interval_seconds`；首个 tick 在启动后间隔触发）；默认上一个完整 UTC 自然月；确定性 job id（period）多节点去重 + 分区键串行；单 provider 失败不阻塞其他 provider；写 system actor `reconciliation.schedule_run` 审计（无凭据/原始账单明细） |
| 多币种 / FX 换算 | ❌ 未实现（USD-only；`fx_rate` 仅历史兼容只读 no-op） |
| 成员端 owner 管理团队（授权端点） | ❌ 未实现（本轮只补齐 owner 分配/约束/展示） |

## 5. 地雷清单（改动前必读）

1. **`key_requests` 审批不是纯状态翻转**：`join_team` 通过时会在同一事务创建 active `team_members` 行
   （或把 `removed` 行恢复为 active `member` 并更新 `joined_at`；`invited` 返回 409），申请者立即获得团队访问权且不自动重启用旧团队作用域 VK；
   `extend_quota` 申请把 `reset_duration` 持久化在 `key_requests.reset_duration`（可空列，迁移 `add_key_request_reset_duration_column`），
   审批弹窗按申请预填 `budget_limit + reset_duration`；通过时若带完整 grant 会调用 `applyMemberQuota` 写入用户的 wildcard 模型配置预算——
   它是**覆盖为新总额**、**删除该模型配置上其余 budgets 只保留/更新一个**（保留单预算语义，跨所有团队生效），不是累加；
   若请求带预算但管理员选择不发放，则只翻转状态、响应 `member_quota_applied:false`，弹窗会显式警告且队列 toast 提示未生效。
   `add_vk` 仍由管理员单独建 VK（不自动建），审批记录回填 `virtual_key_id` 且视图返回 `virtual_key_name`。
   成员只能撤回自己的 `pending` 申请，已终态返回 409；非本人/不存在折叠为 404。`GET /api/governance/key-requests` 的 `kind` 过滤在 SQL 层完成（非法值 400），`total`/分页与过滤一致。
2. **`TeamID` / `CustomerID` / `UserID` 三者互斥**：创建/更新时若同时给出会被拒。
   `scope_team_id` 是治理归属（继承团队预算/模型策略），与 owned `team_id` 相互独立；
   创建团队归属 VK 时两者若同时给出且不相等会被拒。`EffectiveTeamID()` 优先 owned `team_id`，其次 `scope_team_id`。
3. **团队治理 VK 禁止 `allow_all_keys`**（创建/更新时校验）：否则流量会回落到全局 provider key 池、跨团队消耗。
   存量租户已有的 `allow_all_keys=true` 仍可运行，启动/加载时会告警，并通过
   `GET /api/governance/virtual-keys/unsafe-team-keys` 排查。成员派生 VK 会过滤掉无显式 keys 的 provider 配置；
   若团队只有 legacy `allow_all_keys=true` 模板导致过滤后无可用 provider keys，`POST /api/member/virtual-keys` 返回 409（不创建 VK），
   前端创建弹窗用 `GET /api/member/setup-guide` 的 `team_access[].shared_config_ready` 预检并禁用提交。
4. **成员自助建 VK 的身份来源**：一律取自 member session
   （`BifrostContextKeyMemberUserID`），请求体里的 `user_id` 从不被信任。
5. **对账 apply 只校准 actual 侧 datasheet，不改 `standard_prices`**：apply 事务写入缩放后的
   `governance_model_pricing` 行并在既有 `additional_attributes` 记校准标记，随后刷新运行时 pricing cache；
   24h datasheet sync 会把上游新基准乘以已保存 ratio 保留校准，但不修改客户标准价簿。历史日志成本不会内联
   重写，需运行既有 cost-recalc；重复 apply 返回 409，ratio > 5× 的异常账单在 preview 阶段阻止 apply。
6. **成员额度只在 `scope=user` + wildcard `model_name` 这一条模型配置上表达**；
   若要扩展到按模型分别限额，需要改 `applyMemberQuota` 的单预算假设。
7. **`budget.exceeded` 硬告警与软阈值告警走两条路径**：软阈值在请求热路径内联评估百分比/金额规则（规则有进程内 TTL 缓存，写规则后需失效缓存；`spend_rate`/`error_rate` 由 `alert_metric` 任务评估），冷却命中直接返回且零写入，指标回落会写 `resolved_at`；硬阈值 402 不写 `alert_event`、不经 `AlertNotificationJob`（该死路径已删除），而是由 `EnqueueBudgetExceeded` 向订阅 `budget.exceeded` 的已启用 webhook endpoint 扇出，并按 `(scope_type, scope_id, budget_id)` 60 分钟进程内冷却去重。事件状态以 `resolved_at` 为准（无= firing，有= resolved）；`delivery_status=delivered` 只表示已入队，真实结果从 `webhook_deliveries`（`async_job_id=event.id`）关联展示。
8. **最后一名 active owner 守卫**：成员角色更新、管理员移除以及成员自助退出团队（`DELETE /api/member/teams/{team_id}`）
   都在事务内统计 active owner（invited/removed 的 owner 不计入），目标为最后一名 active owner 时返回 409；
   `join_team` 审批永远只建/恢复 `member`，不会绕过 owner 分配路径。
9. **成员自助 VK 的密钥值只返回一次**：创建与轮换响应才带明文 `value`，列表/详情只返回 `id`、`name`、
   `team_name` 等元数据；轮换后旧值立即失效（数据库更新 + `ReloadVirtualKey` 刷新内存态），停用后密钥立即停用并从 active 列表隐藏且不可在成员端重新启用；
   `GET /api/member/virtual-keys` 保持 `virtual_keys` 仅 active 且未过期，additive 增加 `inactive_virtual_keys`（`status=disabled/expired`）供只读展示；
   成员退出团队会停用其团队作用域 VK（`disabled_virtual_keys` 返回 ID 列表），重新加入也不会自动恢复。
10. **成员会话撤销依赖 `sessions.user_id` 列**：改密码 / 退出所有设备只删除 `kind=member AND user_id=当前用户`
    的会话；迁移 `add_session_user_id_column` 之前创建的旧会话 `user_id` 为 NULL，无法按用户撤销，最长 30 天自然过期。
    本计划不新增管理员强制踢出成员会话的端点。
11. **成员端点与管理端会话隔离**：`/api/member/*` 只接受成员会话 cookie（`bf_member_session`），admin cookie 不满足；
    反之 member cookie 不能访问管理端点。登录/邀请接口失败不触发全局跳转，401 分流按当前路径判定。
12. **`/api/member/me` 的 `teams` 只返回 active 状态成员关系**，并解析可读 `team_name`（同时带 `id`/`name`/`role` 与原始 `team_id`/`role_in_team` 别名）；
    已退出/已移除的团队不会出现在成员门户团队列表里，要重新加入需走 `join_team` 申请（`GET /api/member/teams` 排除 active 与 invited，保留 removed 供选择；响应 shape 仍为 `{teams:[{id,name}]}`）。
13. **团队共享模板的预算/限流不继承给成员派生 VK**：`deriveMemberProviderConfigs` 只复制 provider/模型约束与显式 key，不复制模板 VK 级或 ProviderConfig 的
    `budgets` / `rate_limit`；团队预算/限流只在 team 级生效，成员额度单独落在 `scope=user` wildcard 模型配置。UI 与注释已明确说明，勿把成员键配置当成团队预算来源。
14. **成本报表标准账单口径**：`cost` 保留 actual 兼容语义；`cost_standard`/`cost_billed` 按查询窗口末 `end` 的
    `effective_from ≤ end` 最新标准价计算（无精确行回退 provider `*` wildcard；无任何标准价时回退 actual），
    并乘团队定价档 margin；`price_mode=actual` 时 `cost_billed` 取 actual；team 维度行不输出 `cost_actual`/`delta`；
    预算与成员额度热路径仍按 actual 成本扣减，不随标准账单改变。
15. **日志 `cost_accuracy` 兼容边界**：新日志由 logging 插件写入 `provider_reported` / `gateway_estimated` / `unknown`；
    旧行保持 `unknown` 不回填。已知问题：`/api/reports/cost/details` 的 `cost_accuracy` 字段当前为空串
    （`framework/logstore` 的 `listSelectColumns` 尚未选入该列），真实值可通过 `GET /api/logs/{id}` 读取、
    gateway-delta accuracy 过滤也正常生效；待后续修复列表投影。
16. **标准价列表前端筛选 debounce 解构缺陷（已知问题）**：`standardPricesTable` 把 `useDebouncedValue` 返回的字符串
    做了数组解构，筛选请求会只取首字符（如 `provider=e`）返回空列表；待后续修复（当前 E2E 未依赖该筛选）。
17. **自定义 `encryption_salt` 设置后不可更换**：密文头 `salt_version=1` 只绑定当前自定义 salt，更换 salt 会使既有
    `salt_version=1` 行全部不可解（旧 legacy 行仍走 `DefaultSalt`）；恢复路径只有回滚旧 salt 或清库重建，当前不提供 `rotate-key`。
18. **`allow_plaintext_storage` 现有优先级为 env 覆盖 config**：`BIFROST_ALLOW_PLAINTEXT_STORAGE` 覆盖 `config.json`（未知值按
    `false`）；`encryption_salt` 为 config 优先于 env；启动守卫保持不变，schema/注释/测试注释已一致。
19. **成员创建 VK 201 响应已裁剪（兼容边界）**：`POST /api/member/virtual-keys` 201 只返回一次性 `value` + 基础归属字段，
    不再返回 `provider_configs[].keys`/`mcp_configs`/`config_hash`；admin API 不变，发布说明/官网已标注。
20. **重置/停用会话撤销与 disabled 重置边界**：重置密码令牌接受、停用用户（disable 或 status=disabled）均撤销该用户
    member 会话；重新启用不复活旧 cookie；disabled 用户发重置令牌返回 409 且不接受重置激活；旧 `sessions.user_id IS NULL`
    成员会话无法按用户撤销，自然过期；admin 会话不受影响。
21. **Provider 轮换后果与刷新语义**：轮换写入存储值（替换 env/vault 引用、旧值立即失效、不自动回滚）；`refresh_status`
    为 `refreshed|failed|skipped`，刷新失败只返回 warning 不致 HTTP 失败；结构化日志不含新旧凭证，无持久化审计表。
22. **unsafe 端点仅只读、无批量修复**：`GET /api/governance/virtual-keys/unsafe-team-keys` 仅排查；UI 横幅「打开密钥」直达编辑
    Sheet、详情危险态为警告徽标、团队详情共享密钥区只读提示；修复必须逐键显式选择 provider key。
23. **加密启动自动迁移与 CLI 分工**：配置 `encryption_key` 后重启/打开 config store 会自动加密存量明文；CLI
    `admin re-encrypt --dry-run` 只计数、`--confirm` 用于离线/受控窗口迁移（跳过启动自动迁移）。

## 6. 已知风险 / 待观察项

- **存量数据风险**：新增或更新团队归属 VK 时已禁止 `allow_all_keys`，但更早创建的 team-owned VK
  可能仍为 `allow_all_keys=true`，其流量会回落到全局 provider key 池（跨团队消耗）。
  运维侧应通过 `GET /api/governance/virtual-keys/unsafe-team-keys`（可按 `team_id` 过滤）
  逐一排查并补齐显式 provider key 列表；批量写迁移被刻意不提供。
- **加密启动守卫与明文模式警示**：未配置 `encryption_key` 且 `allow_plaintext_storage=false` 时服务拒绝启动；
  配置 key 后重启会自动加密存量明文，也可用 `celer-route-admin admin re-encrypt --dry-run/--confirm` 核对与离线迁移；
  本地 `prepare_env` 显式 `allow_plaintext_storage=true`，安全页会显示「明文模式」警示，生产不要保留该 opt-in。
- **成员 `user_name` 不落日志**（只落 `user_id`）：报表基于 `user_id` 归因；
  若未来需要在日志列表直接展示姓名，需补解析且注意热路径开销。
- **旧成员会话的撤销盲区**：`sessions.user_id` 列上线前的成员会话为 NULL，成员改密码/退出所有设备时不会被删除，
  最长 30 天自然过期；如需立即全部失效，需要单独的存量迁移或运维清理脚本。
- **团队内成员额度为单进程内存 CAS + 周期落库**：10s dump 周期内未落库用量在进程崩溃时可能丢失；当前不参与
  ghost-node reconciliation，多节点下各节点内存用量独立不共享；窗口为滚动 UTC（非 calendar aligned）。如需强一致/
  多节点共享需后续接入分布式预算/幂等重算机制。

24. **团队 owner 工作台授权来源与折叠语义**：`/api/member/teams/{team_id}/*` 只认 member session
    (`BifrostContextKeyMemberUserID`)，绝不读取请求体/query 的 `user_id`；团队不存在、非成员、
    invited/removed 与跨团队统一 404 `Team not found`，active 普通成员执行 owner/admin 动作返回 403。
    团队 admin 仅可调整 `member ↔ admin`、不可操作 owner/不可授予 owner/仅可移除普通 member；
    最后一名 active owner 守卫复用 `CountActiveTeamOwners`（角色降级/移除均 409）。
    邀请/角色/移除/审批与 admin 面共用 `teamworkspacecore.go` 共享状态机，禁止另写一套逻辑。
    `extend_quota` 跨团队个人额度仍由平台管理员审批，团队工作台对 approve/reject 均返回明确 403。
    共享模板 VK 概览只返回 `id/name/is_active/status/expires_at`，不含 provider key 元数据。
25. **持久化审计写入是 best-effort 且白名单裁剪**：`audit_logs` 为 append-only 配置表，写入失败只
    `logWarn`，不改变业务成功/失败，也不因 fake store 未实现而阻断测试；`before_json/after_json`
    仅接受固定白名单键，`password/token/value/api_key/secret/provider_key` 等一律丢弃，字符串与 JSON
    有长度上限；`actor_email` 在写入时快照；`request_id` 取 `x-request-id` 缺失则生成；`ip` 取
    `RemoteAddr`（不信任 XFF）。P5b 起 admin 审计查询/CSV 导出为 `audit` 域只读权限
    （platform-admin/operator/finance/auditor）；团队 owner/admin 只读本团队端点与 UI 见 #37。
    新增敏感写 handler 时必须同步调用 `persistAuditEvent` 并补哨兵脱敏测试（动作覆盖清单见 #37 与
    `handlers/auditcoverage_test.go`）。
26. **团队内成员额度（`team_member_quotas`）与个人总额/团队预算互相独立且 AND**：
    - 个人总额仍是 `scope=user` wildcard 模型配置预算（跨团队、覆盖为新总额、平台管理员含 `extend_quota` 审批）；
      团队内额度是独立表按 `(team_id,user_id)` 一行，仅本团队生效，由团队 owner/admin 管理，不回退到给
      `governance_model_configs` 加 `scope_team_id`。无配额行时治理行为与之前逐字节一致。
    - `LocalGovernanceStore` 只在启动/Reload 时把 **active 成员关系 + 存在团队** 的配额装入内存；
      成员移除/自助退出/接受邀请/`join_team` 审批/团队删除都必须调用 `ReloadTeamMemberQuota`（或
      `DeleteTeam` 走 `DeleteTeamInMemory`）刷新/驱逐，否则热路径会继续使用陈旧额度或错过恢复后的历史额度。
      数据库行在移除/退出/团队删除后保留作审计历史，不再生效；owner 可 DELETE 清除。
    - 热路径检查在 `EvaluateGovernanceRequest` Step 3.5（Team 预算之后、User 之前），仅在
      `request.Model != ""`（LLM 推理）且 VK 同时具 `EffectiveTeamID` 与 `UserId` 时执行；超限返回
      `DecisionBudgetExceeded` → 402，与预算超限同语义。不进入 `BudgetInfo`/`budget.exceeded` 告警路径。
    - 用量在 `UsageTracker.UpdateUsage` 中按 `EffectiveTeamID + UserID + request.Model` 计入；内存更新用
      `sync.Map.CompareAndSwap` 无丢增量；周期 reset（滚动 UTC 窗口，锚定 `created_at`，非 calendar-aligned）与
      10s dump/shutdown flush/启动 reset 复用 `UsageTracker` worker，dump 用 reset generation 避免与重置竞态。
      配置 PUT 只改 `max_limit/reset_duration`，保留运行时 `current_usage/last_reset`；DB 写入一律带
      `last_reset` 前进守卫。
    - 边界：当前为单进程内存 CAS + 周期落库，非分布式强一致；多节点/ghost reconciliation 不结算成员额度用量
      （日志 `BudgetIDs` 不包含配额 ID）；进程崩溃最多丢最近一个 dump 周期（≤10s）的未落库增量；滚动窗口非自然月对齐。
    - 成员只读视图 `GET /api/member/quota` additive 返回 `team_member_quotas`（仅本人 + active 团队）与
      `team_member_quota_note`；不返回非本人/非 active/跨团队行，也不返回 provider key 元数据。
27. **站内通知的 audience 隔离、链接白名单与 best-effort**：
    - `notifications` 共用单表 + `audience`（`user`/`admin`）；成员端点 SQL 硬编码
      `audience='user' AND user_id=<session user>`，管理员端点仅 `audience='admin'`；跨用户、管理员行、
      不存在 id 的标记已读统一折叠 404。管理员行 `user_id` 为 NULL（单 admin 模型，无 per-admin 已读）。
    - 通知写入均为业务成功后的 best-effort（`persistNotificationBestEffort` 带 recover；失败/panic/测试 fake
      未实现只 `logger.Warn`，不回滚业务）；**禁止把密钥/令牌/密码/请求 payload 放入通知**：事件调用方只用
      固定模板 + 安全枚举/标识，helper 额外对敏感赋值/前缀/关键词脱敏并截断长度，且不返回 `purpose`/
      `decision_note`/VK 明文/密钥值/团队名/邮箱等用户可注入文本。
    - `link` 仅允许固定站内相对路径：必须以 `/` 开头，拒绝 `//`、`http://`、`https://`、`javascript:`、
      `data:`、`vbscript:`、query/fragment、反斜杠/空白/控制字符；非法 link 被丢弃（不落库），前端还有
      同源白名单二次校验，只用 `router.navigate({ href })` 内跳。业务方勿在通知中传临时 token 链接。
    - 新增事件接线点：`key_requests` submit/approve/reject/cancel、invitation accept/decline、team member
      role/remove/leave、`team_member_quota.upsert/delete`、alert fired/test；修改这些 handler 时注意保留
      事务提交后的 best-effort 调用位置。新增敏感写操作仍按地雷 #25 补 `persistAuditEvent`；通知已读状态
      变更不是安全审计动作。
    - 到期提醒 job `virtual_key_expiry_reminder` 注册在既有 sidekiq runner（`framework/sidekiq/jobs`），
      24h ticker 为代码常量（无新配置/环境变量，首 tick 24h 后）；扫描 `ListExpiringVirtualKeys`
      keyset 分页（`id > afterID`，默认批 200），只 `Select` 安全元数据列不载入 `Value`；按
      `(kind, audience=user, user_id, target_id=vk.ID)` 去重避免重复提醒；用户自有 VK 通知本人、团队自有
      VK 通知团队 active owner/admin（不通知普通成员/removed）；测试/进程崩溃后重跑不会重复；当前不清理
      旧通知（留存 helper 已预留、无 job）。
    - 前端轮询：铃铛未读数 30s 轮询且 `skipPollingIfUnfocused`（隐藏/失焦暂停）；成员壳登出卸载、admin
      登出 `resetApiState` 后不再请求；管理员铃铛在侧栏底部（非新主导航项），成员铃铛在页头顶栏。
28. **成员日志投影白名单与 SQL 级范围隔离**：
    - 成员日志所有 handler 只返回 `memberLogView` 白名单 DTO，绝不直接序列化 `logstore.Log`；payload 列（`input_history`/`output_message`/`raw_request`/`raw_response`/tools/图片音频等）、provider key 元数据（`selected_key_id/name`、`attempt_trail`、provider configs）与 `metadata/plugin_logs/routing_engine_logs` 永远不出现在响应里；`content_hidden`/`payload_stripped` 行仍只返回元数据，禁止通过 `FindByID` 回拉对象存储内容。
    - 列表/详情均把范围条件放进 `SearchFilters`（成员 `UserIDs=[session user]`，团队 `TeamIDs=[team_id]`，详情再加 `LogIDs=[log_id]`）由 SQL 过滤；历史空 `user_id` 不匹配 `IN (...)` 所以不返回；越权/不存在统一 404。`framework/logstore` 仅 additive 添加 `SearchFilters.LogIDs` 与 `MemberProjection`（后者只影响 SELECT 列，不改 admin `/api/logs` 列表字段/表结构/迁移）；`canUseMatViewFilters` 对 `LogIDs` 强制走 raw 表。
    - 错误摘要故意丢弃上游原始 `error_details` 文本，只输出 `status_code` + 固定 category + 通用 message，避免上游 error 回显 prompt/凭证；新增日志字段时需同步核对投影白名单，不得把新字段自动带入。
    - 团队日志归属沿用团队成本报表语义（`SearchFilters.TeamIDs`：Postgres 匹配 `team_id` 或多值 `team_ids` JSON 数组，SQLite 匹配 `team_id`）；若未来需要按 `scope_team_id` 单独归类，需要先在日志写入侧补充字段并评审，不能在查询侧伪造。
    - 查询参数只认白名单（status/error/model/provider/request_id/virtual_key_id/start_time/end_time/limit/offset）；`user_ids`/`team_ids`/`content_search`/`metadata_*` 等一律忽略，后端强制覆盖身份范围。
29. **团队健康概览的聚合边界**：`GET /api/member/teams/{team_id}/overview` 的 additive `health` 使用既有 `GetStats/GetHistogram/GetTokenHistogram/GetCostHistogram`，固定 7 天 UTC 窗口（含当天向前 6 天，从 UTC 00:00 起），成本为网关 actual（USD）；`success_rate/error_rate` 来自 `SearchStats`（终态请求口径，`error_rate = 100 - success_rate` 仅表示非成功终态占比，含 cancelled）。logStore 不可用/查询出错时只返回 `available:false` 并告警，不能让 overview 失败；不新增表/后台任务。
30. **成员模型目录与 `/v1/models` 同源收窄**：成员有效模型来自 active 团队的模板 VK 派生 provider configs（必须显式 provider keys，legacy `allow_all_keys` 不 ready）+ `TeamPolicyAllowsModel`/黑名单（黑名单优先、空白名单全禁）；通配符 provider 通过 `modelcatalog.GetModelsForProvider` 枚举再过滤，因此依赖 model catalog 的 keyconfig/live/datasheet 状态；模型目录元数据只读 `ModelCatalog.GetModelInfo`（无条目则省略，不编造），价格口径为 catalog USD per token，与日志 actual 成本口径显式区分。setup-guide 新增字段均为 additive，旧字段语义不变；客户端片段只用 `<your_vk_value>` / `<provider/model>` 占位符，不得写入真实密钥。
31. **自测临时 token 的生命周期与安全边界**：
    - 复用 `temp_tokens`（无新表）：`member_self_test` scope 仅授权 `POST /api/member/self-test/{id}`，`ResourceIDInPath={id}` 绑定 VK ID，`MaxTTL=5m`，签发 TTL=60s；**token 里只有 VK ID，不含 VK 明文**；VK 明文只在执行 handler 从 configstore 读取到内存后写入 `BifrostContextKeyVirtualKey`，绝不写回 DB/日志/审计/通知/响应。
    - 执行路由由专用 `memberSelfTestTempTokenMiddleware` 校验 `X-Bifrost-Temp-Token`（调用 `temptoken.Service.Validate` 做 hash 查找/过期/scope 路由替换，再硬校验 scope 与 path id），不依赖 admin 会话，也不依赖 `mcp_enable_temp_token_auth` 开关；admin/member 会话 cookie 不能替代它。
    - 一次性：执行开始/失败/完成都会 `DeleteByResourceID(scope,vk_id)`；签发前也清除同 VK 旧 token；VK rotate/disable、成员退出团队、团队移除成员停用 VK 时联动撤销。若需要严格“消费成功才删”或单条精确删除，需扩展 `ConfigStore` 方法（当前按 `(scope,resource_id)` 删除会同时删掉同 VK 并发签发的其它 token，靠 60s TTL + 签发前清理兜底）。
    - 自测请求固定最小（单条 user 消息 `"ping"`、`max_completion_tokens=8`、`DisableContentLogging=true`），不接受任意 prompt；仍经过完整 Bifrost/治理链（VK/预算/成员额度/模型策略/限流/上游调用）；结果只回安全摘要（status_code/category/generic message），不返回上游响应体/provider key/VK 值。签发/使用/失败走 `persistAuditEvent` 白名单（仅 vk_id/provider/model/status_code/reason 等，无 token/明文），哨兵测试覆盖。
    - 既有 `temp_tokens` 表 `BeforeSave` 在启用 encryption key 时加密 Token 并总是存 SHA-256 hash；未启用加密时与现有敏感表一样处于明文存储模式（部署应配置 encryption_key 或接受既有明文风险）。自测 token 明文只作为签发响应返回一次，前端只保存在局部变量中用完即丢。
32. **团队只读账单与周期对账单的口径、范围与安全边界（P4a）**：
    - 授权与路由：`/api/member/teams/{team_id}/billing/*` 复用 `resolveTeamWorkspaceAccessFor` + `requireTeamManager`（owner/admin 200、普通成员 403、非成员/跨团队/不存在团队 404 折叠）；团队 id 只取已授权 path 解析结果，query/body 里的 `team_id`/`team_ids` 一律不读；普通成员 `/member/usage` 继续只读本人 actual，不开放团队标准账单。
    - 范围强制在查询层：所有聚合/明细/趋势/对账/CSV 调用 `SearchFilters{TeamIDs: []string{access.teamID}}`；成员过滤 `user_id`、provider/model/vk/status 只能在本团队内继续收窄，不能绕过 TeamIDs。SQLite 仅按 `logs.team_id` 过滤，Postgres 沿用既有 `TeamIDs` 多值 `team_ids` 语义（与 admin 团队成本报表同源）。
    - 口径复用：与 `reports_cost.go` 共用 `costPricer`（窗口末 `effective_from ≤ end` 取价、精确行→provider `*` 通配、无价簿回退 actual；`StandardCostWithFallback`/`EffectiveMargin`/`TeamCharge`）与 `newCostNameResolver`；`price_mode` 取团队定价档 mode（`standard` → `cost_billed = standard × margin`；`actual` → `cost_billed = actual` 且 standard 视图不乘 margin；无 profile 默认 standard×1.0）；`delta = cost_actual - cost_standard`；报价以 USD 单币种；预算/成员额度扣减口径仍为 actual，不随标准账单改变。
    - 响应字段：`summary` 输出 `total.{requests,tokens,prompt_tokens,completion_tokens,cost,cost_standard,cost_billed,cost_actual,delta}` + `price_mode`/`pricing_profile`/`pricing_as_of`/`unpriced_requests`/`standard_price_fallback`/`billing_basis`；`details` 为白名单 DTO（仅请求元数据/成本/可读成员+VK+团队名），绝不返回 payload、`selected_key_id/name`、`attempt_trail`、provider config 或 metadata；`by-member/by-vk/by-provider/by-model` 行含 `cost_actual`/`delta`（P4a 显式开放团队只读对账口径；admin 既有 team 行不输出 actual/delta 的语义未改）；`forecast` 复用 `budget_snapshots` 线性投影（`computeBudgetProjection`/`riskLevel`/`risk_thresholds`）与成员额度当前水位，无预算/无快照/加载失败分别显式降级 `available:false`/`reason_code`/`degraded:true`，成员额度无快照只按当前使用百分比判风险。
    - 周期对账单：`?month=YYYY-MM` 按 UTC 自然月解析，非法格式 400；缺省为**上一个完整 UTC 月**；窗口 `[当月 1 日 00:00:00Z, 当月最后一日 23:59:59Z]`（与 `SearchFilters.EndTime <=` 对齐）；`statement` 输出 period、汇总、按成员/供应商/模型拆分、只读定价档快照、预算水位（复用 forecast）、`generated_at` 与口径说明；`statement.csv` 支持 `month` 或 `start_time/end_time`（均无时回落默认上月），`Content-Type: text/csv; charset=utf-8` + `attachment; filename="team-billing-statement-<label>.csv"`，字段经 `csvSafeCell` 对所有以 `= + - @`/tab/CR（含前导空白后）开头单元格加 `'` 前缀防公式注入（负数值也会被加前缀，属严格口径），不含凭证/payload；logStore 缺失时 JSON 降级 `available:false`，CSV 返回 503。
    - 边界与遗留：不改 `core/`、不改 admin `/api/reports/*` 既有字段/权限、不新增表/迁移/配置/定时任务；不做外部供应商 usage API 自动拉取/定时对账（P4c）、多币种/FX、退款/信用额度、价簿 actor/reason 字段迁移与团队对账 apply（后续/P5）；已知口径注意点：标准账单按**查询窗口末**费率为整段窗口重算（非逐请求历史快照），团队日志若同时带多团队归属会按既有 `TeamIDs` 语义计入多个团队聚合，`cost_accuracy` 列表投影仍受地雷 #15 已知问题影响。
33. **告警运营化（P4b1）的严重度、ack/静默语义、指标与团队告警中心**：
    - 模型/迁移：`alert_rules` additive `severity`（默认 `warning`，`info/warning/critical`，BeforeSave 与 HTTP 均校验）与 `created_by_user_id`（admin 创建 actor）；`alert_events` additive `severity` 快照（旧事件默认 `warning`；触发时从规则复制，规则后续改严重度不改历史事件）、`acknowledged_at/by_user_id/by_type`、`silenced_until`；迁移 `add_alert_event_operational_columns` 注册在 `configstoreMigrationSteps` 末尾，逐列 `addColumnIfNotExists`，回滚逐列 drop，SQLite/PG 兼容；拒绝新增规则级静默列（仅事件级静默，避免混淆规则语义）。
    - ack 幂等语义：`AcknowledgeAlertEvent` 只在 `acknowledged_at IS NULL` 时写入（`Updates` 必须 `SkipHooks`，否则 GORM BeforeSave 会因零值 RuleID 拒绝），重复 ack 保留首次 actor/时间并返回 200；`acknowledged_by_type` 只允许 `admin/member`。ack 不改变 firing/cooldown/resolved_at。
    - 静默语义（重要）：静默**只影响通知/投递层与 UI 提示**，不改变告警判定/冷却/恢复。`ActiveAlertEventSilence` 取 `(rule_id, scope_type, scope_id)` 上最新且未过期的 `silenced_until`；静默期内新触发仍按规则冷却创建事件（`delivery_status=skipped` 且继承 `silenced_until`），跳过站内通知与 webhook 入队；`LatestAlertEventForRule` 对 `skipped` 行的排除条件放宽为 `delivery_status <> 'skipped' OR silenced_until IS NOT NULL`，因此静默 skipped 事件**仍推进冷却**、避免每请求重复写事件；旧的无静默 skipped 行继续不推进冷却（K2 回归保持）。已入队的 webhook 不会因事后静默而撤回。静默参数三选一：`duration_seconds`/`duration`（Go duration 或 `Nd`）/`until` RFC3339，必须未来且 ≤7 天（`AlertEventMaxSilenceDuration`）。
    - 指标边界：`rate_limit_rate` = 5 分钟滚动窗口内 `error_details.status_code=429` 的请求数 ÷ 完成请求数 ×100（`logstore.CountErrorStatusCode` 用方言 JSON 提取，SQLite/PG/MySQL/ClickHouse；不新增列/索引）；`latency_p95_ms` = 同一窗口内终态且有 latency 的成功/错误/取消请求 p95（毫秒，`GetLatencyPercentile` 直接查 raw logs，**故意不走** `GetLatencyHistogram` 的 dashboard bucket 快路径——该路径 p95 恒为 0）；两者仍由 `alert_metric` sidekiq 任务每分钟驱动、共用 scope 过滤与 `evaluateRuleValue` 冷却/恢复链；logstore 缺少扩展方法时跳过并告警，不 fire 不 resolve。新增 webhook 事件 `alert.rate_limit_rate` / `alert.latency_p95` 为 additive，既有事件/硬阈值 `budget.exceeded` 语义未变；`provider_auth_error_rate`/`quota_error_rate`/`anomaly_spend` 未实现。
    - 审计与通知：`AlertEvaluator` 触发/恢复以 system actor 写 `audit_logs`（`alert_event.trigger` / `alert_event.resolve`），admin/团队 ack/silence 由 handler 写 `alert_event.ack` / `alert_event.silence`（含 `team_id` 与 `severity`/`acknowledged_*`/`silenced_until` 白名单键，无敏感值）；团队触发通知 active owner/admin（固定模板、target=event ID、link=/member/teams/{id}），admin audience 既有通知保留；静默/ak 不额外写通知避免噪声。团队事件/规则投影不返回 admin webhook channel/delivery endpoint 明细。
    - 团队告警中心授权与范围：仅 `/api/member/teams/{team_id}/alert-events*` 与 `/alert-rules`（复用 D1/D2：owner/admin 可读可 ack/silence，普通 member 403，非成员/跨团队/未知团队 404）；事件严格 `scope_type=team AND scope_id=team_id`，跨团队或 team-scoped VK 事件 id 统一 404；团队规则只读，不开放创建/更新/启停/删除（规则与 webhook channels 仍仅平台管理员）。不新增表/配置/环境变量/后台 ticker。
    - 边界：不做 SMTP/Slack/邮件外部通道（P4b2）、不做外部 usage API 对账（P4c）、不做多管理员 RBAC（P5）、不做通知/告警留存清理；`core/` 未改，因此无 provider-harness 用例变更。
34. **外部通知通道（P4b2）的默认关闭、SecretVar 脱敏、SSRF/TLS 与模板注入边界**：
    - **默认零副作用**：`config.json` 顶层 `notifications` 缺省或 `enabled=false` 时行为与旧版一致：告警扇出不写投递行、不调用外部通知器、不注册 sidekiq 任务/ticker、不发起网络请求；测试发送对 disabled 通道显式返回 `disabled` 并仅写一条 `status=disabled` 的 `event_type=test` 记录（不联网），绝不假成功。配置仅支持 config.json（不存 DB、不提供 API/UI 写入、GET `/api/config` 不序列化 `Config.Notifications`），因此 secret 无需经过任何 API/UI 回传；凭据使用 SecretVar（env/vault/字面量），状态 API 仅暴露 `credential_source`（config/env/vault）与安全元数据，日志/审计/错误均不得出现密码、webhook URL/token；`SanitizeErrorText` 会替换 secret/URL/疑似密钥赋值并截断，`last_error` 入库前脱敏。
    - **启动校验**：禁用通道允许空字段（可暂存配置）；启用 SMTP 必填 host/port(1..65535)/from，校验裸邮箱格式、`reply_to`/`admin_recipients`、用户名需可解析密码、`tls_mode` 仅 `starttls|implicit`；启用 Slack 必填 https 公网 webhook URL；非法配置使主体 `LoadConfig` 返回明确错误且不回显凭据/URL。Schema `additionalProperties:false` 拒绝 `insecure_skip_verify`、`allow_private_network` 等放宽字段。
    - **SMTP 安全**：使用 `net/smtp` + 自定义 TLS 拨号（`core/network.SSRFSafeDialContext` 阻断 loopback/private/CGNAT/link-local/元数据；测试注入 loopback mock dialer + 测试 CA）；`starttls` 默认且强制要求服务器 STARTTLS，`implicit` 用于 465；证书/主机名校验强制开启（无 `insecure_skip_verify`，发送前也拒绝 `InsecureSkipVerify=true`）；模板对规则名/团队名去控制字符/CRLF、脱敏疑似密钥、折叠空白/截断；Subject Q 编码单行、正文 base64、所有 header 二次断言无 CRLF；链接仅站内相对路径白名单（无 query/fragment/token/session）；认证失败/服务器错误仅返回安全阶段/错误码，不含密码或服务器原文。
    - **Slack SSRF/错误**：配置层与发送层双重校验仅 https + 公网主机（含 localhost/metadata 主机名、私有/CGNAT/link-local 字面量拒绝）；生产 HTTP client 使用严格 SSRF dialer、TLS>=1.2、拒绝重定向、不继承环境代理、不提供 `allow_private_network`；网络错误/状态码错误返回固定安全文案，绝不回显 URL、token 或 `url.Error` 原文；响应体仅丢弃读取上限。
    - **异步与重试**：告警评估器 `fanoutExternal` 仅在非静默 firing 时调用（静默期间不投递且不改判定/冷却/恢复）；`extnotify.Service.FanoutAlert` 仅写 queued 行并唤醒 sidekiq（热路径无网络 I/O）；`external_notification_delivery` 使用分区键串行 drain，最多 `max_attempts`（默认 3）次，可重试失败（超时/网络/429/5xx/SMTP 4xx）指数退避写 `next_retry_at`，永久失败直接 `failed`，通道中途禁用则行转 `disabled` 且不联网；仅启用通道时注册 30s 周期补偿 ticker。交易/告警路径的数据库写入沿用 best-effort 风格，单行失败不影响事件持久化/其它通道。
    - **扇出收件人**：SMTP 收件人 = `admin_recipients` +（仅 `scope_type=team`）该团队 active owner/admin 且用户 `status=active` 的邮箱；统一小写/校验/去重/排序，普通成员、removed/邀请中成员、disabled/pending 用户不接收；Slack 收件人为全局配置 webhook（`recipient` 仅存非敏感 channel 标签或 `slack`）。投递表不存 token/完整 URL/请求 payload；`subject/body/link` 仅安全摘要与站内路径；告警事件详情的 `external_deliveries` 仅管理员事件查询层 enrichment（团队投影仍不返回 admin 投递明细）。
    - **边界**：不做多管理员 RBAC/通知回执（P5）、任意自定义 webhook 新协议、告警手动重投界面、P2b 站内通知外部邮件扇出、通知留存清理；既有签名 webhook 投递路径与测试语义保持不变；不改 `core/`。外部 usage API 对账/定时对账由 P4c 实现（见 #35）。
35. **供应商 usage API 客户端与默认关闭定时对账（P4c）的配置、凭据、SSRF、幂等与账务边界**：
    - **默认零副作用**：`config.json` 顶层 `reconciliation` 缺省或 `usage_api.enabled=false` / provider `enabled=false` / `schedule.enabled=false` 时行为与旧版一致：capabilities 仍 `usage_api_available=false` 且页面隐藏 run（E2E 回归保持）、run 仅写 pending/unsupported 批次、不注册 schedule job/ticker、不发起任何 provider 网络请求；不新增必需环境变量。配置仅 config.json（不存 DB、不提供 API/UI 写入、GET `/api/config` 不序列化 `Config.Reconciliation`），凭据用 SecretVar（字面量/env/vault），capabilities/status 仅暴露 `status`/`configured`/`credential_source`/`custom_base_url`，绝不返回 key 明文或 env 变量名；日志/审计/批次 notes/错误均为安全摘要或脱敏文本（Authorization/Bearer/api_key/sk- 模式脱敏，禁回显响应体/URL）。
    - **配置与启动校验**：`reconciliation.usage_api.{enabled,openai,anthropic,deepseek}`，per-provider `{enabled, api_key, base_url?}`；全局与 provider 开关同时为真且 api_key 解析非空才可用（同时启用需至少一个 provider）。`reconciliation.schedule.{enabled, interval_seconds(60..604800, 默认 21600), period("previous_month")}`；schedule 启用需 usage_api 启用且至少一个可用 provider。启用状态下非法字段/缺失凭据/非 https 或内网 `base_url` 使 LoadConfig 启动失败且错误不回显凭据/URL；禁用状态允许暂存字段。Schema `additionalProperties:false` 拒绝 `allow_private_network` 等未知放宽字段。
    - **HTTP/SSRF/解析**：默认端点 openai `https://api.openai.com/v1/organization/costs`（Bearer，unix start/end），anthropic `https://api.anthropic.com/v1/organizations/cost_report`（x-api-key + anthropic-version，RFC3339 starting_at/ending_at），deepseek `https://api.deepseek.com/v1/billing/usage`（Bearer，start_date/end_date）；默认 HTTP client 使用 `core/network.SSRFSafeDialContext` 严格拨号（loopback/private/CGNAT/link-local/元数据阻断）、TLS≥1.2 证书校验、拒绝重定向、不继承代理；`base_url` 覆盖仅允许 https+公网主机（测试通过注入 `http.Client` 访问 loopback mock，不削弱生产默认）；单次超时 15s、可重试错误（超时/网络/408/429/5xx）最多重试 2 次（指数退避）；4xx 分类 auth/not_found/invalid_request 不重试；响应体上限 1MiB；仅 USD，非 USD 币种直接拒绝错误 `unsupported_currency`（不做 FX）；响应解析为每模型聚合（缺模型归 `*`），摘要仅记录 provider/records/total_usd 安全文本。
    - **run/schedule 幂等与账务口径**：配置可用时 `POST /api/reports/reconciliations/run` 真实拉取 provider 账单；已有 matched/applied 批次幂等跳过且不再调用 provider；pending/error/unsupported usage_api 批次按 (provider, period) 复用 `ReplaceReconciliationItemsTx`（保留 batch id 与已捕获网关侧，不产生重复批次）；真实 client 失败写 status=error 批次（保留网关侧、provider_cost=0、delta=-gateway、notes 为脱敏 `usage API request failed: ...`）供手工重跑或发票/手工补齐（`error_summary`/message 脱敏、`requires_invoice_upload=true`）；无凭据/未配置 provider 保持 pending（provider not configured 说明），非首批 provider 保持 unsupported; preview/apply 语义不变（仅校准 actual 侧 datasheet、不改 `standard_prices`、重复 apply 409、ratio 5× 上限、24h sync 保留校准）。调度 `reconciliation_schedule` 静态注册仅在启用且至少一个可用 provider 时发生，ticker 首个 tick 在间隔后（不阻塞启动/不同步联网），默认账期 `[上月1日00:00Z, 当月1日00:00Z)`；确定性 job id `reconciliation-schedule-YYYY-MM` 多节点去重 + 分区键 `reconciliation_schedule` 串行；同一 period matched/applied/pending 跳过（不调用 API），error/unsupported 复用并重试；按 provider 串行、单个失败写 error 批次/结果摘要但不阻塞其他 provider，job 返回 partial_success 而非整体失败；定时/手动 run 写审计（`reconciliation.schedule_run` system actor / `reconciliation.run` admin；仅 provider/status/source/batch_id/outcome/脱敏 reason，无凭据/原始账单明细）；capabilities 的 `schedule.last_run` 为进程内安全元数据（重启清空）。
    - **边界与遗留**：不做多币种/FX 换算、不做价簿 actor/reason 字段迁移与对账结构化快照表（仍留后续）、不做 UI/API 写凭据（仅 config.json/env）、不改 `standard_prices`、不改 `core/`（无 provider-harness 变更）；定时对账默认关闭；`reconciliation_schedule` 失败/耗尽沿既有 sidekiq MaxAttempts，同一 period 确定性 job id 使失败后自动重排需靠人工 run 或下一自然月；error 批次在 scheduler 启用时会在每个调度周期重试同一 provider；团队不可配置/查看 usage API 凭据或 schedule。

36. **多管理员 RBAC / 登录安全 / 会话 / TOTP 的地雷与边界（P5a）**：
    - **兼容与身份解析**：既有 `AuthConfig` 用户名/密码登录继续可用且视作 platform-admin；legacy admin session 的 `sessions.user_id` 为 NULL，**不**计入 `admin_users` 最后一名 platform-admin 守卫。`admin_users` 会话写入 `kind=admin,user_id=admin_user.id`，中间件每次请求 `GetSession` + 查 `admin_users` 校验 `status=active` 与角色（不缓存），因此禁用/删除/重置密码即时失效：`UpdateAdminUserWithPlatformAdminGuard` 在 status=disabled 时同事务删 `kind=admin AND user_id=?` 会话，`DeleteAdminUser` 与 reset-password 同样撤销；重新启用不复活旧 session。legacy 配置管理员不能通过 `POST /api/session/2fa/*` 开启 TOTP（409，提示创建 admin_users 账号并登录）；`/api/session/password` 对 legacy 返回 409（请走安全设置页改 AuthConfig）。admin_users-only 部署（AuthConfig 为 nil）由 `is-auth-enabled`/login 动态识别 active admin_users 允许登录；若 AuthConfig 显式 `is_enabled=false` 则维持全开放认证绕过语义。
    - **RBAC 默认拒绝与例外**：集中映射在 `transports/celer-route-http/handlers/admin_rbac.go`，`AuthMiddleware.completeAdminAuth` 在认证成功后统一执行 method+path 判定（GET/HEAD/OPTIONS 读，其余写）。角色矩阵：platform-admin 全部；operator = infrastructure/governance/observability/alerting 读写 + finance/users/security/audit 只读（不可改价簿/对账、不可改用户、不可改 config/安全、不可管理 admin-users）；finance = finance 读写 + 其余只读（不可改 providers/管理员/安全）；auditor = 仅 observability/finance/audit/alerting 只读（其他域 403，全部写 403）。**未知 admin 端点仅 platform-admin 可访问**（非 platform-admin 一律 403，新增端点需同步补域名映射与矩阵测试）；write 分类对非 GET/HEAD/OPTIONS 一律收紧。self-service `/api/session/*`（logout/me/password/2fa/ws-ticket）对已认证管理员始终允许；`/api/sessions*` 路由 RBAC 放行但 handler 强制作用域（非 platform-admin 仅能列出/撤销 `kind=admin AND user_id=自己` 的会话，跨用户/成员会话 403；platform-admin 可撤销任意 admin/member 会话）；`/api/config` GET 与 `/api/session/me` additive 返回 role/permissions（不含敏感值）；whitelisted public 路径（login/login-2fa/is-auth-enabled/health/assets/临时 token scope）在 RBAC 前短路，不误判。admin_users 管理操作与 2FA/会话撤销写 `audit_logs`（actor_role 白名单字段），密码/secret/TOTP 码/备份码绝不落日志或审计。
    - **登录限流边界**：`LoginRateLimiter` 纯进程内存（按归一化账号标识+TCP peer IP，`admin`/`member` 两套前缀隔离；默认 15m 窗口 5 次失败锁 15m，后续连续触顶按 2× 指数退避封顶 1h，成功清零；429 带 `Retry-After`，锁定前/不存在账号与密码错误统一 401/相同消息，避免枚举；非存在账号执行 dummy bcrypt 比较降低时序差异）。**单节点生效**：多节点不共享状态、重启清空；不持久化失败计数；公网部署仍须在网关/反向代理层做登录限流（见官网 `login-rate-limiting` 文档）。admin 登录的 TOTP challenge 也是内存状态（5m TTL、单次消费、重启失效），不落库；密码正确后先清一次密码失败计数再进入 TOTP 失败计数（共用账号+IP key）。
    - **TOTP 语义**：`framework/auth/totp.go` 标准库 HMAC-SHA1 6 位 30s ±1 window（RFC 6238 测试向量覆盖）；secret 存 `admin_users.totp_secret_encrypted`（启用 encryption key 时经表中 BeforeSave/AfterFind 加密、纳入 `sensitiveTables`/startup re-encrypt，未启用 key 时沿用项目既有明文存储模式）；`setup` 返回 secret/otpauth URI 一次（已启用时 409，先 disable 再重绑），`enable` 校验 code 后生成 8 个备份码并**只返回一次**明文，DB 只存 SHA-256 哈希 JSON；备份码单次消费（消费后移除哈希并保存）；`disable` 需当前密码 + 当前 TOTP 或未用备份码；登录 TOTP 正确/备份码正确才建正式 session，错误计入同一限流；审计 action `admin_user.*` 不含 secret/码/密码。
    - **边界**：不做 OIDC/SSO/SAML/LDAP（留后续）；不做 member TOTP/2FA（成员仍只有密码+限流）；不做持久化登录失败计数/多节点共享限流/TOTP challenge 持久化；不做 API key scope/IP allowlist；不改 `core/`（无 provider-harness 变更）。

37. **P5b 审计团队只读 / CSV 导出 / 留存清理 / 覆盖补漏 / 轻量密钥治理的地雷与边界**：
    - **团队审计授权与强制范围**：`GET /api/member/teams/{team_id}/audit-logs` 与 `/audit-logs/{id}` 挂在团队工作台路由、复用 `resolveTeamWorkspaceAccessFor` + `requireTeamManager`（owner/admin 200；active member 403；非成员/跨 team/invited/removed/未知团队 404 折叠；缺少 member session 401）。列表查询把 `params.TeamID` 强制覆盖为 path 解析出的 `team_id`，客户端 query `team_id` 一律忽略；详情用 `GetAuditLogByID` 后校验 `row.TeamID == path team_id`，跨团队/全局(`team_id=NULL`)/不存在统一 404。团队端点不提供 CSV 导出（仅 admin 导出）。
    - **CSV 导出安全边界**：`GET /api/audit-logs/export.csv` 注册在 `/api/audit-logs/{id}` 之前，复用同一套过滤参数（action/actor_type/actor_id/actor_email/target_type/target_id/team_id/时间窗/`start`/`end` 别名）；固定导出 14 列（`id, created_at, actor_type, actor_id, actor_email, action, target_type, target_id, team_id, summary, before_json, after_json, request_id, ip`），只读既有白名单字段，不新增列；每格经 `csvSafeCell` 对 `= + - @`/tab/CR（含前导空白后）加 `'` 前缀防公式注入；响应 `text/csv; charset=utf-8` + `Content-Disposition: attachment; filename="audit-logs-YYYYMMDD.csv"`；按 `auditExportBatchSize=500` 分批查询，总量上限 `maxAuditExportRows=10000`（超限设置 `X-Audit-Export-Truncated: true` 且停止继续拉取）；过滤非法时间仍返回 400。RBAC `resolveAdminDomain("/api/audit-logs/export.csv")` 命中 `audit` 域，GET 视为读，POST 等写方法仍拒绝。
    - **留存配置默认关闭**：`config.json` 顶层 `audit.retention_days`（默认 0）与 `notifications.retention_days`（默认 0，位于 `notifications` 对象）均为 config.json-only（Go 运行时 `Config.Audit`/`Config.Notifications` 不序列化）；负数启动校验失败；0 = 永不清理。仅当任一值 >0 时 server 在 sidekiq 注册 `audit_retention_cleanup` 并启动 24h ticker（`AuditRetentionJobInterval`，首个 tick 在启动后 24h，不做启动同步清理）；默认配置下不注册 handler、不启 goroutine、零删除副作用。手动 `EnqueueAuditRetentionCleanupNow` 在 disabled 时返回错误。
    - **分批删除与方言兼容**：ConfigStore 新增 `DeleteAuditLogsBefore(ctx, before, limit)` 与 `DeleteNotificationsBeforeBatch(ctx, before, limit)`（同步更新 `MockConfigStore`）；实现先按 `created_at < cutoff ORDER BY created_at, id LIMIT n` 选 id，再 `DELETE WHERE id IN (...)`，每批默认 500、上限 5000，避免 PostgreSQL 不支持 `DELETE ... LIMIT` 与长事务锁。Job 循环直到某批删除数 `< batchSize` 或 0（幂等，不删新行）；Audit 与 Notifications 失败互不阻塞，失败记 `logger.Warn` 并返回聚合错误由 sidekiq 标记失败，不 panic/不崩进程；清理**绝不写审计**（避免自循环），日志仅输出批量计数与 cutoff，不含记录内容。
    - **审计覆盖核对与新增动作**：P1~P5a 已覆盖动作保持（admin_user.* / session.revoke* / team workspace 全部写 / 额度 / 模型策略 / 告警规则与事件 / 通知通道测试 / 自测 / 价簿与对账 / 治理写路径）；P5b 补齐此前仅进程日志或漏写的敏感路径：`member.password_change`（成功与当前密码错误）、`member.logout_all`、`team_member.leave`、`user.disable_vks`、`user.delete`、`invitation.accept`、`invitation.decline`、`alert_rule.test`；补 `handlers/auditcoverage_test.go`（动作清单 + 文件含 `persistAuditEvent` + 白名单禁字段断言）与 `auditAllowedFields` 哨兵测试。注意仍有既有非本阶段范围的管理面写路径（如 config/MCP/provider CRUD 等）未全量迁移到持久化审计，若要求"全写操作持久化"需另立阶段逐项补并同步清单。
    - **价簿/对账 reason 边界**：`PUT /api/reports/standard-prices`、`DELETE /api/reports/standard-prices/{id}?reason=`、`POST /api/reports/standard-prices/sync` 与 `POST /api/reports/reconciliations/run` 请求体支持可选 `reason`；`POST .../reconciliations/{id}/apply` 支持可选 JSON body `{"reason":"..."}`（非空非法 body 返回 400）；reason 写入审计 summary/after 白名单（`reason` 已在白名单内，另有长度截断）。**不改 `standard_prices` 表结构/不加列，不新增对账结构化快照表**；对账 run/apply 审计还带 provider/status/source/period_start/period_end/批次 id/ratio/count 与 actor，不含 usage API 凭据、原始发票行或 provider 账单明细；apply 的 notes 快照语义保持既有实现。
    - **轻量密钥治理边界**：团队概览 additive `expiring_virtual_keys`（窗口 7 天，`expiring_virtual_keys_window_days=7`）汇总团队自有模板 VK 与 `scope_team_id=team` 的成员 VK 中"已过期 / 7 天内即将过期 / 已停用且过期"的项，仅返回 `id/name/owner_type(team|member)/status(expiring_soon|expired|disabled)/expires_at`；不返回 VK 值/provider_configs/keys/config_hash；scope 查询失败降级为空列表并告警，不影响 overview。前端概览新增只读「即将过期 / 已过期密钥」卡片。**不做强制轮换策略、不做 API key scope / IP allowlist、不做自动轮换**。
    - **边界**：不做 OIDC/SSO/SAML/LDAP、不做 member TOTP/2FA、不做多节点共享登录限流/TOTP challenge 持久化、不做多币种/FX、不改 `core/`（无 provider-harness 变更）。

38. **J1 邀请安全与用途拆分（2026-12-27）的地雷与边界**：
    - **用途拆分与旧数据兼容**：`invitations.purpose`（`team_invite`/`password_reset`，默认 `team_invite`）迁移 `add_invitation_purpose_column` 注册到 `configstoreMigrationSteps`（幂等可回滚，旧行回填默认团队邀请）。**旧历史 pending reset 行迁移后默认成为 `team_invite`**：旧 `/invite/{token}` 链接按团队邀请语义处理（对应团队已不存在/无团队时创建邀请流程不再产生孤儿，旧无 team 的 reset 行无法用于重置）；管理员需重新签发新的 `/reset-password/{token}`。团队邀请端点严格拒绝 password_reset token（GET 404 / accept·decline 410 一致不泄露），重置端点严格拒绝 team_invite token（GET 404 / accept·decline 410）。密码重置行 `team_id`/`role_in_team` 为空串，不再写 `role_in_team=member` 语义。
    - **已有账号邀请安全语义**：接受 team_invite 命中已有 active 用户时绝不覆盖 `password_hash`、不撤销既有会话、不允许设置新密码（提交 `password` 直接 400）：必须携带与邀请邮箱匹配的有效 member 会话 cookie（`sessions.kind=member`、未过期、`sessions.user_id == token user_id`）直接接受，或提供正确 `current_password`（bcrypt 校验）接受；缺失/错误/跨邮箱/过期会话均拒绝（400/409 明确错误，不泄露账号枚举）。公开视图返回 additive `existing_account`/`requires_current_password`（仅持 token 者可查公开 GET）与 `accepted_via`；新邮箱/历史 pending 用户仍走设置新密码 + 密码策略路径（并撤销旧 member 会话）；disabled 仍 409 不激活。团队 owner/admin 因此无法借邀请接管已有账号。
    - **最后 owner 与创建状态机**：创建团队邀请校验团队存在（未知/已删 404，admin 与团队工作台同一共享实现）、邮箱规范化/长度/明显非法校验 400、拒绝邀请已是 active 成员（409 引导用成员角色变更）；同一团队+同一邮箱新邀请在 store 事务内吊销旧 pending team_invite，重发也会吊销其它 pending，旧链接接受 410；`AcceptInvitationTx` 若更新 active membership 角色会在同事务执行 `CountActiveTeamOwners` 守卫并映射 409；密码重置完全不触碰 `team_members`，不破坏 owner。
    - **join_team 状态机**：提交校验团队存在（未知 404）；同一用户+团队仅允许一个 pending join_team（handler 预检 409 + store `CreateKeyRequest` 事务兜底 `ErrPendingJoinRequestExists`）；邀请接受同事务将 pending join_team 置为 cancelled（响应/审计记录 `cancelled_key_request_ids`，通知团队 owner/admin），消除审批队列残留与 409 冲突；`removed` 成员重新申请规则不变。
    - **有效过期状态**：`ListInvitations` 计算有效状态：`status=pending` 只返回未过期 pending（排除过期 pending），`status=expired` 同时匹配持久化 expired 与过期 pending，列表视图展示 effective status；公开 GET 既有自动落库 expired 保留；重发仍允许过期 pending（未落库 expired）轮换续期，持久化 expired 仍按终态 409（如需续期请新建邀请）。列表读取不写库。
    - **公开端点限流**：`PublicRateLimiter`（`publicratelimiter.go`，滑动窗口，默认 1 分钟 60 次，可按 action+客户端 IP 注入窗口/阈值/时钟）应用于 `/api/invitations/{token}` GET/accept/decline 与 `/api/password-resets/{token}` GET/accept/decline；超限先于 token 查询返回 429 + `Retry-After`，不泄露令牌/账号存在性；**单节点进程内存边界**：多节点不共享、重启清空，公网部署仍需网关/反代限流。
    - **审计/API/UI**：邀请 create/resend/revoke/accept/decline 与密码重置 create(`user.reset_password_token`)/accept(`user.password_reset_accept`)/decline(`user.password_reset_decline`) 持久化审计，白名单新增 `purpose`/`existing_account`/`accepted_via`/`cancelled_key_request_ids`，禁字段含 `current_password`/`new_password` 等；新增 `/reset-password/$token` 独立页（复用密码策略 schema/行内校验，中英文 locale、data-testid）、`/invite/$token` 已有账号交互（当前密码/会话直接接受/去 `/member` 登录，绝不显示设置新密码表单）、管理员用户页重置链接改为 `/reset-password/<token>`；可复用服务函数 `AcceptTeamInvitation`/`AcceptPasswordReset`（`invitationacceptservice.go`）供 J4 站内接受接入。边界：邮件投递（J2）、站内邀请收件箱/无密码接受 UI（J4）、过期提醒/批量邀请/onboarding（J3）不在本轮；不改 `core/`（无 provider-harness 变更）。
