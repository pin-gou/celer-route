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
| `users`（`user.go`） | 全局成员账号 | `email` 唯一、`password_hash`（邀请接受前为 nil）、`status`=pending/active/disabled、`role`=admin/member | 已实现：邀请接受时创建；`/api/governance/users` 管理（编辑资料/角色、重新启用、停用、重置密码令牌、删除级联）；成员自助 `PUT /api/member/me`、改密码、退出所有设备 |
| `team_members`（`teammember.go`） | 用户 × 团队 | `(team_id,user_id)` 唯一；`role_in_team`=owner/admin/member；`status`=invited/active/removed | 已实现：邀请接受 `AcceptInvitationTx`（可授予 owner/admin/member）、`join_team` 审批（只建 member）、角色修改（owner/admin/member）、移除（软删）、成员自助退出团队 `DELETE /api/member/teams/{team_id}`（软删 + 停用团队作用域 VK）；约束：最后一名 active owner 不可降级或移除（409） |
| `invitations`（`invitation.go`） | 团队邀请 | `team_id`、`email`、`token` 唯一、`role_in_team`、`status`、`expires_at`(7d)、`created_by_user_id` | 已实现：创建/列表/吊销、重发（轮换 token + 续期 7d）、公开拒绝 `POST /api/invitations/{token}/decline`、公开查询 + 接受；公开视图返回 `team_name` |
| `key_requests`（`keyrequest.go`） | 用户 × 团队请求 | `kind`=join_team/extend_quota/add_vk、`status`=pending/approved/rejected/cancelled、`virtual_key_id`、`approved_by_user_id`、`budget_limit`、`decision_note` | 已实现：提交/我的/全量/approve/reject + 成员撤回 `POST /api/member/key-requests/{id}/cancel` |
| `governance_virtual_keys`（`virtualkey.go`） | VK（归属：team / customer / user，三者互斥；另可带 `scope_team_id` 继承团队治理） | `team_id`、`customer_id`、`user_id`、`scope_team_id`、`is_active`、`expires_at`、`last_used_at`、`budgets`、`provider_configs` | 已实现：管理面 CRUD（含 `user_id` / `scope_team_id`）＋成员自助 `POST /api/member/virtual-keys`、轮换 `POST /api/member/virtual-keys/{id}/rotate`、停用 `POST /api/member/virtual-keys/{id}/disable` |
| `sessions`（`sessions.go`） | admin / member 登录会话 | `token`、`kind`=admin/member、`user_id`（成员会话归属，可空，迁移 `add_session_user_id_column`）、`expires_at` | 已实现：admin 登录 + member 登录；成员登录写入 `user_id`，改密码与退出所有设备按 `kind=member AND user_id=?` 撤销 |
| `governance_budgets`（`budget.go`） | 可挂在 VK / Team / Customer / User 作用域模型配置 / ProviderConfig / ModelConfig 上 | `max_limit`、`current_usage`、`reset_duration`、`last_reset`、override 字段 | 已实现：CRUD、检查、用后回写 |
| `governance_model_configs`（`modelconfig.go`） | 全局 / VK / 用户 / 团队作用域 | `scope`、`scope_id`、`model_name`、`provider`、`budgets`、`rate_limit_id` | 已实现：scoped 预算/限流检查；成员额度落在 `scope=user` + wildcard `model_name` 上 |
| `team_model_policies`（`teammodelpolicy.go`） | 团队 × provider 模型策略 | `allowed_models`、`blacklisted_models`（黑名单优先；空白名单=全禁） | 已实现：管理面 CRUD + 请求门禁 + `/v1/models` 收窄 |
| `config_keys`（`key.go`） | provider 密钥 | `provider`、`key_id`、`models`、`weight`、`budgets` | 已实现；凭证轮换 `POST /api/providers/{provider}/keys/{key_id}/rotate` |

### 分账 / 告警

| 表 | 作用 | 写路径现状 |
| --- | --- | --- |
| `standard_prices`（`standard_price.go`） | 版本化标准价簿，`(provider, model, effective_from)`，`model="*"` 为 provider 默认行，USD | 已实现：`/api/reports/standard-prices` CRUD / sync / preview |
| `team_pricing_profiles`（`team_pricing_profile.go`） | 团队定价档：`mode`=standard/actual，`margin_multiplier ≥ 1` | 已实现：`/api/reports/team-pricing-profiles` |
| `billing_reconciliations`（`billing_reconciliation.go`） | 对账批次：供应商 usage API / 发票 / 手工，对比 Σactual 与供应商账单 | 已实现：reconciliation run/preview/apply（事务）＋ sidekiq job |
| `alert_rules` / `alert_events`（`alertrule.go` / `alert_event.go`） | 告警规则与触发事件 | 已实现：`/api/alert-rules`、`/api/alert-events`；软阈值走 `AlertEvaluator`，硬阈值走 sidekiq 异步投递 |
| `budget_snapshots`（`budgetsnapshot.go`） | 每小时预算采样，用于耗尽时间预测 | 已实现：`budgetsnapshotjob` + `/api/governance/budgets/{id}/projection` |

> 注意：任务描述里写的 `model_configs` 实际表名是 `governance_model_configs`。

## 2. 治理检查链（每个请求）

`plugins/governance/main.go` → `EvaluateGovernanceRequest`：

| 步骤 | 内容 |
| --- | --- |
| 解析 | 解析 VK；若 VK 有 `user_id`，写入 `EvaluationRequest.UserID`，并把 `BifrostContextKeyGovernanceUserID` 发布到上下文（供日志/遥测归因） |
| Step 1 | VK 身份（存在/active/过期/provider/model 过滤）＋ VK 级预算/限流层级 |
| Step 2 | Customer 预算（VK 直属 customer，或经 `EffectiveTeamID` 解析到团队所属 customer） |
| Step 3 | Team 预算（`EffectiveTeamID`：owned `team_id` 优先，其次 `scope_team_id`） |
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
| 成员门户路由与入口 | ✅ 已实现：成员登录 `/member`（已登录重定向 `/member/home`）；成员门户 `/member/home`、`/member/keys`、`/member/usage`、`/member/setup-guide`、`/member/requests`、`/member/settings`；邀请/重置密码接受页 `/invite/$token`；管理员审批队列 `/workspace/governance/key-requests`；旧成员门户路径已移除（不做旧路径重定向） |
| `join_team` 审批自动建 membership | ✅ 已实现（固定创建 `member`，不提供 owner/admin 分配路径） |
| 团队 owner 角色（分配 / 约束 / 展示） | ✅ 已实现：邀请与成员角色更新可授予 owner，最后一名 active owner 不可降级/移除（409），管理端与成员端角色本地化展示；**仅分配/约束/展示**，成员端 owner 管理团队权限不在本轮 |
| 成员请求（`key_requests`）提交与审批 | ✅ 已实现（成员 `/member/requests` 支持 join_team / extend_quota / add_vk 提交与撤回 pending；管理员在 `/workspace/governance/key-requests` 审批；`extend_quota` 审批时自动落用户作用域预算并热加载；`add_vk` 不自动建 VK，管理员手动建） |
| 成员自助账户 | ✅ 已实现：改显示名 `PUT /api/member/me`、改密码 `POST /api/member/me/password`（旧会话失效需重新登录）、退出所有设备 `POST /api/member/me/logout-all`；`/member/settings` 提供表单 |
| 成员团队自助 | ⚠️ 部分已实现：后端 `GET /api/member/teams`（可加入团队选择器使用）与 `DELETE /api/member/teams/{team_id}`（退出团队）已实现；成员门户暂无「退出团队」按钮（留作后续） |
| 成员自助虚拟密钥管理 | ✅ 已实现：`/member/keys` 自助创建（继承团队共享配置）、轮换密钥值（仅返回一次新值、旧值立即失效）、停用；列表显示可读团队名 |
| 管理端用户管理 | ✅ 已实现：用户列表/详情可编辑显示名与角色（admin/member）、重新启用 disabled 用户；停用 / 停用 VK / 删除差异有文案说明 |
| 团队成本报表：summary/trend/details/forecast/cost-by-vk/cost-by-member | ✅ 已实现（`cost-by-member` 按 team 过滤；`cost-by-vk` 仍内存过滤，见地雷 #5） |
| VK 的 `user_id` 注入到 `EvaluationRequest.UserID` | ✅ 已实现（`PreLLMHook` 从 VK 归属填充） |
| `main.go` 在 `UserID != ""` 时跳过 VK 预算层级 | ✅ 已修复，带回归测试 |
| 日志行携带成员归属 | ✅ 已实现（`user_id`；`user_name` 故意留空，报表按 `user_id` join） |
| 团队共享套餐的配额模型 / 结算 / UI | ✅ 已实现（成员额度 = user 作用域模型配置预算；标准价簿 + 团队定价档 + 报表；成员门户） |
| `governance_virtual_keys.user_id` 的创建/更新写路径 | ✅ 已实现（管理面 CRUD + `POST /api/member/virtual-keys`） |
| 成员自助创建 VK（继承团队套餐） | ✅ 已实现 |
| 团队模型策略（D6 ACL）与 `/v1/models` 同步收窄 | ✅ 已实现 |
| Provider key 凭证轮换 | ✅ 已实现 |
| 分账闭环（价簿 / 网关盈亏 / 对账 / 缓存节省 / 闲置 key / 预算预测） | ✅ 已实现 |
| 告警闭环（规则 / 事件 / 通知 / 投影） | ✅ 已实现（`cache_miss_rate` 指标为 P1，创建即 422） |
| 存量 `allow_all_keys` 团队 VK 的批量迁移 | ❌ 未实现（刻意只提供只读排查端点，修复需逐 key 显式列 key） |
| 团队 `cost-by-vk` 的 SQL 级 team 过滤 | ❌ 未实现（先查全站排行再内存筛 team） |
| 成员端 owner 管理团队（授权端点） | ❌ 未实现（本轮只补齐 owner 分配/约束/展示） |

## 5. 地雷清单（改动前必读）

1. **`key_requests` 审批不是纯状态翻转**：`join_team` 通过时会创建 active `team_members` 行
   （申请者立即获得团队访问权）；`extend_quota` 通过时若带 `budget_limit + reset_duration`，
   会调用 `applyMemberQuota` 写入用户的 wildcard 模型配置预算——它会**删除该模型配置上其余 budgets，
   只保留/更新一个**，不是累加（保留现有单预算语义）。`add_vk` 仍由管理员单独建 VK，审批记录只回填 `virtual_key_id`。
   成员只能撤回自己的 `pending` 申请，已终态返回 409；非本人/不存在折叠为 404。
2. **`TeamID` / `CustomerID` / `UserID` 三者互斥**：创建/更新时若同时给出会被拒。
   `scope_team_id` 是治理归属（继承团队预算/模型策略），与 owned `team_id` 相互独立；
   创建团队归属 VK 时两者若同时给出且不相等会被拒。`EffectiveTeamID()` 优先 owned `team_id`，其次 `scope_team_id`。
3. **团队治理 VK 禁止 `allow_all_keys`**（创建/更新时校验）：否则流量会回落到全局 provider key 池、跨团队消耗。
   存量租户已有的 `allow_all_keys=true` 仍可运行，启动/加载时会告警，并通过
   `GET /api/governance/virtual-keys/unsafe-team-keys` 排查。
4. **成员自助建 VK 的身份来源**：一律取自 member session
   （`BifrostContextKeyMemberUserID`），请求体里的 `user_id` 从不被信任。
5. **`cost-by-vk` 仍然先查全站 team 排行再在内存里筛 team**（查询本身没有 team 过滤），
   与已按 team 过滤的 `cost-by-member` 不同。
6. **成员额度只在 `scope=user` + wildcard `model_name` 这一条模型配置上表达**；
   若要扩展到按模型分别限额，需要改 `applyMemberQuota` 的单预算假设。
7. **`budget.exceeded` 硬告警与软阈值告警走两条路径**：软阈值在请求热路径内联评估（规则有进程内 TTL 缓存，
   写规则后需失效缓存）；硬告警记录 `alert_event` 后交给 sidekiq 异步投递，不阻塞 402 响应。
8. **最后一名 active owner 守卫**：成员角色更新与移除都在事务内统计 active owner（invited/removed 的 owner 不计入），
   目标为最后一名 active owner 时返回 409；`join_team` 审批永远只建 `member`，不会绕过 owner 分配路径。
9. **成员自助 VK 的密钥值只返回一次**：创建与轮换响应才带明文 `value`，列表/详情只返回 `id`、`name`、
   `team_name` 等元数据；轮换后旧值立即失效（数据库更新 + `ReloadVirtualKey` 刷新内存态），停用后密钥立即停用并从成员列表隐藏且不可在成员端重新启用。
10. **成员会话撤销依赖 `sessions.user_id` 列**：改密码 / 退出所有设备只删除 `kind=member AND user_id=当前用户`
    的会话；迁移 `add_session_user_id_column` 之前创建的旧会话 `user_id` 为 NULL，无法按用户撤销，最长 30 天自然过期。
    本计划不新增管理员强制踢出成员会话的端点。
11. **成员端点与管理端会话隔离**：`/api/member/*` 只接受成员会话 cookie（`bf_member_session`），admin cookie 不满足；
    反之 member cookie 不能访问管理端点。登录/邀请接口失败不触发全局跳转，401 分流按当前路径判定。
12. **`/api/member/me` 的 `teams` 只返回 active 状态成员关系**，并解析可读 `team_name`（同时带 `id`/`name`/`role` 与原始 `team_id`/`role_in_team` 别名）；
    已退出/已移除的团队不会出现在成员门户团队列表里，要重新加入需走 `join_team` 申请。

## 6. 已知风险 / 待观察项

- **存量数据风险**：新增或更新团队归属 VK 时已禁止 `allow_all_keys`，但更早创建的 team-owned VK
  可能仍为 `allow_all_keys=true`，其流量会回落到全局 provider key 池（跨团队消耗）。
  运维侧应通过 `GET /api/governance/virtual-keys/unsafe-team-keys`（可按 `team_id` 过滤）
  逐一排查并补齐显式 provider key 列表；批量写迁移被刻意不提供。
- **加密启动守卫**：未配置 `encryption_key` 且 `allow_plaintext_storage=false` 时服务拒绝启动；
  存量明文数据用 `celer-route-admin admin re-encrypt --confirm` 迁移。
- **成员 `user_name` 不落日志**（只落 `user_id`）：报表基于 `user_id` 归因；
  若未来需要在日志列表直接展示姓名，需补解析且注意热路径开销。
- **旧成员会话的撤销盲区**：`sessions.user_id` 列上线前的成员会话为 NULL，成员改密码/退出所有设备时不会被删除，
  最长 30 天自然过期；如需立即全部失效，需要单独的存量迁移或运维清理脚本。
