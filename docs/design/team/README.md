# 团队共享 LLM 套餐 — 现状速查

> 本文件只记录**当前代码的实际情况**，不描述未来设计。行号基于 `feat/team-shared-quota`
> 分支的当前提交，改动后请顺手校正。
>
> 用途：给后续阶段（P1~P4）的实现者一份"哪里已经有什么、哪里还是空的"对照表。

## 1. 数据表一览

| 表（`framework/configstore/tables/`） | 归属纬度 | 关键字段 | 写路径现状 |
| --- | --- | --- | --- |
| `governance_teams`（`team.go`） | 团队 | `customer_id`、`rate_limit_id`、`source_id`、`calendar_aligned`、`budgets` 关系 | 已实现：`/api/governance/teams` CRUD |
| `team_members`（`teammember.go`） | 用户 × 团队 | `(team_id,user_id)` 唯一；`role_in_team`=owner/admin/member；`status`=invited/active/removed；`joined_at` | 已实现两处写入：邀请接受 `AcceptInvitationTx`、`join_team` 审批（`keyrequests.go` approve）。只有 GET 列表，没有成员的独立增删改 API |
| `users`（`user.go`） | 全局成员账号 | `email` 唯一、`password_hash`（邀请接受前为 nil）、`status`=pending/active/disabled、`role`=admin/member | 已实现：邀请接受时创建；`/api/governance/users` 管理 |
| `invitations`（`invitation.go`） | 团队邀请 | `team_id`、`email`、`token` 唯一、`role_in_team`、`status`、`expires_at`、`created_by_user_id` | 已实现：创建/列表/吊销 + 公开接受 |
| `key_requests`（`keyrequest.go`） | 用户 × 团队请求 | `kind`=join_team/extend_quota/add_vk、`status`、`virtual_key_id`、`approved_by_user_id`、`budget_limit` | 已实现：提交/我的/全量/approve/reject；`join_team` 审批会**自动创建 members 行** |
| `governance_virtual_keys`（`virtualkey.go`） | VK（可指 team / customer / user） | `team_id`、`customer_id`、`user_id`、`is_active`、`expires_at`、`budgets`、`provider_configs` | CRUD 已实现；**`user_id` 列没有任何生产写路径**（创建 handler 不收该字段，`UpdateVirtualKey` 的列清单也不含 `user_id`，只有测试直接写表） |
| `governance_budgets`（`budget.go`） | 可挂在 VK / Team / Customer / ProviderConfig / ModelConfig 上 | `max_limit`、`current_usage`、`reset_duration`、`last_reset`、override 字段 | 已实现：CRUD、检查、用后回写 |
| `governance_model_configs`（`modelconfig.go`） | 全局 / VK / 用户 / 团队作用域 | `scope`、`scope_id`、`model_name`、`provider`、`budgets`、`rate_limit_id` | 已实现：scoped 预算/限流检查 |
| `config_keys`（`key.go`） | provider 密钥 | `provider`、`key_id`、`models`、`weight`、`budgets` | 已实现 |

> 注意：任务描述里写的 `model_configs` 实际表名是 `governance_model_configs`。

## 2. 治理检查链（每个请求）

`plugins/governance/main.go` → `EvaluateGovernanceRequest`：

| 步骤 | 位置 | 内容 |
| --- | --- | --- |
| Step 1 | `main.go:1022-1028` | VK 身份（存在/active/过期/provider/model 过滤）＋ VK 级预算/限流层级 |
| Step 2 | `main.go:1030-1048` | Customer 预算（VK 直属 customer，或 VK→team→customer） |
| Step 3 | `main.go:1050-1063` | Team 预算 |
| Step 4 | `main.go:1065-1068` | User 预算 / 限流 / user-scoped model config |

Step 1 的 `EvaluateVirtualKeyRequest` 内部用
`store.collectBudgetsFromHierarchy` 一次性把 **ProviderConfig → VK → Team → Customer**
整条预算链拿出来做检查（见下一节），所以 Step 1 被跳过时，这条链上的所有预算检查
就一起消失了；Step 2/3 只会再单独复查 customer / team 预算。

`main.go:1026` 的现状：

```go
skipVKBudgetLimit := evaluationRequest.UserID != "" || skipBudgetsAndRateLimits
```

## 3. 预算扣费/检查的收集顺序

`plugins/governance/store.go:3439` `collectBudgetsFromHierarchy(vk, provider)`：

`ProviderConfig（仅当前 provider）→ VK 自身 budgets → Team budgets（经 vk.TeamID）→ Customer budgets（VK 直属或经 team）`

结果按 entity 分组成 `EntityWiseBudgets`（key 为 `provider名` / `"VK"` / `"Team"` / `"Customer"`），
交给 `CheckBudget` 逐条比较 `current_usage >= EffectiveMaxLimit()`。
PostLLMHook 之后的使用量回写用的是同一套顺序（`ProviderConfig → VK → Team → Customer`）。

## 4. 已实现 / 未实现

| 能力 | 状态 | 负责阶段 |
| --- | --- | --- |
| Team / Customer / User / VK / ProviderConfig / ModelConfig 预算与限流的结构、CRUD、检查 | ✅ 已实现 | — |
| 团队 CRUD、成员列表、邀请、成员登录（`/api/member/*`） | ✅ 已实现 | — |
| `join_team` 审批自动建 membership | ✅ 已实现 | — |
| 成员请求（`key_requests`）提交与审批 | ✅ 已实现（审批不自动建 VK） | — |
| 团队成本报表：summary/trend/details/forecast/cost-by-vk | ✅ 已实现 | — |
| `cost-by-member` 按 team 过滤 | ✅ 已在 P0 修复（此前返回全站排行） | P0 |
| 预算"归属人不得绕过检查"的护栏测试 | ✅ 已加（`budgetUserAttribution_test.go`，`budgetguard` tag，红） | P0 |
| VK 的 `user_id` 注入到 `EvaluationRequest.UserID` | ❌ 未实现（`PreLLMHook` 恒写 `UserID: ""`） | P1 |
| `main.go:1026` 在 `UserID != ""` 时跳过 VK 预算层级 | ❌ 缺陷，待修 | P1 |
| 日志行携带成员 / 套餐归属信息 | ❌ 未实现 | P1 |
| 团队共享套餐的配额模型 / 结算 / UI | ❌ 未实现（本表不展开设计） | P2~P4 |
| `governance_virtual_keys.user_id` 的创建/更新写路径 | ❌ 未实现（列已建模） | P3 |

## 5. 地雷清单（改动前必读）

1. **`main.go:1026`**：`skipVKBudgetLimit := evaluationRequest.UserID != "" || ...`
   —— 只要 `EvaluationRequest.UserID` 非空，Step 1 就跳过 VK 限流与整条
   ProviderConfig → VK → Team → Customer 预算链。OSS 当前 `PreLLMHook` 恒传空
   `UserID`，所以该分支从未触发；P1 一旦注入 user 归属，相关预算会静默失效。
   `budgetUserAttribution_test.go` 就是这条护栏。
2. **`governance_virtual_keys.user_id`**：`/api/member/virtual-keys*` 与
   `/api/member/usage` 都按 `user_id` 过滤，但该列没有被任何生产写路径写入，
   因此成员门户当前看不到任何 VK。别把它当成已经在用的归属列。
3. **`cost-by-vk` 仍然先查全站 team 排行再在内存里筛 team**（P0 有意保持原行为），
   与已修复的 `cost-by-member` 不同，它的查询本身没有 team 过滤。
4. **`key_requests` 审批不是纯状态翻转**：`join_team` 通过时会创建 active
   `team_members` 行（`keyrequests.go` 的 `approve`），申请者立即获得团队访问权。

## 6. 已知风险 / 待观察项

- **存量数据风险**：P3b 起，新增或更新团队归属 VK 时必须显式列出 provider key（禁止 `allow_all_keys`）。但 P3b 之前创建的 team-owned VK 可能仍为 `allow_all_keys=true`，其流量会回落到全局 provider key 池（跨团队消耗）。运维侧应通过 `GET /api/governance/virtual-keys?scope_team_id=<id>` 或按团队筛选逐一排查并补齐。P4 将提供批量检测/迁移入口。
