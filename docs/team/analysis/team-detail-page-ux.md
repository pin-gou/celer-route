# 团队详情页用户体验分析与分阶段计划

- **分析对象**：管理端团队详情页 `/workspace/governance/teams/$teamId`（`ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx` 及其子组件），以及相邻的 `/members` 子路由。
- **分析方式**：只读代码与现有测试/导航盘点走查（参考成员门户团队工作台 `ui/app/member/teams/$teamId/views/memberTeamWorkspaceView.tsx` 的 Tabs 模式）。
- **当前状态**：T1–T5 五阶段均已落地（T5 补齐验收护栏、浏览器回归用例与文档收口），工作区实现位于 `ui/app/workspace/governance/teams/$teamId/`。
- **原现状核心问题**：页面是 5 张同权重卡片纵向堆叠 + 1 张混合语义的快捷入口卡；快捷入口里同时存在跨路由跳转与 `#` 锚点，且「管理成员」与「团队成员」重复指向 `/members`；切换无 URL 状态、锚点在嵌套滚动容器下定位错位；预算区块在快捷入口中缺少入口；头部操作层级与文案/可访问性仍待统一。

## 一、五要素诊断结论

| 要素 | 诊断结论 | 证据 |
| --- | --- | --- |
| 战略层（Strategy） | 团队详情页缺少“先看什么、再配什么”的运营主线：概览/就绪度缺失，预算、模型策略、共享密钥、定价档平铺为同权重卡片，管理员难以判断团队是否可安全交付给成员。 | `teamDetailView.tsx` 旧结构：`TeamBudgetSection`、`TeamMemberUsageSection`、`TeamPricingProfileSection`、`TeamSharedKeysSection`、`TeamModelPoliciesSection` 顺序堆叠 |
| 范围层（Scope） | 页面承载了治理配置、成员用量、计费定价等多个范围，但没有范围边界说明与分区导航；成员管理在独立子路由，却同时被顶栏按钮与快捷入口重复暴露；预算分区无导航入口。 | `teamDetailView.tsx` 旧 `team-detail-quick-links`（6 个按钮）与头部 `team-detail-manage-members`；`teamMembersView.tsx` |
| 结构层（Structure） | 信息架构以纵向卡片堆叠 + 混合快捷入口为主，不是可分享的页签/分区；锚点与嵌套滚动容器（`clientLayout.tsx` 中多层 `overflow-auto`）耦合，导致定位错位；成员入口语义重复。 | `teamDetailView.tsx` `#team-*` 锚点；`ui/app/clientLayout.tsx` 的滚动容器 |
| 骨架层（Skeleton） | 分区切换状态只在视口内有效，刷新/分享/前进后退无法恢复；返回图标缺少可访问名称；团队 ID 无法一键复制；浏览器标题不体现团队名；成员管理深链与共享密钥提示未收敛到对应分区。 | `teamDetailView.test.tsx` 旧断言只验证 `#team-*` 链接；页面未设置 `document.title` |
| 表现层（Surface） | 「管理成员」按钮混排 `Users` + `UserPlus` 双图标；快捷入口混合路由/锚点语义且顺序不一致；i18n 仅覆盖部分交互，缺少页签与复制/标题文案；视觉层级与操作层级未区分。 | `teamDetailView.tsx` 旧头部与快捷入口；`ui/locales/{en,zh-CN}/governance-ui.json` |

## 二、T1–T5 分阶段完成情况

### T1（已完成）：结构骨架与导航收口

- 将团队详情页改为 URL 驱动的页签结构：`overview`、`model-policies`、`budget`、`shared-keys`、`pricing-profile`，使用 `nuqs` 的 `tab` search param 保存状态；切换页签写入 URL 并滚动回内容顶部（兼容嵌套滚动容器）。
- 成员管理保留在 `/workspace/governance/teams/$teamId/members` 子路由，作为页签导航中的单一跳转项（`team-detail-manage-members`），移除重复的快捷入口卡片与双图标混排按钮。
- 兼容旧 hash 锚点：`#team-model-policies` / `#team-shared-keys` / `#team-member-usage` / `#team-pricing-profile`（并兼容 `#team-budget-section` / `#team-budget`）进入时落到对应页签，并规范化为 `?tab=`、清除 fragment 以避免嵌套滚动错位。
- 头部收口：返回按钮补 `aria-label`，团队 ID 旁增加复制按钮（复用 `useCopyToClipboard`），保留成员申请跨路由入口，`document.title` 体现团队名。
- 旧 `team-detail-link-*` 锚点入口由页签替代。**T5 统一评估结论**：旧 testid（`team-detail-link-model-policies`、`team-detail-link-shared-keys`、`team-detail-link-member-usage`、`team-detail-link-pricing-profile`、`team-detail-link-members`、`team-detail-quick-links`）不再保留兼容别名；仓库内 E2E/Vitest/文档已同步清理，外部书签使用旧 hash 时仍可映射到对应 `?tab=`。头部保留的 `team-detail-link-key-requests` 并非旧快捷入口，而是按团队预筛的成员申请入口。
- 不修改 `ui/lib/navigation/breadcrumb.ts` 纯解析器，导航不变量测试保持一致。

### T2（已完成）：概览与团队就绪度（战略 + 范围）

- 在 `overview` 页签新增 `teamOverviewSection.tsx`：首屏共享密钥缺失阻塞横幅、团队就绪清单（共享密钥 / 邀请成员 / 模型策略 / 预算限流 / 可选定价档，已完成项折叠）、指标卡（成员、待处理邀请、待处理成员申请、本月用量、预算水位、共享密钥与模型策略状态）以及跨页入口。
- 指标与清单入口核实并复用真实路由参数：成员页、`key-requests?team_id&status=pending`（`status` URL 预筛）、`logs?team_ids`、`audit?team_id`（`team_id` URL 预筛）、`alerting/events?scope_type=team&scope_id`、`reports/budget-forecast?team_id`。
- 团队详情头部新增“更多”菜单，复用抽取后的 `teamDialogs.tsx` 提供编辑团队信息与删除团队；成员页共享密钥横幅改为直达 `api-keys` 团队共享密钥创建深链（`create=1&owner=team&team_id&scope_team_id`），消除往返循环。

### T3（已完成）：核心配置任务区体验重构

- **模型策略**：chip/tag 输入（逗号/Enter/粘贴/退格/移除，`*` 表示全部模型并覆盖窄条目）、新增策略可在一次提交中填写初始允许/禁用模型、按提供商联想可用模型（来自 `/models`）、行内编辑保存/取消与未保存标记（`data-dirty`）、保存失败保留草稿并展示行内错误、删除二次确认、D6 兜底自动补 `["*"]` 的本地化警告；`onDirtyChange` 回传至详情页，切页签或进入成员页前弹出未保存确认框（`team-detail-unsaved-dialog`，可留下或放弃）。
- **共享密钥**：空态与已有列表都提供「新建共享密钥」直达 `api-keys` 团队创建深链；已有列表保留逐键配置入口；不安全密钥只读风险提示捷编辑深链；加载/错误/重试与统一状态组件。
- **预算/限流**：空态直接提供编辑 CTA（`team-budget-empty-edit`）打开预算 Sheet；预算明细行保留只读告警/预测入口；边界文案说明预算按网关 actual 成本扣减、标准账单在管理端报表按定价档展示。
- **成员用量**：默认隐藏零用量成员并提供展开/收起（`aria-expanded`），前成员分组保留；标题区与空态都提供带 `team_ids` 的完整用量日志链接；成本口径折叠说明；错误态可重试。
- **定价档**：加载/错误重试统一；编辑 Sheet 内联校验 `margin_multiplier ≥ 1`、保存/重置/服务端错误本地化提示；预算与定价档统一使用同一「编辑」动词。
- **未保存状态策略**：保留 Radix Tabs 默认卸载非活动页签内容；当前唯一需要保护的脏表单是模型策略编辑/新增草稿，通过详情页统一守卫拦截页签切换与成员页跳转（不引入全局 beforeunload）。

### T4（已完成）：表现层与全局状态统一

- 团队详情页与成员页统一容器 `mx-auto max-w-6xl p-6 md:p-8`、语义标题层级、主/副 CTA 视觉层级、术语与文案清理（LLM token=词元、认证 token=令牌、统一共享密钥/模型策略表述）。
- 新增 `teamSectionStates.tsx` 提供统一骨架、错误（`role="alert"` + 重试）、空态组件，各区块与成员页状态一致。
- 补齐无障碍：图标按钮本地化 `aria-label`/`title`、表格 `caption`、表单 `label`/`aria-describedby`/`aria-invalid`、页签 `aria-label`、加载态 `aria-busy` 与可见/屏幕阅读器忙碌提示。
- 表格窄屏保留 `overflow-x-auto` 容器并提供移动端横向滚动提示；头部与页签使用 flex-wrap 保证 375×812 视口可操作且无页面级横向溢出；Sheet 移动端全宽。

### T5（已完成）：验收护栏、回归用例与文档收口

- **Playwright E2E**：
  - 新增 `tests/e2e/features/governance/team-detail.spec.ts`，基于 `createTeam` / `createInvitation` / `createTeamSharedConfig` 等既有 fixture 新建专属团队并在 `finally` 清理（不删除预置团队），覆盖：
    - `?tab=` 深链与刷新定位、非法 tab 回退、旧 hash 规范化、旧快捷入口/testid 与重复成员入口不存在；
    - 概览共享密钥阻塞引导、就绪清单状态与跳转（模型策略页签）、指标与跨页入口参数（`team_id`/`status=pending`/`team_ids`/`scope_type=team` 等）；
    - 模型策略新增初始允许/禁用、chip 编辑取消/保存、脏状态切页签确认（留下/放弃）与成员页守卫；
    - 共享密钥空态创建深链与已有列表新建/配置深链；
    - 预算空态 CTA 打开 Sheet、定价档编辑 Sheet 校验/保存；
    - 成员用量零用量成员展开/收起（该用例仅用 `page.route` 固定成本汇总，避免为 UI 断言制造推理流量；成员与团队均走真实 API 并清理）与完整用量日志链接；
    - 成员页共享密钥横幅直达创建深链并落到 `api-keys`；
    - 375×812 移动端概览/模型策略/成员页无横向溢出、头部与页签可操作。
  - 同步更新受影响的 `governance-extensions.spec.ts`（改用新建临时团队而非硬编码种子 ID）、`reports.spec.ts` 与 `unsafe-team-keys.spec.ts`（均已改用 `?tab=` 进入对应页签）；全仓不再有指向已移除旧快捷入口 testid 的失效选择器。
- **Vitest 护栏**：
  - `teamDetailView.test.tsx` 补齐全部合法 `?tab=` 深链、全部旧 hash（含预算别名）规范化、页签内容挂载与既有脏状态/入口断言；
  - `navInvariants.test.ts` 明确固定团队详情与成员子路由为 `detail` allowlist（不产生重复导航入口）并校验对应面包屑轨迹；
  - 既有概览/模型策略/共享密钥/预算/定价档/成员用量/成员页测试继续覆盖 chip、D6 守卫、深链参数与统一状态。
- **文档收口**：更新本分析文档、`docs/team/status.md`，新增用户文档 `website/docs/features/team-detail.mdx` 并在 `website/sidebars.js` 登记；同步 `website/docs/features/team-workspace.mdx`、`navigation.mdx`、`team-billing.mdx`、`unsafe-team-keys.mdx` 的相关说明。

## 三、最终信息架构

`/workspace/governance/teams/$teamId?tab=<tab>`（缺省 `overview`）：

| 页签 | 内容 | 关键深链/交互 |
| --- | --- | --- |
| `overview` | 共享密钥阻塞横幅（仅在缺失且查询成功时展示）、团队就绪清单（`team-readiness`，4 项必选 + 1 项可选定价档，已完成折叠）、指标卡（`team-overview-metrics`）、跨页入口卡、成员用量（`team-member-usage`） | `api-keys?create=1&owner=team&team_id&scope_team_id`、成员页、`key-requests?team_id&status=pending`、`logs?team_ids`、`audit?team_id`、`alerting/events?scope_type=team&scope_id`、`reports/budget-forecast?team_id`、页签切换链接 |
| `members`（独立子路由） | 成员名单、邀请列表/状态筛选、邀请 Sheet（支持已有用户搜索）、成员额度 Sheet、共享密钥缺失横幅 | `/workspace/governance/teams/$teamId/members`；banner 直达 `api-keys` 创建深链；返回团队详情 |
| `model-policies` | 按提供商模型策略表（允许/禁用 chip 输入与保存/取消/删除）、新增策略表单（选择或自定义提供商 + 初始允许/禁用模型） | D6 兜底、行内错误、脏状态离开确认 |
| `budget` | 团队预算/限流水位与 actual 成本边界说明、空态 CTA、编辑 Sheet（多预算行、token/request 限流、校准开关）、告警/预测链接 | `team-budget-edit` / `team-budget-empty-edit` -> `team-budget-sheet` |
| `shared-keys` | 不安全密钥只读风险提示（逐键编辑深链）、共享密钥列表/空态/加载/错误、新建与配置入口 | 新建/空态 -> `api-keys?create=1&owner=team&team_id&scope_team_id`；配置 -> `api-keys?selected_vk=<id>`；风险项 -> `api-keys?selected_vk=<id>&edit=1` |
| `pricing-profile` | 当前定价档徽标与生效说明、默认标准价状态、编辑 Sheet（standard/actual + margin、保存/重置/行内错误）、加载/错误重试 | `team-pricing-profile-edit` -> `team-pricing-profile-sheet` |

- 头部：返回团队列表（`team-detail-back`）、团队名（`h1`）、团队 ID + 复制按钮（`team-detail-copy-id`）、客户徽标、按团队预筛成员申请（`team-detail-link-key-requests`）、更多菜单（编辑/删除团队）。
- 页签导航：5 个 URL 页签 + 1 个成员子路由入口（`team-detail-manage-members`），使用 `role="tablist"` / `aria-label`；旧 hash 映射到对应 `?tab=` 并清除 fragment。

## 四、关键决策

1. **URL 状态优先**：页签状态只存 `?tab=`（nuqs），刷新/分享/前进后退可恢复；旧 `#team-*` 仅作入口兼容并立即规范化，避免嵌套滚动容器下的原生锚点错位。
2. **成员管理保持独立子路由**：成员表与邀请运营复杂度高，保留 `/members` 子路由并作为页签条中的单一入口，避免与详情页重复按钮。
3. **概览是“可交付性检查”而非数据堆叠**：共享密钥缺失作为首屏阻塞项；就绪清单区分必选与可选定价档；每个未完成项与指标卡都给出带真实过滤参数的下一步动作；查询失败按卡片降级而不是整页空白。
4. **配置区按任务而非实体分页**：模型策略强调透视与草稿安全（chip + 脏状态守卫），共享密钥强调空态引导与不安全存量修复，预算/定价档强调空态直达编辑与口径说明，成员用量强调成本口径与完整日志入口。
5. **不在详情页内重复实现后端能力**：编辑团队/删除团队复用 `teamDialogs.tsx`；共享密钥创建/配置/修复统一跳转 `api-keys` 深链；审批/日志/审计/告警/预测统一跳转既有页面并带团队过滤参数。
6. **未保存状态只保护真实存在的表单草稿**：当前只有模型策略编辑/新增有草稿态，因此守卫收敛在详情页；切页签与进入成员页均经过确认，预算/定价档在 Sheet 内独立保存或取消。
7. **验收护栏与文档同批收口**：旧 testid 不做隐式兼容，避免两套入口长期漂移；新增 E2E 使用临时团队 fixture 并清理，文档同时记录信息架构与维护约定。

## 五、遗留边界与维护注意事项

- **未保存守卫范围**：仅模型策略页签存在草稿守卫；成员页内部 Sheet、预算/定价档 Sheet 的未保存更改依赖用户取消/确认，暂无全局 beforeunload。切换页签会卸载非活动页签内容（Radix 默认行为），不要假设跨页签保留本地输入。
- **旧 hash 兼容范围**：仅支持 `TEAM_DETAIL_HASH_TO_TAB` 中列出的旧锚点；新增页签若需要兼容旧 hash，请同时更新映射表、`teamDetailView.test.tsx` 与 E2E。
- **testid 与路由契约**：`team-detail-*`、`team-overview-*`、`team-readiness-*`、`team-policy-*`、`team-budget-*`、`team-shared-keys-*`、`team-pricing-profile-*`、`team-member-usage-*`、`team-members-*` 被 E2E/Vitest 引用，改名需同步 `tests/e2e/` 与 `ui/src/__tests__/`。旧快捷入口 testid（`team-detail-quick-links` / 旧 `team-detail-link-*` 锚点）已移除，不恢复。
- **成员页仍是唯一成员/邀请运营入口**：团队详情的成员指标、就绪清单与跨页入口都指向 `/members`；不存在第二个管理成员按钮。导航与面包屑按 allowlist `detail` 处理，不注册为独立导航项。
- **外部依赖与数据口径**：成本汇总/预算/定价档依赖既有报表与治理接口；成员用量的零用量折叠以“当前月该团队成本汇总”为准，前成员分组仅在历史有消费时出现。预算按 actual 扣减、标准账单按标准价簿 × 定价档，两者边界文案需保持与后端语义一致。
- **测试环境边界**：E2E 需要可用的管理端登录态与 config store；成员用量零用量用例通过 route stub 固定成本响应，其余路径使用真实 API 并在 `finally` 清理临时团队/成员/共享密钥。新增 spec 可先通过 `npx playwright test --list` 验证枚举，再在有可用 dev server 的环境执行定向用例。
- **文档维护**：用户文档位于 `website/docs/features/team-detail.mdx`；成员门户侧工作台说明仍在 `team-workspace.mdx`，两者职责不同，变更时避免混淆。
