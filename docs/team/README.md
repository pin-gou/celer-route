# 团队共享 LLM 套餐 — 业务目标与业务流程

> 本文档描述「团队 / 成员 / 分账 / 告警」这一组能力想要达成的**业务目标**与**端到端流程**，
> 不展开实现细节。数据表结构、治理检查链与现状对照见 [`./status.md`](./status.md)。
> 管理端侧边栏/命令面板/面包屑与成员门户导航的信息架构、本地偏好、验收护栏与维护约定见
> [`./status.md`](./status.md) 第 7 节；面向用户的说明见官网 `website/docs/features/navigation.mdx`。

## 一句话目标

把 celer-route 从“一个管理员 + 一堆全局虚拟密钥”的单租户网关，演进为
**多团队、多成员共享 LLM 套餐、按人/按团队结算并能提前预警**的成本治理平台。

五个目标连成一条链：

**人能进来（身份）→ 团队能共享套餐（配额）→ 成本能分得清（分账）→ 异常能提前知道（告警）→ 这一切能安全运营（加固）。**

---

## 目标 1：身份与成员体系——从「一把密码」到「可入离职的人」

### 要解决的问题

原来只有 dashboard admin 一个登录态：虚拟密钥无法归属到人，成员离职只能手工停一堆 key，
成本报表也只能算到 key。

### 业务模型

| 对象 | 含义 | 关键设计 |
|---|---|---|
| `users` | 全局人员账号 | `status` = pending（受邀未设密码）/ active / disabled；`role` = admin / member |
| `team_members` | 人 × 团队 | `role_in_team` = owner / admin / member；`status` = invited / active / **removed（软删，保留历史归因）** |
| `invitations` | 团队邀请 / 独立密码重置令牌 | 7 天 TTL，token 唯一，`purpose`=team_invite（默认）/password_reset 严格隔离；团队邀请绑定团队，密码重置不依赖团队/成员关系 |
| `sessions.kind` | 区分 admin 会话与 member 会话 | 成员登录独立于 dashboard admin |

### 业务流程

```
管理员在团队下创建邀请 (/api/governance/teams/{id}/invitations)
   ↓  校验团队存在/邮箱/非 active 成员；同团队同邮箱旧 pending 自动失效；生成一次性链接 /invite/<token>（7 天有效；列表可再次复制/重发/吊销，被邀请人可拒绝）
   ↓  支持一次提交最多 50 个邮箱的批量邀请（逐项结果、部分失败不回滚已成功项、重复/非法格式/active 成员/权限逐项失败、失败项可重试）
   ↓  配置 SMTP + notifications.public_base_url 时异步发送邀请邮件（收件人仅邀请 email，投递行不存 token/链接/正文；未配置/失败时仍可复制链接手动发送）
   ↓  到期前 48 小时内 sidekiq 每日扫描：已有 active 账号写一次 `invitation.expiring` 站内通知；配置事务邮件时再排队一次 `invitation.reminder` 邮件（SMTP 关闭零投递行/零网络）
被邀请人打开 /invite/<token>：新邮箱/历史 pending 用户设置密码 (/api/invitations/{token}/accept)；
已有 active 账号必须使用匹配的 member 会话或提交当前密码（current_password）接受 ← 绝不覆盖密码/撤销会话；
若邀请邮箱已是 active 用户，创建/重发时另写一条站内通知 invitation.received（link /member/invitations，无 token，按邀请 id 去重）；
成员登录后可在 /member/invitations 收件箱直接接受/拒绝（member session 确认归属，跨邮箱/不存在/用途不符 404 折叠，重复/过期 410）；
事务：建/激活 user + 建 team_members + 取消 pending join_team + 标记 accepted（最后 active owner 守卫 409）
   ↓
管理员「重置密码令牌」(/api/governance/users/{id}/reset-password-token) 生成独立 /reset-password/<token>（password_reset 用途；无团队用户也可用；不改 team_members；接受后撤销 member 会话；配置 SMTP + public_base_url 时异步发送重置邮件并 additive 返回投递状态，始终保留可复制链接兜底）
   ↓
接受邀请成功后展示下一步指引（团队与角色、setup-guide、创建/查看密钥、提交/查看申请、查看模型、成员首页，owner/admin 可进团队工作台；均为固定站内链接）
   ↓
成员独立登录 (/api/member/login，登录页 /member) → 进入成员门户 /member/*
   ├─ 首页 /member/home（账号信息、团队与角色、快捷入口；owner/admin 可见「管理团队」入口）
   ├─ 团队邀请 /member/invitations（发给本人邮箱的团队邀请；接受无需重输密码，拒绝通知创建者/团队 owner/admin）
   ├─ 团队工作台 /member/teams/{team_id}（owner/admin：概览/成员/邀请/申请审批/模型策略）
   ├─ 我的密钥 /member/keys（自助创建 / 轮换 / 停用；密钥值仅创建或轮换时显示一次）
   ├─ 我的申请 /member/requests（join_team / extend_quota / add_vk 提交与撤回）
   ├─ 我的用量 /member/usage（用量与额度水位）
   ├─ 接入指南 /member/setup-guide
   └─ 账号设置 /member/settings（改资料 / 改密码 / 退出所有设备）
   ↓
管理员侧：成员申请审批 /workspace/governance/key-requests / 编辑成员与改角色（owner / admin / member，最后一名 active owner 不可降级或移除）/ 重新启用 / 移除成员（软删）/ 停用账号（级联停用其全部 VK）/ 重置密码（独立 /reset-password/<token>，password_reset 用途）
```

> 成员门户统一使用 `/member/*`（不保留旧路径重定向），管理员审批队列位于「治理 → 成员申请」`/workspace/governance/key-requests`。

### 业务价值

人员可入离职；权限、密钥、成本第一次能落到“人”上，且离职后历史账单仍可归因。

---

## 目标 2：团队共享套餐——「团队买一份，成员各自用，管理员把关」

### 要解决的问题

LLM 预算通常按团队采购（一份套餐 / 一个团队 provider key 池），但用量要按成员区分，
且不能让成员随意消耗到团队之外。

### 业务模型

- **团队套餐模板** = 一个 team-owned 虚拟密钥（带 `team_id`），其 `provider_configs` 携带团队购买的
  provider keys 和允许模型。成员**不直接改**它。
- **成员密钥** = 成员自助创建的 VK：`user_id` = 本人、`scope_team_id` = 团队、`team_id` = nil，
  provider 配置从团队模板复制后按**团队模型策略**（`team_model_policies` 白名单/黑名单，黑名单优先，
  空白名单 = 全禁）收窄。
- **成员额度（个人总额）** = 挂在 `user` 作用域模型配置上的预算（`governance_model_configs` scope=user + wildcard model）；它是**跨所有团队生效的个人总额**，`extend_quota` 批准语义是**覆盖为新总额**（非累加），仍只由平台管理员审批。
- **团队内成员额度**（P2a / D5） = 独立表 `team_member_quotas` 按 `(team_id, user_id)` 一行，仅在本团队生效，由团队 owner/admin 在团队工作台设置/删除；按滚动 UTC 窗口和 actual 成本扣减，与个人总额、团队预算同时生效（任一耗尽即拒 402）；无配额行时完全不改变现状；仅约束 LLM 推理请求（MCP 工具调用不计入）。
- **团队预算/限流**只在 team 级生效，成员派生 VK **不继承**模板 VK / ProviderConfig 的 `budgets` / `rate_limit`（模板只负责团队购买的 provider keys 与模型约束）。
- **身份可信来源**：一律取自 member session（`BifrostContextKeyMemberUserID`），**不信任请求体里的 user_id**。

### 业务流程

① 成员自助建密钥：

```
成员 POST /api/member/virtual-keys
   → 前置预检：GET /api/member/setup-guide team_access[].shared_config_ready
     （团队模板必须派生显式 provider keys；legacy allow_all_keys 模板无可用 keys 时 409 拒绝）
   → 继承团队模板的 provider/模型/keys
   → 按团队模型策略收窄（交集；黑名单优先；空白名单=全禁）
   → 生成归属本人 + scope_team_id 的 VK（明文 value 仅创建/轮换响应返回一次）
成员退出团队（/member/home「退出团队」按钮 + 确认）→ 软删 membership 并停用其该团队作用域 VK（不可在成员端恢复）
```

② 申请—审批闭环（`key_requests`）：

```
成员在 /member/requests（或首页快捷入口）提交 join_team / extend_quota / add_vk
  ├─ 提交校验团队存在（未知 404）且同用户同团队只允许一个 pending join_team（重复 409）；接受邀请会取消 pending join_team
  ├─ join_team 用团队选择器（GET /api/member/teams 只列未加入/removed 团队，invited 已排除）
  ├─ extend_quota：展示当前额度与「申请后的新总额」（覆盖为新总额、非累加、跨所有团队生效），必带 reset_duration
  └─ pending 申请可自助撤回（POST /api/member/key-requests/{id}/cancel）
        ↓
管理员在 治理 → 成员申请 (/workspace/governance/key-requests，支持 status/kind/team_id 服务端筛选) 审批
  ├─ join_team    → 自动创建 active member；若是 removed 成员则在同一事务恢复为 active member（角色 member、
  │                  刷新 joined_at；不自动重新启用旧团队作用域 VK）；invited 返回 409 走邀请接受
  ├─ extend_quota → 弹窗按申请预填 budget_limit + reset_duration；直接批准即写入/覆盖 user 作用域预算并热加载。
  │                  若请求带预算但管理员选择「不发放额度」，仅翻转状态并显式警告（响应 member_quota_applied:false）
  └─ add_vk       → 仍由管理员在管理面单独建 VK（保持“管理员是 VK 生命周期唯一负责人”）：
                     弹窗提供 VK 选择器与预填建 VK 深链（create=1&owner=user&user_id&team_id&scope_team_id），
                     审批后回填 virtual_key_id，审批队列与成员「我的申请」展示关联 VK 名称/ID 形成可追溯审计
```

③ 团队 owner/admin 工作台（`/api/member/teams/{team_id}/*`，P1）：

```
团队 owner/admin 在 /member/teams/{team_id} 管理本团队
  ├─ 成员：列表、改角色（admin 仅 member↔admin，不可触碰/授予 owner；最后 active owner 守卫 409）、移除（软删 + 停用团队作用域 VK）
  ├─ 邀请：创建（7 天一次性链接；admin 不可邀请 owner；校验团队/邮箱/非 active 成员；同团队同邮箱旧 pending 自动失效）/ 批量创建（最多 50 项、逗号/换行多邮箱、逐项结果与失败重试）/ 列表（有效过期状态、`resendable` 与状态筛选；过期但底层 pending 可重发，终态不可重发/吊销）/ 重发 / 吊销；跨团队邀请 404
  ├─ 申请：审批/拒绝本团队 join_team、add_vk（复用 admin 共享状态机）；extend_quota 明确 403 留给平台管理员
  ├─ 模型策略：本团队 team_model_policies CRUD（复用校验/黑名单优先语义）
  ├─ 成员额度：本团队成员 team_member_quotas 列表/设置/删除（仅本团队 active 成员；写入热加载并审计）
  ├─ 审计（只读）：本团队 audit_logs 列表/过滤/详情（强制 team_id=路径团队、跨团队 404、无导出）
  └─ 概览只读：团队名/成员计数/预算水位/模型策略摘要/定价档/共享模板 VK 安全视图（不含 provider key 元数据）
                 + 即将过期/已过期密钥只读提醒卡片（7 天窗口，仅安全字段，不做强制轮换策略）
                 + 成员加入管道卡片（已加入成员/待接受邀请/48h 内即将过期/已过期/待审批 join_team，仅聚合计数并可跳转邀请/申请 Tab）
非成员 / 跨团队一律 404 折叠；普通成员 403；身份只取自 member session
```

④ 成员门户可见性与团队生命周期（只读，不触碰请求热路径）：

```
/member/usage        → 个人总额水位 + 各 active 团队内成员额度水位（team_member_quotas）+ 团队共享预算水位（team_scopes）
                        + 402/403 可能来自个人总额、团队内额度、团队预算或团队模型策略的提示
/member/setup-guide  → 按团队的可用模型约束（team_access）+ 有效模型目录/价格/能力 + provider/model 命名说明
                        + 错误码速查 + 可复制客户端配置片段（OpenAI SDK Python/TS、curl、Claude Code、Cursor）
                        + 跳转 /member/keys 创建/轮换密钥与 /member/logs、/member/models；不返回任何 provider key 元数据
/member/models       → 有效模型清单（按 active 团队共享配置 + 模型策略收窄并跨团队去重；catalog 能力/价格 USD per token）
/member/logs         → 本人日志安全元数据投影（状态/耗时/词元/actual 成本/实际 provider+model/错误摘要/request_id 复制；
                        可按状态、provider、模型、request_id、VK、时间窗过滤；绝不返回 prompt/response payload 或 provider key 元数据）
/member/keys         → active 密钥列表 + 只读「已停用 / 已过期」分区（inactive_virtual_keys；不可在成员端重启用）
                        + 每行「测试密钥」Sheet（短期一次性 temp token 经网关发起固定最小 chat 自测，不回显 VK 值/token）
/member/home         → 团队与角色列表 + 退出团队按钮（确认弹窗）；最后一名 active owner 退出返回 409
团队工作台 /member/teams/{team_id} → 「日志」Tab（团队 owner/admin 可读本团队日志安全元数据 + 7 天健康概览卡片；
                        普通成员 403、非成员/跨团队 404；日志归属过滤与团队成本报表共用 SearchFilters.TeamIDs 语义）
                        + 「账单」Tab（P4a 只读账单：期间选择、standard/actual/billed/delta 卡片、趋势图、
                        按成员/模型/供应商拆分、分页明细、周期对账单月份选择 + CSV 下载、预算/成员额度水位；
                        预算仍按 actual 扣减，账单按标准价簿 × 定价档 margin，USD；接口同挂 D1/D2 团队授权）
```

> 自助排障的安全边界：日志只返回白名单元数据（错误仅 status_code + 固定 category + 通用 message），
> 不触达 payload/provider key 元数据；临时 token 复用 `temp_tokens`，只绑定 VK ID 不含 VK 明文，60s 一次性，
> VK 轮换/停用/退出团队/被移除时联动撤销，签发/使用/失败只写安全审计（无 token/VK 明文）。
> 团队只读账单/周期对账单（P4a）已落地，详见 [`./status.md`](./status.md) 地雷 #32 与官网「团队只读账单与周期对账单」；
> 对账 apply 仍仅平台管理员，playground 模型对比与外部通道不在本阶段范围；
> 团队审计只读（P5b）与即将过期密钥只读提醒已在团队工作台落地（团队侧不含 CSV 导出）。

⑤ 请求时的治理链（每个 LLM 请求）：

```
VK 身份校验
  → VK.user_id 注入 EvaluationRequest.UserID
  → VK.scope_team_id 注入团队上下文
Step1 ProviderConfig → VK → Team → Customer 预算链 / 限流
Step2 Customer 预算
Step3 Team 预算
Step3.5 团队内成员额度（team_member_quotas，team_id × user_id，仅 LLM 推理；无配额行跳过）
Step4 User 预算 / 限流 / user 作用域模型配置（个人总额）
```

`GET /v1/models` 列表与请求门禁共用同一套 `TeamPolicyAllowsModel` 判定，
保证**列表里能看到的 = 请求真能用的**。

### 业务价值

一次团队采购可被 N 个成员安全共享；成员自助但不越权——provider key 范围、模型范围、额度
都由管理员侧策略约束。

---

## 目标 3：分账闭环——算清「网关成本 vs 团队账单」这笔账

### 要解决的问题

日志里的 `cost` 是网关按 datasheet 算出的**实际成本**（actual），但对团队成员收费要按对外
**标准价**（standard）；两者的差额就是网关毛利/亏损。必须有一本可版本化的价簿、一套团队定价档，
以及用供应商官方账单校准价簿的机制。

### 业务模型

| 对象 | 作用 |
|---|---|
| `standard_prices` | 版本化标准价簿：按 `(provider, model, effective_from)`，改价只新增不覆盖（旧 id 复用/重复版本返回 409）；仅未来生效行可删除；`model="*"` 为 provider 默认行；USD 单币种（`fx_rate` 仅历史兼容 no-op）；Sync 支持倍率 + 预览/确认并按 `(provider, model)` 去重跳过已生效版本 |
| `team_pricing_profiles` | 团队特例：`mode` = standard（按价簿 × margin 计费）/ actual（自备账号按实际成本），`margin_multiplier ≥ 1`；无 profile 默认 standard × 1.0；团队详情提供配置 UI，cost 报表按窗口末 `effective_from ≤ end` 取价应用该定价档 |
| `billing_reconciliations` | 对账批次：供应商 usage API（首批 openai / anthropic / deepseek；P4c 默认关闭、config.json SecretVar 凭据、USD-only、SSRF-safe HTTP client）、上传发票 CSV 或手工录入；对比供应商账单与网关 Σactual 算 delta 修正系数；能力状态由运行时推导，无可用 usage API 时页面仍降级为发票/手工并隐藏 run；配置后展示客户端/凭据来源/定时任务安全状态 |

### 业务流程

```
价簿维护  →  standard-prices：新建版本 / 预约 effective_from / Sync 预览确认（跳过已有生效版本）/ 日志影响预览
                ↓ 团队按标准价簿 × 团队定价档 margin 计费（mode=actual 取实际成本）
报表分账  →  cost（standard / actual / billed / delta；按团队/成员/VK/provider 拆分；UTC 窗口与导出；
           │       预算/成员额度仍按网关实际成本扣减，与标准账单边界分列）
           →  gateway-delta（Σactual − Σstandard：负=亏损，正=毛利，附 coverage 覆盖率；accuracy 筛选）
           →  cache-savings（语义缓存节省：窗口视角 + 进程内统计双口径，tracker 可选）
           →  budget-forecast（每小时 budget_snapshots 拟合耗尽时间；展示预算归属与范围筛选）
           →  idle-keys（N 天未用 VK，服务端分页/搜索/仅 active，展示 team/user 归属）
                ↓ 发现偏差
对账校准  →  reconciliation：capabilities（无可用 usage API 时上传发票 CSV / 手工录入，按 (provider, period)
           │                复用同期 pending/error/unsupported usage_api 批次，避免重复批次；
           │                配置 reconciliation.usage_api 后 run 真实拉取 USD 账单，失败写脱敏 error 批次）
           │   → preview（看差异、修正比例、受影响日志）→ apply（事务；按 provider/gateway 比例校准 actual 侧
           │                 datasheet，不改 standard_prices；刷新运行时 pricing cache；24h sync 保留校准系数；
           │                历史日志需运行既有 cost-recalc 重算）
                ↓
           校准后的实际成本回到价本；标准价簿需由管理员另行新建版本调整（对账不会静默改写客户账单）
```

后台任务（sidekiq）：`reconciliationjob` 为可按需内联执行的 run（`POST /api/reports/reconciliations/run`）并提供可注册/入队接口；
`reconciliation_schedule` 定时对账仅在 `reconciliation.schedule.enabled=true` 且存在可用 provider 时注册/运行（默认关闭，无 ticker、无启动同步网络调用；默认上一个完整 UTC 自然月、按 provider+period 幂等、写 system actor 审计）；`budgetsnapshotjob`（每小时采样）、
`idlevkjob`（每 30 分钟扫日志刷新 `last_used_at`）。

### 业务边界（仍未实现 / 刻意延后）

- **预算 vs 账单**：治理热路径预算与成员额度继续按 **网关实际成本（actual）** 扣减；管理端报表与团队 owner/admin 只读账单/周期对账单
  都按标准价簿 × 团队定价档（mode=standard|actual + margin）展示并显式区分 `cost_standard`/`cost_billed`/`cost_actual`/`delta`；
  普通成员的 `/member/usage` 仍只读本人 actual 与额度水位，不开放团队标准账单。
- **团队只读账单边界**：团队作用域端点只复用既有 cost 查询/取价逻辑（SQL 层强制 `TeamIDs=[team_id]`），不返回 provider key 元数据、
  payload 或他团队记录；周期对账单按 UTC 自然月（默认上月），CSV 导出做公式前缀转义；不做多币种/FX、退款/信用额度，也不迁移价簿 actor/reason 审计字段（留后续）；外部供应商 usage API 自动拉取与默认关闭定时对账已由 P4c 落地（仅平台管理员 config.json 管理）。
- **对账只校准 actual 侧**：不静默修改 `standard_prices`；apply 后运行时取价缓存立即刷新，但历史日志成本由既有 cost-recalc 重算。
- **未实现项**：价簿 actor/reason 审计字段与对账结构化快照表（需新增迁移，显式延后）、多币种/FX 换算；外部 usage API 凭据客户端/自动拉取与默认关闭定时对账已由 P4c 落地（见阶段 16）。
- **兼容边界**：旧日志 `cost_accuracy=unknown` 保持历史真实默认值不回填；默认零新增配置/环境变量/数据库迁移。

### 业务价值

团队账单可解释、可审计、可预测；网关盈亏一目了然；闲置密钥可定期清理。

---

## 目标 4：告警闭环——在「花爆了 / 出错了」之前通知到人

### 要解决的问题

原来只有预算耗尽时的 402 拒绝，属于事后；预算预测、软阈值预警、通知投递都没有。

### 业务模型

- 规则 `alert_rules`：范围（global / team / virtual_key / customer / user / model）×
  指标（预算消耗率 `budget_usage_percent`、预算金额 `budget_usage_amount`、消费速率 `spend_rate`、错误率 `error_rate`、限流比例 `rate_limit_rate`（5 分钟 429 比例）、延迟 p95 `latency_p95_ms`；`cache_miss_rate` 暂不支持，创建即 422、UI 隐藏）×
  严重度（`info` / `warning` / `critical`，默认 `warning`）× 阈值方向（仅 `gte` / `lte`）× 启停状态（`enabled` / `disabled`）× 冷却时间 × 通知通道（既有签名 webhook endpoint 通过 `webhook_id` 绑定；告警事件另可扇出到**默认关闭**的 SMTP / Slack 外部通道，不替代 webhook）。
- 事件 `alert_events`：记录触发观测值/阈值/消息、严重度快照与投递状态；**恢复状态以 `resolved_at` 为唯一来源**（无 = firing，有 = resolved，不另设 status 列）；支持运营 `acknowledged_at/by` 与事件级 `silenced_until`；删除规则后历史事件仍可查（orphan 标记）。
- 投递 `webhook_deliveries`：真实投递结果（成功/失败/重试/耗尽）；`alert_events.delivery_status=delivered` 只表示**已入队**，UI 区分「已入队」与真实投递结果。
- 快照 `budget_snapshots`：每小时采样（并支持管理员「立即采样」），用于拟合“预计多久耗尽”与消费速率评估。
- 规则/事件/测试发送写操作与全局列表仍为 admin 面；团队 owner/admin 在团队工作台只读本团队规则并可对本团队告警事件 ack/静默（普通成员 403、跨团队/非成员 404）；投递复用既有 webhook endpoint 订阅（`webhooks[].events` 支持 `alert.budget_threshold` / `alert.spend_rate` / `alert.error_rate` / `alert.rate_limit_rate` / `alert.latency_p95` / `budget.exceeded`）。

### 业务流程

```
① 软阈值（请求热路径 + 指标后台评估）
   治理检查时 AlertEvaluator.EvaluateSoftThresholds
     ├─ budget_usage_percent / budget_usage_amount：请求热路径内联评估（规则进程内 TTL 缓存，写规则后失效）
     ├─ spend_rate / error_rate / rate_limit_rate / latency_p95_ms：alert_metric 后台任务从 budget_snapshots / logstore 5 分钟滚动窗口计算
     → 命中阈值 → 写 alert_event（金额按金额比较、百分比按百分比比较；快照规则 severity）
     → 冷却窗内直接返回且零写入（不写 skipped、不刷新冷却基准）
     → 投递到规则绑定且订阅对应 alert.* 事件的已启用 webhook endpoint（真实结果从 webhook_deliveries 关联）
     → 规则/范围存在未过期 silenced_until 时：仍记录事件并推进冷却，但跳过站内通知、webhook 与外部通道投递（不改变判定/恢复语义）
     → 未静默时可选扇出到已启用的 SMTP / Slack 外部通道：只写 queued 投递行并用 sidekiq 异步发送（有界重试/指数退避，热路径无网络 I/O）
     → 下一次评估指标回落不再命中 → 写 resolved_at 恢复（不重复投递）
     → ack 仅标记运营跟进（幂等、保留首次 actor/时间）；触发/恢复/ack/静默写持久化审计

② 硬阈值（402 budget.exceeded）
   系统级事件，独立于 alert_rules，不写 alert_event、不经 AlertNotificationJob（该死路径已删除）
     → 向订阅 budget.exceeded 的已启用 webhook endpoint 广播
     → 同一 (scope_type, scope_id, budget_id) 60 分钟冷却去重（持续 402 只通知一次）
     → 不阻塞 402 响应

③ 预测与采样
   每小时 budget_snapshot（或管理员在预算预测页/规则详情手动「立即采样」，返回真实 job_id）
     → /api/governance/budgets/{id}/projection（取当前预算窗口内最新 N 条快照）
     → 风险口径：high ≥90% 用量或 ≤24h 耗尽；medium ≥75% 或 ≤72h；rate<=0 也按用量百分比判风险
     → 报表 budget-forecast 与规则详情展示预测/风险/样本数/新鲜度并互链

④ 可查与验证
   管理员事件中心 /workspace/alerting/events（按规则/scope/事件/投递状态/state/severity/acknowledged/时间窗口过滤；orphan 事件可访问）
     → 事件详情展示观测值、严重度、恢复时间线、真实投递结果、ack/静默状态与操作
   管理员规则详情展示最近事件、预算投影与编辑/启停/删除；测试发送按通道真实返回
     delivered / failed / disabled / not_subscribed / endpoint_not_found（不再假成功）
   团队工作台「告警」Tab /member/teams/{team_id}（owner/admin）
     → 仅本团队 scope 告警事件列表/详情（severity/ack/state 过滤）、ack/静默（≤7 天，写审计）、本团队规则只读
     → 普通成员不可见团队告警；非成员/跨团队 404 折叠
```

### 业务边界（仍未实现 / 刻意延后）

- **通道**：既有 webhook endpoint 协议保持不变（签名、SSRF 保护、队列重试与投递历史）；告警事件可选 SMTP / Slack 外部通道已于 P4b2 落地（默认关闭、config.json SecretVar、SMTP TLS 强制校验、Slack 严格 SSRF、无请求热路径网络 I/O、投递历史可查；不做任意自定义 webhook 新协议）；不做外部 usage API 对账（P4c）。
- **严重度与运营语义**：规则与事件已带 `severity`；ack 只标记跟进，事件级静默只在有效期内抑制通知/投递、仍按冷却记录事件并保持 `resolved_at` 恢复语义；不提供规则级静默、告警自动重投或告警/快照留存清理。
- **可见性**：团队 owner/admin 可在团队工作台查看/ack/静默本团队 scope 告警事件并只读本团队告警规则；普通成员看不到团队告警（仅通过个人站内通知获取与本人相关事件），团队不可创建/修改规则，规则与 webhook 通道仍由平台管理员维护；不做多管理员 RBAC（P5）。
- **投递语义**：`delivered` 是「已入队」，真实结果从 `webhook_deliveries` 关联展示；告警事件不提供自动重投入口（投递失败可在 Webhook 投递历史中查看）。
- **配置与迁移**：新增幂等可回滚 additive 迁移 `add_alert_event_operational_columns`（alert_rules/alert_events 运营列）与 `webhooks[].events` 新事件枚举 `alert.rate_limit_rate`/`alert.latency_p95`；无新增配置项/环境变量/后台 ticker；无告警/快照保留清理策略。`core/` 未改，无 provider-harness 变更。

### 业务价值

从“撞墙才 402”变成“快撞墙前预警 + 有订阅式推送通道 + 有真实投递结果与历史可查 + 可预测耗尽风险”。

---

## 目标 5：安全与资产防护——让上面这套东西能放心运营

目标 5 已收口（P0 脱敏 → P1 安全运营闭环 → P2 打磨与护栏），默认零新增配置/环境变量/数据库迁移：

| 风险 / 缺口 | 处理 |
|---|---|
| 团队密钥 `allow_all_keys=true` 会回落到全局 key 池（跨团队偷吃成本） | 新建/更新团队 VK 时禁止 `allow_all_keys`；只读排查端点 `GET /api/governance/virtual-keys/unsafe-team-keys`（`team_id/offset/limit/note`）；虚拟密钥页横幅支持加载/错误态、按团队筛选、查看全部并直达编辑 Sheet，详情危险态改为警告徽标 + Edit 入口，团队详情共享密钥区只读风险提示；**不提供批量自动修复**（逐键人工确认） |
| Provider key 泄露只能删了重建，引用它的 VK 全失联 | `POST /api/providers/{provider}/keys/{key_id}/rotate` 原地换 Value、保留 KeyID/Name，拒绝空/掩码/新旧相同；UI 展示 plain/env/vault 来源与 `config_hash` 同步提示、替换 env/vault 引用/旧值立即失效/不自动回滚后果；响应 additive `refresh_status` + `warnings` 不再静默成功；结构化 actor 日志（无持久化审计表） |
| 凭证出现在调试日志/打印里 | `SecretVar` 实现全 `fmt` verb（值/指针）脱敏并保留 `GetValue()` 内部明文；JSON wire 不变 |
| 存储加密姿态不可见、默认明文/固定盐 | `GET /api/config` additive 只读 `storage_encryption`（不含 key/salt）；安全设置页「存储加密」卡片显示加密状态/自定义 salt/残留明文行，并提供明文模式警示与 `admin re-encrypt --dry-run/--confirm` 命令/文档链接；默认 `allow_plaintext_storage=false`，无 `encryption_key` 拒绝启动；`encryption_salt`（base64，最小 16 bytes=128 bits、推荐 32 bytes，**设置后不可更换**，换 salt 使 `salt_version=1` 不可解）；`allow_plaintext_storage` 保持 env 覆盖 config 的既有优先级；配置 key 后重启自动加密存量明文，CLI `--dry-run` 计数/`--confirm` 离线受控迁移；`rotate-key` 保持 reserved/不支持 |
| 成员密码基线与会话撤销缺口 | 邀请接受/重置接受/自助改密/管理员统一 `GetPasswordPolicyFailures`（12 位+大写+小写+数字+特殊字符，UI 同源行内错误）；重置接受事务与停用用户撤销 member 会话，重新启用不复活旧 cookie；disabled 用户发重置令牌 409 且不接受重置激活；旧 `sessions.user_id IS NULL` 会话自然过期；admin/member cookie `Secure` 统一 `X-Forwarded-Proto: https || ctx.IsTLS()` |
| 成员创建 VK 201 泄露 provider key 元数据（R9） | `POST /api/member/virtual-keys` 201 收窄为一次性 `value` + 基础归属字段（`id/name/team_id/scope_team_id/team_name/is_active/expires_at/updated_at`），移除 `provider_configs[].keys`/`mcp_configs`/`config_hash`；admin API 不变，发布说明需标注该收窄 |
| Bedrock / MCP 出站 SSRF；单请求 panic 崩整个网关 | Bedrock/MCP/webhook 出站 SSRF 拨号校验保持严格阻断（loopback/私有/CGNAT/link-local/元数据），MCP 连接错误与 UI/文档说明受控代理/allowlist/公网入口路径，**不新增 `allow_private_network` 字段**；MCP 五个 goroutine、`providers/utils/stream.go` 与 `FetchAndStoreLiveForKey` goroutine 外层 panic recover + 堆栈日志 + channel/waitgroup 收尾 |
| 安全操作缺统一结构化日志与持久审计 | 保留结构化进程日志 + 新增 `audit_logs` 持久化审计（P1）：团队 owner 工作台写操作与 provider rotate、成员 VK rotate/disable、管理员 VK rotate/disable/delete、用户停用/重置令牌/角色状态、标准价簿/定价档/对账 apply、告警规则 CRUD、预算相关写入均写审计；白名单 diff 绝不记录密钥/令牌/密码；admin `/workspace/audit` 与 `GET /api/audit-logs` 查询。**P5b 补齐**：团队 owner/admin 本团队只读审计端点 + 工作台「审计」Tab（无导出）、admin CSV 导出（白名单 14 列 / 公式注入防护 / 最多 10,000 行）、config.json `audit.retention_days`/`notifications.retention_days`（默认 0 关闭）驱动的 sidekiq 分批留存清理 job、成员改密/离队/邀请接受拒绝/用户停用 VK 删除/告警测试等审计补漏、价簿与对账 run/apply 可选 `reason` 写审计、团队概览即将过期/已过期密钥只读提醒。边界：不改 `standard_prices` 表结构/不加对账快照表、不做团队审计导出、不做强制轮换策略/API scope/IP allowlist |
| 官网缺安全专题与事实错误 | 官网新增静态加密、Provider 凭证轮换、成员安全、unsafe 团队密钥、MCP 严格 SSRF 文档；`dashboard-auth` 修正为 bcrypt 与 cookie/Bearer/Basic/temp token 认证方式；部署文档补齐必配加密字段与迁移流程 |

**后续未实现边界**（显式延后，不阻塞前四条业务流程）：key/salt 轮换工具、MCP 内网放行字段、OIDC/SSO/SAML/LDAP、member TOTP/2FA、持久化登录失败计数/多节点共享限流、API key scope/IP allowlist、强制密钥轮换策略；多管理员账号 + RBAC + 登录失败内存限流 + 管理员会话管理 + 管理员 TOTP 2FA（P5a）已落地，团队内成员额度（P2a）、团队日志投影（P2b）、站内通知（P4）、团队只读账单/周期对账单（P4a）、团队告警中心（P4b1）、默认关闭的 SMTP/Slack 外部通知通道（P4b2）、默认关闭的供应商 usage API 对账/定时对账（P4c）与审计团队只读/CSV 导出/留存清理/覆盖补漏/轻量密钥治理（P5b）已落地；价簿 `reason` 仅写审计白名单，`standard_prices` 加列与对账结构化快照表仍留待迁移评审。公网部署建议先在反向代理层做登录接口限流（内存限流仅单节点）、网络隔离与 TLS 终止。

多团队多成员之后，攻击面和误配置面都放大了；这些加固是前四条业务流程能上生产的前提。

---

## 端到端串起来

```
管理员：建团队 → 绑 provider key → 配团队预算/限流/模型策略/定价档
   ↓
邀请成员 → 成员打开 /invite/<token> 接受并设密码 → 成员登录 /member 进入门户 /member/*
   ↓
成员申请额度/加入团队 → 管理员在 /workspace/governance/key-requests 审批（自动落额度/自动建成员）
   ↓
成员自助建 / 轮换 / 停用 VK（继承团队套餐，按策略收窄）
   ↓
请求走治理链：ProviderConfig → VK → Team → Customer + User 预算/限流 + 团队模型 ACL
   ↓
日志带用户/团队归属 → 报表按人/团队分账 + 缓存节省 + 闲置排查
   ↓
告警规则监控预算/消费/错误率 → 事件 → 订阅告警事件的 webhook endpoint（硬阈值 402 走独立 budget.exceeded + 冷却去重）
   ↓
按需对账（供应商账单/发票/手工 vs 网关实际成本）→ preview → apply 校准 actual 侧 datasheet（不改 standard_prices；历史日志需 cost-recalc 重算）
```

---

## 阶段演进

| 阶段 | 内容 |
|---|---|
| 阶段 1–2 | 身份基座：`users` / `team_members` / `invitations` / `key_requests` / 成员登录与成员门户 |
| 阶段 3 | 团队共享套餐：`scope_team_id`、团队模型策略、成员额度申请自动落额、成员自助 VK |
| 阶段 5 | 分账闭环：`standard_prices` / `team_pricing_profiles` / 对账 + 网关盈亏 + 缓存可观测 |
| 阶段 6 A/B/C | team 级模型 ACL、加密硬化、alerting + reports + 团队/用户详情页 |
| 阶段 7 | 每部署可配 Argon2id salt |
| 阶段 8 | 身份与成员体系体验闭环：`/invite/$token` 落地页、`/member/*` 独立门户、审批队列、成员自助账户与密钥、管理端用户编辑/重新启用、owner 分配与最后 owner 约束 |
| 阶段 9 | 目标 3 分账闭环收口：cost 标准账单/团队定价档接入、对账使用能力状态与 manual/批次复用 + apply 缓存刷新/同步保护、价簿版本化与 Sync 预览去重、统一 UTC 窗口与维度/预测降级、`logs.cost_accuracy` 写入、导出与闲置 key/预算预测体验、E2E 与文档同步 |
| 阶段 10 | 目标 4 告警闭环收口：金额/百分比/消费速率/错误率评估与冷却零写入、`resolved_at` 恢复、硬阈值 `budget.exceeded` 订阅+去重、Webhook 告警事件订阅表单、规则 CRUD 实体选择器与详情修复、全局事件中心/详情/真实投递结果/测试发送反馈、预算投影最新窗口/风险口径/手动采样、`user`/`model` scope 与团队预算只读互链、过时文案清理、E2E alerting smoke + local 运行时验证与文档同步 |
| 阶段 11 | 目标 5 安全与资产防护收口：SecretVar 全 fmt 脱敏、MCP/后台 goroutine panic 恢复、存储加密姿态 API 与安全页只读卡片/明文警示、加密语义护栏与 re-encrypt 流程对齐、成员密码策略与重置/停用会话撤销、成员创建 VK 201 响应裁剪、unsafe 团队密钥 UI 修复闭环、Provider 凭证轮换来源/刷新结果/后果提示、Cookie Secure 统一、结构化 actor 日志与 MCP SSRF 运维指引、官网安全专题/文档修正、E2E 扩展 + local 运行时验证与文档同步（默认零新增配置/迁移） |
| 阶段 12 | 团队自治 P1/P2a：团队 owner/admin 工作台（成员/邀请/审批/模型策略）+ 持久化审计底座；**团队内成员额度（D5）**：`team_member_quotas` 自管用量/窗口、治理 Step 3.5 检查与 usage 回写/周期 reset/dump、成员/团队 reload 热刷新、成员只读水位、前端配额 Tab 与成员用量卡片、i18n 与文档同步 |
| 阶段 13 | 团队只读账单与周期对账单（P4a）：`/api/member/teams/{team_id}/billing/{summary,trend,details,by-member,by-vk,by-provider,by-model,forecast,statement,statement.csv}` 复用 cost 价簿/定价档逻辑、SQL 级团队过滤、UTC 月账单与安全 CSV、团队工作台「账单」Tab、Go 测试 + i18n/构建验证 |
| 阶段 13 | 站内通知 P2b（D4）：`notifications` 表 + 幂等可回滚迁移；成员/管理员 audience 隔离端点（列表/未读数/单条已读/全部已读）；审批/邀请/成员变更/团队额度/告警事件 best-effort 通知接线；密钥到期提醒 sidekiq job（每日扫描 7 天内/已过期 active VK，keyset 分页 + 按 kind/user/target 去重）；成员端与管理端铃铛（未读徽标、分页、已读、站内 link 白名单跳转）；哨兵脱敏/隔离/事件集成/到期提醒测试与文档同步；不做外部通道（SMTP/Slack/usage API）与留存清理 job |
| 阶段 14 | 告警运营化与团队告警中心（P4b1）：alert_rules/alert_events additive severity/created_by_user_id/ack/silence 列与幂等可回滚迁移；`rate_limit_rate`（429 比例）与 `latency_p95_ms` 指标及新增 webhook 事件枚举；ack 幂等、事件静默仅抑制通知/投递且保持冷却/恢复语义不变；管理员 ack/静默端点与 severity/acknowledged 过滤；团队 `/api/member/teams/{team_id}/alert-events*` + 只读 `alert-rules`（D1/D2 授权/404 折叠/跨团队隔离）；触发/恢复/ack/静默审计与团队 owner 告警站内通知；前端 admin severity/ack/静默展示与操作 + 团队工作台「告警」Tab；Go/日志/治理/迁移测试、i18n/build 与文档同步；不做 SMTP/Slack/usage API 对账/多管理员 RBAC/留存清理 |
| 阶段 15 | 外部通知通道 P4b2（SMTP/Slack，默认关闭）：`notifications.{smtp,slack,delivery}` config.json schema + SecretVar（env/vault）校验；告警 firing 扇出（admin_recipients + team active owner/admin 邮箱去重；静默不投递）；`external_notification_deliveries` 表 + 幂等可回滚迁移；sidekiq 异步投递有界重试/指数退避/超时；SMTP net/smtp 强制 TLS 证书校验与模板头注入防护；Slack https + 严格 SSRF 拨号/重定向拒绝/错误脱敏；管理员状态/测试发送/投递历史端点与 `/workspace/config/notifications` UI、告警事件详情外部投递展示；不做 usage API 对账/多管理员 RBAC/自定义 webhook 新协议/手动重投界面/P2b 通知外部扇出 |
| 阶段 16 | 供应商 usage API 对账 P4c（默认关闭）：`reconciliation.usage_api`/`schedule` config.json schema + SecretVar 凭据/SSRF-safe base_url 校验；`framework/reconciliation` openai/anthropic/deepseek adapter（超时/有限重试/4xx/5xx 分类/响应上限/USD-only 拒绝非 USD/错误日志脱敏）；capabilities additive 客户端/来源/schedule 安全状态；run 配置可用时真实拉取并支持 error 批次复用/幂等跳过/脱敏错误反馈，run 写审计；`reconciliation_schedule` sidekiq job 默认不注册，启用后按上一完整 UTC 月串行/幂等/多节点确定性 job id 去重/partial success/system actor 审计；前端对账页状态/定时任务/边界说明；不做多币种/FX、价簿 actor/reason/对账快照表、UI 写凭据、不改 `core/` |
| 阶段 19 | J1 邀请安全/用途拆分（purpose column、独立 /reset-password、已有账号不接管、Accept* 服务、公开限流、审计/UI/文档）；J2 邀请/密码重置事务邮件闭环：复用 notifications.smtp + additive public_base_url/transactional_enabled、事务事件入队既有 external_notification_delivery 队列（投递行不存 token/链接/正文、worker 重读邀请校验并 supersede 旧 queued）、模板与链接白名单/注入防护、终态 system 审计（sent/failed 一次）、状态 API/UI 邮件状态与中性复制链接提示、清理 OSS 邮件文案；J4 成员站内邀请收件箱：`/api/member/invitations` 列表/接受/拒绝（member session 归属校验、404 折叠、复用 AcceptTeamInvitation 无密码/不撤会话/最后 owner 409/过期重复 410）、active 用户邀请站内通知 `invitation.received`（fixed link、target_id 去重、脱敏）、成员门户 `/member/invitations` 页面与导航、通知路由白名单、Go/UI 测试与文档同步；**J3 邀请运营化**：管理端/团队邀请 effective `resendable` 本地化状态与筛选、sidekiq `invitation_expiry_reminder`（48h 窗口/每日 ticker/keyset/确定性 job id 多节点去重、active 用户 `invitation.expiring` 站内通知一次、事务邮件启用时 `invitation.reminder` 去重一次、SMTP 禁用零投递/零网络）、管理端与团队批量邀请（最多 50、逐项结果/部分失败不回滚/失败重试、复用共享创建事务与审计无 token）、管理员已有用户选择器（`/api/governance/users?search=` additive 且不暴露给团队 owner）、团队概览 `onboarding_pipeline` 聚合与管道卡片、接受成功页/成员收件箱下一步站内引导；无新表/迁移/必需环境变量，不改 `core/`；J1→J4→J3 全部收口，公开自助注册/加入为后续边界 |
| 阶段 18 | P5b 审计收尾：团队 owner/admin 只读审计端点 + 团队工作台「审计」Tab（强制 team 过滤、跨团队 404、member 403、无导出）；admin `GET /api/audit-logs/export.csv`（复用过滤/白名单 14 列/公式注入防护/最多 10,000 行/RBAC audit 读）；`config.json` `audit.retention_days` + `notifications.retention_days`（默认 0）+ sidekiq `audit_retention_cleanup` 分批删除（ConfigStore `DeleteAuditLogsBefore`/`DeleteNotificationsBeforeBatch`，SQLite/PG 兼容，清理不写审计）；审计覆盖补漏（成员改密/退出全部设备、成员离队、用户停用 VK/删除、邀请接受/拒绝、告警规则测试）+ 覆盖清单测试；价簿 create/delete/sync 与对账 run/apply 可选 `reason` 写审计；团队概览即将过期/已过期密钥只读提醒；不做 OIDC/SSO、member 2FA、强制轮换/API scope/IP allowlist、多币种/FX、不改 `core/` |
| 阶段 17 | 多管理员账号 + RBAC + 登录防护 + 会话管理 + 管理员 TOTP 2FA（P5a）：`admin_users` 表 + 幂等可回滚迁移（角色 platform-admin/operator/finance/auditor、status active/disabled、bcrypt、TOTP secret 加密敏感列、备份码哈希 JSON）；`/api/admin-users` CRUD/重置密码/删除 + 最后一名 active platform-admin 409 守卫 + 审计不含密码；legacy AuthConfig 登录兼容（platform-admin）；admin_users 登录 + TOTP 挑战/登录 2fa + 禁用即时拒绝；admin/member 登录失败内存限流（账号+IP，窗口/锁定/指数退避/429/清零，单节点边界）；集中式 method+path RBAC（未知端点默认拒绝、auditor 只读、finance 只读/财务写、operator 基础设施读写、self-service 例外）；`/api/sessions` 列表/撤销/revoke-others（platform-admin 可撤销成员会话，token 掩码，撤销即时失效）；`/api/session/me` 与 `/api/config` additive `admin_access` 角色/permissions；前端 `/workspace/admin-users`、`/workspace/sessions`（改密/2FA/会话）、登录页 TOTP 步骤、导航按角色隐藏、中英文 locale+data-testid；RFC 6238 TOTP 标准库实现与加密/审计不回显；不做 OIDC/SSO/SAML/LDAP、member 2FA、持久化失败计数、API key scope/IP allowlist，不改 `core/` |

## 刻意取舍

1. **审批不自动建 VK**——`add_vk` 通过后仍需管理员手动建 key，理由是“管理员是 VK 生命周期
   唯一负责人”，避免成员通过审批链间接造出未受控密钥；审批弹窗只提供选择器与预填建 VK 深链，并回填展示结果。
2. **`margin_multiplier` 不允许 < 1**——防团队拿网关的真实成本自我补贴，破坏团队之间的
   隔离记账契约。
3. **个人总额保持单预算且覆盖为新总额；团队内额度独立成表**——`scope=user` + wildcard model 仍是个人总额
   （`extend_quota` 覆盖为新总额、跨所有团队、平台管理员专属）；团队内额度使用独立 `team_member_quotas` 表自管
   `current_usage/reset_duration/last_reset`，不复用 `governance_budgets` 行，避免污染预算列表/重置/删除/告警路径。
   （P2a 落地，取代早期「暂不新增按团队额度表」的取舍；见 D5 降级方案理由。）
4. **团队预算/限流只在 team 级生效**——成员派生 VK 不继承模板 VK / ProviderConfig 的预算与限流，
   避免复制预算造成重复或意外扣减；团队共享模板只承载 provider keys 与模型约束。
5. **对账只校准 actual 侧 datasheet**——维持“供应商账单不直接重写客户标准价簿”的不变量：apply 只缩放
   `governance_model_pricing`（actual 侧）并刷新运行时取价缓存、通过 `additional_attributes` 记录校准系数避免 24h
   datasheet sync 回滚；`standard_prices` 不变，历史日志需另行运行 cost-recalc。
6. **预算/额度继续按 actual 成本扣减**——不在目标 3 改动治理请求热路径，团队标准账单与成员/团队预算水位之间的
   口径边界在管理端报表与成员/团队 UI 中显式标注。

仍未纳入本目标的边界：成员创建 VK 的 201 响应**已裁剪**为一次性 `value` + 基础归属字段（移除 provider key 元数据，见目标 5）；
存量 `allow_all_keys=true` 团队 VK 仍只提供只读排查端点 + UI 逐键修复闭环，不提供批量自动修复；
价簿 actor/reason 审计字段与对账结构化快照留待后续迁移评审；外部 usage API 客户端与默认关闭的定时对账已在 P4c 落地；团队 owner/admin 只读账单与周期对账单已在 P4a 落地（普通成员仍只读本人 actual）。
目标 4 的未实现边界：多管理员 RBAC 留待 P5；外部 usage API 对账已由 P4c 落地（默认关闭、仅 USD、SecretVar 凭据、SSRF-safe、定时对账默认关闭）；
告警事件不提供自动重投或告警/快照/通知留存清理。**P4b2 已落地默认关闭的 SMTP / Slack 外部通知通道**（告警事件扇出、SecretVar 凭据不回显、SMTP TLS 证书校验与模板注入防护、Slack 严格 SSRF、sidekiq 有界重试与投递历史、管理员状态/测试发送/历史端点与 UI）；**P4b1 已落地告警运营化与团队告警中心**（严重度、ack/事件级静默、429 比例与延迟 p95 指标、团队工作台告警 Tab、审计与团队 owner 告警通知）；**P2b 已落地站内通知中心**（`notifications` 表、成员/管理员隔离端点、审批/邀请/成员/额度/告警事件接线、密钥到期提醒 job、双端铃铛）；仍未做 P2b 站内通知事件的外部投递、通知留存清理 job、通知重发、团队自定义订阅与任意自定义 webhook 新协议。
目标 5 的未实现边界：key/salt 轮换工具、MCP `allow_private_network` 字段、OIDC/SSO/SAML/LDAP、member TOTP/2FA、持久化/多节点登录限流（内存单节点）、
API key scope/IP allowlist、强制密钥轮换策略、团队审计 CSV 导出（团队只读审计与 admin 导出已落地）、价簿/对账结构化快照表迁移（`reason` 已写审计）；**多管理员账号 + RBAC + 登录防护 + 会话管理 + 管理员 TOTP 2FA 已由 P5a 落地**（见阶段 17）；**团队审计只读/CSV 导出/审计留存清理/覆盖补漏/轻量密钥治理已由 P5b 落地**（见阶段 18）。
