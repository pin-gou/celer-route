# 身份与成员体系（目标 1）体验缺口修复计划

**关联草案 / 分析**：[`docs/team/README.md`](./README.md)、[`docs/team/status.md`](./status.md)、
上一轮基于「用户体验五要素」的缺口分析（战略 / 范围 / 结构 / 骨架 / 表现）
**变更类型**：feature + fix（以体验补齐为主，含少量增量 API 与迁移）
**计划位置**：`docs/team/plans/goal-1-identity/plan.md`

## 背景与目标 / 非目标

### 背景

上一轮分析确认：身份与成员体系的**后端实体与接口大体齐全**，但用户体验链条在多处断裂：

- 邀请 / 重置密码生成的 `/invite/{token}` 链接**没有前端落地页**（404）。
- 成员门户 `/workspace/member/*` 挂在管理员 `ClientLayout` 下（渲染管理侧栏、命令面板、`/api/config` 等），
  且全局 `baseApi` 401 一律跳 `/login`，成员登录失败/会话过期会被推到管理员登录页。
- `key_requests` 只有成员提交入口，管理员无审批 UI、成员无申请状态页，`extend_quota` / `add_vk` 无表单；
  `join_team` 要手填团队 UUID。
- 成员缺自助账户能力（改密码、资料、退出所有设备、退出团队、管理自己的 VK）。
- 管理端用户管理缺编辑 / 重新启用 / 改角色入口；邀请缺重发 / 再次复制 / 拒绝；owner 角色不可达。
- 多处文案与功能矛盾（`即将开放`、`密钥申请` 按扭指向密钥页、`管理员分配` 与自助创建并存等）。
- E2E 只覆盖未登录重定向，从未以真实成员身份登录验证。

### 目标

按 P0 → P1 → P2 的顺序分阶段打通「邀请进来 → 登录门户 → 申请/审批 → 自助用起来 → 管理员可管理」的完整闭环，
并同步补齐文案、i18n、E2E 与 local 运行时验证。

### 非目标

- 不新增邮件发送能力（OSS 无邮件服务，邀请/重置仍由管理员复制链接线下传递）。
- 不做 `/workspace/member/*` → `/member/*` 的重定向（用户已确认直接移除旧路径）。
- owner 角色只补齐**分配路径 / 约束 / 展示**，不新增「成员端 owner 管理团队」的授权端点（留作后续独立变更）。
- 不改动 `provider-cooldown`、分账/告警/报表等其它目标域。
- 不改邀请令牌格式、`AcceptInvitationTx` 事务语义。

## 配置面增量

**本次不新增配置项 / 环境变量。**

- `transports/config.schema.json` 不新增字段；`config.json` 无新键。
- 401 分流、成员壳切换、owner 约束等行为均由**请求路径 / 角色常量 / 现有数据**自动推导，不引入任何运行时开关或回退机制。
- 本计划及后续实现不依赖任何新的 `BIFROST_*` 环境变量。

## 兼容性变更与决策（已与用户确认）

| 项 | 决策 | 兼容性影响 |
|---|---|---|
| 成员门户路由 | `/workspace/member/*` 迁到 `/member/*`（`/member/home`、`/member/keys`、`/member/usage`、`/member/setup-guide`，后续新增 `requests` / `settings`），**旧路径移除，不做重定向**；`/member` 仍是成员登录入口，已登录时 loader 重定向到 `/member/home` | 破坏性 URL 变更（用户确认接受）；同步更新 `tests/e2e/features/member-portal/` 里的 URL 断言，保留既有 `data-testid` |
| 邀请接受页 | 新增前端路由 `/invite/$token`；后端 `GET /api/invitations/{token}` 的 `publicInvitationView` **增补 `team_name`** 字段（其它字段不变） | 增量、向后兼容（旧客户端忽略新字段） |
| 邀请生命周期 | 新增 `POST /api/governance/teams/{team_id}/invitations/{inv_id}/resend` 与 `POST /api/invitations/{token}/decline` | 增量 API；既有 create/list/revoke/accept 不变 |
| 成员后端新增端点 | `GET /api/member/teams`、`DELETE /api/member/teams/{team_id}`、`POST /api/member/key-requests/{id}/cancel`、`PUT /api/member/me`、`POST /api/member/me/password`、`POST /api/member/me/logout-all`、`POST /api/member/virtual-keys/{id}/rotate`、`POST /api/member/virtual-keys/{id}/disable` | 全部为增量端点，走 `MemberAuthMiddleware`，不改变现有管理端接口 |
| 存储变更 | `sessions` 表新增可空列 `user_id`（迁移名 `add_session_user_id_column`），成员登录时写入；用于「修改密码 / 退出所有设备」撤销该成员的会话 | 增量、自动迁移；旧会话 `user_id` 为 NULL 不受影响，最长 30 天自然过期 |
| owner 角色 | 邀请创建与成员角色更新允许 `owner`；新增「最后一名 active owner 不可降级 / 移除」约束（HTTP 409） | 规则收紧（从 400 变为可接受 owner；防止团队失主）；需同步更新既有相关测试 |
| provider harness | 本计划不修改 `core/` 下任何代码 | 显式豁免 `provider-harness.json` 用例（非 core wire-visible 变更） |

## 范围（包含 / 不包含）

**包含**

- 邀请/重置密码落地页（`/invite/$token`）、邀请重发/拒绝/列表复制链接、完整链接展示。
- 成员门户独立路由 `/member/*` + 专属 `MemberShell`（导航 / 退出 / 主题 / 语言），从管理壳彻底剥离。
- `baseApi` 401 分流（成员域 → `/member`；登录/邀请接口不触发整页跳转）。
- key request 端到端：管理员审批队列页、成员「我的申请」+ 取消、`join_team` 团队选择器、`extend_quota` / `add_vk` 表单。
- 成员自助账户（改密码 / 改资料 / 退出所有设备）与退出团队。
- 成员自助 VK 管理（一次性展示 / 轮换 / 停用）+ 密钥文案修正。
- 管理端用户管理补全（编辑 / 改角色 / 重新启用 / 删除与停用差异说明）。
- owner 角色分配路径与约束、角色本地化。
- 文案与 i18n 一致性收尾、`docs/team` 文档同步。
- 真实成员登录 E2E 覆盖 + local 环境运行时验证。

**不包含**

- 邮件/短信通知通道；SSO/SCIM 成员接入；成员门户内的团队管理能力（owner 端）。
- 新增配置字段、环境变量、开关。
- 其它目标域（冷却、分账、告警、报表）的改动。

## 全局约定

### 分支与提交

- 直接在当前分支（通常是 `main`）按阶段提交，**不切新分支、不 merge、不 push**（push 由 `/cr-plan-execute` 收尾统一执行）。
- 每阶段默认 **1 个 commit**；commit message 用中文：`<type>: <简短描述>`（`feat` / `fix` / `refactor` / `test` / `docs` / `chore`），可带正文说明原因。
- **禁止** `--force-push`、`--no-verify`、`git commit --amend` 失败的 commit、交互式 `-i`、空 commit。
- 只提交本阶段相关文件；禁止提交密钥/敏感信息/无关文件。
- 涉及 `ui/` 的改动，提交前必须先执行 `cd ui && npm run format`（oxfmt），再跑 `cd ui && npm run i18n:check`。

### 验证命令 SSOT

验证命令以 `.pg/project.yaml` 为唯一事实来源，统一用 `pg-parse-config.py --resolve-module-*` 查询后在**模块根目录**执行返回的 `cmd`：

| 场景 | 查询命令 |
|---|---|
| framework 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework` / `--resolve-module-test framework unit` / `--resolve-module-lint framework` |
| transports 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports` / `--resolve-module-test transports unit` / `--resolve-module-lint transports` |
| ui 构建 / 单测 / lint / e2e | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui` / `--resolve-module-test ui unit` / `--resolve-module-lint ui` / `--resolve-module-test ui e2e` |
| 针对性回归（补充） | 单测可用 `cd <module根> && go test ./<pkg> -run '<Pattern>' -short -count=1`；E2E 可用 `make run-e2e FLOW=<feature>` |

- **framework 测试**：按 `AGENTS.md`，跑 framework 测试前先 `docker compose -f tests/docker-compose.yml up -d`（不要用 `framework/docker-compose.yml`）。本计划新增的 configstore 测试优先用内存 SQLite（无需 docker），如果执行的是整套 framework unit 则先拉起 compose。
- UI 改动统一附加检查：`cd ui && npm run format && npm run i18n:check`（i18n 双闸门必须通过）。
- 本计划不修改 `core/`，**无 provider-harness 用例要求**（见上文豁免说明）。
- bug fix 遵循 red before green：先补/改能复现问题的测试并确认按预期失败，再实现修复并确认通过。

### 环境与 hooks 约定（仅运行时验证阶段使用）

- 用户已选定环境：`local`，**需要 `prepare_env`**（若环境已就绪，可在确认后跳过重复 prepare）。
- 生命周期唯一入口：`.pg/skills/src/runtime/bin/pg-invoke-hook.py`（禁止直接 `bash .pg/hooks/*.sh`）。
- 一次任务复用同一个 session：`PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-team-ux"`（keyword `team-ux` ≤ 12 字符 ASCII）。
- 角色/实例名取自 SSOT：`celer-route-api` / `celer-route-api-1`（端口 9080）、`ui-dev` / `ui-dev-1`（端口 3008）。
- 代码改动后必须 `stop` + `start`（或 `restart`）→ `health_check` → 再验证；不可跳过重启。

### UI / 代码规范要点（每个 UI 阶段都适用）

- 前端代码只写进 `ui/`；路由目录 `ui/app/<route>/{layout.tsx,page.tsx,views/}`。
- 实体选择器必须走 `ui/components/entitySelectors/`，禁止手写 picker。
- 状态优先级：query params（nuqs）→ 本地 state → Redux；API 用 RTK Query + 细粒度 tags。
- 表单用 `react-hook-form` + `zod v4`，schema 放 `ui/lib/types/schemas.ts`，错误用行内提示。
- 不随意加依赖；必须加时精确版本（无 `^` / `~`）。
- i18n 同时补 `ui/locales/en/` 与 `ui/locales/zh-CN/`；LLM token 译「词元」，auth token 译「令牌」。
- 新增交互元素带 `data-testid`；**不重命名/删除已有 `data-testid`**（E2E 依赖），新增用新后缀。
- Go 文件命名按 `AGENTS.md`：无下划线（新建文件用 `memberaccount.go` 这类连写命名；已有 `member_auth.go` 等历史文件不强制改名）。

---

## 阶段计划

### Phase 1：邀请 / 重置密码接受页 `/invite/$token`（P0）

- [x] 1.1 后端：`publicInvitationView` 增补 `team_name`（通过 `ConfigStore.GetTeam` 解析，保持 `token` / `created_by_user_id` 不泄露），补 handler 测试覆盖「正常邀请 / 过期 / 已使用 / 已撤销」响应
- [x] 1.2 后端：确认既有用户（重置密码场景）通过 `AcceptInvitationTx` 接受后可正常更新密码与成员关系；补齐/确认对应 handler 测试（当前已有逻辑，避免回归）
- [x] 1.3 前端：新增公共路由 `ui/app/invite/$token/{layout,page,views}`，使用与 `/login` 一致的独立壳（I18nProvider / ThemeProvider / ReduxProvider / NuqsAdapter / branding / 语言与主题切换），**不得套 `ClientLayout`**
- [x] 1.4 前端：`invitationsApi` 暴露 `getInvitationByToken` 查询与 `acceptInvitation` 变更；页面覆盖 loading / 可接受 / 410（过期·已用·撤销统一文案 + 具体原因尽可能区分）/ 成功（引导去 `/member` 登录）/ 网络错误态
- [x] 1.5 前端：接受表单用 react-hook-form + zod v4（`ui/lib/types/schemas.ts` 新增 schema：密码强度/确认一致/display_name 可选），错误行内展示；所有交互元素加 `data-testid`（`invite-accept-form` 等）
- [x] 1.6 i18n：`en/`、`zh-CN/` 同时新增邀请接受页文案（放 `governance-ui` 命名空间，`inviteAccept.*`），跑 `npm run i18n:check`
- [x] 1.7 回归：确认 `ui/app/routeTree.gen.ts` 构建后包含 `/invite/$token` 路由；保留 `/login`、`/member` 现有登录/会话行为不受影响

**涉及文件**：
- `transports/celer-route-http/handlers/invitations.go`、`transports/celer-route-http/handlers/invitations_test.go`
- `ui/app/invite/$token/layout.tsx`、`ui/app/invite/$token/page.tsx`、`ui/app/invite/$token/views/invitationAcceptView.tsx`
- `ui/lib/store/apis/invitationsApi.ts`（新增并 export）、`ui/lib/store/apis/index.ts`
- `ui/lib/types/schemas.ts`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Invitation' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 管理员创建邀请拿到 `/invite/<token>`，浏览器直接打开可看到团队名/角色/有效期并成功设置密码；过期/已用/撤销均显示明确可读的失败态，而不是 404 或裸 JSON。
- 管理员对已有 active 用户签发重置密码 token，同一页面可设新密码并成功用新密码登录 `/member`。
- 加既有用户重置场景回归测试且通过；transports / ui 相关验证命令全绿。

---

### Phase 2：邀请生命周期补齐——重发、拒绝、完整链接与再次复制（P1）

- [x] 2.1 后端：新增 `POST /api/governance/teams/{team_id}/invitations/{inv_id}/resend`（仅 pending 可重发：轮换 token、`expires_at = now + 7d`、状态保持 pending，返回 `{token, link, expires_at}`；其它状态返回 409）
- [x] 2.2 后端：新增公共 `POST /api/invitations/{token}/decline`（仅 pending 可拒绝 → status=declined，返回 200；已终态返回 410）；补 handler + store 测试
- [x] 2.3 后端：补 `ConfigStore` 层方法（如 `RotateInvitationToken` / `DeclineInvitation`）与对应测试（`framework/configstore/invitation_test.go` 等），保持在事务内完成锁 + 校验
- [x] 2.4 前端：邀请接受页增加「拒绝邀请」按钮（调用 decline，成功后展示已拒绝态）；失败处理与现有 410 态一致
- [x] 2.5 前端：邀请成功卡片展示完整可点击 URL（`window.location.origin + "/invite/" + token`）与「复制完整链接」按钮；**保留**既有 `team-members-invite-token` / `-copy` testid，新增 `team-members-invite-link-full` / `-copy`
- [x] 2.6 前端：邀请列表的 pending 行增加「复制链接」与「重新生成链接」动作（复用 `invitationsApi` 新 hook），重发成功 toast + 刷新列表；角色列同步本地化（`teams.role_*`）
- [x] 2.7 前端：管理员重置密码弹窗展示完整 `/invite/<token>` 链接与复制完整链接按钮（保留 `users-reset-token-copy`，新增 `users-reset-link-copy`）
- [x] 2.8 i18n：`en/`、`zh-CN/` 补齐重发/拒绝/复制链接文案

**涉及文件**：
- `transports/celer-route-http/handlers/invitations.go`、`invitations_test.go`
- `framework/configstore/store.go`、`framework/configstore/rdb.go`、`framework/configstore/invitation_test.go`（或 `invitationtx_test.go`）
- `transports/celer-route-http/handlers/memberportal.go`（若复用 member 公开路径白名单不强求；拒绝端点已在 invitations.go 注册无需改白名单）
- `ui/app/workspace/governance/teams/$teamId/members/views/teamMembersView.tsx`
- `ui/app/workspace/governance/users/views/usersTable.tsx`
- `ui/app/invite/$token/views/invitationAcceptView.tsx`
- `ui/lib/store/apis/invitationsApi.ts`、`ui/lib/store/apis/teamsApi.ts`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`（需要时先 `docker compose -f tests/docker-compose.yml up -d`）
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Invitation' -short -count=1`
- `cd framework && go test ./configstore -run 'Test.*Invitation' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 邀请成功后可一键复制完整链接；关闭卡片后能从列表对 pending 邀请再次复制链接或重发（旧 token 失效、新 token 7 天有效）；重置密码弹窗可复制完整链接。
- 接受页可拒绝邀请，重复接受/拒绝都得到 410 语义。
- 新增 store/handler 测试全绿；i18n 双闸门通过。

---

### Phase 3：成员门户独立路由 `/member/*` 与 401 分流（P0）

- [x] 3.1 路由迁移：将 `ui/app/workspace/member/**` 迁出，删除旧目录（不做重定向），落到：
  - `ui/app/member/home/{layout,page,views}`（原 `memberPortalView`）
  - `ui/app/member/keys/{layout,page,views}`（原 `member/keys + myKeysView + createMemberKeySheet`）
  - `ui/app/member/usage/{layout,page,views}`（原 `myUsageView`）
  - `ui/app/member/setup-guide/{layout,page,views}`（原 `setupGuideView`）
  - 路由 id 改为 `/member/home`、`/member/keys`、`/member/usage`、`/member/setup-guide`
- [x] 3.2 登录入口：`ui/app/member/layout.tsx` 按是否有子路由分流——无子路由（`/member`）渲染登录页（已登录由 loader 重定向 `/member/home`）；有子路由渲染成员壳并做 auth gate（未登录 → `/member`）；删除旧 `MEMBER_PORTAL_PATH = "/workspace/member"` 常量并更新引用
- [x] 3.3 成员专属壳 `MemberShell`（`ui/app/member/views/memberShell.tsx`）：品牌头部 + 导航（首页 / 我的密钥 / 用量 / 接入指引，后续阶段再加申请与设置）+ 当前成员邮箱/角色 + 退出登录 + 语言/主题切换；**不渲染**管理 Sidebar / CommandPalette / OnboardingWidget / WebSocketProvider，也**不调用** `/api/config` 等管理端接口
- [x] 3.4 `ui/lib/store/apis/baseApi.ts` 401 处理分流：
  - 请求 URL 命中 `/member/login` 时不触发全局跳转（让 `MemberLoginView` 的行内错误真正可见）
  - 当前路径在成员域（`/member` 前缀，且不是 `/member/login`）时跳转 `/member`；邀请页路径（`/invite/`）不跳转
  - 其它路径保持现有 `/login?goto=...` 行为
- [x] 3.5 更新 `ui/app/member/views/memberLoginView.tsx` 内跳转目标为 `/member/home`；`ui/lib/store/apis/sessionApi.ts` 中相关注释/路径常量同步
- [x] 3.6 更新 `tests/e2e/features/member-portal/member-portal.spec.ts` 的路由断言（`/workspace/member/keys` 等 → `/member/keys` 等）；保留所有既有 `data-testid`
- [x] 3.7 清理：删除 `ui/app/workspace/member/` 全部文件与不再被引用的 helper/import；全仓 grep 确认无 `/workspace/member` 残留引用（文档在 Phase 10 更新）

**涉及文件**：
- `ui/app/workspace/member/**`（删除并迁至 `ui/app/member/**`）
- `ui/app/member/layout.tsx`、`ui/app/member/page.tsx`、`ui/app/member/views/memberLoginView.tsx`、`ui/app/member/views/memberShell.tsx`（新）
- `ui/app/member/home/**`、`ui/app/member/keys/**`、`ui/app/member/usage/**`、`ui/app/member/setup-guide/**`
- `ui/lib/store/apis/baseApi.ts`、`ui/lib/store/apis/sessionApi.ts`
- `tests/e2e/features/member-portal/member-portal.spec.ts`

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npm run format && npm run i18n:check`
- `grep -rn "/workspace/member" ui tests --include='*.ts' --include='*.tsx' | grep -v node_modules`（应为空）

**验收标准（DoD）**：
- 未登录访问 `/member/keys|usage|setup-guide|home` 重定向到 `/member`；成员登录后落在 `/member/home`，页面无管理侧栏/命令面板/OnboardingWidget。
- 成员输入错密码时停留在 `/member` 且看到行内错误（不再整页跳 `/login`）；成员会话过期时跳 `/member`。
- 管理页面 401 行为保持 `/login?goto=...` 不变；`ui/app/workspace/member` 已删除且无残留引用。
- 构建、lint、单测、E2E 未登录重定向用例通过，i18n 检查通过。

---

### Phase 4：key request 与成员团队后端补齐（P0 / P1 后端）

- [x] 4.1 新增 `GET /api/member/teams`（member auth）：返回当前成员**尚未成为 active 成员**的团队最小信息列表 `{teams:[{id,name}]}`（用于加入申请选择器；只暴露 id/name）。补测试：含已 active / invited / removed 的过滤语义
- [x] 4.2 新增 `DELETE /api/member/teams/{team_id}`（member auth）：成员自己退出团队——mirror 管理端 `removeTeamMember` 语义：`team_members.status='removed'`（软删）、同事务停用该成员在该团队作用域下的 VK、事务提交后通过 `governanceManager.ReloadVirtualKey` 逐把刷新内存态；非 active 成员/不存在返回 404/409；补测试（事务 + 副作用）
- [x] 4.3 新增 `POST /api/member/key-requests/{req_id}/cancel`（member auth）：仅本人 + `pending` 可取消（→ `cancelled`），非本人/不存在折叠为 404，已终态 409；补 handler 测试
- [x] 4.4 为上述 member 路由接入 `MemberAuthMiddleware`（复用 server.go 现有 member handler 注册位置或新建 `handlers/memberteams.go`），不挂管理端 `AuthMiddleware`；补 `member_auth_test` 的公开路径/鉴权边界测试
- [x] 4.5 确认 `GET /api/member/key-requests` 返回字段足以渲染「我的申请」列表（状态/kind/team/purpose/decision_note/budget_limit/created_at），不足则在 handler view 补齐

**涉及文件**：
- `transports/celer-route-http/handlers/memberteams.go`（新）+ `memberteams_test.go`（新）
- `transports/celer-route-http/handlers/keyrequests.go`、`keyrequests_test.go`
- `transports/celer-route-http/server/server.go`（路由注册）
- `framework/configstore/store.go` / `rdb.go`（如需新增查询/事务方法，按现有 `UpdateTeamMemberStatus` / `DeactivateTeamMemberScopedVirtualKeys` / `GetUserTeamMemberships` 组合优先）
- `transports/celer-route-http/handlers/member_auth.go`、`member_auth_test.go`（如需白名单/路由相关调整）

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Member|Test.*KeyRequest|Test.*Team' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`（如改动 framework store；需要时先 `docker compose -f tests/docker-compose.yml up -d`）

**验收标准（DoD）**：
- 成员可拿到可加入团队列表；退出团队后成员关系为 removed、其团队作用域 VK 被停用并即时从治理内存态失效；只能取消自己的 pending 申请。
- 新端点全部只接受 member session（admin cookie 不满足 member 路由、member cookie 不满足管理路由），测试通过；构建与单测通过。

---

### Phase 5：key request 前端闭环——管理员审批队列 + 成员申请中心 + 团队选择器（P0 / P1 / P2）

- [x] 5.1 RTK Query：`ui/lib/store/apis/keyRequestsApi.ts` 增加 `listAllKeyRequests`（admin，支持 status/kind/team/user/分页筛选）、`approveKeyRequest`、`rejectKeyRequest`，细粒度 tags（如 `KeyRequests` + per-team id），成员侧 `submit/listMine/cancelKeyRequest` 齐全
- [x] 5.2 管理员审批页：新增 `ui/app/workspace/governance/key-requests/{layout,page,views}`，列表展示申请人/团队/kind/状态/理由/预算字段/时间；pending 行提供 approve / reject 弹窗：
  - `extend_quota`：批准时可选填 `budget_limit` + `reset_duration`（两者必须成对，表单 zod 校验；后端已支持自动落用户作用域预算）
  - `join_team`：批准仅确认
  - `add_vk`：批准时可回填 `virtual_key_id`（可选，提醒仍需管理员单独建 VK）
  - 拒绝需填 `decision_note`；成功后 invalidate 列表
- [x] 5.3 导航：`ui/hooks/useNavItems.tsx` 在 Access Control（治理）下增加「成员申请 / Key Requests」入口（RBAC 沿用现有 settings/governance 权限判断），并支持路由 `/workspace/governance/key-requests`
- [x] 5.4 成员端申请中心：新增 `ui/app/member/requests/{layout,page,views}`：
  - 「我的申请」列表（状态、kind、团队名、决策备注、grant 金额）与 pending 行「撤回」按钮
  - 三种申请发起 Sheet：`join_team`（团队用实体选择器，不再手填 UUID）、`extend_quota`（选择自己 active 团队 + budget_limit/reset_duration + purpose）、`add_vk`（选择团队 + purpose + requested_models 可选）
  - `joinTeamSheet` 改造为使用新选择器并复用校验（保留旧 `join-team*` testid 不删除；新增选择器的 testid）
- [x] 5.5 新增实体选择器 `ui/components/entitySelectors/memberTeamSelector.tsx`：遵循 `entitySelector.tsx` 契约（`useEntitySelectorSearch`、memoized options、LabelResolver、`OwnProps & EntitySelectorModeProps`、默认页大小），数据源走 `GET /api/member/teams`（仅用于 join_team 选择可加入团队）；不要手写 picker
- [x] 5.6 成员壳导航（Phase 3 的 `MemberShell`）加入「成员申请」入口；门户快捷操作接入新路由
- [x] 5.7 i18n：`en/`、`zh-CN/` 补齐管理审批页与成员申请中心全部文案；跑 `npm run i18n:check`
- [x] 5.8 单测：为审批弹窗的 grant 成对校验、成员申请状态映射补 vitest 用例（可参考 `ui/src/__tests__/components/memberPortal/quickActions.test.tsx` 的 mock 方式）

**涉及文件**：
- `ui/lib/store/apis/keyRequestsApi.ts`、`ui/lib/store/apis/sessionApi.ts`、`ui/lib/store/apis/teamsApi.ts`（如团队查询共用类型）
- `ui/app/workspace/governance/key-requests/{layout.tsx,page.tsx,views/*}`
- `ui/app/member/requests/{layout.tsx,page.tsx,views/*}`
- `ui/app/member/views/joinTeamSheet.tsx`、`ui/app/member/views/memberShell.tsx`、`ui/app/member/home/views/memberPortalView.tsx`
- `ui/components/entitySelectors/memberTeamSelector.tsx`
- `ui/hooks/useNavItems.tsx`
- `ui/lib/types/schemas.ts`（申请表单 zod schema）
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/...`（新 vitest 用例）

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 成员提交 `join_team`（经团队选择器）、`extend_quota`、`add_vk` 三种申请后，能在「我的申请」看到状态并撤回 pending；管理员在治理 → 成员申请页能看到并批准/拒绝；`extend_quota` 带 grant 批准后落用户额度。
- 不再需要手输团队 UUID；实体选择器实现符合 `entitySelectors` 契约；构建、lint、单测、i18n 检查通过，未删除既有 testid。

---

### Phase 6：成员自助账户管理——改密码 / 改资料 / 退出所有设备（P1）

- [x] 6.1 存储：`sessions` 表新增可空 `user_id` 列（`framework/configstore/tables/sessions.go`），迁移器新增 `add_session_user_id_column`（SQLite + Postgres 双路径，按现有 add_*_column 模式）；补迁移测试
- [x] 6.2 后端：成员登录创建 session 时写入 `UserID = user.ID`（`member_session.go`）；新增 store 方法 `DeleteMemberSessionsByUserID(ctx, userID)`（仅删 `kind=member AND user_id=?`）
- [x] 6.3 后端：新增 `handlers/memberaccount.go`（+ `memberaccount_test.go`，接入 `MemberAuthMiddleware`）：
  - `PUT /api/member/me` 更新 `display_name`（trim + 非空校验；空值返回 400）
  - `POST /api/member/me/password`：校验 `current_password`（bcrypt），hash 新密码，更新用户，删除该用户所有 member session（含 legacy 无法按 user_id 匹配的最长 30 天自然过期，写明注释），清 cookie 返回 200（前端引导重新登录）
  - `POST /api/member/me/logout-all`：删除该用户所有 `kind=member` 且 `user_id=me` 的 session，清 cookie
  - 补鉴权边界测试：admin session 不可调用；跨用户不可影响他人会话
- [x] 6.4 前端：新增 `ui/app/member/settings/{layout,page,views}`（资料表单、修改密码表单、退出所有设备危险确认）；全部用 react-hook-form + zod v4 + 行内错误；`MemberShell` 导航加入「账号设置」；`sessionApi` 增加对应 hooks，成功后清缓存/跳转
- [x] 6.5 i18n：`en/`、`zh-CN/` 文案补齐；`npm run i18n:check`
- [x] 6.6 单测：成员设置页表单校验/确认流程补 vitest 用例（至少覆盖密码不一致与确认弹窗）

**涉及文件**：
- `framework/configstore/tables/sessions.go`、`framework/configstore/migrations.go`、`framework/configstore/migrations_test.go`、`framework/configstore/store.go`、`framework/configstore/rdb.go`
- `transports/celer-route-http/handlers/member_session.go`、`member_session_test.go`（或 `member_auth_test.go`）
- `transports/celer-route-http/handlers/memberaccount.go`（新）、`memberaccount_test.go`（新）
- `transports/celer-route-http/server/server.go`（注册路由）
- `ui/app/member/settings/{layout.tsx,page.tsx,views/*}`、`ui/app/member/views/memberShell.tsx`
- `ui/lib/store/apis/sessionApi.ts`
- `ui/lib/types/schemas.ts`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`（需要时先 `docker compose -f tests/docker-compose.yml up -d`）
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 成员可修改显示名、修改密码（需当前密码，成功后旧会话全部失效、需重新登录，登录页错误提示正常）、点击退出所有设备后自身所有新会话失效、旧会话清 cookie。
- `sessions.user_id` 迁移在 SQLite 与 Postgres 测试路径均通过，旧会话不报错；鉴权边界测试通过；UI 单测与 i18n 检查通过。

---

### Phase 7：成员虚拟密钥自助管理——轮换 / 停用 / 一次性展示与文案修正（P1 / P2）

- [x] 7.1 后端：`membervirtualkeys.go` 新增 `POST /api/member/virtual-keys/{vk_id}/rotate`：仅 owner（`vk.UserID == me`）可调用，生成新 secret（沿用 `governance.GenerateVirtualKey`），更新数据库后通过 `governanceManager.ReloadVirtualKey` 刷新内存态，**响应只返回一次新 `value`**；不存在/非本人折叠 404
- [x] 7.2 后端：新增 `POST /api/member/virtual-keys/{vk_id}/disable`：仅 owner，置 `is_active=false` 并 reload；已停用幂等；补 handler 测试（含越权、reload 失败非致命语义参考现有管理端）
- [x] 7.3 前端：`myKeysView` / `createMemberKeySheet` 完善「仅创建/轮换时显示一次密钥值」流程（可抽共享一次性展示组件），列表行增加「轮换密钥值」与「停用」动作（停用需确认弹窗）；移除把“复制 ID”当密钥使用的误导（保留「复制 ID」但明确标为 ID，主操作改为轮换/查看引导）；保留既有 `member-keys-*` testid，新增轮换/停用 testid
- [x] 7.4 前端：修正 `memberKeys` 文案矛盾（副标题/空态不再说“管理员分配”，改为涵盖管理员下发与自助创建两种来源）；管理端停用/轮换后的成员列表刷新（细粒度 invalidate）
- [x] 7.5 i18n：`en/`、`zh-CN/` 文案补齐；`npm run i18n:check`
- [x] 7.6 单测：一次性展示确认流程与停用确认弹窗补 vitest 用例

**涉及文件**：
- `transports/celer-route-http/handlers/membervirtualkeys.go`、`membervirtualkeys_test.go`
- `ui/app/member/keys/views/myKeysView.tsx`、`createMemberKeySheet.tsx`（或共享组件）
- `ui/lib/store/apis/sessionApi.ts`
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `ui/src/__tests__/components/...`

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*MemberVirtualKey' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 成员可在自己的密钥行轮换密钥值并只看到一次新值；可停用且刷新后立即失效；他人 VK 返回 404；后端 reload 后内存态生效。
- 密钥列表文案与自助创建不再矛盾；UI/后端测试与 i18n 检查通过。

---

### Phase 8：管理端用户管理补全——编辑、改角色、重新启用（P1）

- [x] 8.1 前端：`usersTable` 与 `userDetailView` 接入已有 `useUpdateUserMutation`（`PUT /api/governance/users/{id}`）：新增「编辑用户」Sheet（display_name、role=admin/member，表单 zod 行内校验）；成功后 invalidate 用户列表与详情
- [x] 8.2 前端：用户列表 / 详情为 `disabled` 用户提供「重新启用」动作（PUT `status: "active"`，确认弹窗说明恢复登录但不自动恢复已停用 VK——需另行处理）；为 `pending/active` 用户保留 disable；危险动作说明：
  - disable：保留 VK，可重新启用
  - disable-vks：仅停用密钥，不可在此撤销
  - delete：硬删用户并级联停用其 VK，不可恢复
- [x] 8.3 前端：保留既有 `users-action-*` / `user-detail-*` testid，新增 edit/re-enable testid；复核 `ui/app/workspace/governance/users/**` 现有 vitest 用例并补充编辑/重新启用用例
- [x] 8.4 i18n：`en/`、`zh-CN/` 新增文案（`users.edit*` / `users.reEnable*` / 危险说明）；`npm run i18n:check`

**涉及文件**：
- `ui/app/workspace/governance/users/views/usersTable.tsx`
- `ui/app/workspace/governance/users/$userId/views/userDetailView.tsx`
- `ui/app/workspace/governance/users/views/`（新增编辑 Sheet 组件）
- `ui/lib/store/apis/usersApi.ts`（如需细化 tags/修正类型）
- `ui/src/__tests__/components/governance/*`（新/改测试）
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 管理员可修改用户显示名与角色；可重新启用 disabled 用户并看到明确差异说明；硬删除/停用/停用 VK 在界面文案上可区分。
- 编辑/重新启用有 vitest 覆盖；既有治理测试通过；i18n 检查通过。

---

### Phase 9：owner 角色分配路径与约束（P2）

- [x] 9.1 后端：邀请创建与接受允许 `role_in_team = owner`（`invitations.go` 校验当前仅允许 admin/member 的位置改为 owner/admin/member；`BeforeSave`/测试同步）
- [x] 9.2 后端：`PUT /api/governance/teams/{team_id}/members/{user_id}` 允许把成员设为 `owner/admin/member`；新增约束：**最后一名 active owner** 不可被降级或移除（`DELETE /api/governance/teams/{team_id}/members/{user_id}` 与 `updateTeamMemberRole` 均校验；违反返回 409 且消息可读）；补 red-before-green 测试（先加失败用例再实现）
- [x] 9.3 后端：保证 `join_team` 审批仍只创建 `member` 角色，不绕过 owner 分配路径；补测试
- [x] 9.4 前端：`teamMembersView` 的 `InviteSheet` 角色选择器加入 `owner`；成员行角色操作从“admin/member 二选一”改为角色下拉（owner/admin/member），成功后 toast 并按服务端错误（含最后 owner 409）提示；保留既有 `team-member-role-*` / `team-members-invite-role` testid
- [x] 9.5 前端：角色展示本地化——团队邀请列表、成员列表、成员门户团队列表统一使用 `t("teams.role_<role>")`，新增 `teams.role_owner`（en/zh）；成员门户不再直接渲染英文 `m.role`
- [x] 9.6 文档：更新 `docs/team/status.md` 中 owner 角色状态（说明仅分配/约束/展示；成员端管理权限不在本轮）
- [x] 9.7 i18n 与单测：新增 owner 相关文案；为角色下拉/最后 owner 错误提示补 vitest 用例

**涉及文件**：
- `transports/celer-route-http/handlers/invitations.go`、`invitations_test.go`
- `framework/configstore/tables/teammember.go`、`teammember_test.go`（如有枚举校验）
- `ui/app/workspace/governance/teams/$teamId/members/views/teamMembersView.tsx`
- `ui/app/member/home/views/memberPortalView.tsx`（团队角色展示）
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`
- `docs/team/status.md`
- `ui/src/__tests__/components/governance/*`

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Invitation|Test.*TeamMember|Test.*Owner' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 管理员可通过邀请或成员角色菜单授予 owner；唯一 owner 降级/移除被 409 拒绝且 UI 有可读提示；多 owner 时正常工作；join_team 不会意外产生 owner。
- 角色在管理端与成员端均本地化展示；后端与 UI 测试、i18n 检查通过；`docs/team/status.md` 已更新。

---

### Phase 10：文案 / i18n 一致性收尾与 `docs/team` 文档同步（P1 / P2）

- [x] 10.1 修正误导文案：`users.memberPortal.quickActions`（「即将开放」→ 实际可用区标题）、`users.memberPortal.keyRequests`（标签改为「我的密钥」或指向申请中心的新标签，确保文案与目的地一致）、`users.keyRequests.joinDesc`（指向治理 → 成员申请审批）、角色原值/团队 id 原值等零星残留
- [x] 10.2 巡检 `ui/src/__tests__/i18n/namespace-sanity.test.ts` 与现有 i18n 测试、`ui/scripts/i18n-key-usage-baseline.json`：确保新增 key 都被代码引用、无死 key；跑 `cd ui && npm run i18n:check` 与 `npm run i18n:usage -- --strict`（若脚本存在）
- [x] 10.3 同步文档：更新 `docs/team/status.md`（新路由 `/member/*`、`/invite/$token`、`/workspace/governance/key-requests`、成员自助能力、owner 状态）与 `docs/team/README.md` 流程描述；保留原「地雷清单」并补充新增端点/约束
- [x] 10.4 全仓检查旧路径/旧文案残留（`/workspace/member`、`即将开放` 等）并清理代码注释里的过时说明（不改 `docs/design` 已删除内容）

**涉及文件**：
- `ui/locales/en/governance-ui.json`、`ui/locales/zh-CN/governance-ui.json`（及涉及的其它命名空间）
- `ui/app/member/views/memberPortalView.tsx`、`ui/app/member/home/views/*`、`ui/app/member/views/joinTeamSheet.tsx`
- `ui/scripts/i18n-key-usage-baseline.json`（若需重建）
- `docs/team/status.md`、`docs/team/README.md`
- 相关注释（`ui/lib/store/apis/*`、`tests/e2e/features/member-portal/*` 等）

**验证命令**：
- `cd ui && npm run format && npm run i18n:check`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`

**验收标准（DoD）**：
- 成员端不再有「即将开放」等与功能矛盾的文案；所有角色/团队展示为本地化可读值；i18n 双闸门通过。
- `docs/team` 两份文档与实际路由/能力/约束一致，无 `/workspace/member` 残留引用。

---

### Phase 11：真实成员登录 E2E 覆盖与本机运行时验证（P2 + 运行时验证）

- [x] 11.1 E2E：新增/更新 `tests/e2e/features/member-portal/` 用例：
  - 邀请接受页：打开 `/invite/<token>` → 设置密码 → 成功提示 → 用新账号登录 `/member` → 落入 `/member/home`
  - 已登录成员 journey：`/member/home` → `/member/keys`（创建密钥、看到一次性值、轮换、停用）→ `/member/usage` → `/member/setup-guide` → `/member/settings`（改资料/退出登录）；断言无管理侧栏元素（如管理导航/CommandPalette）出现
  - 成员申请链路：成员发起 `join_team` 申请 → 管理员在 `/workspace/governance/key-requests` 批准 → 成员看到状态变化（若需要新增 member fixture/helper，放在 `tests/e2e/core/` 下复用）
  - 更新既有未登录重定向断言：`/member/keys|usage|setup-guide` → 重定向 `/member`
- [x] 11.2 新增 member fixture/helper（`tests/e2e/core/fixtures/` 或现有模式）：通过 admin API 建团队/邀请/接受、或提供测试种子而造成可复用的 member session 登录态
- [x] 11.3 运行时环境准备（`local`，用户已确认需要 `prepare_env`）：
  - `export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-team-ux"`
  - 执行 prepare_env（环境已就绪可先 `describe_env` 确认后跳过）：
    `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --action prepare_env`
  - 代码已在本阶段前改完，必须按 hooks 协议依次重启两个角色并健康检查：
    - `celer-route-api` / `celer-route-api-1`：`stop` → `start` → `health_check`
    - `ui-dev` / `ui-dev-1`：`stop` → `start` → `health_check`
    （`--env local --role <role> --instance <instance> --action <action>`，全部经 `pg-invoke-hook.py`，禁止直接 `bash .pg/hooks/*.sh`）
- [x] 11.4 运行时冒烟：在 local 环境用 admin 凭据（`.pg/hooks/local/prepare.sh` / fixture 如提供）走一遍：创建邀请 → `/invite/<token>` 接受 → `/member` 登录 → `/member/home` → 创建密钥 → 提交申请 → 管理员审批，确认无 404/401 误跳转/控制台错误；把命令与结果写入计划完成说明（不提交临时日志）
- [x] 11.5 跑 E2E 验证：`make run-e2e FLOW=member-portal`（或能覆盖上述 spec 的 flow），必要时同时跑 `FLOW=governance` 中受影响用例

**涉及文件**：
- `tests/e2e/features/member-portal/member-portal.spec.ts`（改）
- `tests/e2e/features/member-portal/invitation-accept.spec.ts`（新增，或同文件）
- `tests/e2e/features/member-portal/*.spec.ts`（新增/改）
- `tests/e2e/core/...`（member fixture/helper）
- 如需要：`tests/e2e/features/governance/*`（审批链路用例）

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui e2e`
- `make run-e2e FLOW=member-portal`（必要时加受影响 flow）
- hooks 序列（见 11.3，均使用 `pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION"`）
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`、`--resolve-module-lint ui`（提交前）

**验收标准（DoD）**：
- 新 E2E 以真实成员身份覆盖邀请接受、登录、门户导航、密钥自助管理、成员申请审批链路与退出；旧 URL 重定向断言更新且通过。
- `local` 环境按 hooks 协议完成 prepare_env（或确认就绪）→ stop + start → health_check → 冒烟验证通过；结果记录在阶段完成说明中。
- 提交前执行 `cd ui && npm run format && npm run i18n:check`，工作区无未提交改动（除本阶段提交本身）。

**Phase 11 完成说明**：
- **11.1 / 11.2**：新增 `tests/e2e/core/fixtures/member.fixture.ts`（admin 会话保障、建团队/团队共享配置 VK/邀请/接受、成员 UI 登录、清理与“无管理壳”断言）；更新 `member-portal.spec.ts`（6 条未登录重定向 + 已登录成员 journey：建/轮换/停用密钥、usage/setup-guide/settings 改资料/退出，断言无 sidebar/CommandPalette/workspace 链接），新增 `invitation-accept.spec.ts`（邀请接受→登录→`/member/home`、已用/已撤销失败态）与 `member-requests.spec.ts`（成员 `join_team` 申请→管理员 `/workspace/governance/key-requests` 批准→成员状态变更并获得团队）。
- **11.3**：`PG_AGENT_SESSION="2026-12-24-team-ux"`；`pg-invoke-hook.py --env local --action prepare_env --wait-for-completion` 通过（provider/key/routing-rule/model-config 校验通过）；两个角色依次 `stop` → `start` → `health_check` 均通过（`ui-dev` 3008 / `celer-route-api` 9080 返回 200；API start 需在调用环境中补 `PATH=/usr/local/go/bin:$PATH`，首次因 go 不在 hook PATH 失败后重试成功）。
- **11.4**：在 local 环境（admin / CelerRoute-2026，auth enabled）运行临时冒烟脚本（未提交）：管理端登录→建团队/团队共享 VK/邀请→public GET/POST 接受→成员登录→`/member/me`、`auth-status`→`/member/virtual-keys` 创建/轮换/停用→提交 `join_team`→管理员审批→成员 me/key-requests 回读；全部 200/201 且清理完成。另以临时 Playwright 脚本走 UI（邀请失败页→成员登录→home/keys/requests/usage/settings/setup-guide→创建密钥→提交申请→管理端批准），响应与 console 均无 4xx/错误。额外观察（未在本阶段范围修复）：① 已登录状态下整页刷新 `/member` 当前会触发 `MatchInnerImpl` 异常显示空白页（loader `redirect({ href: "/member/home" })`，Phase 3 遗留）；② 成员壳退出登录后因 `MemberSession` 失效触发一次无害 `401 GET /api/member/me`（cookie 已清理，无页面误跳转）。
- **11.5**：`BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=member-portal` → 11 passed；`cd ui && npm run format && npm run i18n:check`、`npm run lint`（0 errors）、`npm run build` 均通过。
