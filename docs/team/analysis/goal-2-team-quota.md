# 目标 2：团队共享套餐 — 用户体验五要素缺口分析

- **分析对象**：`docs/team/README.md`「目标 2：团队共享套餐——「团队买一份，成员各自用，管理员把关」」
- **分析基线**：`b13dc850a7a444502ca3fc34eccdef7708a00945`（`test: Phase 11 新增真实成员登录 E2E 用例与本机运行时验证`，2026-12-25）
- **分析方式**：只读代码走查（当前代码为准，不沿用旧假设）
- **主要覆盖范围**：
  - 后端：`transports/celer-route-http/handlers/{memberportal,membervirtualkeys,keyrequests,memberteams,teammodelpolicies,governance,invitations,member_session}.go`、`framework/configstore/tables/{keyrequest,virtualkey,teammodelpolicy}.go`、`framework/configstore/rdb.go`、`plugins/governance/{main,resolver,teammodelpolicy,utils}.go`
  - 前端：`ui/app/member/{home,keys,requests,usage,setup-guide}/`、`ui/app/workspace/governance/{key-requests,teams,users}/`、`ui/app/workspace/virtual-keys/`、`ui/components/entitySelectors/`、`ui/lib/store/apis/{sessionApi,keyRequestsApi,teamsApi}.ts`、`ui/lib/types/schemas.ts`、`ui/locales/{en,zh-CN}/governance-ui.json`
  - 测试：`transports/celer-route-http/handlers/{membervirtualkeys,keyrequests,memberteams,invitations}_test.go`、`tests/e2e/features/member-portal/`、`ui/src/__tests__/components/{governance,memberPortal}/`
- **严重度定义**：
  - **P0**：核心闭环断裂，用户按正常路径操作会得到「看似成功但实际未生效」或「批准后权限未变化」。
  - **P1**：主流程存在明显断点/需要管理员绕过或额外知识，影响启用、额度控制或自助服务。
  - **P2**：局部体验、文案、一致性、可理解性或边缘场景问题。

> 说明：部分条目属于已文档化的**策略/设计取舍**（标为「取舍」），并非实现 bug；报告区分了「取舍未在 UI 表达清楚」与「实现缺陷」。

---

## 一、五要素逐层缺口表

### 1. 战略层（Strategy）— 产品目标与用户心智是否对齐

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| S1 | 「团队套餐」首次配置动线断裂：团队详情「Create shared key」只跳全局 `/workspace/config/api-keys`，不预填团队归属；而 VK 新建表单给新 provider 配置默认 `key_ids: ["*"]`，与后端「团队归属/团队作用域 VK 禁止 `allow_all_keys`」直接冲突，按默认操作保存必 400。 | `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx:43-47`；`ui/app/workspace/virtual-keys/views/virtualKeySheet.tsx:504-510`；`transports/celer-route-http/handlers/governance.go:1794-1807`；`framework/configstore/tables/virtualkey.go:97-111` | 管理员必须自行理解「团队 VK / 显式 provider key / scope」三套概念并在报错后手工修正，团队套餐启用门槛高。 | P1 |
| S2 | 「成员额度」的作用域表达与页面语境不一致（取舍 + UI 误导）：额度实际写入 user 作用域 wildcard model config，是**跨所有团队共享**的全局个人额度；但管理端入口挂在每个团队成员行的「Configure quota」上，界面无跨团队提示。多团队成员在团队 A 设置额度会同时约束其在团队 B 的调用。 | `ui/app/workspace/governance/teams/$teamId/members/views/teamMembersView.tsx:476-479`；`ui/app/workspace/governance/teams/$teamId/members/views/memberQuotaSheet.tsx:20-25,69-80`；`transports/celer-route-http/handlers/keyrequests.go:393-458`；`docs/team/status.md:113-114` | 管理员误以为是「本团队额度」，造成跨团队配额冲突或意外限流；不新增按团队额度模型也可通过文案与展示规避。 | P1 |
| S3 | 成员侧看不到「团队共享套餐」的关键约束：`/api/member/quota` 只返回 user 作用域额度，成员看不到团队共享预算水位；门户也没有「我可用的模型」清单，setup guide 只提示「Replace the model id with one you are allowed to use」；团队预算耗尽或模型被团队 ACL 拦截时成员无从预判/解释 402/403。 | `transports/celer-route-http/handlers/memberportal.go:331-378`；`ui/app/member/usage/views/myUsageView.tsx:223-286`；`ui/app/member/setup-guide/views/setupGuideView.tsx:150-157`；`plugins/governance/resolver.go:328-384` | 成员共享的是一份团队套餐，却只能看到个人额度；失败原因不可见，增加向管理员追问与排障成本，自助体验不闭环。 | P1 |

### 2. 范围层（Scope）— 功能是否覆盖「团队买一份、成员各自用、管理员把关」

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| R1 | `extend_quota` 申请—审批闭环静默失效：成员表单要求 `reset_duration`（zod required），但提交时只发 `budget_limit`（`reset_duration` 未进入 payload，后端 submit 结构体无该字段，`key_requests` 表也无该列）；管理员审批弹窗不预填成员申请中的 `budget_limit`，默认全空，直接点批准时 `applyQuota=false`，请求变成 approved 但额度未变；审批响应里的 `member_quota_applied:false` 也被前端忽略。另外 `applyMemberQuota` 是「覆盖为新总额」而非「在现有额度上加」，申请文案却写「quota increase」，成员表单也不展示当前额度。 | `ui/app/member/requests/views/extendQuotaSheet.tsx:40-55`；`ui/lib/types/schemas.ts:1783-1795`；`transports/celer-route-http/handlers/keyrequests.go:89-95,269-274,312-350,447-455`；`framework/configstore/tables/keyrequest.go:39-54`；`ui/app/workspace/governance/key-requests/views/keyRequestDecisionDialog.tsx:63-79`；`ui/app/workspace/governance/key-requests/views/keyRequestsView.tsx:65-74` | 目标 2 核心的「成员申请额度 → 管理员批准 → 额度生效」链路出现「approved 但额度没变」且双方不知道；重置窗口信息丢失；增量/总额语义不明还可能把额度调低。 | P0 |
| R2 | `join_team` 对已退出/被移除（`removed`）成员：提交侧允许（`membership == nil` 或 `status == removed` 可提交），审批侧只在 `existing == nil` 时创建 `team_members`，对已存在的 `removed` 行不更新，直接把请求标为 approved。成员看到申请通过但仍是 removed，团队访问权没有恢复。现有测试只覆盖了「新建 membership」，没有 removed 重新加入用例。 | `transports/celer-route-http/handlers/keyrequests.go:124-133,358-380`；`transports/celer-route-http/handlers/memberteams.go:81-90`；`transports/celer-route-http/handlers/keyrequests_test.go:585-627` | 成员申请重新加入团队后「审批成功但进不去」，且该路径是文档约定的重新加入方式；审批记录失真。 | P0 |
| R3 | `add_vk` 审批闭环缺少引导（「不自动建 VK」是有意取舍，但流程未收口）：审批弹窗只给一个自由文本 `virtual_key_id` 输入框，没有使用已有的 `VirtualKeySelector`、没有跳到「创建 VK」并预填申请人+团队的入口；审批完成后管理端队列不展示回填的 VK，成员端「我的申请」也不显示 `virtual_key_id`/签发的 key，成员不知道哪个 key 是为该申请签发的。 | `ui/app/workspace/governance/key-requests/views/keyRequestDecisionDialog.tsx:140-156`；`ui/app/workspace/governance/key-requests/views/keyRequestsView.tsx:216-218`；`ui/app/member/requests/views/memberRequestsView.tsx:141-145`；`ui/components/entitySelectors/virtualKeySelector.tsx:1-83` | 管理员需手工建 key、再回来粘贴 ID（或忽略 ID），成员需要自行猜哪把 key 是新发的；审计字段形同虚设。 | P1 |
| R4 | 成员「退出团队」只有后端 `DELETE /api/member/teams/{team_id}`，成员门户和 RTK Query 都没有入口/客户端方法；成员无法自助离开团队（并触发团队作用域 VK 停用），只能请求管理员移除。（跨目标：目标 1 留下的已知缺口） | `transports/celer-route-http/handlers/memberteams.go:44-45,126-200`；`ui/lib/store/apis/sessionApi.ts:57-61,353-358`（仅有 joinable teams 查询，无 leave mutation）；`docs/team/status.md:78` | 团队自助生命周期不闭环；成员换组/停用时无法立即止损自己的团队密钥。 | P1 |
| R5 | `leaveTeam` 缺少「最后一名 active owner 不可移除」守卫：管理端 `removeTeamMember` 在事务内统计 active owner 并以 409 拒绝，但成员自助 `leaveTeam` 直接把 membership 置为 removed，不检查 owner 数量，可绕过管理端约束留下无主团队（违反 status #8 的不变量）。 | `transports/celer-route-http/handlers/memberteams.go:126-172`（无 `CountActiveTeamOwners`）；`transports/celer-route-http/handlers/invitations.go:348-356,440-448`；`docs/team/status.md:117-118` | owner 成员可在成员门户（或直接调 API）离开导致团队失主，后续无人可管理团队。 | P1 |
| R6 | 成员密钥列表只返回 active 且未过期 VK；已停用/已过期键直接从列表与 setup guide 消失，成员看不到「曾经有过的 key / 为什么失效」，也无法区分主动停用与管理员/退出团队停用；`myKeysView` 里的 `!vk.is_active` 状态展示成了死代码。（取舍：不提供成员端重新启用，可保留） | `transports/celer-route-http/handlers/memberportal.go:138-145,402-405`；`ui/app/member/keys/views/myKeysView.tsx:137-139`；`docs/team/status.md:119-120` | 成员对密钥生命周期缺乏可理解性；出现「昨天还能用的 key 今天不见了」的困惑。 | P2 |
| R7 | 团队模型策略编辑器硬编码 20 个 provider（`ALL_PROVIDERS`），与 `StandardProviders`（70+）及已配置/自定义 provider 不一致；UI 没有自由输入 provider 的入口，因此 cerebras、opencode、parasail、自定义 provider 等无法在页面新增策略（后端接口本身支持任意 provider）。 | `ui/app/workspace/governance/teams/$teamId/views/teamModelPoliciesSection.tsx:19-40,74-78,222-241`；`core/schemas/bifrost.go:65-136` | 使用非白名单 provider 的团队无法通过 UI 配置模型 ACL，「管理员把关」缺口。 | P2 |
| R8 | 管理端成员申请队列的「类型（kind）」筛选未落库：前端把 `kind` 作为查询参数发给 `/api/governance/key-requests`，但 handler 和 `ListKeyRequests` 都只处理 `status/user_id/team_id`，前端再对**当前页**结果做客户端 `filter(kind)`；分页总数与 offset 仍是未过滤的，可能整页假空或跨页遗漏。 | `ui/app/workspace/governance/key-requests/views/keyRequestsView.tsx:40-63`；`ui/lib/store/apis/keyRequestsApi.ts:104-113`；`transports/celer-route-http/handlers/keyrequests.go:212-240`；`framework/configstore/rdb.go:7052-7062` | 管理员按类型筛选审批队列不可靠，容易漏审某类申请。 | P2 |
| R9 | 成员自助创建 VK 的 201 响应直接序列化完整 `TableVirtualKey`（含 `provider_configs`、关联 provider key 的 id/key_id 元数据），与 member portal「provider key 元数据不返回」的边界注释不一致；前端类型只需要 `id/name/value/team_id/scope_team_id/expires_at`。（与目标 5 安全重叠） | `transports/celer-route-http/handlers/membervirtualkeys.go:204-219`；`transports/celer-route-http/handlers/memberportal.go:22-24`；`ui/lib/store/apis/sessionApi.ts:123-138`；`transports/celer-route-http/handlers/membervirtualkeys_test.go:98-120` | 响应面超出成员端所需，暴露 provider key 标识/配置元数据；后续收敛可能影响依赖这些字段的调用方/测试。 | P2 |
| R10 | 团队共享模板 VK 上的 budget / rate limit 不会带入成员派生 VK：`deriveMemberProviderConfigs` 只复制 `Provider/Weight/AllowedModels/BlacklistedModels/KeepAllKeys=false/Keys`，不复制 provider config 的 `Budgets`/`RateLimit`（也不复制模板 VK 级预算/限流）。管理员若把「套餐限制」配在团队模板上，成员键会绕过该限制（仅团队级 budget 生效）。 | `transports/celer-route-http/handlers/membervirtualkeys.go:451-483`（结构体字面量缺 `Budgets`/`RateLimitID`）；`transports/celer-route-http/handlers/membervirtualkeys.go:35`（注释：no budgets） | 预算/限流语义与管理员预期可能不符（取决于管理员把限制放在 team 还是 template 上），存在超额消耗风险；至少需要明确提示或继承。 | P2 |

### 3. 结构层（Structure）— 信息架构、导航与流程组织

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| T1 | 团队相关入口分散且返回链路错误：团队详情左上返回箭头跳到 `/workspace/config/api-keys` 而不是 `/workspace/governance/teams`；成员管理、模型策略、共享 key、预算、成员用量与审批队列（独立顶层路由 `/workspace/governance/key-requests`）之间没有互链/按团队过滤的跳转。 | `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx:102-119,137-143`；`ui/app/workspace/governance/virtual-keys/layout.tsx:1-7`（重定向到 api-keys）；`ui/app/workspace/governance/key-requests/views/keyRequestsView.tsx:97-134` | 管理员在「团队套餐」配置过程中被反复带到全局密钥页，容易迷失上下文；团队维度审批不可直达。 | P2 |
| T2 | 成员「申请加入团队」选择器包含已有 `invited` 状态的团队：`GET /api/member/teams` 把 invited 也列为 joinable（注释说明），但提交 `join_team` 对 invited 返回 409「already a member ... accept your invitation」；选择器展示了实际不能申请的目标。 | `transports/celer-route-http/handlers/memberteams.go:81-108`；`transports/celer-route-http/handlers/keyrequests.go:124-133` | 成员选择一个团队后收到 409 错误，产生困惑；已有待接受邀请的引导应指向邀请链接而非申请表单。 | P2 |
| T3 | 成员接入指南缺关键信息与动作：只显示 base URL、key 的 id/name 和带占位符的 curl，不展示可用模型清单、不提供从指南跳到「我的密钥」创建/轮换的入口；文档链接指向 GitHub 仓库而不是面向成员的文档页。 | `ui/app/member/setup-guide/views/setupGuideView.tsx:114-176`；`transports/celer-route-http/handlers/memberportal.go:384-417` | 新成员要完成第一次成功调用仍需离开页面摸索；「所配即所得」不完整。 | P2 |

### 4. 骨架层（Skeleton）— 交互与状态处理

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| K1 | 模型策略行保存失败仍清除本地编辑态：`onSave` 调用 `submit(...)` 后无论成功失败都删除 `editing[p.id]`，`submit` 返回 false 也未检查；遇到 422（例如现有 VK allowlist 与团队策略交集为空）时管理员输入被丢弃、页面还显示旧值。 | `ui/app/workspace/governance/teams/$teamId/views/teamModelPoliciesSection.tsx:88-97,115-128` | 输错/被约束拒绝后需要重填，且难以察觉保存失败后内容已回退。 | P2 |
| K2 | 删除团队模型策略无确认对话框：点击 trash 图标立即调用删除接口，策略删除意味着 ACL 放宽（原本被团队禁止的模型可能立刻可用）。 | `ui/app/workspace/governance/teams/$teamId/views/teamModelPoliciesSection.tsx:99-106,210-212` | 误触即放宽团队模型门禁，缺少撤销/确认。 | P2 |
| K3 | 成员创建 key 不预检模板可用性：团队只有 legacy `allow_all_keys=true` 模板时，`deriveMemberProviderConfigs` 会生成 `AllowAllKeys=false` 且 `Keys` 为空（deny-all）的 provider 配置，创建接口仍 201 返回可用 key 值；成员发请求时才失败并无法从门户得知原因。且前端在团队无共享配置时也允许点击提交，只在 409 后展示映射文案。 | `transports/celer-route-http/handlers/membervirtualkeys.go:131-145,460-463,475-482`；`ui/app/member/keys/views/createMemberKeySheet.tsx:91-113` | 成员拿到「创建成功」但永远调不通的 key；legacy 团队需管理员先修模板，缺乏前置提示。 | P2 |

### 5. 表现层（Surface）— 文案、i18n、视觉反馈

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| V1 | D6 兜底 toast 显示原始 i18n key：`d6Guard` 的 `toaster` 收到的是 `toast` 对象（不是 `t`），调用 `toaster.warning("teams.teamPolicies.d6AutoFillWarning")` 输出字面量 key，而不是本地化文案。 | `ui/app/workspace/governance/teams/$teamId/views/teamModelPoliciesSection.tsx:116,289-295` | 管理员看到 `teams.teamPolicies.d6AutoFillWarning` 原始字符串，不知道自动补了 `["*"]`；文案不可读。 | P2 |
| V2 | 文案与实际语义不符/中英不一致：① `teams.teamPolicies.subtitleDesc` 英文写「narrows VK allowlists to the **union** of these lists」，中文写「取交集」，代码实际是交集（`isModelAllowed` / `deriveMemberProviderConfigs`）；② `teams.budget.description` 中英文都写「成员密钥默认继承，除非单独覆盖 / Member keys inherit them unless overridden」，但成员 VK 没有 team budget override 通道（成员额度是附加的 user-scoped 预算，不是覆盖团队预算）。 | `ui/locales/en/governance-ui.json:742`；`ui/locales/zh-CN/governance-ui.json:742`；`plugins/governance/resolver.go:595-615`；`ui/locales/en/governance-ui.json:772`；`ui/locales/zh-CN/governance-ui.json:772`；`transports/celer-route-http/handlers/membervirtualkeys.go:159-169` | 管理员对模型 ACL 的合成规则和团队预算的继承规则产生错误预期，配置行为与文案不一致。 | P2 |
| V3 | 审批/拒绝弹窗描述把 `kind` 原样插值：`approveDesc`/`rejectDesc` 使用 `{{kind}}`，调用处传入 `request.kind`（如 `extend_quota` / `add_vk`），而不是本地化后的类型标签。 | `ui/app/workspace/governance/key-requests/views/keyRequestDecisionDialog.tsx:257-267`；`ui/locales/en/governance-ui.json:945-947`；`ui/locales/zh-CN/governance-ui.json:945-947` | 中文界面会出现「批准 team 的 extend_quota 申请」这类中英混杂文案，降低可信度。 | P2 |

---

## 二、严重度汇总

| 严重度 | 数量 | 条目 |
|---|---|---|
| P0 | 2 | R1（extend_quota 申请—审批额度未闭环）、R2（removed 成员 join_team 审批不恢复 membership） |
| P1 | 6 | S1、S2、S3、R3、R4、R5 |
| P2 | 14 | R6、R7、R8、R9、R10、T1、T2、T3、K1、K2、K3、V1、V2、V3 |

---

## 三、与其它目标的依赖 / 重叠提示

- **目标 1（身份与成员体系）**：
  - 成员会话、成员门户 `/member/*`、邀请 `/invite/$token`、审批队列已在位，本目标直接复用；E2E fixture（`tests/e2e/core/fixtures/member.fixture.ts`）与 `tests/e2e/features/member-portal/member-requests.spec.ts` 可扩展覆盖 `extend_quota`/`add_vk`，无需新体系。
  - **残留重叠**：R2（removed 重新加入）、R4（成员退出团队无 UI）、R5（leaveTeam 缺最后 owner 守卫）是目标 1 阶段 8 的收尾缺口，但与目标 2 的团队密钥生命周期直接相关；建议本目标一并收口，避免下一目标重复改同一批文件。
- **目标 3（分账闭环）**：
  - 成员用量页和团队「成员用量」卡片目前展示的是日志里的网关实际成本（`cost`），不是未来目标 3 的团队标准价账单；相关文案/口径不要在目标 2 写死，避免目标 3 上线后出现「成员看到 $A、账单是 $B」的不一致。成员额度预算当前按网关成本流水扣减，与标准价计费的边界留待目标 3 定义。
- **目标 4（告警闭环）**：
  - S3 若决定在成员门户展示团队共享预算水位，应复用现有 budget `current_usage/max_limit`（只读）；不要在目标 2 新建告警规则/事件或另行缓存预算。团队预算耗尽 402 的成员侧解释口径可与目标 4 的错误文案统一。
- **目标 5（安全与资产防护）**：
  - R9（create member VK 响应携带 provider key 元数据）、K3（legacy `allow_all_keys` 模板派生 deny-all key）、R5（owner 守卫）都与加固相关；供应商 key 轮换、团队 VK `allow_all_keys` 存量排查属于目标 5 既有范围，不做重复实现。
  - R7 模型策略 provider 下拉应复用现有 provider 配置数据源（避免再维护一份硬编码清单）。

---

## 四、建议的本目标范围

### P0（必须完成，否则目标 2 闭环不成立）

1. **R1 `extend_quota` 完整往返**
   - `key_requests` 新增可空 `reset_duration` 列（增量迁移）；成员提交 accept/store `reset_duration`；`keyRequestView` 返回 `reset_duration`（additive）。
   - 成员表单明确展示「当前额度」与「申请后的新总额（或明确标为增量）」；管理端审批弹窗预填成员申请的 `budget_limit` + `reset_duration`。
   - 审批仍允许「不改变额度」策略，但在请求带 `budget_limit` 而管理员选择不发放时，弹窗内显式警告；前端消费 `member_quota_applied`，避免「approved 但未生效」无提示。
   - 补 Go handler 测试（提交持久化 reset_duration / 批准落预算 / 空批准行为）与 E2E（成员提交 → 管理员批准 → 成员 `/member/usage` 额度变化）。
2. **R2 `join_team` 对 removed 成员生效**
   - 审批时若存在 `removed` membership：在同一事务中恢复为 `active`、角色固定为 `member`、更新 `joined_at`（不自动重新启用其旧团队作用域 VK，保持保守，成员可在门户重新创建/由管理员启用）。
   - 回归测试覆盖 removed → approve → active；同时保留「join_team 永远只建/恢复为 member」与最后 owner 约束。

### P1（主流程可用性与体验闭环）

3. **S1 团队套餐配置动线**：团队详情「Create shared key」带团队上下文深链到 VK 新建（预填 owner=team / team_id）；VK 表单在 team owner 或 scope team 生效时不再默认 `key_ids: ["*"]`（默认空/显式选择）并内联提示原因，提交前校验避免靠 400 才发现。
4. **S3 成员可见性**：在成员门户展示只读的团队共享套餐约束——至少「团队预算水位 + 该团队/成员 key 的有效可用模型清单」；优先通过扩展现有 `/api/member/quota` 与 `/api/member/setup-guide` 的 additive 字段实现，不新增配置项；若不愿暴露团队总额，最小降级为 402/403 文案明确说明「团队预算/团队模型策略」。
5. **S2 成员额度作用域表达**：保留 user 作用域全局额度模型，管理端成员行/弹窗文案注明「适用于该成员在所有团队的 LLM 推理」，并在弹窗内展示已加入团队；不新增按团队额度表。
6. **R3 `add_vk` 引导闭环**：审批弹窗改为 `VirtualKeySelector`（带申请人/团队过滤的 fallback 提示）并提供「去创建该成员/团队的 VK」深链（预填 `ownerType=user` + `user_id` + `scope_team_id`）；已决策行显示关联 VK 名称/ID，成员端申请记录也显示签发结果。
7. **R4 + R5 成员退出团队**：成员门户接入退出团队按钮（确认框 + 说明会停用哪些团队作用域 VK）并接 RTK mutation；`leaveTeam` 在事务内复用 `CountActiveTeamOwners`，最后一名 active owner 返回 409，与管理员移除一致。

### P2（打磨项，可并行或独立小 PR）

- R6 成员密钥列表增加只读「已停用/已过期」分区或说明（不提供成员端重新启用）。
- R7 模型策略 provider 选项从现有 provider 列表数据源生成（含已配置/自定义 provider），移除硬编码数组。
- R8 后端 `ListKeyRequests` 增加 `kind` 过滤参数，前端移除当前页客户端过滤。
- R10 明确并统一「团队预算只在 team 级生效」或让派生成员 VK 继承模板 provider 级预算/限流；先在 UI 提示，避免误解。
- T1 修正团队详情返回目标为团队列表，并增加团队 ↔ 审批队列/成员管理互链（可按 team 预筛）。
- T2 `GET /api/member/teams` 排除 `invited`（或前端在已有邀请时引导接受邀请），避免选择后 409。
- T3 setup guide 增加可用模型提示与跳转「我的密钥」动作；修正文档链接。
- K1 保存失败保留编辑态并展示行内错误；K2 删除策略加确认；K3 创建 key 前提示模板无可用 provider key/策略全禁。
- V1 修正 `d6Guard` toast 本地化调用；V2 修正 union/intersection 与 budget override 文案（同步 en/zh-CN）；V3 审批弹窗使用本地化 kind 标签。
- R9（响应裁剪）默认留作目标 5 安全项单独决策，避免本目标引入破坏性响应变更。

---

## 五、自主决策记录（含待用户决策清单默认值）

> 以下为「待用户决策清单」的推荐默认值；计划制定者可直接采用，无需再阻塞提问。

| 决策项 | 推荐默认值 | 兼容性 / 影响 |
|---|---|---|
| **配置面增量** | 不新增 `config.json` 字段、不新增 `BIFROST_*` 环境变量、不新增 feature flag / 开关；所有行为由现有数据推导（membership.status、active owner 计数、VK 的 user_id/team_id/scope_team_id、请求路径/角色）。 | 与项目「尽量不新增配置面」原则一致；无需改 `transports/config.schema.json`。 |
| **存储变更** | 仅新增一个可空列：`key_requests.reset_duration`（字符串，复用现有 reset duration 枚举，迁移命名遵循既有风格，如 `add_key_request_reset_duration_column`）。既有行保持 NULL → 审批弹窗按未填写处理。 | 增量、自动迁移、向后兼容；若坚持零迁移，备选是删除成员表单的 reset_duration 字段（由管理员审批时决定窗口），但会丢失成员意图，**不推荐**。 |
| **API 兼容性** | 只做 additive：`POST /api/member/key-requests` 接受可选 `reset_duration`；`keyRequestView` 增加 `reset_duration` 字段；`ListKeyRequests` 增加可选 `kind` 查询参数；approve `join_team` 恢复 removed membership 是行为修复（无 shape 变更）。不删改现有字段/路由。 | 旧客户端忽略新字段即可；`create member VK` 响应不裁剪（R9 留待目标 5），避免破坏性变更。 |
| **成员额度模型** | 保持「user 作用域 wildcard model config 单预算」为个人额度（不做按团队额度 schema），按 R1 明确「新总额」语义并通过文案标明跨团队生效。 | 不改 `applyMemberQuota` 单预算假设（status 地雷 #6），仅修正展示与文案。 |
| **add_vk 取舍** | 维持「审批不自动建 VK、管理员是 VK 生命周期唯一负责人」；仅补引导（深链预填 + `VirtualKeySelector` + 前后端展示回填结果）。 | 不推翻 `docs/team/README.md` 的取舍 1，不扩大审批自动副作用。 |
| **成员可见性** | 默认在成员门户展示只读的团队共享预算水位与可用模型清单（additive 成员端点字段，不新增开关）；如后续认为团队总额敏感，可仅保留模型清单 + 402 解释文案。 | 纯展示、只读、复用 governance 数据，不影响请求热路径。 |
| **退出团队归属** | 将 R4（门户入口）+ R5（最后 owner 守卫）纳入本目标 P1 一起完成（目标 1 残留收尾）。 | 低成本、同一批文件；避免目标 2 结束后团队生命周期仍有漏洞。 |
| **运行时验证环境** | 统一使用 `local` + `prepare_env`（沿用目标 1 约定）；生命周期只走 `.pg/skills/src/runtime/bin/pg-invoke-hook.py`；任务 session 复用同一 ID（建议 keyword `team-quota`），改代码后 `stop`/`start` → `health_check`。 | 不新增环境变量；不直接执行 `.pg/hooks/*.sh`。 |
| **测试与 provider harness** | 目标 2 改动集中在 `transports/`、`framework/configstore`、`ui/`；若不动 `core/`，按规则**显式豁免** provider-harness 用例并写入计划。测试覆盖：Go handler 回归（removed rejoin、reset_duration 往返、leaveTeam owner 409、kind 过滤）、configstore 迁移测试（sqlite，无需 docker）、vitest（决策弹窗/策略行错误保留/i18n）、E2E 扩展 `tests/e2e/features/member-portal/member-requests.spec.ts` 覆盖 extend_quota 与 add_vk 引导。 | 复用现有 fixture/CI 入口；不新增测试基础设施。 |
