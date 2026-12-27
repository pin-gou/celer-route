# 团队共享 LLM 网关 — 用户故事地图与 P0~P5 分阶段实施计划

> **执行记录（2026-12-27，J3 邀请运营化、过期提醒、批量邀请与 onboarding 管道）**：**本轮 J3** 已落地（J1→J2→J4→J3 最后阶段，同一产品全部能力、不改 `core/`）：**有效状态与运营展示**：确认/补强 admin 与团队列表 effective `status`（pending/expired/accepted/declined/revoked）与 `resendable`（过期但底层 pending 仍可重发续期，持久化终态不可重发/吊销）；`status=pending` 排除过期、`status=expired` 包含过期 pending；读取时有效状态（不新增落库清理 job/迁移）；团队工作台邀请 Tab 与管理员团队成员页本地化状态徽标、状态筛选、过期可重发提示与 actions 由 `resendable` 驱动；**过期提醒**：新增 sidekiq `invitation_expiry_reminder`（48h 窗口常量、24h ticker 首 tick 后置、默认批 200 keyset、确定性日 job id `invitation-expiry-YYYY-MM-DD` + 分区键 `invitation_expiry_reminder` 多节点去重、单行失败不中断/列表失败告警不崩、查询不选 token 列）仅扫 `purpose=team_invite` usable pending 即将过期邀请；匹配 active 用户写 `invitation.expiring` 站内通知（link 固定 `/member/invitations`、固定模板含角色枚举+到期时间、无 token/password/团队名注入面、按 `(kind,user_id,target_id=邀请 id)` 去重只提醒一次）；新邮箱/pending/disabled 无站内通知；SMTP 事务邮件已启用且有效 `public_base_url` 时按邀请 id 去重排队 `invitation.reminder`（复用 J2 队列/worker/模板，投递行不存 token/链接/正文；SMTP 禁用/事务邮件关闭时零投递行/零网络/不调用 mailer；worker 发送前仍校验 usable，终止/过期跳过；提醒邮件模板带 Reminder 文案与正确 `/invite/<token>` 链接，终态审计无 token/链接/收件人）；**批量邀请与已有用户选择**：管理端 `POST /api/governance/teams/{id}/invitations/batch` 与团队工作台 `POST /api/member/teams/{id}/invitations/batch`（additive，保留单条端点；最多 50 项；支持 `invitees:[{email,role?}]` 或 `emails`+`role`；逐项返回成功（invitation_id/token/link/email_status/email_delivery）或失败（status_code/code/固定 reason），部分失败不回滚已成功项；批内重复邮箱/非法格式/非法角色/active 成员/团队 admin 邀请 owner 逐项失败；复用 J1 `createInvitationRecord`/旧 pending 吊销与 J2 邮件入队/站内通知；审计 `invitation.batch_create` + 逐邀请 `invitation.create` 无 token）；`GET /api/governance/users` additive `search`（邮箱/display_name 大小写不敏感并转义 LIKE 通配符，仍仅管理员/RBAC，无 `password_hash`）供管理端既有用户选择器（选择填充邮箱，已有账号写 `invitation.received`）；团队工作台邀请 Tab 多邮箱批量（逗号/换行、上限提示、空输入/全成功/部分失败/全失败 toast、逐项结果卡片、失败项单条重试不清空已成功结果）；**onboarding 管道与首用引导**：团队概览 additive `onboarding_pipeline`（`active_members/pending_invitations/expiring_soon_invitations/expiring_window_hours=48/expired_invitations/pending_join_requests`，仅聚合计数、无 token/link/email，沿用 D1/D2：owner/admin 200、member 403、非成员/跨团队/未知团队 404，查询失败降级 0）前端管道卡片与跳转邀请/申请 Tab；公开接受响应 additive `team_name/role_in_team`（成员收件箱已有），`/invite/$token` 与 `/member/invitations` 成功态展示下一步站内固定链接清单（团队与角色、`/member/setup-guide`、`/member/keys`、`/member/requests`、`/member/models`、`/member/home`，owner/admin `/member/teams/$teamId`，不携带 token/session/query）；**测试与兼容**：ConfigStore 新增 `ListExpiringTeamInvitations`/`GetTeamInvitationCounts` 与 `ListUsers(search)` 同步 MockConfigStore；Go configstore/jobs/extnotify/handlers（effective/resendable、批量权限矩阵/部分失败/重复/上限/旧 pending/通知/审计无 token、用户搜索、onboarding 聚合与权限、accept additive、提醒窗口/去重/幂等/SMTP 禁用零网络/启用 mock SMTP 提醒链接/失败不崩/确定性 job 去重、审计覆盖 `invitation.batch_create` 与白名单字段）与 UI vitest、format/i18n/build 全部通过；**无新表/新迁移/新配置/必需环境变量；公开 token 接受/J1 无密码安全/J2 投递/J4 收件箱语义不变；J1→J4→J3 全部收口**。**边界**：不做 J5 公开自助注册/发现/自助加入入口；不新增邀请过期落库清理 job（沿用读取时有效状态）；批量接口不是全有或全无事务（逐项结果设计）；SMTP/外部网络默认关闭，提醒默认仅站内；不改 `core/`。细节/地雷见 `docs/team/status.md` #41。此前：**执行记录（2026-12-27，J4 成员站内邀请收件箱与无密码站内接受）**：**本轮 J4** 已落地（同一产品全部能力、不改 `core/`）：新增成员会话端点 `GET /api/member/invitations`（仅当前 active 成员规范化邮箱匹配且 `purpose=team_invite`；默认 effective pending/可处理，支持 `status=pending|expired|accepted|declined|revoked|all`，有效过期状态与公开流程一致；分页 + `pending_count`/`total`；安全投影 id/team_id/team_name/role_in_team/inviter(display_name/kind，解析失败安全降级)/created_at/expires_at/status/actionable/can_accept/can_decline，**不返回 token/link/email/原始 creator**）、`POST /api/member/invitations/{id}/accept`（active member 会话 + 邮箱归属校验；不存在/跨邮箱/用途不符/跨团队统一 404 折叠；复用 J1 `AcceptTeamInvitation` 传 `SessionUserID`，active 账号不改密码/不撤会话/不强制重登；成员 upsert、最后 active owner 409、取消 pending join_team、`ReloadTeamMemberQuota`、团队 owner/admin `invitation.accepted` 通知、审计 `invitation.accept` actor member（accepted_via=member_session，无 token/password）；过期/终态/并发重复接受 410、disabled 拒绝）、`POST /api/member/invitations/{id}/decline`（归属校验 404 折叠；仅 usable pending，重复/过期 410；复用 declined 状态 + 创建者/团队 owner/admin `invitation.declined` 通知 + `invitation.decline` 审计）；三端点全部挂 `MemberAuthMiddleware` 并移除历史 `/api/member/invitations/` 未认证前缀白名单（补回归测试）；`ConfigStore.ListTeamInvitationsByEmail`（SQL 强制邮箱/purpose + 有效状态/pagination/pendingCount）同步 `MockConfigStore`；管理员/团队工作台创建与重发 `team_invite` 成功后，若邮箱匹配现有 active 用户 best-effort 写 `invitation.received` 站内通知（link 固定 `/member/invitations`、无 token、团队名/角色消毒、`(kind,user,target_id=邀请 id)` 去重防 resend 重复；新邮箱/disabled/pending/password_reset 不发；既有接受/拒绝给 manager 通知保持）；前端成员门户新增 `/member/invitations`（`memberShell` 导航入口、团队/角色/邀请人/过期/状态列、待处理/全部/状态筛选、接受/拒绝确认弹窗、成功卡片提供 `/member/setup-guide`、`/member/home` 与 owner/admin `/member/teams/$teamId` 入口、加载/空/错误/过期不可操作态、不展示 token、中英文 locale + data-testid）与 RTK Query `memberInvitationsApi`；通知铃铛前后端同源 link 白名单允许固定 `/member/invitations` 且仍拒绝外链/query/token；`auditcoverage_test.go` 增 `memberinvitations.go` 条目；Go 列表隔离/无 token/过期状态/接受保留 hash+会话/最后 owner 409/join_team 取消/通知/审计/拒绝/404 折叠/重复 410/disabled/创建通知去重与非 active/password_reset 跳过/恶意团队名消毒/通知白名单/ConfigStore 查询测试 + UI vitest、format/i18n/build 验证；**无新表/新迁移/新配置/必需环境变量，公开 `/api/invitations/{token}`、`/reset-password/$token` 与 J2 邮件行为保持兼容**。**边界**：J3 过期提醒/批量邀请/onboarding 不在本轮；不提供邀请 token 列表给成员；不改 `core/`（无 provider-harness 变更）。细节/地雷见 `docs/team/status.md` #40。此前：**执行记录（2026-12-27，J2 团队邀请与密码重置邮件投递闭环）**：**本轮 J2** 已落地（同一产品，不再区分 OSS/付费版，不改 `core/`）：复用 `config.json` 顶层 `notifications.smtp`（默认 disabled、SecretVar、严格 TLS/SSRF）作为产品邮件通道，additive 新增 `notifications.public_base_url`（仅 http/https，去尾斜杠并拒绝 userinfo/query/fragment/反斜杠/路径穿越，绝不使用请求 Host 拼接；缺失时事务邮件显示 `not_configured` 且零投递行/零网络，告警邮件不受影响）与 `notifications.transactional_enabled`（SMTP 启用时默认 true，可显式 false 仅保留告警邮件），同步 schema/Go 校验/测试且无新增必需环境变量；`extnotify` 新增事务事件 `invitation.team_invite`/`invitation.password_reset`（预留 `invitation.reminder`），唯一收件人 = 邀请行规范化 `email`（绝不使用 `admin_recipients`、无抄送/调用方收件人）；邀请创建/重发与管理员重置令牌只写 `external_notification_deliveries` queued 行并入队既有 sidekiq `external_notification_delivery`（请求热路径无 SMTP 网络），**投递行不存 token/完整链接/Subject/正文**，worker 发送时重新读取邀请行校验 purpose/pending/未过期/未吊销/团队存在/收件人一致（终止/过期/无效则 disabled 跳过），以最新 token 在内存渲染 `<base>/invite/<token>` 或 `<base>/reset-password/<token>`（仅白名单路径且同源校验）；同事件旧 queued 行 supersede 防重发重复邮件风暴，密码重置同理；复用 P4b2 有界重试/指数退避/超时/错误脱敏与模板转义/CRLF/头注入防护，终态 sent/failed 写 system actor 审计 `invitation.email.sent`/`invitation.email.failed`（仅 purpose/channel/attempts/event_type/delivery_id/脱敏错误，重试不刷审计；禁 token/链接/正文/收件人/凭据）；`GET /api/notifications/channels/status` additive `transactional` 安全状态（host only，无凭据/路径/query），`GET /api/notifications/deliveries` 区分事件类型/`transactional` 标记且不展示 token/链接/正文；邀请列表/创建/重发与重置令牌响应 additive `email_status`/`email_delivery` 且保留 token/link 手动兜底；前端团队工作台邀请 Tab、管理员团队成员页、用户重置令牌弹窗展示邮件状态/脱敏失败原因/中性复制链接提示，通知通道页新增事务邮件状态卡与事件类型过滤；清理 UI OSS 邮件能力边界/「无邮件服务」文案并同步官网/status/README/计划文档；Go 默认禁用/配置校验/模板注入/链接白名单/异步 mock SMTP 成功/失败重试耗尽/超时/通道中途禁用/审计一次/重发 supersede/终止跳过/凭据与 token 哨兵/审计覆盖/schema/迁移无新表测试与 UI format/build/i18n 通过；无新表/新迁移/必需环境变量，不改 `core/`。**边界**：成员站内邀请收件箱/无密码站内接受（J4）、过期提醒/批量邀请/onboarding 管道（J3）不在本轮；不提供 config.json 之外的邮件配置/凭据回显；事务邮件不投递临时/自测 token；SMTP 禁用或 base URL 缺失保持既有复制链接行为（仅文案中性化）。细节见 `docs/team/status.md` #39。此前：**执行记录（2026-12-27，J1 邀请安全、用途拆分与状态机修复）**：**本轮 J1** 已落地（按 J1→J2→J4→J3 串行首阶段，全部在 OSS 同一产品实现，不改 `core/`）：`invitations` additive `purpose`（`team_invite` 默认 / `password_reset`）迁移 `add_invitation_purpose_column`（注册到 `configstoreMigrationSteps`、幂等可回滚、旧行回填 team_invite）；管理员重置密码令牌改为独立 `password_reset` 用途（不依赖 team_id/成员关系，孤儿用户可签发；链接 `/reset-password/<token>`；新增公开 `GET/POST /api/password-resets/{token}[/accept|/decline]`；重置接受校验密码策略/bcrypt、保留 role/status 语义、disabled 409、不触碰 `team_members`/role_in_team、撤销 member 会话、审计 `user.password_reset_accept/decline`；团队邀请与重置端点严格按 purpose 隔离并折叠 404/410）；已有 active 用户接受 team_invite 不得接管/覆盖密码（匹配 member 会话 cookie 或校验 current_password 才可接受，绝不改密码/撤会话/允许设置新密码；新邮箱或 pending 用户仍设置新密码并遵循策略；disabled 409；公开 GET additive `existing_account`/`requires_current_password`，UI `/invite/$token` 渲染已有账号交互；审计/响应哨兵不含 password/current_password/token）；创建邀请校验团队存在（未知 404，admin/团队共享）、邮箱规范化/长度/非法校验、拒绝已是 active 成员（409）、同团队+邮箱旧 pending 事务内吊销（旧链 410）、重发轮换并续期；`AcceptInvitationTx` 更新 active membership 角色时同事务执行 active owner 守卫（409），密码重置不破坏 owner；join_team 提交校验团队存在（404）并阻止重复 pending（409），邀请接受同事务取消 pending join_team 并通知/审计；邀请列表/筛选 effective status（`status=pending` 排除过期、`status=expired` 包含过期 pending、公开 GET 自动过期保留）；公开邀请与重置端点内存滑动窗口限流（429 + Retry-After，可注入参数/时钟，单节点边界写入文档）；审计白名单补 `purpose`/`existing_account`/`accepted_via`/`cancelled_key_request_ids`、禁字段含 `current_password`/`new_password`；新增独立 `/reset-password/$token` 页面（复用密码策略 schema、中英文 locale、data-testid）与管理员用户页重置链接/文案更新；可复用接受服务 `AcceptTeamInvitation`/`AcceptPasswordReset` 留给 J4；Go 迁移/幂等回滚/账号接管回归/密码重置隔离/最后 owner/邀请创建与重复 pending/join_team 校验与取消/effective expired 筛选/限流/审计哨兵测试覆盖，既有测试按新安全语义更新说明；文档更新 docs/team + website 邀请与密码重置。**边界**：邮件投递 J2、站内邀请收件箱/无密码接受 UI J4、过期提醒/批量邀请/onboarding J3 不在本轮；旧历史 pending reset 行迁移后默认 team_invite 仅按团队邀请处理，需重新签发新重置令牌；不再引入 OSS/付费版能力边界；不改 `core/`（无 provider-harness 变更）。细节见 `docs/team/status.md` #38。此前：**执行记录（2026-12-26，P5b 最终收尾）**：**本轮 P5b（审计留存/导出/团队审计 + 审计覆盖扫尾 + 轻量密钥治理）** 已落地：团队 owner/admin 只读审计端点 `GET /api/member/teams/{team_id}/audit-logs[/{id}]`（复用 D1/D2 授权：owner/admin 可读、member 403、非成员/跨团队/未知团队 404 折叠、强制 `team_id=path` 忽略客户端 team_id、详情跨团队/全局/不存在 404）与团队工作台「审计」Tab（列表/过滤 action/actor/时间/详情 Sheet/本地复制，只读无导出，中英文 locale + data-testid）；admin 审计中心 `GET /api/audit-logs/export.csv`（复用过滤参数、固定 14 列白名单、`text/csv` + attachment、公式注入前缀 `'` 防护、分批最多 10,000 行并设 `X-Audit-Export-Truncated`、RBAC audit 读允许 platform-admin/operator/finance/auditor、写方法仍拒绝）；`config.json` additive `audit.retention_days`（默认 0）+ `notifications.retention_days`（默认 0），仅显式 >0 时 server 注册 sidekiq `audit_retention_cleanup` + 24h ticker（首个 tick 在启动后，不阻塞启动/默认零副作用），ConfigStore 新增 `DeleteAuditLogsBefore`/`DeleteNotificationsBeforeBatch`（先选 id 再按主键分批删除，兼容 SQLite/PG，同步 MockConfigStore），清理本身不写审计、失败仅告警；审计覆盖补漏：成员改密/退出全部设备、成员离队、用户停用 VK/删除、邀请接受/拒绝、告警规则测试补齐 `persistAuditEvent`，并新增动作清单与白名单禁字段代码级测试 `auditcoverage_test.go`；价簿 create/delete/sync 与对账 run/apply 支持可选 `reason` 写入审计 summary/after 白名单（不改 `standard_prices` 表结构/无迁移，对账审计含 actor/reason/provider/批次 id/period/source/ratio/count 且不含凭据/发票明细）；团队概览 additive `expiring_virtual_keys`（7 天内过期/已过期团队与成员作用域密钥安全字段）+ 只读提醒卡片（不做强制轮换策略/API scope/IP allowlist）；Go 测试覆盖团队审计权限与范围隔离、CSV 字段/过滤/公式注入/哨兵/行数上限、留存默认关闭与分批删除幂等、RBAC export、覆盖清单/价簿 reason；UI format/build/i18n 与 status/README/官网审计+团队工作台+RBAC 文档同步。**最终边界**：不做 OIDC/SSO/SAML/LDAP、member 2FA、多节点共享登录限流/TOTP challenge 持久化、API key scope/IP allowlist、强制密钥轮换策略、多币种/FX、团队审计 CSV 导出、`standard_prices` 加列/对账结构化快照迁移；不改 `core/`（无 provider-harness 变更）。细节/地雷见 `docs/team/status.md` #37。此前：**本轮 P5a（多管理员账号 + RBAC + 登录防护 + 会话管理 + 管理员 TOTP 2FA）** 已落地：新增 `admin_users` 表与幂等可回滚迁移（角色 platform-admin/operator/finance/auditor、status active/disabled、username 规范化唯一、bcrypt、TOTP secret 加密敏感列纳入 sensitiveTables、备份码哈希 JSON）；平台管理员 `/api/admin-users` CRUD/重置密码/删除与最后一名 active platform-admin 事务守卫 409，管理操作写审计且不含密码；legacy AuthConfig 单管理员登录继续可用且视作 platform-admin；`POST /api/session/login` 先 legacy 再 admin_users，TOTP 启用返回内存一次性 challenge（5m TTL、不建正式会话），`POST /api/session/login/2fa` 校验 TOTP/单次备份码后建 `kind=admin,user_id=admin_user.id` 会话，错误统一 401 不枚举；admin/member 登录失败内存限流（账号标识+客户端 IP，15m 窗口 5 次失败锁 15m 起指数退避至 1h，成功清零，429+Retry-After，单节点边界）；集中式 method+path RBAC（domain+read/write；platform-admin 全部、operator 基础设施/治理/可观测/告警读写+财务/用户/安全/审计只读、finance 财务读写+其余只读、auditor 仅日志/报表/审计/告警只读且禁止写；未知 admin 端点非 platform-admin 默认拒绝；self-service `/api/session/*` 例外）；中间件每请求查 session + admin_users 状态拒绝 disabled/撤销会话即时失效；`GET /api/sessions`（掩码 token，platform-admin 全量/其他角色仅自身 admin 会话）、`DELETE /api/sessions/{id}` / `POST .../revoke`、`POST /api/sessions/revoke-others`；TOTP RFC 6238 标准库 HMAC-SHA1/6 位/30s/±1 window、secret 加密不回显、一次性备份码哈希、setup/enable/disable 与登录 2FA 审计无敏感值；`GET /api/session/me` 与 `/api/config` additive `admin_access` 返回角色/permissions 供前端导航按角色隐藏；前端 `/workspace/admin-users`、`/workspace/sessions`（个人改密/TOTP/会话管理）、登录页 TOTP 步骤、中英文 locale 与 data-testid；Go 迁移/CRUD/最后管理员/密码策略/审计不含密码/legacy 兼容/限流/枚举/TOTP RFC/备份码/会话列表撤销/RBAC 矩阵测试 + UI format/build/i18n 与官网/status/README 文档同步。边界：不做 OIDC/SSO/SAML/LDAP、不做 member TOTP/2FA、不做持久化登录失败计数（单节点内存）、不做 API key scope/IP allowlist、不改 `core/`（无 provider-harness 变更）。细节/地雷见 `docs/team/status.md` #36。此前：**本轮 P4c（供应商 usage API 客户端与默认关闭定时对账）** 已落地：`config.json` 顶层 `reconciliation.usage_api.{enabled,openai,anthropic,deepseek}`（per-provider `enabled` + SecretVar `api_key` + 可选 `base_url`）与 `reconciliation.schedule.{enabled,interval_seconds,period}`，全部默认 disabled、config.json-only、GET `/api/config` 不序列化、启用时缺失凭据/非法字段/非 https 或内网 `base_url` 启动校验失败且不回显凭据；新增 `framework/reconciliation` 提供 openai（`/v1/organization/costs`）/anthropic（`/v1/organizations/cost_report`）/deepseek（`/v1/billing/usage`）adapter，HTTP 15s 超时、有限重试（超时/网络/408/429/5xx 最多 2 次）、4xx 分类错误、1MiB 响应上限、仅 USD 拒绝非 USD（不做 FX）、错误/日志/notes/审计脱敏、严格 SSRF-safe dialer + https 公网 `base_url` 限制 + 拒绝重定向；capabilities 运行时推导（默认维持 `usage_api_available=false` 与页面隐藏 run 的既有行为），additive 返回 `configured_usage_api_providers`/`usage_api_clients`（enabled/disabled/not_configured + credential_source + custom_base_url）/`schedule`（含进程内 last_run 安全元数据）；`POST /api/reports/reconciliations/run` 配置可用时真实调用 client（USD 金额/明细/摘要），已有 matched/applied 幂等跳过（不再联网）、pending/error/unsupported 复用批次、真实失败写 status=error 可复用批次并返回脱敏 error_summary，无凭据保持 pending/unsupported，run 写 `reconciliation.run` 审计；新增默认关闭 `reconciliation_schedule` sidekiq job（仅启用且至少一个可用 provider 时注册 + 周期 ticker，首个 tick 后置、不阻塞启动、默认 6h 可配，默认上一完整 UTC 自然月，确定性 period job id 多节点去重 + 分区键串行，按 provider 串行/单失败不阻塞其他/partial_success，matched/applied/pending 跳过、error 复用重试，写 system actor `reconciliation.schedule_run` 审计）；前端对账页展示客户端/凭据来源/定时任务状态与边界说明（仅 USD、config.json/env 管理、默认关闭）及脱敏 run 错误反馈，i18n 同步；Go 配置/校验/SecretVar 哨兵/adapter HTTP mock/超时/重试/4xx/5xx/响应上限/非 USD/SSRF/run 真实路径/幂等/失败/部分成功/定时任务/多节点去重/审计测试 + UI format/build/i18n 与官网/status/README 文档同步。边界：不做多币种/FX、价簿 actor/reason 迁移与对账结构化快照表（留后续）、不做 UI 写凭据（config.json/env 管理）、默认不开启任何定时任务、不改 `standard_prices`、不改 `core/`（无 provider-harness 变更）。细节/地雷见 `docs/team/status.md` #35。此前：**本轮 P4b2（SMTP / Slack 外部通知通道，默认关闭、SecretVar、SSRF/TLS 防护）** 已落地：`config.json` 顶层 `notifications.{smtp,slack,delivery}`（schema + Go 校验；默认全部 disabled；SMTP host/port/from/邮箱/TLS 策略与 Slack https 公网 URL 启用时校验失败拒绝启动；SecretVar 密码/webhook URL 支持 env/vault 引用且 API/UI/日志/审计/错误永不回显；无 `insecure_skip_verify`/`allow_private_network` 放宽字段）；SMTP 使用 `net/smtp` 强制证书校验（starttls 默认/implicit）、模板控制字符与头注入防护/密钥脱敏/正文 base64/仅站内相对链接；Slack 仅 https + `core/network.SSRFSafeDialContext` 严格 SSRF（loopback/private/CGNAT/link-local/元数据阻断）、拒绝重定向、错误不含 URL/token；告警 firing 非静默时扇出（SMTP：admin_recipients + 团队作用域 active owner/admin 用户邮箱去重仅 active 用户；Slack：全局 webhook），既有 webhook 路径不变；`external_notification_deliveries` 表 + 幂等可回滚迁移注册到 `configstoreMigrationSteps`，sidekiq `external_notification_delivery` 分区串行异步投递（有界重试/指数退避/超时，通道中途禁用转 disabled 不联网；默认禁用时不注册任务/ticker 零开销）；管理员 `GET /api/notifications/channels/status`、`POST /api/notifications/channels/test`（真实 sent/failed/disabled/not_configured + 脱敏错误 + 无凭据审计）、`GET /api/notifications/deliveries`（分页/通道/状态过滤 + 脱敏）与告警事件详情 additive `external_deliveries`；前端 `/workspace/config/notifications`（状态卡、默认关闭与 config.json-only 说明、测试发送真实反馈、投递历史）与告警事件详情外部投递展示，中英文 locale + data-testid；Go 迁移/配置/SecretVar 哨兵/SSRF/SMTP mock TLS/重试上限与状态转移/扇出静默/测试发送测试 + UI i18n/build 与官网/status/README 文档同步。边界：仅 config.json 配置（无 API/UI 写配置或凭据回显）；不做 usage API 对账（P4c）、多管理员 RBAC（P5）、自定义 webhook 新协议、告警手动重投界面、P2b 站内通知外部扇出、通知留存清理；不改 `core/`（无 provider-harness 变更）。细节/地雷见 `docs/team/status.md` #34。此前：**本轮 P4b1（告警运营化与团队告警中心，不含外部通道 SMTP/Slack 与 usage API 对账）** 已落地：`alert_rules` additive `severity`(info/warning/critical, 默认 warning)/`created_by_user_id`，`alert_events` additive `severity` 快照/`acknowledged_at`/`acknowledged_by_user_id`/`acknowledged_by_type`/`silenced_until`，迁移 `add_alert_event_operational_columns`（幂等可回滚，注册到 configstoreMigrationSteps，SQLite/PG 兼容）；新增 `rate_limit_rate`（5 分钟窗口 429/完成请求 %）与 `latency_p95_ms`（5 分钟窗口原始延迟 p95 ms）评估（沿用 `alert_metric` sidekiq + `AlertEvaluator` 冷却/resolved_at 语义，logstore 新增只读 `CountErrorStatusCode`/`GetLatencyPercentile`，新增 webhook 事件 `alert.rate_limit_rate`/`alert.latency_p95`）；管理员可 ack/silence 任意事件（`POST /api/alert-events/{id}/ack|silence`，body duration_seconds/duration/until 三选一、≤7d）；事件级静默有效期内同 `(rule,scope)` 新触发仍按冷却写事件（skipped + 继承 silenced_until，冷却前进）但跳过通知与 webhook，不改变判定/恢复；ack 幂等仅标记跟进；事件触发/恢复/ack/静默写持久化审计（system/member/admin actor，无敏感值），团队 scope 触发向 admin 与 team active owner/admin 写站内通知（静默期与 ack/静默本身不写通知避免噪声）；团队工作台新增 `/api/member/teams/{team_id}/alert-events[/{id}[/ack|/silence]]` 与只读 `/alert-rules`（D1/D2 owner/admin、member 403、非成员/跨团队/未知团队与跨团队事件/team-scoped VK 事件 404；规则 CRUD/channels 仍仅 admin；团队投影省略 webhook endpoint 明细）；前端 admin 告警页/规则表单展示 severity 与 ack/静默状态及操作，团队工作台新增「告警」Tab（事件列表/详情 Sheet/过滤/ack/静默/只读规则表），中英文 locale + data-testid；Go 迁移/存储/评估/日志指标/sidekiq/handler/权限测试与 UI i18n/build 验证。本轮显式不做 SMTP/Slack/邮件外部通道（P4b2）、外部 usage API 对账（P4c）、多管理员 RBAC（P5）、规则级静默、告警自动重投、通知/告警留存清理，不改 `core/`（无 provider-harness 变更）。细节/地雷见 `docs/team/status.md` #33。此前：**本轮 P4a（团队只读账单与周期对账单，对应计划 P3 的团队只读账单部分）** 已落地：`GET /api/member/teams/{team_id}/billing/{summary,trend,details,by-member,by-vk,by-provider,by-model,forecast,statement,statement.csv}` 复用既有 cost 价簿/团队定价档计算与 `costPricer`/`nameResolver`，全部查询在 `SearchFilters.TeamIDs=[team_id]` 层强制过滤（query/body `team_id` 忽略），沿用 D1/D2 授权（owner/admin 200、member 403、非成员/跨团队 404 折叠）；`summary/trend/details/拆分` 显式输出 `cost_standard/cost_billed/cost_actual/delta`（delta=actual−standard）、`price_mode`/`pricing_profile`/`pricing_as_of`/`standard_price_fallback`，无价簿回退 actual、mode=actual 账单取 actual、标准模式 × margin；`details` 白名单投影含可读成员/VK/供应商/模型归属，不含 payload/provider key 元数据；`forecast` 复用预算快照投影与成员额度水位并显式降级；`statement` 按 UTC 月（`month=YYYY-MM`，默认上月；end 为最后一日 23:59:59Z）输出周期汇总/拆分/只读定价档快照/预算水位/`generated_at`/口径；`statement.csv` 支持月或 `start_time/end_time`，固定表头、CSV 转义 + `= + - @`/tab/CR 前缀 `'` 防公式注入、无凭证/payload，规范 Content-Type/Disposition；前端团队工作台新增「账单」Tab（共享 UTC 窗口控件、四卡片、recharts 趋势、拆分表、明细分页、周期月份+CSV 下载、预算额度水位、显式口径说明、中英文 locale、`data-testid`）。本轮显式不做外部供应商 usage API 自动拉取/定时对账（P4c）、多币种/FX、退款/信用额度、价簿 actor/reason 审计字段迁移、团队对账 apply 与 admin 报表语义变更。细节/地雷见 `docs/team/status.md` #32。此前：**本轮 P3（成员/团队自助可观测与接入体验，对应计划 P2 / D6+D7）** 已落地：新增成员/团队日志安全投影端点与 `/member/logs` + 团队工作台「日志」Tab/7 天健康概览；`GET /api/member/models` + setup-guide additive 模型目录/能力/价格/错误码/客户端片段 + `/member/models`；复用 `framework/temptoken` 新增 `member_self_test` scope（60s 一次性、固定最小 `ping` 请求、VK 轮换/停用/退出/移除联动撤销、无 VK 明文落库、审计哨兵测试）。本轮显式不做团队账单/对账（后续）、外部通道（后续）、admin RBAC/SSO（后续）、playground 模型对比，也不改 `framework/logstore` 表结构（仅查询侧 additive `LogIDs`/`MemberProjection`）。细节与地雷见 `docs/team/status.md` #28~#31。此前：P1（团队 owner 工作台 + 持久化审计底座 `audit_logs`）先于 D5 团队内成员额度落地；D5 随后作为 **P2a** 单独实现。随后 **P2b** 先行落地 D4 站内通知中心（`notifications` 表、成员/管理员隔离端点、事件接线、到期提醒 sidekiq job、双端铃铛）。（团队 owner 工作台 + 持久化审计底座 `audit_logs`）先于 D5 团队内成员额度落地；D5 随后作为 **P2a** 单独实现。随后 **P2b** 先行落地 D4 站内通知中心（`notifications` 表、成员/管理员隔离端点、事件接线、到期提醒 sidekiq job、双端铃铛），未做 P2 的成员日志投影/自测，也未做 P4 外部通道与通知留存清理。D5 最终选择**自管 `team_member_quotas.current_usage/reset_duration/last_reset`**（不引用 `TableBudget` 行、不给 `governance_model_configs` 加 `scope_team_id`）：经核对预算列表/reset/dump/告警/删除路径会枚举所有 `governance_budgets` 行，复用会污染这些路径；自管方案独立加载、CAS 回写与周期 reset/dump，语义边界更清晰且可回滚。治理检查落在 Step 3.5（仅 `request.Model != ""`），写后通过 `ReloadTeamMemberQuota` 热刷新/驱逐；成员移除/退出/团队删除保留 DB 历史但不再生效。落地细节与风险见 `docs/team/status.md` 地雷 #26、#27。

- **文档性质**：**实施计划（Plan），不是现状说明**。本文档只描述后续要做什么、边界与验收标准；当前代码事实以 [`../status.md`](../status.md) 与 [`../README.md`](../README.md) 为准，附录 A 仅记录本次撰写时核对到的基线事实。
- **基线**：`main` @ `0a114fb9`（2026-12-26）。
- **关联文档**：`README.md`（业务目标与流程）、`status.md`（现状速查与地雷）、`docs/team/analysis/goal-{2,3,4,5}-*.md`（各目标缺口分析）、`docs/team/plans/goal-*/plan.md`（已落地阶段计划）。
- **本轮 P0 交付范围**：仅新增本文档，**不实现功能、不修改现有代码、不新增迁移**。本文档中所有「路由 / 表 / 中间件 / 页面」均为规划命名，最终以各阶段实施评审为准。

---

## 一、背景与目标

当前 celer-route 已经具备「管理员中台 + 成员只读门户」的团队共享基础：团队、成员、邀请、成员自助 VK、个人额度、团队预算、团队模型策略、标准价簿、团队定价档、对账、告警、成员门户均已有落地实现（详见 `status.md`）。下一阶段要把这套能力从「管理员统一运营」演进为：

**团队可自治、成员可自助排障、财务可对账、运营可通知、安全可审计的团队共享 LLM 网关。**

四个核心变化：

1. **团队可自治**：团队 `owner` / `admin` 在团队作用域内管理成员、邀请、模型策略、审批与团队内额度，平台管理员保留全局超集与计费/VK 生命周期权威。
2. **成员可自助排障**：成员能安全查看本人/本团队的请求元数据（脱敏投影），并用短期临时 token 自测密钥，不暴露 provider key 元数据与请求内容。
3. **财务可对账**：团队 owner/admin 可读团队账单口径（standard / billed / actual / delta 显式区分），价簿与对账具备 actor/reason 与结构化快照；预算仍按 actual 成本扣减。
4. **运营可通知、安全可审计**：站内通知（`notifications`）与持久化审计（`audit_logs`）落地；外部通道（SMTP / Slack / usage API）在默认关闭、SecretVar、SSRF 防护前提下渐进开放。

### 非目标（P0~P5 之外）

- 不做多管理员 RBAC 重构（admin 仍是全局超集，账号层面仍为单一 dashboard admin / member 账号模型）。
- 不开放成员直接编辑团队共享模板 VK / provider key（保持「管理员是 VK 生命周期唯一负责人」的既有取舍；团队 owner/admin 只读或走申请）。
- 不把预算/成员额度扣减口径从 **actual** 改为 standard（标准账单只作为报表/对账口径）。
- 不改 `core/` 与 provider 转换逻辑；若某一阶段确实触碰 `core/`，需按 `AGENTS.md` 同步补 provider-harness 用例。
- 不引入第三方消息队列/新外部依赖；异步任务复用 `framework/sidekiq` 与既有 `framework/webhooks` 基础设施。

---

## 二、用户故事地图

按「角色 × 旅程」组织，P0~P5 逐列补齐能力。每一格对后期阶段都是可独立验收的垂直切片。

| 角色 \ 旅程 | 进入团队 | 日常共享与自治 | 自助排障 | 对账与费用 | 通知 | 审计 |
|---|---|---|---|---|---|---|
| **平台管理员**（admin session） | 邀请/接受/停用/重置（已实现） | 全局团队 CRUD、VK 生命周期、预算/模型 ACL/定价档（已实现）；保留全局超集审批 | 全局日志详情（已实现，P2 与成员投影共用脱敏思路） | 价簿、对账 apply、盈亏报表（已实现）；P3 补 actor/reason 与结构化快照 | P4 管理员通知中心 + 外部通道配置（默认关闭） | P5 全局审计查询/导出，覆盖既有 `logAudit` 写入点 |
| **团队 owner** | 接受邀请成为 owner；最后一名 active owner 守卫（已实现） | **P1**：团队成员管理、邀请、模型策略、审批 `join_team`/`add_vk`、团队内成员额度；团队预算/共享模板只读 | **P2**：团队维度日志元数据投影（无 payload）、团队成员用量、临时 token 自测 | **P3**：团队 standard/billed/actual 只读账单与对账批次只读/导出（口径显式标注） | **P4**：团队角色变更/审批/预算阈值站内通知 | **P5**：团队审计只读（本团队动作） |
| **团队 admin** | 同上（分配路径已实现） | **P1**：与 owner 的差异见权限矩阵（不可触碰 owner、不可授予 owner） | **P2**：同 owner（团队日志/用量/自测） | **P3**：同 owner 只读 | **P4**：同 owner | **P5**：同 owner 只读 |
| **普通成员** | 邀请接受、自助登录 `/member`（已实现） | 个人额度、个人 VK、个人申请（已实现）；**P1**：团队内额度可见/待评审、团队信息与成员目录按矩阵限制 | **P2**：仅本人日志元数据投影、临时 token 自测、安全 setup-guide | **P3**：本人 actual 成本与额度水位（已有 `/api/member/usage`、`/api/member/quota` 延续）；不可看他人/团队标准账单 | **P4**：站内通知（审批结果、密钥/额度变化、预算阈值） | **P5**：仅本人相关审计（可选，默认不开放） |
| **非成员 / 跨团队用户** | — | **一律 404 折叠**（不泄露团队是否存在） | 仅能访问本人资源；团队作用域路由 404 | 同上 | 仅能读 `user_id = 本人` 的通知 | 无 |

> **核心故事线**：
> 1. 平台管理员把团队交给人（已实现）→ 团队 owner 在 `/member/teams/{team_id}/*` 自管成员与策略（P1）→ 成员在门户自测密钥、查脱敏日志（P2）→ 团队 owner 看只读账单并与平台对账（P3）→ 关键事件推送到人和外部通道（P4）→ 所有敏感写操作留下可查询、可导出的审计（P5）。

---

## 三、P0~P5 分阶段总览

| 阶段 | 主题 | 一句话目标 | 依赖 | 主要交付 | 不做什么（边界） | 阶段验收（DoD） |
|---|---|---|---|---|---|---|
| **P0** | 架构准备 | 冻结权限、路由、表结构、投影、通道与测试契约 | 既有身份/门户/治理基座 | 本文档；后续按评审落**最小共享代码骨架**（授权 helper、表模型/迁移占位、fixture helper 约定） | 本轮不实现功能、不改现有代码；骨架阶段不改现有响应/热路径 | 文档评审通过；决策项状态明确；迁移原则与 release-checklist 约定可执行；fixture 三会话策略确认 |
| **P1** | 团队可自治 | 团队 owner/admin 可在 `/api/member/teams/{team_id}/...` 管理本团队；引入团队内成员额度 | P0；现有 `team_members`、`team_model_policies`、`key_requests`、`invitations`、governance 热路径 | 团队作用域授权 helper；成员管理/角色/邀请/模型策略/审批 API；`team_member_quotas` 表与治理接入；成员门户团队管理 UI | 不放宽 admin 全局语义；`extend_quota` 仍归平台管理员；不开放共享模板 VK/provider key 写入；不信任请求体 `user_id` | 三角色权限矩阵单测/E2E 全绿；非成员 404 折叠；最后 owner 守卫保持；额度超限 402/429 语义正确；迁移幂等且可回滚 |
| **P2** | 成员可自助排障 | 成员安全看日志元数据 + 短期临时 token 自测密钥 | P1（团队作用域路由）；`framework/logstore`、`framework/temptoken` | `/api/member/logs`、`/api/member/logs/{id}`、团队作用域日志投影；`member_self_test` temp token scope；门户日志/自测 UI | 不返回任何 prompt/response payload；不返回 provider key 元数据；不新增明文 VK 存储；不改 logstore 表结构（除非独立评审） | 投影白名单测试（哨兵密钥/内容绝不出现）；跨团队/非本人 404；temp token TTL/一次性/失效联动；既有 `/member/*` 回归全绿 |
| **P3** | 财务可对账 | 团队只读账单视图 + 价簿/对账可追溯 | P1；现有 `standard_prices`、`team_pricing_profiles`、`billing_reconciliations`、cost/delta 报表 | 团队作用域只读账单 API/UI（口径显式标注）；`standard_prices` actor/reason 字段；对账结构化快照表/字段；可选 usage API 客户端（默认关闭，见 P4 安全边界） | 不改治理热路径 actual 扣减；`apply` 仍只校准 actual 不改 `standard_prices`；不做多币种/FX；不静默改历史日志成本 | 账单口径与 admin 报表同源；团队/成员看不到其他团队数据；actor/reason 与快照落库可查；迁移 additive；既有对账测试与不变量回归 |
| **P4** | 运营可通知 | 站内通知中心 + 外部通道安全开放 | P0 通知表设计、P1 角色、既有 alert/webhooks/sidekiq | `notifications` 表/API/UI；事件源接线（审批、角色、密钥、额度、告警）；SMTP/Slack/usage API 通道（默认关闭，SecretVar + SSRF） | 外部通道默认关闭；不阻塞请求热路径；通知不含凭证/令牌；不接受任意 URL 直连内网；不改既有 webhook 协议语义 | 用户隔离（只能读本人/本团队授权通知）；已读/未读状态；哨兵密钥不出现；默认配置下外部通道不可用且有明确状态；SSRF 拨号测试通过 |
| **P5** | 安全可审计 | 持久化 `audit_logs` + 审计查询/导出/留存 | P0 审计契约；P1~P4 动作清单；既有 `audithelpers.go` 写入点 | `audit_logs` 表/写入 helper/查询导出 API；补齐敏感写操作；留存清理 job；审计 UI（admin + 团队只读） | 不记录密钥/令牌/密码/请求 payload；不阻塞热路径；不做不可变 WORM/外部 SIEM（可导出）；不改既有业务错误语义 | 全动作白名单 diff 单测 + 哨兵值测试；查询权限与团队隔离；索引/留存/清理不阻塞启动；release-checklist PASS |

---

## 四、各阶段详细规划

### P0 架构准备（本轮交付：设计文档）

**目标**：在写任何团队自治/审计/通知代码前，把最容易返工的契约一次性定死：权限判定、路由与身份来源、表结构、迁移方式、日志投影、临时 token、外部通道边界、E2E 三会话 fixture。

**范围**
- 本文档（用户故事地图、P0~P5 计划、决策清单、影响面、迁移原则、测试策略）。
- 评审通过后允许落地的**最小共享骨架**（后续单独提交，不在本轮）：
  - 团队作用域授权 helper 的接口与错误语义（404 折叠 / 403 区分）；
  - `audit_logs`、`notifications`、`team_member_quotas` 表的字段定义评审（表模型与迁移可延后到对应阶段落地，避免提前引入空表）；
  - 请求上下文补充 `request_id` / 客户端 IP 的统一读取约定（供 P5 审计与 P4 通知 trace 复用）；
  - E2E fixture 扩展点约定（三角色会话构造 helper 名称与返回值）。

**依赖**：无代码依赖；依赖既有身份体系与 `status.md` 地雷清单。

**边界**：不新增 API、不改现有响应、不改 governance 热路径、不新增 config schema 字段、不新增环境变量、不新增数据库迁移（本轮仅文档）。

**验收**：本文档评审通过；决策清单中「已拍板」项无异议；待决策项指定 owner 与截止阶段；每个阶段的影响面清单与验收标准被接受。

---

### P1 团队可自治

**目标**：把现有 admin-only 的团队管理能力安全下放到团队作用域，让 owner/admin 可以自治，同时保持 admin 为全局超集，并引入「按团队成员额度」而不破坏现有个人总额与团队预算语义。

**范围**
1. **团队作用域授权 helper**（见 D1/D2）
   - 从 member session `BifrostContextKeyMemberUserID` 推导调用者；读取 `team_members(team_id, user_id)` 必须 `status=active`。
   - 非 active 成员 / 不存在团队 / 跨团队 → **404 折叠**；active 成员但角色不足 → **403**。
   - `role_in_team ∈ {owner, admin, member}`；`role_in_team` 不再只是展示字段（当前代码中管理面权限是全局 admin middleware，不读取它，见附录 A）。
2. **团队作用域路由**（`/api/member/teams/{team_id}/...`）
   - 成员管理：列表、改角色、移除（复用软删 + 停用该团队作用域 VK 的事务与最后 active owner 守卫）。
   - 邀请：创建/列表/重发/吊销（复用现有邀请事务与 token 规则；接受仍走公开 `/api/invitations/{token}`）。
   - 审批队列：本团队 `key_requests` 列表与 `join_team` / `add_vk` 审批；`extend_quota` 保留平台管理员（见权限矩阵）。
   - 团队模型策略：本团队 CRUD（复用 `TeamPolicyAllowsModel` / VK allowlist 校验与热加载）。
   - 团队只读信息：成员列表、共享水位/用量摘要、生效模型约束（不返回 provider key 元数据）。
3. **按团队成员额度**（见 D5）
   - 新增 `team_member_quotas` 表（推荐方案），支持团队 owner/admin 对**本团队成员**设置团队作用域额度；与个人 user-scope 总额并存，任一耗尽即拒（明确语义：个人额度 = 跨团队总额，团队内额度 = 该团队下该成员的额外上限）。
   - 治理热路径接入点见 D5；写入后热加载 `LocalGovernanceStore`。
4. **前端**
   - 成员门户新增团队管理视图（如 `/member/teams/$teamId`），按角色显示/隐藏入口；复用 `entitySelectors` 与 i18n 双语言；新增交互元素加 `data-testid`，不重命名既有 testid。

**依赖**：P0；既有 `team_members`、`invitations`、`key_requests`、`team_model_policies`、`governance`、`member_auth.go`。

**边界**
- admin 管理面 `/api/governance/*` 语义保持不变（admin 仍可操作所有团队）；新路由是增量成员会话面。
- `extend_quota` 仍是平台管理员审批（用户总额跨团队生效，不能让单个团队 owner 影响其他团队）。
- 不开放团队共享模板 VK / provider key 写入；`add_vk` 仍不自动建 VK（既有取舍）。
- 不修改 `BifrostContextKeyMemberUserID` 身份来源规则；请求体/查询参数里的 `user_id` 一律忽略或拒绝。
- 不改变最后一名 active owner 守卫与软删历史归因。

**验收**
- 权限矩阵表驱动 Go 测试（owner / admin / member / 非成员 / 跨团队）全部通过；非成员与跨团队 404、角色不足 403。
- 团队 owner/admin 在 UI 与 API 完成：邀请、改角色、移除、模型策略修改、审批 `join_team`、调整团队内成员额度；越权动作被拒且不产生数据变更。
- 额度生效：超团队内额度被治理层拒绝并返回与既有预算冲突一致的 402/429 语义；删除额度后回退到原有行为；热加载无需重启。
- 迁移测试（SQLite 内存 + PostgreSQL 环境）通过且可回滚；`release-checklist` PASS。
- E2E 三角色用例通过；既有 member-portal 三套 spec 不回归。

---

### P2 成员可自助排障

**目标**：成员和团队 owner/admin 能在不接触敏感内容与 provider key 元数据的前提下定位问题：看请求元数据、看失败原因摘要、用短期临时 token 自测密钥。

**范围**
1. **成员日志安全投影**（见 D6）
   - 新端点（规划）：`GET /api/member/logs`、`GET /api/member/logs/{log_id}`（本人范围）；团队维度在同一套路由族下提供 `GET /api/member/teams/{team_id}/logs`、`GET /api/member/teams/{team_id}/logs/{log_id}`（owner/admin）。
   - 仅元数据白名单；严格过滤 `UserID`/`TeamIDs` 范围；查询失败/不存在/越权统一 404 折叠。
2. **临时 token 自测**（见 D7）
   - 新 temptoken scope（规划名 `member_self_test`）绑定 `resource_id = virtual_key_id`，TTL ≤ 15 分钟；成员通过本人会话签发，服务端加载 VK 值发起极小固定自测请求，**不把 VK 明文写入 temp token 或任何新表**。
   - 自测不算“请求内容排障”，返回状态/模型/延迟/错误类型摘要；不返回上游原始响应与 provider key 信息。
3. **前端**
   - 成员门户新增「我的日志 / 排障」页（如 `/member/logs`）与密钥行「自测」入口；团队 owner/admin 在团队管理视图内查看团队日志元数据。
   - 展示口径说明（cost 为网关 actual 成本、不含 payload）；错误态与 404 折叠一致，不暴露团队/资源存在性。

**依赖**：P1（团队作用域授权与路由）；既有 `framework/logstore` 查询接口与 `framework/temptoken`。

**边界**
- 不返回任何请求/响应内容（`input_history`、`responses_input_history`、`output_message`、`raw_request`、`raw_response`、passthrough body、tools/audio/image 等）。
- 不返回 provider key 元数据（`selected_key_id`、`selected_key_name`、`attempt_trail`、provider config/keys、routing/plugin 内部日志）；不改变 admin `/api/logs` 现有行为。
- 不新增 logstore 表或列；若确需索引，按 release-checklist 的 logstore 后台索引路径单独评审，不放进启动同步迁移。
- 自测不得写入/复制 VK 明文到新表、日志、通知或审计；不提供任意 prompt 注入接口（固定极小请求或受限模板）。

**验收**
- 投影白名单 Go 测试：在日志中埋入哨兵 VK/密钥/密码/prompt 文本，响应中均不出现；`content_hidden` / `payload_stripped` 行仍安全返回元数据。
- 范围测试：成员只能看到本人日志；成员调用团队日志 403；其他团队用户调用 404；owner/admin 仅看到本团队日志（元数据）。
- temp token：过期/已消费/已停用 VK 均拒绝；轮换/停用 VK 或退出团队后 token 失效；token 表仅存 hash + 加密 token；自测响应不含 provider key 元数据。
- UI 页面在 3 个角色下状态正确；E2E 通过；既有 spec 回归。

---

### P3 财务可对账

**目标**：让团队 owner/admin 看懂「团队账单 vs 网关实际成本」，并让价簿与对账过程可追溯（actor/reason + 结构化快照），继续维持预算按 actual 扣减的不变量。

**范围**
1. **团队只读账单视图**
   - 端点规划：`GET /api/member/teams/{team_id}/billing/summary|details|export`（owner/admin），数据源复用 admin 端 cost/gateway-delta/team-pricing 计算逻辑，字段显式区分 `cost_actual`、`cost_standard`、`cost_billed`、`delta`、`pricing_as_of`、`price_mode`、`cost_accuracy`，并在响应中带口径说明。
   - 成员本人视图延续 `/api/member/usage`（actual + 额度水位），不暴露团队标准账单与成员间明细（除非 owner/admin 请求）。
2. **价簿可追溯**
   - `standard_prices` 增加 `created_by_user_id` / `reason` 等 additive 字段（或独立审计事件引用），新建/删除/同步写操作记录 actor/reason；仅未来生效行删除语义不变。
3. **对账可追溯**
   - 对账结构化快照（新增 additive 表或独立快照表，如 `billing_reconciliation_snapshots`，记录 batch_id、provider、period、调整前后、ratio、applied_by、applied_at、notes 摘要），替代仅存 `notes` 文本；保留 apply 事务、防重复 apply、`standard_prices_modified=false`、`cost-recalc` 提示。
4. **可选外部 usage API 客户端**
   - 若纳入本阶段，必须遵守 D8：默认关闭、SecretVar 凭据、SSRF 严格拨号、离线/按需运行、preview 后才 apply、无定时隐式批量拉账单；未配置时 capabilities 继续 `usage_api_available=false`。

**依赖**：P1；既有 `reports_cost.go`、`reports_standard_prices.go`、`reports_reconciliation.go`、`standard_prices` / `team_pricing_profiles` / `billing_reconciliations`；P0 审计契约供 actor/reason 字段对齐（持久化审计表在 P5）。

**边界**
- 治理热路径 budget / member quota 继续按 **actual** 扣减；标准账单只读展示，不改 402/429 判定。
- 对账 `apply` 仍只校准 actual 侧 datasheet，不改 `standard_prices`；历史日志仍需 `cost-recalc`。
- 不做多币种/FX、不做定时对账 ticker、不改变上传发票/手工录入降级路径。

**验收**
- 团队只读账单数字与 admin 同窗口/同团队报表一致（共享计算函数测试）；非成员/跨团队 404，普通成员访问团队账单 403。
- 价簿新建/删除/sync 与对账 apply 的 actor/reason/结构化快照可查询；哨兵密钥不出现。
- 对账 apply 不变量回归（重复 apply 409、ratio 5× 限制、24h sync 保留校准、`standard_prices` 不被改写）全部通过。
- 新增字段/表迁移 additive；`release-checklist` PASS；既有 reports/reconciliation 测试不回归。

---

### P4 运营可通知

**目标**：让关键事件到达正确的人（站内通知优先），并在明确安全边界下可选开放外部通道；不在请求热路径阻塞通知 I/O。

**范围**
1. **站内通知（`notifications`）**（见 D4）
   - 表 + 服务 + 端点：成员侧 `GET /api/member/notifications`、标记已读（单个/全部）；管理员侧端点形态按 D4 待决策项拍板。
   - 事件源（首批建议）：邀请接受/拒绝、`key_requests` 审批结果（含 `member_quota_applied:false` 提示）、角色变更/移除/退出团队、VK 轮换/停用、额度/预算阈值告警（复用告警事件）、团队内成员额度变更（P1）。
   - 写通知在业务事务提交后 best-effort 入队/写入，失败只告警不回滚业务。
2. **外部通道（默认关闭）**（见 D8）
   - SMTP：邮件通知模板（转义用户内容、链接直达门户不含会话/临时 token）；凭据与主机配置走 SecretVar + 显式配置开关。
   - Slack：复用/对齐既有 webhook 签名与投递机制（或专用 Slack adapter），webhook URL 作为 SecretVar，不落日志。
   - usage API：见 P3 / D8。
   - 所有外部投递走 sidekiq 任务与有界重试，不进请求热路径；失败结果可查。
3. **前端**
   - 成员壳与管理员壳都增加通知入口（铃铛/通知中心），支持未读计数、分页、标记已读、跳转 `link`（仅站内相对路径白名单）。
   - 管理端设置页新增外部通道配置卡片（默认关闭状态可见，凭据只写不读/一次性显示）。

**依赖**：P0 通知表设计；P1 团队角色（决定团队通知受众）；既有 `framework/sidekiq`、`framework/webhooks`、告警评估/事件管线。

**边界**
- 外部通道默认关闭，未配置时 UI/API 明确显示「未启用」，绝不静默尝试投递。
- 通知 `title/body/link` 禁止包含密钥、令牌、密码、请求 payload；`link` 仅允许站内路径白名单（禁止 `javascript:`、外部跳转与带凭据 query）。
- 管理员通知与成员通知严格隔离；member session 不能读取 admin audience 记录。
- 不改既有 webhook 协议/签名语义；Slack/SMTP 不替代既有告警 webhook 订阅。

**验收**
- 通知表迁移幂等、可回滚；用户只能读 `user_id = 本人` 或经团队成员校验的团队通知；管理员通知无越权泄露。
- 事件写通知与已读/未读状态测试；通知内容哨兵测试（不出现 VK/provider key/token/password）。
- 默认配置下外部通道 disabled 且 API/UI 状态一致；启用后 SSRF 拨号测试（loopback/private/CGNAT/元数据阻断）、超时/重试上限、SecretVar 脱敏测试通过。
- E2E：审批通过后成员看到通知并标记已读；既有告警/webhook 测试不回归。

---

### P5 安全可审计

**目标**：把现有分散在进程日志中的安全写操作收敛为持久化、可查询、可导出、按团队隔离的 `audit_logs`（同时保留结构化进程日志作为运维备份）。

**范围**
1. **`audit_logs` 表与写入 helper**（见 D3）
   - 新表 + store 方法；统一 `audit.Event` 写入入口（由现有 `audithelpers.go` 的 `logAudit` 演进，先双写：进程日志 + DB best-effort）。
   - 覆盖动作清单：provider key rotate、成员 VK create/rotate/disable、用户停用/重置令牌/角色变更、邀请 create/resend/revoke/accept/decline、团队/成员角色变更/移除/退出、模型策略写入、审批通过/拒绝、团队内额度写入、价簿/定价档/对账 apply、外部通道配置变更、P4 通知相关敏感写操作。
   - 每条记录使用**写白名单 diff**（见 D3），禁止全量对象快照。
2. **查询与导出**
   - 管理员：`GET /api/governance/audit-logs`（过滤：action/actor_type/actor_id/team_id/target_type/target_id/时间窗口/分页）+ CSV 导出；写入不可通过 API 修改/删除。
   - 团队只读：`GET /api/member/teams/{team_id}/audit-logs`（owner/admin，仅 `team_id` 匹配本团队，脱敏字段与 admin 一致）。
   - 套餐级留存策略：后台 sidekiq 清理 job 按批删除过期行（保留天数可先固定/后续配置化，避免启动迁移做清理）。
3. **前端**
   - 管理端新增审计中心页面（如 `/workspace/audit` 或安全设置子页），支持过滤、详情 diff、CSV 导出；团队管理视图内审计只读 tab。
4. **请求关联**
   - 统一从请求上下文读取/生成 `request_id`，记录客户端 IP（默认 `RemoteAddr`，代理信任策略需显式评审后启用 XFF）；不把 token/cookie 写入审计。

**依赖**：P0 审计字段与白名单契约；P1~P4 的动作命名；现有 `audithelpers.go` 调用点；`framework/sidekiq` 做清理。

**边界**
- 审计写入 best-effort（异步或请求后写入），**阻塞热路径**与业务失败语义不被审计故障改变；若业务事务回滚，不应留下“成功”审计（写入时机在提交后）。
- 禁止记录密钥/令牌/密码/payload/完整请求头；`before_json`/`after_json` 只保留白名单字段与长度上限。
- 不改变既有 `logAudit` 进程日志格式的运维可读性（双写过渡期）；不把审计表放到 logstore 高频表；不实现 WORM/外部 SIEM。
- 不做启动期全量回填历史进程日志（不可行）；仅覆盖上线后的写操作，历史窗口由现有进程日志承担并显式说明。

**验收**
- 表迁移（新建表 + 索引）在 SQLite/PostgreSQL 幂等，可回滚；`release-checklist` PASS（启动同步路径 O(1)）。
- 写白名单与哨兵测试：传入含 provider key/VK 明文/password/token 的对象，序列化后的 `before_json`/`after_json` 断言不含任何哨兵值；超长字段截断。
- 权限测试：admin 可全量查询；team owner/admin 仅本团队；member/非成员 404/403；导出遵循同权限。
- 动作覆盖检查：敏感写 handler 调用审计 helper（可用测试注册表或静态清单核对）；清理 job 分批且有界。

---

## 五、阶段—文件 / 模块影响面清单

> 仅列**预计改动面**；带「新」的为规划新建文件，带「复用/参考」的为现有基线。P0 本轮实际只新增本文档。

| 阶段 | 后端 handlers / server | configstore / tables / migrations | plugins / framework | 前端 UI | 测试 | 文档 |
|---|---|---|---|---|---|---|
| **P0** | 无运行时改动（后续骨架：团队作用域授权 helper，新 `transports/celer-route-http/handlers/memberteamscope.go`） | 无迁移（后续：`tables/{auditlog,notification,teammemberquota}.go` 模型评审） | 无 | 无 | fixture 契约评审（`tests/e2e/core/fixtures/member.fixture.ts` 扩展点约定） | **新增 `docs/team/analysis/user-story-map-plan.md`**；更新 `README.md`/`status.md` 的规划索引（后续） |
| **P1** | 新团队作用域 handler（成员/邀请/模型策略/审批/额度）；复用 `invitations.go`、`keyrequests.go`、`teammodelpolicies.go` 的业务与事务；`member_auth.go` 身份约定；`server.go` 路由与中间件接线；`audithelpers.go` 记录动作（P5 再落表） | 新 `tables/teammemberquota.go`；`migrations.go` 末尾追加迁移并在 `configstoreMigrationSteps` 注册；`store.go`/`rdb.go`/sqlite/postgres 方法；**同步更新所有 ConfigStore fake/mock**（如 `transports/celer-route-http/lib/config_test.go`、handler 测试 fake） | `plugins/governance/store.go`（加载/热更新小编额 map、`collectBudgetsFromHierarchy`/用量回写接入）；`plugins/governance/main.go`（Step 4 附近新增团队内额度检查）；`plugins/governance/resolver.go`；预算重置 worker 兼容性验证 | 新成员门户团队管理视图（`ui/app/member/teams/$teamId/*`）；`memberShell.tsx` 导航；`ui/lib/store/apis/teamsApi.ts`（成员侧团队作用域 API）或新 API 文件；`ui/locales/{en,zh-CN}/*`；`ui/lib/types/schemas.ts` | 新 handler 测试（权限矩阵/404 折叠/最后 owner/审批/额度）；`framework/configstore` 迁移与 store 测试；`plugins/governance` 热路径测试；扩 `member.fixture.ts`（三角色/跨团队）；新 `team-autonomy.spec.ts`；既有 `member-portal.spec.ts` / `member-requests.spec.ts` / `invitation-accept.spec.ts` 回归 | 更新 `docs/team/{README,status}.md`；`website/docs/` 团队自治/成员额度文档 |
| **P2** | 新 `transports/celer-route-http/handlers/memberlogs.go`（投影 DTO + 范围过滤）；`membervirtualkeys.go`（自测签发/执行）；`temptokens.go`（注册 `member_self_test` scope）；`server.go` 接线 | 无表结构变更（优先）；若需查询优化仅加 store 方法，不改 `framework/logstore` 表（如确需索引走 logstore 后台索引路径单独评审） | `framework/temptoken/scope.go`（scope 常量）；复用 `service.go`（hash + 加密存储）；`framework/logstore` 读取接口复用（`SearchFilters` 已有 `UserIDs`/`TeamIDs`） | 新成员日志/排障页（`ui/app/member/logs/*`）；密钥行自测 Sheet；`ui/lib/store/apis/logsApi.ts`（成员投影 API 或新文件）；团队管理视图内团队日志 tab；i18n | 投影哨兵/字段白名单测试；范围隔离与 404 折叠测试；temp token TTL/失效/不落明文字符串断言；E2E `member-logs.spec.ts` | `website/docs/` 成员排障/自测说明；`status.md` 更新 |
| **P3** | `reports_cost.go`、`reports_standard_prices.go`、`reports_reconciliation.go` 抽取/复用团队只读账单逻辑；新团队作用域账单 handler（如 `memberbilling.go`）；`server.go` | `tables/standard_price.go` additive 列（actor/reason）；新对账结构化快照表（如 `tables/billing_reconciliation_snapshot.go`）+ `migrations.go` 追加步骤；store/rdb 方法 | `framework/sidekiq/jobs/reconciliationjob.go`（若启用 usage API 客户端）；`framework/modelcatalog` 取价缓存不变量回归；无治理热路径改动 | 成员门户团队账单只读页（`ui/app/member/teams/$teamId/billing/*` 或复用团队视图 tab）；admin 价簿/对账页补齐 actor/reason/快照展示；`reportsApi.ts`；i18n | 账单口径一致性测试（与 admin 同函数）；team 隔离测试；对账 apply 不变量回归；迁移测试；E2E 团队只读账单 | 更新 `README.md` 边界（团队标准账单只读开放范围）、`status.md`、对账/价簿文档 |
| **P4** | 新 `transports/celer-route-http/handlers/notifications.go`（成员 + 管理员端点）；外部通道配置 API（可进 `config.go` 或独立 handler）；事件源在既有写 handler 提交后调用通知服务；`server.go` | 新 `tables/notification.go` + `migrations.go` 追加步骤 + `store.go`/`rdb.go` 方法（ConfigStore 接口同步 mock）；若需外部通道投递记录表，单独评估 | 新通知写入/查询服务（可放 `framework/` 或 handlers 内部）；复用 `framework/sidekiq` 做投递/重试；新 SMTP/Slack adapter（如 `framework/notify/`）；复用 `framework/webhooks` 签名/SSRF 客户端；`transports/config.schema.json` 新增默认关闭字段；SecretVar 通道凭据 | 成员壳/管理员壳通知铃铛与通知中心（如 `ui/app/member/notifications/*`、admin 通知抽屉/页）；管理端外部通道设置卡片；`notificationsApi.ts`；i18n | 通知隔离/已读/链接白名单测试；哨兵内容测试；外部通道默认关闭/SSRF/SecretVar 脱敏测试；事件源集成测试；E2E `notifications.spec.ts` | `website/docs/` 通知与外部通道配置（默认关闭/SSRF/凭据）；`status.md` |
| **P5** | 新 `transports/celer-route-http/handlers/auditlogs.go`（admin 查询/导出、团队只读）；`audithelpers.go` 扩展为 DB + 进程日志双写；各敏感 handler 补齐审计事件；请求 ID/IP 读取约定（中间件或 helper） | 新 `tables/auditlog.go` + `migrations.go` 追加步骤 + 索引 + store/rdb 查询/清理方法（ConfigStore 接口同步 mock） | `framework/sidekiq` 留存清理 job；审计写入 best-effort（请求提交后/异步队列）；不触碰 governance/logstore 热表 | 管理端审计中心页（如 `ui/app/workspace/audit/*` 或安全页子视图）；团队管理视图审计只读 tab；`auditLogsApi.ts`；i18n | 白名单 diff/哨兵测试；权限/团队隔离/导出测试；迁移/清理测试；动作覆盖测试；E2E 审计查询 | `website/docs/` 审计字段/留存/告警与审计差异；`status.md`；`catalog`/security 文档同步 |

**跨阶段注意事项**

- **ConfigStore 接口变更**：新增表通常伴随 `framework/configstore/store.go` 接口方法与 `rdb.go`/`sqlite.go`/`postgres.go` 实现；仓库中存在多个 fake/mock store（`transports/celer-route-http/lib/config_test.go` 与各 handler 测试内 fake），每次接口扩展必须同步更新，否则 transports 测试编译失败。
- **UI**：任何涉及 `ui/` 的提交前按仓库规范执行 `cd ui && npm run format`，并跑 `npm run i18n:check`（en/zh-CN 键集合 + 代码引用双闸门）。
- **provider-harness**：P0~P5 计划只改 `transports/`、`framework/`、`plugins/`、`ui/`、`docs/`；若某阶段不可避免改到 `core/` wire-visible 行为，必须同时补 `tests/e2e/api/collections/provider-harness.json` 用例；否则在阶段 PR/提交说明中显式声明豁免原因。

---

## 六、已拍板 / 待决策项清单

> 说明：标「**已拍板（P0 基线）**」的是本文档冻结并作为后续实现约束的建议，评审未提出反对即按此执行；标「**待决策**」的需在对应阶段开工前由主 agent/用户拍板，并记录到本节。

| ID | 决策项 | 结论 / 建议 | 状态 | 最晚决策时点 |
|---|---|---|---|---|
| D1 | 团队作用域权限判定与错误语义 | active + role∈{owner,admin}；非成员/跨团队 404 折叠；角色不足 403；owner/admin 权限矩阵见下 | 已拍板（P0 基线） | P0 |
| D2 | 团队作用域路由与身份来源 | `/api/member/teams/{team_id}/...`；身份只取 member session `BifrostContextKeyMemberUserID`，绝不信任请求体 `user_id` | 已拍板（P0 基线） | P0 |
| D3 | `audit_logs` 表结构与脱敏 | 字段/索引/白名单 diff/禁记清单见下；保留期与查询权限细节待 P5 开工前定 | 已拍板（字段基线）+ 细节待决策 | P0（字段）/ P5（留存） |
| D4 | `notifications` 表结构与管理员通知形态 | 字段基线见下；管理员通知采用「单表 + `audience` + 可空 `user_id`」或独立接口/表 | 字段基线已拍板；管理员形态**待决策** | P4 开工前 |
| D5 | 按团队成员额度方案 | 推荐新增 `team_member_quotas` 表；不推荐给 `governance_model_configs`/预算加 `scope_team_id`；降级方案见下 | 推荐方案已拍板；预算复用细节 P1 前确认 | P1 开工前 |
| D6 | 成员日志安全投影规则 | 仅本人/本团队、元数据白名单、去 payload 与 provider key 元数据 | 已拍板（P0 基线） | P0 |
| D7 | 短期临时 token 自测方案 | 复用 `framework/temptoken` + `temp_tokens`（hash + 加密），不落库 VK 明文；新 scope `member_self_test` | 已拍板（P0 基线） | P0 |
| D8 | 外部通道安全边界 | SMTP / Slack / usage API 默认关闭；SecretVar 凭据；SSRF 严格拨号；离线/异步；具体厂商与是否首启**待决策** | 边界已拍板；启用范围待决策 | P4 开工前 |
| D9 | 迁移/兼容/E2E 策略 | additive、幂等、SQLite+PostgreSQL、经过 release-checklist；E2E 三角色会话复用现有 fixture | 已拍板（P0 基线） | P0 |

### D1 团队作用域权限（已拍板基线）

- **判定**：member session 解析出 `user_id` 后，查询 `team_members(team_id, user_id)`：
  - 行不存在 / `status != active` / 团队不存在 → **404**（折叠为「not found」，不区分团队不存在与无权访问，防拓扑探测）。
  - `status = active` 且 `role_in_team = member` 执行 owner/admin 专属动作 → **403**。
  - `role_in_team ∈ {owner, admin}` 按以下矩阵授权。
- **owner / admin / member 权限矩阵（建议冻结）**：

| 能力 | 团队 owner | 团队 admin | 普通 member | 非成员 / 跨团队 |
|---|---|---|---|---|
| 查看团队基本信息 / 成员列表 | ✅ | ✅ | ❌ 403（本人信息走 `/api/member/me`） | ❌ 404 |
| 邀请创建 / 列表 / 重发 / 吊销 | ✅ | ✅ | ❌ 403 | ❌ 404 |
| 修改成员角色 | ✅（含 owner/admin/member；最后一名 active owner 不可降级 409） | ✅ 仅限 `member ↔ admin`；**不可**操作 owner、不可授予 owner | ❌ 403 | ❌ 404 |
| 移除成员（软删 + 停用该团队作用域 VK） | ✅（不可移除最后一名 active owner 409） | ✅ 仅限移除 `member`；不可移除 owner/admin | ❌ 403 | ❌ 404 |
| 审批 `join_team` / `add_vk`（本团队） | ✅ | ✅ | ❌ 403 | ❌ 404 |
| 审批 `extend_quota` | ❌（保留平台管理员） | ❌ | ❌ | ❌ 404 |
| 团队模型策略读（含生效模型交集） | ✅ | ✅ | 仅 `setup-guide` 收窄结果（既有） | ❌ 404 |
| 团队模型策略写 | ✅ | ✅ | ❌ 403 | ❌ 404 |
| 团队预算 / 限流 / 定价档 / 共享模板 VK / provider keys | 仅只读摘要（脱敏水位/配置摘要，无 provider key 元数据） | 仅只读摘要 | 仅 `/api/member/quota` 团队共享水位 | ❌ 404 |
| 团队预算 / 共享模板 VK / provider keys 写 | ❌（仅平台管理员） | ❌ | ❌ | ❌ |
| 团队内成员额度（`team_member_quotas`，P1） | ✅ 仅本团队成员，可读写（写需审计） | ✅ 仅本团队成员，可读写（写需审计） | 仅读取本人额度（通过 `/api/member/quota`） | ❌ 404 |
| 团队日志元数据（P2） | ✅ 本团队（脱敏投影） | ✅ 本团队（脱敏投影） | 仅本人日志（无团队他人） | ❌ 404 |
| 团队只读账单（P3） | ✅ | ✅ | ❌ 403（仅本人 usage） | ❌ 404 |
| 团队审计只读（P5） | ✅ 本团队 | ✅ 本团队 | ❌ 403 | ❌ 404 |

- **与现有行为的关系**：平台管理员（admin session）仍通过既有 `/api/governance/*` 管理所有团队，语义不变；`extend_quota` 涉及跨团队个人总额，继续由平台管理员审批（避免团队 owner 影响该成员在其他团队的额度）。
- **最后一名 active owner 守卫**：复用现有 `CountActiveTeamOwners` 事务内校验（降级/移除/自助退出均 409），P1 不得绕过；审批 `join_team` 仍只授予 `member`。

### D2 团队作用域路由与身份来源（已拍板基线）

- **路由约定**：团队作用域成员路由统一为
  `/api/member/teams/{team_id}/<resource>[/{id}]`
  （例如规划：`/members`、`/invitations`、`/model-policies`、`/key-requests`、`/quotas`、`/logs`、`/billing`、`/audit-logs`）。
  - 现有非团队作用域的成员路由（`/api/member/virtual-keys`、`/api/member/key-requests`、`/api/member/me` 等）保持不变；不新增旧路径重定向。
  - 公开邀请接受/拒绝端点 `/api/invitations/{token}` 不变。
- **身份来源**：所有成员端点（含团队作用域）调用者身份**只**取自 `MemberAuthMiddleware` 写入的 `BifrostContextKeyMemberUserID`（当前代码见 `member_auth.go`）；请求体/查询参数中的 `user_id`、`actor_id`、`role_in_team` 均视为不可信输入：
  - 客户端不可指定/覆盖操作者身份；
  - 路径中的 `{user_id}`（如改角色/移除目标）只能是**目标对象**，且必须先通过团队作用域所有者校验与成员关系校验；
  - 请求体若夹带 `user_id` 字段：忽略或 400 拒绝（实现阶段二选一并写测试固化；推荐忽略并在 handler 测试中断言未生效）。
- **角色与成员状态**：`team_members.status=active` + `role_in_team`；`invited`/`removed` 不授予任何团队作用域权限；`users.status` 由 session middleware 保证 active（既有行为）。

### D3 审计表 `audit_logs` 字段设计（基线已拍板；留存细节待 P5 决策）

**表：`audit_logs`**（configstore 表，非 logstore 高频表；append-only）

| 字段 | 类型/约束 | 说明 |
|---|---|---|
| `id` | `varchar(36)` PK | UUID |
| `actor_type` | `varchar(20) not null` | `admin` / `member` / `system`（与现有 `audithelpers.go` 常量对齐） |
| `actor_id` | `varchar(255) not null` | admin 为用户名标识（与 `adminActorFromStore` 一致）或 user id；system 可为空串，禁止猜造 |
| `actor_email` | `varchar(320)` nullable | 写入时快照（用户后续改名/删除仍可读）；system 可空；不经卡片/日志泄露 |
| `action` | `varchar(100) not null` | 点分命名，如 `invitation.create`、`team_member.role_change`、`virtual_key.rotate`、`reconciliation.apply` |
| `target_type` | `varchar(50) not null` | e.g. `invitation`、`team_member`、`virtual_key`、`user`、`standard_price`、`billing_reconciliation`、`notification_channel` |
| `target_id` | `varchar(255)` nullable | 目标标识（不存明文凭证） |
| `team_id` | `varchar(255)` nullable | 团队作用域过滤键；全局动作为 NULL/空 |
| `summary` | `varchar(500)` | 人类可读摘要（不含敏感值，长度截断） |
| `before_json` | `text` nullable | 白名单 diff（变更前），长度上限并截断 |
| `after_json` | `text` nullable | 白名单 diff（变更后） |
| `request_id` | `varchar(255)` nullable | 关联请求 ID（从请求上下文/生成器获取） |
| `ip` | `varchar(64)` nullable | 客户端 IP（默认 `RemoteAddr`；XFF 仅在显式受信代理评审后启用） |
| `created_at` | `timestamp not null` | UTC 写入时间 |

**索引（建议）**：
- `(team_id, created_at)` —— 团队审计倒序分页；
- `(actor_id, created_at)` —— 追查某个操作者；
- `(action, created_at)` —— 按动作筛选；
- `(target_type, target_id, created_at)` —— 追查某个对象历史；
- `(created_at)` —— 全局时间窗口筛选与留存清理。
- 新建表在启动迁移中 O(1)；索引随建表创建（空表），如需后续大表在线索引调整，按 release-checklist 评审，不在启动做隐式重建。

**禁止记录（硬约束）**：
- 任何密钥/令牌/密码明文或哈希：provider key value、`SecretVar` 值、VK 明文 value、invitation/reset/temp token、session token、password/password_hash/API key、webhook secret、SMTP/Slack 凭据。
- 请求/响应 payload：`input_history`、`output_message`、`raw_request/response`、tools、图片/音频等；不引用日志内容。
- 完整请求头/Cookie/Authorization；`before_json`/`after_json` 禁止整对象 JSON 序列化回传（只允许动作级白名单字段，如角色变更仅 `{role_in_team}`、邀请状态仅 `{status, role_in_team}`、VK 停用仅 `{is_active, disabled_reason}`）。
- 防御性兜底：序列化前对字段集合做白名单裁剪，长度上限（如每字段 ≤ 4KB、总 JSON ≤ 8KB），禁止把 `tables.*` 整行直接交给审计序列化。

**写入语义**：业务写成功后 best-effort 写入（事务提交后；失败只 `logAuditWarn`，不改变业务成功/失败）；审计行不可通过公开 API 更新/删除；清理只由后台留存 job 按批执行。留存天数与是否允许团队 owner 看本团队审计范围见 P5 开工前细节确认（默认建议：admin 全量 + team owner/admin 本团队只读；留存默认值在 P5 与用户在评审中确定，避免未经确认的配置变更）。

### D4 通知表 `notifications` 字段设计（字段基线已拍板；管理员形态待决策）

**表：`notifications`**

| 字段 | 类型/约束 | 说明 |
|---|---|---|
| `id` | `varchar(36)` PK | UUID |
| `user_id` | `varchar(255)` nullable | 接收成员 user id；管理员通知形态见待决策项 |
| `team_id` | `varchar(255)` nullable | 团队作用域通知归属（用于团队过滤与权限校验），全局通知为 NULL |
| `kind` | `varchar(64) not null` | 事件类型，如 `key_request.approved`、`team.role_changed`、`quota.updated`、`budget.threshold`、`invitation.accepted` |
| `title` | `varchar(255) not null` | 不含敏感信息 |
| `body` | `text` | 摘要说明；禁止密钥/令牌/密码/payload |
| `link` | `varchar(500)` nullable | 站内相对路径白名单（如 `/member/requests`、`/member/teams/{id}`、`/workspace/...`）；拒绝外部 URL 与 `javascript:` |
| `read_at` | `timestamp` nullable | NULL = 未读；写入 UTC 时间 = 已读（单条或全部） |
| `created_at` | `timestamp not null` | 创建时间（倒序查询） |

**建议索引**：`(user_id, read_at, created_at)`（成员未读/列表）、`(team_id, created_at)`（团队通知/清理）；可选 `(kind, created_at)`。

**管理员通知形态（待决策，两个候选）**
- **方案 A（推荐）**：共用 `notifications` 表，additive `audience varchar(32) not null default 'user'`（取值 `user` / `admin`），管理员通知 `user_id` 为空、`audience='admin'`；成员接口 SQL 硬编码 `audience='user' AND user_id=<session user>`（绝不返回 admin 行）；管理员接口 `audience='admin'` 走 admin middleware。优点：单一表/单一清理与 UI 组件；未来多管理员时需再引入 `notification_receipts` 做每人已读状态（当前单 admin 可用 `read_at`）。
- **方案 B**：管理员通知独立表/独立接口（如 `admin_notifications`），彻底隔离字段与生命周期；代价是表/查询/清理/UI 双份实现。
- **P0 建议**：P4 开工前在评审中选 A（推荐）或 B；无论哪种，**严禁 member session 读 admin audience 行**，且 `team_id` 范围需在查询时二次校验调用者 active owner/admin 成员关系。

**事件与投递**：站内通知写库即可（请求/事务后 best-effort）；外部通道（SMTP/Slack）作为独立投递任务从通知事件扇出，失败不回滚站内记录；通知体不拼接密钥/原始请求内容。

### D5 按团队成员额度方案（推荐方案已拍板；细节 P1 前确认）

**问题**：现有成员额度 = `governance_model_configs` 上 `scope=user` + wildcard `model_name` 的单条个人总额（`extend_quota` 覆盖为新总额，跨所有团队生效）。团队自治需要「团队 owner/admin 给本团队成员设一个仅在本团队生效的额度」而不影响其他团队，也不破坏现有个人总额与团队预算。

**方案对比**

| 维度 | 方案 A（推荐）：新增 `team_member_quotas` 表 | 方案 B：给 `governance_model_configs` / `governance_budgets` 增加 `scope_team_id` |
|---|---|---|
| 数据隔离 | 新表独立，不污染现有任意 scope 的行语义 | 需改变既有 scope 唯一性/含义（user → user×team），所有按 scope=user 查询的路径都要适配 |
| 迁移风险 | additive 新表 + O(1) 创建；旧代码完全忽略；无存量行回填 | 既有表上加列/改索引/可能回填；SQLite 索引/约束变更风险；治理所有查询需兼容新旧语义 |
| 热路径改动 | 在 governance 扩展一个新额度类型/检查点 | 改动 `collectModelConfigsFor`、`EvaluateUserRequest`、scope 链、配额 API 等共享逻辑，回归面大 |
| 语义清晰度 | 个人总额（跨团队）与团队内额度（按 team×user）边界清晰 | 同一张表塞两种含义，容易混淆覆盖/叠加与重置窗口 |
| 回滚 | 关闭功能/清空或 drop 新表即回到现状；不丢现有数据 | 回滚列/索引复杂，且需清理混合语义行 |
| 风险 | 需要小心接入治理加载、用量回写与重置 | 对现有全部租户影响面不可控 |

**明确推荐：方案 A（新增 `team_member_quotas` 表）**。

- **表结构建议（P1 细化）**：
  - `id`、`team_id`、`user_id`（唯一索引 `(team_id, user_id)`）、`budget_id`（可选，指向复用 `governance_budgets` 行承担窗口/用量重置）、`max_limit`、`reset_duration`、`current_usage`（若不复用 budget 行）、`last_reset`、`created_by_user_id`、`created_at`、`updated_at`。
  - 推荐优先复用既有 `TableBudget` 行（新表持有 `budget_id` 引用）以复用已有的预算检查/用量回写/周期重置机制；**开工前必须验证**：预算重置 worker 是否按全表扫描/按归属类型处理、预算管理列表/quota API 是否会枚举到该行、删除团队/成员时的清理策略、SQLite/PostgreSQL 索引与并发写。若验证成本高，降级为 `team_member_quotas` 自带 `current_usage/reset_duration/last_reset` 并复用 `CheckBudget` 纯逻辑，由治理 PostLLMHook 单独回写（不推荐首选，但保持不回退到方案 B）。
- **与 `plugins/governance` 热路径的集成点（计划）**：
  1. **加载/缓存**：`LocalGovernanceStore` 在 `LoadData`/刷新时从 configstore 读取 `team_member_quotas`（若复用 TableBudget，也加载其 budget 到现有 `budgets` map），维护 `teamID\x00userID → quota`（及可选 budget ID）索引；写入后通过 governance manager 的热更新/重载刷新内存态。
  2. **请求检查 `EvaluateGovernanceRequest`（`plugins/governance/main.go`）**：在 Step 3（Team 预算）与 Step 4（User 总额）附近新增团队内成员额度检查：仅当请求解析到 `effectiveTeamID` 且存在请求归属 `user_id`（`EvaluationRequest.UserID`，由 VK.user_id 注入）时查询并 `CheckBudget`。语义：**个人总额（user scope）与团队内额度是 AND 关系，任一耗尽即拒**；仅在 `scope_team_id`/owned team 指向的团队生效；无额度行时完全回退现状。
  3. **预检查/用量收集 `plugins/governance/store.go`**：`collectBudgetsFromHierarchy` 或新增专用收集函数，把匹配的团队内额度 budget/ID 纳入 check 与 PostLLMHook usage 回写路径（并确保日志 `BudgetIDs` 记录与既有预算归因一致）；**不得改变**个人 user-scope 额度的既有收集逻辑（回归 `budgetUserAttribution_test.go`、`scopeteam_test.go`）。
  4. **重置/周期**：复用既有 budget reset 机制或独立重置逻辑，按 `reset_duration` 窗口在 UTC 口径重置；热加载在写额度后即时生效。
  5. **API/UI**：团队 owner/admin 通过 `/api/member/teams/{team_id}/quotas` 增删改本团队额度；成员通过 `/api/member/quota` 视图看到本人在各团队的额度水位（additive 字段，不返回 provider key 元数据）。
- **迁移风险与回滚**：
  - 风险：`ConfigStore` 接口新增方法引发 fake/mock 同步；governance 内存加载与热更新并发一致性；额度与日志 `BudgetIDs` 归因；若复用 `governance_budgets`，预算列表/重置/删除路径可能误处理链接行（必须写测试覆盖）；团队成员移除/退出/团队删除时的额度清理（建议随成员关系终止保留历史或软清理，需在 P1 明确）。
  - 迁移：新表 additive + 明确命名索引 + 幂等 `HasTable`/`HasIndex` + rollback drop；不修改现有表列（若最终复用 `TableBudget` 已有字段则零列变更）。
  - 回滚：停止使用新表并把功能开关/路由下掉 → 旧行为立即恢复（旧代码不读新表）；数据回滚可保留表或 drop 表（若链接了 budget 行，需在 rollback 迁移/运维脚本按 `team_member_quotas.budget_id` 定向清理，避免孤儿预算影响列表）。
- **额度语义边界**：团队内额度不改变 `extend_quota` 的平台管理员独占审批；成员可同时受个人总额、团队预算、团队模型策略、团队内额度约束；MCP 工具调用是否计入沿用既有成员额度说明（成员额度仅作用于 LLM 推理，见 `memberQuotaNote`），团队内额度默认与之一致并在 UI 文案标注。

### D6 成员日志安全投影规则（已拍板基线）

**端点（规划）与范围**
- `GET /api/member/logs`、`GET /api/member/logs/{log_id}`：仅返回 `user_id = session user` 的日志（本人 VK 归属；如历史日志无 user_id 则不返回）。
- `GET /api/member/teams/{team_id}/logs`、`GET /api/member/teams/{team_id}/logs/{log_id}`：仅 active `owner`/`admin` 可取；SQL 过滤命中该团队的日志（`team_id` 或团队多值列匹配），并二次校验成员关系；member 角色 403；非成员/跨团队 404。
- `{log_id}` 详情必须复用同范围过滤后再取详情，避免先查全量再判权导致的信息泄露/竞态。

**返回字段白名单（仅元数据）**
- 安全字段：`id`、`timestamp`、`provider`、`model`、`alias`（如有）、`object`（请求类型）、`status`、`stop_reason`、`latency`、`prompt_tokens`/`completion_tokens`/`total_tokens`（如允许）、`cost`（明确标注为网关 **actual** 成本）、`cost_accuracy`、`stream`、`virtual_key_id`/`virtual_key_name`（仅归属本人的本人视图；团队视图可展示 VK 名称/ID 便于排障，但不含 provider key）、`team_id`/`team_name`（团队视图/本人归属团队）、`user_id`/`display_name`（仅团队 owner/admin 的团队视图可展示成员归属；本人视图仅本人）、`error` 的安全投影（如 `type`/`status_code`/截断且脱敏后的 `message`，或仅保留 `error_type` 与状态码——实现阶段确定并在白名单测试固化）。
- **去除（永不出现在响应中）**：
  - 所有 payload 列：`input_history`、`responses_input_history`、`output_message`、`responses_output`、`embedding_output`、`rerank_output`、`ocr_output`、`params`、`tools`、`tool_calls`、各 speech/transcription/image/video 输入输出、`cache_debug`、`guardrail_debug`、`content_summary`、`raw_request`、`raw_response`、`passthrough_request_body`、`passthrough_response_body`；
  - provider key 元数据与内部路由信息：`selected_key_id`、`selected_key_name`、`attempt_trail`、`provider_configs`/provider key 列表、`routing_rule_id/name`、`routing_engines_used`、`routing_engine_logs`、`plugin_logs`、`selected_prompt_*`、`budget_ids`、`rate_limit_ids`、`metadata`、`redaction_mapping`、`cluster_node_id`、`parent_request_id`（如实现需要再逐个评审，默认隐藏）。
- **特殊状态**：`content_hidden=true` / `payload_stripped=true` 行仍只返回元数据，绝不从对象存储回拉内容；`error_details` 永不原样返回（可能含上游请求/凭证片段），必须白名单投影。
- **查询参数白名单**：仅允许时间窗口（start/end）、model、provider、status、分页 limit/offset（服务端 clamp）、`virtual_key_id`（本人视图可筛且后端强制叠加 user 归属过滤；团队视图可筛且须属于该团队）；禁止 `content_search`、任意 `metadata_filters`、`user_ids` 越权注入等；后端始终强制叠加身份/范围条件，不能只依赖前端传参。

### D7 短期临时 token 自测方案（已拍板基线）

- **复用现有 `framework/temptoken` 与 `temp_tokens` 表**（字段：`id`、`token`（表内加密）、`token_hash`（SHA-256 唯一）、`scope`、`resource_id`、`expires_at`；BeforeSave 自动 hash + 加密），不新增表、不新增明文 VK 存储。
- **新 scope（规划名）**：`member_self_test`（常量放 `framework/temptoken/scope.go` 与现有 `mcp_auth` / `mcp_headers_auth` / `oauth2_consent` 同模式注册）：
  - 允许路由仅限自测端点（如 `POST /api/member/self-test/{id}` / `GET /api/member/self-test/{id}`，以最终路由为准），`ResourceIDInPath = "{id}"`，`resource_id = virtual_key_id`；
  - `MaxTTL` ≤ 15 分钟（建议 5~10 分钟）；
  - 签发：`POST /api/member/virtual-keys/{vk_id}/self-test-token`（本人 session，校验 VK `user_id = session user`、VK active 且未过期；不存在/他人/已停用按 404 折叠或明确状态，实现阶段按统一语义固化）。
  - 执行：自测端点凭 temp token 定位 VK（服务端从 configstore 读取 VK 的 `SecretVar` 值到内存），在**服务端**发起一次极小、固定/受限的自测请求（建议固定最小 prompt + 极小 max tokens，或仅连通性/模型可用性探测；**不接收任意用户 prompt 注入**，避免被当作免费推理入口）；请求仍走内部网关/治理检查（额度/模型策略仍生效），响应只返回安全元数据（`status`、`model`、`latency_ms`、安全错误类型），不返回上游原始响应、provider key 元数据或 VK 值。
  - **生命周期**：token 到期自然失效（复用既有 `TempTokenSweepWorker`）；可设计为一次性自测后删除（`DeleteByResourceID`），或在 VK rotate/disable、成员退出团队时联动删除该 VK 绑定的 temp token；无论是否一次性，均需限制 TTL 与自测频次（按成员/VK 限流）。
  - **安全**：temp token 明文只在响应中出现一次（或直接内嵌自测链接，不落日志），DB 只存 hash + 加密 token；审计/日志/通知绝不打印 token 与 VK 值；scope 校验严格按既有 `temptoken` middleware；不复用 admin token 路由。

### D8 外部通道（SMTP / Slack / usage API）安全边界（边界已拍板；启用范围待决策）

**通用硬约束（默认关闭 + 安全基线）**
1. **默认关闭**：所有外部通道默认 `enabled=false`，未配置凭据时 API/UI 明确显示未启用，不尝试连接、不静默降级成「假成功」；配置项 additive 写入 `transports/config.schema.json`，不新增必需环境变量。
2. **SecretVar 凭据**：SMTP 密码/API key、Slack webhook URL、usage API 凭据/Token 全部用 `SecretVar` 存储（支持 env/vault 引用与静态加密，打印/序列化走 Redacted；API 响应不回显值，创建/轮换一次性返回或仅返回配置状态）。URL 含密钥的（Slack）也按 SecretVar 处理，禁止进日志/审计/错误消息。
3. **SSRF 防护**：所有用户/管理员配置的外部 URL（Slack webhook、usage API base URL、邮件服务器如以 URL 形式出现）必须使用 `core/network` 的严格拨号校验（`SSRFSafeDialContext` 同级别：阻断 loopback/private/CGNAT/link-local/multicast/元数据，每次拨号解析校验防 DNS rebinding，覆盖重定向）。SMTP 若需内网邮件中继，只能通过显式受控代理/运维批准的 allowlist 方案，且需单独评审，**默认不新增放行内网字段**；不得直接裸用 `net/http`/`fasthttp` 默认客户端。
4. **异步与有界失败**：投递/拉取走 `framework/sidekiq` 任务或离线触发，不进请求热路径/治理热路径；有界超时、响应体大小上限、重试次数与退避上限；失败记录结果但绝不阻塞业务响应。
5. **最小泄露**：通道配置变更写审计（P5）但不含凭据；错误信息脱敏（不打印 URL query/token/Authorization header）；邮件/消息正文不含 VK/provider key/密码/请求 payload；通知链接仅站内相对路径，不携带会话或一次性 token。
6. **审计与可观测**：通道启用/禁用/凭据轮换/测试发送均产生审计事件与状态可见性；测试发送返回真实结果而非假成功。
7. **数据最小化与合规**：SMTP 只发必要事件摘要；Slack/usage API 只传事件/用量所需字段；usage API 仅拉账单聚合数据，不拉请求内容。

**分通道说明**
- **SMTP（邮件）**：仅作为通知通道，不承担邀请/重置链接投递（现有邀请仍由管理员复制链接，避免扩大凭证链路）；模板转义防注入；TLS 证书校验开启（不默认跳过）；收件人地址来自用户邮箱且仅站内角色允许；失败重试有界并记录投递状态。
- **Slack**：通过 SecretVar webhook URL 或 OAuth token 发送固定事件消息；URL 经严格 SSRF 拨号校验；消息体仅安全摘要与站内链接；事件订阅白名单（避免把审计明细/请求内容推到第三方）。
- **usage API（对账）**：仅在配置凭据后 capabilities 才报告 `usage_api_available=true`；客户端只做只读账单拉取，按 provider/period 参数校验与白名单限制；严格 SSRF/超时/大小上限；结果为待确认批次，必须经过 preview→确认 apply；apply 仍只校准 actual 侧 datasheet，不改 `standard_prices`；未配置/不可用时 UI 继续降级 invoice/manual，不自动批量拉取（无定时隐式调用）。

### D9 迁移/兼容/E2E 策略（已拍板基线）

见第七、八节。

---

## 七、表迁移与兼容原则

### 1. 迁移机制事实（核对自当前代码）
- configstore 迁移是 **Go 定义的顺序列表**：`framework/configstore/migrations.go` 中 `configstoreMigrationSteps`（当前末尾为 `add_scope_team_id_to_virtual_keys`）按声明顺序执行，部分 migration 函数在文件末尾定义，采用 `migrator.New(...)` / `RunSingleMigration` + `m.Migrate()` 模式；表模型位于 `framework/configstore/tables/*.go`（如 `TableTeamModelPolicy` 在 `teammodelpolicy.go`，`TableKeyRequest` 在 `keyrequest.go`）。
- 新表迁移参考 `migrationAddTeamModelPoliciesTable` / `migrationAddBillingReconciliationsTables`：`tx = tx.WithContext(ctx)`，`mg := tx.Migrator()`，`if !mg.HasTable(&tables.TableXXX{}) { mg.CreateTable(...) }`，rollback 同样 `HasTable` 后 `DropTable`；列迁移用 `addColumnIfNotExists` / `dropColumnIfExists`（`migrator` 包），索引用显式命名 + `HasIndex`/`CreateIndex`/`DropIndex`（参考 `migrationAddScopeTeamIDToVirtualKeys`）。
- 迁移全程在 `triggerMigrations()` 启动时同步执行，PostgreSQL 有 advisory lock（key `1000001`）；`RunSingleMigration` / configstore migration 默认事务执行（参见 release-checklist 技能说明）。

### 2. 原则
1. **Additive only**：只新增表、可空/带常量默认值的列、显式命名的索引；不删除/重命名/改类型已有列，不改既有约束语义；不在启动迁移里做大表回填/全表 UPDATE/DELETE。破坏性变更如确需，单独评审并提供双读/迁移窗口。
2. **Idempotent**：每个迁移可重复执行不报错：建表/建索引前 `HasTable`/`HasIndex`，加列用 `addColumnIfNotExists`，删列用 `dropColumnIfExists`；migration ID 唯一并注册进 `configstoreMigrationSteps`；rollback 分支可安全 drop（只 drop 本次新增对象）；补迁移 create/rollback/重复执行测试（优先 SQLite 内存，PostgreSQL 环境覆盖）。
3. **SQLite 与 PostgreSQL 双兼容**：
   - 不使用 Postgres-only 语法或依赖方言的 native 类型；JSON 存储沿用现有 `serializer:json`/`type:json` 或 `text` 模式；
   - 索引名显式且全局唯一（SQLite 索引名库级唯一，参考已有 `idx_...` 命名）；
   - SQLite 无 `ALTER TABLE ... DROP COLUMN IF EXISTS` 语法（`dropColumnSQL` 已按方言处理）；避免在 SQLite 大表做 dump/recreate 式删列；
   - 时间字段统一 UTC、用 `time.Time` + `null` 标签，索引与查询避免时区依赖（参考现有投影/快照实现）；涉及布尔用常量默认值（PG 11+ metadata-only，SQLite 安全）。
4. **启动成本 O(1) / release-checklist**：所有新增迁移必须在 P0 阶段写入计划后，实施 PR 前按 `.claude/skills/release-checklist/SKILL.md` 两项检查评估并产出 PASS/WARN/FAIL：
   - Check 1（高规模死锁/锁竞争）：新表无大表 `ALTER`/非并发索引/批量回填；配置库表低行数也要保持幂等与短事务；**不得改动 `framework/logstore/migrations.go` / `matviews.go` 的请求日志高频表**（若 P2 确需日志索引，走 `ensurePerformanceIndexes` 后台并发路径并在实施阶段单独评估）。
   - Check 2（启动阻塞）：迁移只做建空表/加索引（空表）/轻量列变更；审计、通知等表的留存清理必须放后台 sidekiq 分批 job，不进启动同步路径；不设计无界回填循环。
   - 迁移失败要可诊断（带 migration name 的 wrap error 与日志），便于运维定位。
5. **向后兼容与默认零配置**：旧版本代码不读新表/新列即可继续运行；新功能默认关闭或空数据回退现状（如 `team_member_quotas` 无行 = 原行为、外部通道默认 disabled、通知无行无影响）；API 仅追加字段/端点，已有响应字段语义不变（如 `POST /api/member/virtual-keys` 201 已裁剪的收缩边界不再扩大）；新增配置字段有默认值并在 schema/docs 同步，默认零新增必需环境变量。

---

## 八、E2E Fixture 与测试策略

### 1. 现有 fixture 基线（核对自 `tests/e2e/core/fixtures/member.fixture.ts`）
- 已有：`ensureAdminSession`、`createTeam`、`createInvitation(role: member|admin|owner)`、`acceptInvitationViaApi`、`createTeamSharedConfig`、`provisionMember({email, password, teamName, role, withSharedConfig, teamBudgets})`、`cleanupMemberFixtures`、`createMemberKeyViaApi`、`openMemberBrowser`、`loginMemberViaUI`、`expectMemberShellWithoutAdminChrome`、`apiPath`、`uniqueEmail`。
- 现有 E2E：`tests/e2e/features/member-portal/{member-portal,member-requests,invitation-accept}.spec.ts`；已覆盖未登录重定向、真实成员登录、密钥创建/轮换/停用、资料修改、退出登录等。
- 注意：成员门户已迁到 `/member/*`，管理员中间件与成员 cookie（`bf_member_session`）严格隔离；成员会话 cookie 与 admin session 不同名但测试应使用独立 browser context/APIRequestContext，避免共享 cookie jar 造成身份串台。

### 2. 三角色会话 fixture 策略（P0 冻结约定）

后续阶段需要 **三种成员会话**（均由现有 `provisionMember` / 邀请流程构造，不新增测试后门）：

| 会话类型 | 构造方式（计划复用现有 helper） | 用途 |
|---|---|---|
| **团队 owner 会话** | `provisionMember({ role: "owner", withSharedConfig: true })` 创建团队 A + owner 用户；用 `openMemberBrowser` 独立 context→`loginMemberViaUI` | 验证团队作用域路由可读写、审批/成员/策略/额度/团队日志/团队账单/团队审计；验证最后 owner 守卫（可再邀请一个 owner 测试降级/移除 409） |
| **普通成员会话** | 在同一团队 A 用 `provisionMember` 或管理员创建邀请 + `acceptInvitationViaApi` 创建 `role: "member"` 用户，独立 context 登录 | 验证团队 owner/admin 专属路由 403、仅本人资源可访问、日志/额度/通知只含本人范围；验证审批/改角色/移除不可越权 |
| **跨团队用户会话** | 在团队 B `provisionMember` 创建用户（或后续通过现有 `join_team` 申请+admin 审批加入团队 B 构造多团队成员），独立 context 登录 | 用团队 B 成员/owner 访问团队 A 的 `/api/member/teams/{teamA}/...` 必须 404 折叠；日志/账单/通知/额度不跨团队泄露；跨团队资源 id 猜测返回 404 |

- **fixture 扩展（P1 实施时）**：保持现有 `provisionMember` 签名不变；新增可选 helper（命名待定，例如 `provisionTeamWithRole`、`provisionCrossTeamUser`、`createMemberSessionRequest(request, member)` 返回带该成员 session 的 APIRequestContext、`loginMemberInNewContext(browser, baseURL, member)` 封装）；所有新 helper 返回可清理句柄并纳入 `cleanupMemberFixtures`（已支持 `teamIds`/`userIds`/`extraVirtualKeyIds`/`providerKey`，按需扩展清理字段）。
- **数据隔离与清理**：每个测试用 `Date.now()` 唯一后缀（现有 `uniqueTeamName`/`uniqueEmail`），`try/finally` 保证 context 与 fixture 清理；不依赖测试顺序。

### 3. 分层测试策略

| 层级 | 覆盖重点 | 建议位置 |
|---|---|---|
| **Go handler 单测**（red-before-green） | 三角色权限矩阵表驱动（owner/admin/member/非成员/跨团队）；404 折叠 vs 403；最后 active owner 409（改角色/移除/退出/审批边界）；请求体 `user_id` 被忽略；审批 `join_team`/`add_vk` 与 `extend_quota` 403；通知/审计哨兵值；日志投影字段白名单与 payload 绝不出现；temp token TTL/失效/不落明文（断言响应与存储字符串） | 新 handler `*_test.go`（如 `memberteamscope_test.go`、`memberlogs_test.go`、`notifications_test.go`、`auditlogs_test.go`）及对现有 `invitations_test.go`/`keyrequests_test.go`/`teammodelpolicies_test.go` 的回归；P5 加总审计从 `request_id`/IP 读取测试 |
| **configstore / 迁移测试** | 新表 create/rollback/重复迁移幂等；SQLite 内存自动迁移链可跑通；索引存在；查询/清理按 `team_id`/`user_id`/时间过滤；PostgreSQL 环境（如 CI/本地可用）验证方言一致性 | `framework/configstore/*_test.go`（参考 `invitation_test.go`、`migrations_perf_test.go`）；涉及 ConfigStore 接口变更时同步所有 mock |
| **governance 热路径测试** | `team_member_quotas` 命中时 402/429 与既有语义一致；无额度行回退现状；个人总额 AND 团队内额度；PostLLMHook 用量回写计入对应 budget；热更新即时生效；`budgetUserAttribution_test.go`/`scopeteam_test.go` 回归 | `plugins/governance/*_test.go`（新增如 `teammemberquota_test.go`） |
| **迁移安全审计** | 实施 PR 前运行 release-checklist 两项检查（高规模锁竞争/启动阻塞），产出报告；不得改 logstore 高频表同步迁移 | `.claude/skills/release-checklist/SKILL.md` 流程；非代码改动 |
| **UI 单测 / i18n** | 角色可见性（owner/admin/member 的导航/按钮差异）、通知已读状态、日志投影字段渲染、错误态（403/404 不泄露）、`data-testid` 新增、`npm run i18n:check` 双闸门 | `ui/src/__tests__/**`；`ui/locales/{en,zh-CN}/*.json` |
| **Playwright E2E** | 三角色真实登录闭环（团队自治、成员排障、团队账单只读、通知已读、审计查询/导出）；既有 `member-portal.spec.ts`、`member-requests.spec.ts`、`invitation-accept.spec.ts` 全绿；不得重命名/删除既有 `data-testid` | `tests/e2e/features/member-portal/*.spec.ts` 新增 `team-autonomy.spec.ts`、`member-logs.spec.ts`、`notifications.spec.ts` 等；`tests/e2e/core/fixtures/member.fixture.ts` 扩展 |
| **契约/哨兵** | 在所有对成员开放的响应（日志/账单/通知/审计/自测）埋入哨兵 provider key、VK 明文、password、token、prompt；断言响应与导出不含哨兵；审计 before/after 白名单 | 上述 Go handler 测试 + E2E 断言 |
| **provider harness** | 本计划默认不触碰 `core/`，因此显式豁免；若某阶段修改 `core/` 且客户端可观察，则必须补 `tests/e2e/api/collections/provider-harness.json` 用例并结构化验证 | `AGENTS.md` 规则与 `.claude/skills/harness-test-writer/SKILL.md` |

- **验证命令约定**：以 `.pg/project.yaml` 为 SSOT，用 `pg-parse-config.py --resolve-module-build/-test/-lint` 查询模块命令后在模块根目录执行；UI 改动提交前 `cd ui && npm run format && npm run i18n:check`；framework 整套测试前按 `AGENTS.md` 启动 `tests/docker-compose.yml`（新增迁移单测优先内存 SQLite，不依赖容器）。
- **bug fix 纪律**：涉及修复时先写复现测试并确认按预期失败，再实现修复并确认通过。

---

## 九、主要风险与待验证项（P0 记录）

| 风险/待验证 | 说明 | 缓解/建议 |
|---|---|---|
| 团队角色当前仅描述性 | 现状 `updateTeamMemberRole` 注释明确 `role_in_team` 是描述性字段，管理面权限是全局 admin middleware，不读取角色；P1 将启用角色判定，必须全量回归原有 admin 面测试 | P1 引入独立团队作用域 auth helper，不改 admin 路由既有鉴权；加三角色边界测试 |
| `extend_quota` 跨团队语义 | 用户总额跨所有团队生效，团队 owner 审批会越权影响其他团队 | 已拍板保留平台管理员；团队内额度走 `team_member_quotas`（D5） |
| 复用 `TableBudget` 的副作用 | 若 `team_member_quotas` 链接 `governance_budgets` 行，预算列表/quota/重置/删除路径可能误枚举或误清理 | P1 前先验证预算重置与管理列表路径；必要时降级为表内自管用量并复用 CheckBudget 逻辑；写测试覆盖 |
| 通知/审计表体量增长 | `audit_logs`/`notifications` 长期增长会影响查询与备份 | 索引 + 后台分批清理 job；不阻塞启动；留存策略 P5 评审确定 |
| 成员日志投影遗漏字段 | `logstore.Log` 字段多且新增字段可能默认被带出；`error_details` 可能含敏感内容 | 用独立 DTO 白名单而非直接序列化 `Log`；测试用哨兵值；新增 log 字段时需同步检查投影 |
| 临时 token 滥用/泄露 | 自测接口若接受任意 prompt 会变免费推理；token 在 URL 中可能进日志 | 仅固定极小请求；限流；token 一次性/TTL 短；日志脱敏；scope 路由白名单；不落明文 VK |
| 外部通道内网可达性 | SMTP 内网中继、Slack/usage API 内网地址与 SSRF 冲突 | 默认关闭；严格拨号阻断；需要内网时走受控代理/allowlist 单独评审，不默认开 `allow_private_network` |
| 新增 ConfigStore 方法波及 mock | 仓库多处 fake store 实现接口，漏改导致编译/测试失败 | 每阶段接口变更后跑 transports 全量单测；影响面清单已标注 |
| 管理员通知多人演进 | 当前单 admin；未来多管理员时单 `read_at` 无法区分 | D4 方案 A 预留 `audience`，多管理员时再加 receipts 表（additive） |
| 时区/窗口口径 | 团队账单与留存/额度重置跨时区易出错 | 复用现有 UTC 窗口解析与 `budget_snapshots` UTC 归一化；测试覆盖非 UTC 主机（参考已修复的投影时区测试） |

---

## 附录 A：撰写时核对的现状基线（仅供对照，不是计划）

> 以下为 2026-12-26 核对 `main` @ `0a114fb9` 时确认的事实，避免计划与现状混淆；权威现状仍以 `docs/team/status.md` 为准。

1. **身份与团队基座已存在**：`users`、`team_members`（`role_in_team=owner/admin/member`、`status=invited/active/removed`）、`invitations`、`key_requests`、`sessions`（`kind=admin/member` + `user_id`）表与 store 方法已落地；成员登录独立 cookie `bf_member_session`，`MemberAuthMiddleware` 写入 `BifrostContextKeyMemberUserID`；`role_in_team` 当前为描述性标签（见 `invitations.go` 注释），管理面鉴权仍是全局 admin middleware。
2. **已实现的成员路由**：`/api/member/{login,auth-status,logout,me,me/password,me/logout-all}`、`/api/member/{teams,teams/{team_id}}`（仅可申请团队列表 + 自助退出）、`/api/member/{key-requests,...}`、`/api/member/{virtual-keys, virtual-keys/{id}/quota, virtual-keys/{id}/rotate, virtual-keys/{id}/disable}`、`/api/member/{usage,setup-guide,quota}`；管理面团队/成员/邀请/审批/模型策略在 `/api/governance/teams/*`、`/api/governance/key-requests/*` 下，均为 admin 中间件。
3. **团队作用域路由尚未实现**：目前不存在 `/api/member/teams/{team_id}/...` 的子资源路由（除 `DELETE /api/member/teams/{team_id}` 自助退出外）；团队 owner/admin 不能在成员会话下管理自己团队。
4. **暂无 `audit_logs` / `notifications` 表及 API**：安全审计目前仅 `transports/celer-route-http/handlers/audithelpers.go` 的 `logAudit` 结构化进程日志（provider rotate、VK rotate/disable、用户停用/角色/邀请治理等已接入，但不落库、不可查询）；无站内通知持久化表（UI 的 appSlice notifications 是浏览器本地 toast）。
5. **成立中的治理热路径**：`plugins/governance/main.go` `EvaluateGovernanceRequest` 顺序为 VK（身份+预算/限流）→ Customer → Team（`EffectiveTeamID`：owned `team_id` 优先、其次 `scope_team_id`）→ User（`scope=user` wildcard 模型配置个人额度）；`store.go` `collectBudgetsFromHierarchy` 负责 `ProviderConfig → VK → Team → Customer` 预算收集与用量回写；存在 `budgetUserAttribution_test.go`、`scopeteam_test.go` 回归护栏。
6. **日志字段现状**：`framework/logstore/tables.go` 的 `Log` 含 payload/敏感列（`input_history`、`responses_input_history`、`output_message`、`raw_request`、`raw_response`、passthrough body、tools 等）、provider key 相关列（`selected_key_id`、`selected_key_name`、`attempt_trail`）、归属列（`user_id`、`team_id`、多值团队列）与 `content_hidden`/`payload_stripped` 标志；`SearchFilters` 支持 `UserIDs`/`TeamIDs`/`VirtualKeyIDs` 等服务端过滤。成员侧目前只有 `/api/member/usage` 聚合与 `/api/member/quota`，没有成员日志列表/详情端点。
7. **temptoken 现状**：`framework/temptoken/{scope,service,sweeper}.go` + `framework/configstore/tables/temptokens.go`（`temp_tokens`：hash 查询 + 加密存储真实 token）；已有 `mcp_auth`、`mcp_headers_auth`、`oauth2_consent` scope 注册于 `transports/celer-route-http/handlers/temptokens.go` / `server.go`；可用于新增 `member_self_test` scope，无需新表。
8. **外部通道现状**：告警通道仅支持既有签名的 webhook endpoint（`framework/webhooks`，已有严格 `SSRFSafeDialContext`、签名、重试、投递历史；endpoint 有 `allow_private_network` 既有字段，SecretVar 存 secret）；Slack/SMTP 仅保留兼容枚举/结构字段（`framework/configstore/tables/alertrule.go` 的 `AlertChannelTypeSlack` / `AlertChannelTypeSMTP` 与保留字段），无实际投递实现，UI/README 隐藏并标注暂不支持；对账 `capabilities` 明确 `usage_api_available=false`（外部 usage API 客户端未接入），无定时对账 ticker。
9. **分账现状**：`standard_prices`（版本化、`effective_from`、USD-only、仅未来行可删、sync 预览去重）、`team_pricing_profiles`、`billing_reconciliations` 与 cost/gateway-delta/cache-savings/budget-forecast/idle-keys 报表、对账 preview/apply（只校准 `governance_model_pricing` actual 侧、`standard_prices_modified=false`、防重复 apply/24h sync 保护、历史需 cost-recalc）已实现；**价簿 actor/reason 字段、对账结构化快照、团队 owner 标准账单只读视图**明确未实现（留后续评审/迁移）。
10. **安全防护现状**：`core/network/ssrf.go` 有 `SSRFSafeDialContext` / `IsPublicIP`（阻断 loopback/private/CGNAT/link-local/元数据等，含 IPv6 嵌入 IPv4 处理）；`SecretVar` 已实现全 fmt 脱敏、Redacted、静态加密；`audithelpers.go` 禁记凭证/令牌/密码的约定已存在；密码策略、成员会话撤销、provider 轮换/结构日志等目标 5 收口项已实现但无审计表。
11. **迁移现状**：`framework/configstore/migrations.go` 中 `configstoreMigrationSteps` 有序注册迁移，末尾为 `add_scope_team_id_to_virtual_keys`；`RunSingleMigration` 可单独运行；表模型在 `framework/configstore/tables/`；`migrations_perf_test.go` 会按步骤列表切片验证链路。新增表/列需按此机制注册并保持幂等。
12. **E2E fixture 现状**：`tests/e2e/core/fixtures/member.fixture.ts` 已提供 `provisionMember`（支持 `role: member|admin|owner`、`withSharedConfig`、团队预算）、邀请/接受/清理/登录/独立浏览器 context 等 helper；现有 member-portal 三个 spec 全部走真实成员登录与 API 流程。

---

## 附录 B：各阶段开工前检查单（引用用）

- [ ] 对应决策项的「待决策」已在评审中拍板并回写本文档（D4 管理员通知形态、D5 budget 复用细节、D8 外部通道启用范围、D3 留存/团队审计可见范围）。
- [ ] 涉及新表/列：迁移 ID 已注册进 `configstoreMigrationSteps`，实现幂等 + rollback + SQLite/PG 兼容，跑 `release-checklist` 两项检查（Check 1 锁竞争 / Check 2 启动阻塞）并留存报告。
- [ ] 涉及 ConfigStore 接口：`rdb.go`/`sqlite.go`/`postgres.go` 实现与所有 fake/mock 同步更新。
- [ ] 涉及治理热路径：确认无额度行/功能关闭时行为逐字节回退现状；跑 `plugins/governance` 相关回归（含 `budgetUserAttribution`、`scopeteam`、`teammodelpolicy`）。
- [ ] 涉及 UI：`data-testid` 新增不重命名/删除既有；`cd ui && npm run format && npm run i18n:check`（en/zh-CN LLM token 用「词元」、auth token 用「令牌」）。
- [ ] 涉及成员/团队/通知/审计/日志响应：哨兵测试确认不含 provider key/VK 明文/password/token/payload；404 折叠与跨团队隔离测试通过。
- [ ] 涉及 E2E：三角色（owner/普通成员/跨团队）会话使用独立 context；既有 member-portal 三个 spec 全绿；新 spec 加入对应 feature 运行。
- [ ] 触碰 `core/` 时（不应发生）：补 `provider-harness.json` 回归用例；否则在提交说明中显式声明 harness 豁免及原因。

---

## 九、P5b 最终执行总结（P0~P5 收尾）

| 阶段 | 状态 | 已交付要点 | 显式边界 / 后续 |
|---|---|---|---|
| P0 架构准备 | ✅ 完成 | 用户故事地图、D1~D9 决策基线、迁移/投影/审计白名单契约 | — |
| P1 团队可自治 | ✅ 完成 | 团队 owner/admin 工作台（成员/邀请/审批/模型策略/额度）、授权 helper 404 折叠、`team_member_quotas`、持久化 `audit_logs` 底座与 admin 审计中心 | 团队共享模板 VK/provider key 写入仍仅平台管理员 |
| P2a/P2b 成员自助排障与通知 | ✅ 完成 | 成员/团队日志安全投影、`member_self_test` 临时 token 自测、站内通知中心（成员/admin 隔离、到期提醒 job） | 不返回 payload/provider key 元数据；不落 VK 明文 |
| P3 / P4a 财务可对账 | ✅ 完成 | 团队只读账单/周期对账单 + CSV、价簿/对账 apply、标准/actual/billed/delta 口径 | 不做多币种/FX；团队对账 apply 仅平台管理员；预算仍按 actual |
| P4b1/P4b2/P4c 运营通知与外部通道 | ✅ 完成 | 告警运营化 + 团队告警中心；默认关闭 SMTP/Slack（SecretVar/SSRF/TLS/重试）；默认关闭 usage API 对账与定时对账 | 外部通道仅 config.json 配置；不做告警手动重投；仅 USD |
| P5a 多管理员 RBAC/2FA/会话 | ✅ 完成 | `admin_users`、四角色集中式 RBAC、TOTP 2FA、会话管理、登录失败内存限流、legacy admin 兼容 | 不做 OIDC/SSO/SAML/LDAP；不做 member 2FA；不限流多节点共享 |
| P5b 审计收尾与轻量密钥治理 | ✅ 完成 | 团队 owner/admin 本团队只读审计端点+Tab、admin CSV 导出、`audit.retention_days`/`notifications.retention_days` 默认 0 驱动的 sidekiq 分批清理、审计覆盖补漏与清单测试、价簿/对账可选 `reason` 写审计、团队概览即将过期/已过期密钥只读提醒 | 团队侧无 CSV 导出；不改 `standard_prices` 加列/不建对账快照表；不做强制轮换策略/API key scope/IP allowlist |

**全局未实现 / 显式边界（P0~P5 之外或明确延后）**：OIDC/SSO/SAML/LDAP；member TOTP/2FA；多节点共享登录失败限流与 TOTP challenge 持久化；API key scope / IP allowlist；强制密钥轮换策略；多币种/FX；`standard_prices` actor/reason 列与对账结构化快照表迁移；团队审计 CSV 导出；不可变 WORM/外部 SIEM；启动期历史进程日志回填；`core/` 未改动（因此无 provider-harness 用例变更）。
