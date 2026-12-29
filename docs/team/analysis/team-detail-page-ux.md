# 团队详情页用户体验分析与分阶段计划

- **分析对象**：管理端团队详情页 `/workspace/governance/teams/$teamId`（`ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx` 及其子组件），以及相邻的 `/members` 子路由。
- **分析方式**：只读代码与现有测试/导航盘点走查（参考成员门户团队工作台 `ui/app/member/teams/$teamId/views/memberTeamWorkspaceView.tsx` 的 Tabs 模式）。
- **现状核心问题**：页面是 5 张同权重卡片纵向堆叠 + 1 张混合语义的快捷入口卡；快捷入口里同时存在跨路由跳转与 `#` 锚点，且「管理成员」与「团队成员」重复指向 `/members`；切换无 URL 状态、锚点在嵌套滚动容器下定位错位；预算区块在快捷入口中缺少入口；头部操作层级与文案/可访问性仍待统一。

## 一、五要素诊断结论

| 要素 | 诊断结论 | 证据 |
| --- | --- | --- |
| 战略层（Strategy） | 团队详情页缺少“先看什么、再配什么”的运营主线：概览/就绪度缺失，预算、模型策略、共享密钥、定价档平铺为同权重卡片，管理员难以判断团队是否可安全交付给成员。 | `teamDetailView.tsx` 旧结构：`TeamBudgetSection`、`TeamMemberUsageSection`、`TeamPricingProfileSection`、`TeamSharedKeysSection`、`TeamModelPoliciesSection` 顺序堆叠 |
| 范围层（Scope） | 页面承载了治理配置、成员用量、计费定价等多个范围，但没有范围边界说明与分区导航；成员管理在独立子路由，却同时被顶栏按钮与快捷入口重复暴露；预算分区无导航入口。 | `teamDetailView.tsx` 旧 `team-detail-quick-links`（6 个按钮）与头部 `team-detail-manage-members`；`teamMembersView.tsx` |
| 结构层（Structure） | 信息架构以纵向卡片堆叠 + 混合快捷入口为主，不是可分享的页签/分区；锚点与嵌套滚动容器（`clientLayout.tsx` 中多层 `overflow-auto`）耦合，导致定位错位；成员入口语义重复。 | `teamDetailView.tsx` `#team-*` 锚点；`ui/app/clientLayout.tsx` 的滚动容器 |
| 骨架层（Skeleton） | 分区切换状态只在视口内有效，刷新/分享/前进后退无法恢复；返回图标缺少可访问名称；团队 ID 无法一键复制；浏览器标题不体现团队名；成员管理深链与共享密钥提示未收敛到对应分区。 | `teamDetailView.test.tsx` 旧断言只验证 `#team-*` 链接；页面未设置 `document.title` |
| 表现层（Surface） | 「管理成员」按钮混排 `Users` + `UserPlus` 双图标；快捷入口混合路由/锚点语义且顺序不一致；i18n 仅覆盖部分交互，缺少页签与复制/标题文案；视觉层级与操作层级未区分。 | `teamDetailView.tsx` 旧头部与快捷入口；`ui/locales/{en,zh-CN}/governance-ui.json` |

## 二、T1–T5 分阶段计划

### T1（本轮已完成）：结构骨架与导航收口

- 将团队详情页改为 URL 驱动的页签结构：`overview`、`model-policies`、`budget`、`shared-keys`、`pricing-profile`，使用 `nuqs` 的 `tab` search param 保存状态；切换页签写入 URL 并滚动回内容顶部（兼容嵌套滚动容器）。
- 成员管理保留在 `/workspace/governance/teams/$teamId/members` 子路由，作为页签导航中的单一跳转项（复用原 `team-detail-manage-members` testid），移除重复的快捷入口卡片与双图标混排按钮。
- 兼容旧 hash 锚点：`#team-model-policies` / `#team-shared-keys` / `#team-member-usage` / `#team-pricing-profile`（并兼容 `#team-budget-section` / `#team-budget`）进入时落到对应页签，并规范化为 `?tab=`、清除 fragment 以避免嵌套滚动错位。
- 概览页签先承接现有「成员用量」区块，保留全部既有卡片与共享密钥创建深链（`api-keys?create=1&owner=team&team_id&scope_team_id`）。
- 头部收口：返回按钮补 `aria-label`，团队 ID 旁增加复制按钮（复用 `useCopyToClipboard`），保留成员申请跨路由入口，`document.title` 体现团队名。
- 旧 `team-detail-link-*` 锚点入口由页签替代并在测试/文档中显式记录；关键 E2E testid（`team-detail-*`、`team-shared-keys*`、`team-model-policies*`、`team-pricing-profile*`）保留，相关 E2E 进入路径更新为 `?tab=...`。
- 不修改 `ui/lib/navigation/breadcrumb.ts` 纯解析器，导航不变量测试保持一致。

### T2（本轮已完成）：概览与团队就绪度（战略 + 范围）

- 在 `overview` 页签新增 `teamOverviewSection.tsx`：首屏共享密钥缺失阻塞横幅、团队就绪清单（共享密钥 / 邀请成员 / 模型策略 / 预算限流 / 可选定价档，已完成项折叠）、指标卡（成员、待处理邀请、待处理成员申请、本月用量、预算水位、共享密钥与模型策略状态）以及跨页入口。
- 指标与清单入口核实并复用真实路由参数：成员页、`key-requests?team_id&status=pending`（补齐 `status` URL 预筛）、`logs?team_ids`、`audit?team_id`（补齐 `team_id` URL 预筛）、`alerting/events?scope_type=team&scope_id`、`reports/budget-forecast?team_id`。
- 团队详情头部新增“更多”菜单，复用抽取后的 `teamDialogs.tsx` 提供编辑团队信息与删除团队；成员页共享密钥横幅改为直达 `api-keys` 团队共享密钥创建深链，消除往返循环。
- 成员用量明细继续保留在概览下方详情区，留待 T3 继续优化。

### T3：核心配置任务区体验重构

- 分别优化模型策略、共享密钥、预算/限流、成员用量四个核心任务区：空态/已配置态层级、表单校验反馈、保存后状态一致性、跨页深链衔接。
- 评估页签间未保存表单状态（必要时参考 provider 详情页 dirty guard 或保留组件挂载策略）。

### T4：表现层与全局状态统一

- 统一文案与术语（LLM token=词元、auth=令牌）、视觉层级与卡片密度；统一加载/错误/空态样式；补齐可访问性（图标按钮 aria-label、键盘导航、焦点管理）与响应式布局。
- 收敛页签与成员页头部样式，确保窄屏下页签可横向滚动且操作区不溢出。

### T5：验收护栏、文档与回归

- 补齐/更新 Vitest、Playwright E2E 用例，覆盖页签 URL 状态、旧 hash 兼容、重复入口去除、深层链接与就绪度入口。
- 更新团队模块文档（`docs/team/`、`website/docs/` 若涉及用户可见行为），执行 `format`、`i18n:check`、`build` 与定向测试回归。

## 三、T1 遗留与后续注意

- 概览仅为最小承接（成员用量），T2 补齐就绪度与入口聚合前不要将成员用量移出或以其他方式丢失。
- 旧快捷入口的 `data-testid`（`team-detail-link-model-policies`、`team-detail-link-shared-keys`、`team-detail-link-member-usage`、`team-detail-link-pricing-profile`、`team-detail-link-members`、`team-detail-quick-links`）已随卡片移除，由 `team-detail-tab-*` 与 `team-detail-manage-members` 替代；后续如需兼容外部书签/脚本，请在 T5 统一评估。
- 目前页签切换会卸载非活动页签内容（Radix Tabs 默认行为），T3 需确认是否存在需要保留的未保存表单状态。
