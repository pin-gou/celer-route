# 安全与资产防护（目标 5）体验缺口修复计划

**关联草案 / 分析**：[`docs/team/README.md`](../../README.md)「目标 5：安全与资产防护——让上面这套东西能放心运营」、[`docs/team/status.md`](../../status.md)、[`docs/team/analysis/goal-5-security.md`](../../analysis/goal-5-security.md)（五要素缺口分析）
**变更类型**：fix + feature（P0 脱敏修复、P1 安全运营闭环与启动引导、P2 打磨与回归护栏；**无新增配置项/环境变量、默认零新增数据库迁移**，仅修订既有加密字段 schema 文案与 additive API 读字段）
**计划位置**：`docs/team/plans/goal-5-security/plan.md`

## 背景与目标 / 非目标

### 背景

目标 1–4 已完成（身份与成员体系、团队共享套餐、分账闭环、告警闭环），当前代码已包含成员登录/邀请/重置令牌/成员门户/成员自助 VK、团队模型策略与预算、标准价簿/团队定价档/对账、告警规则/事件/投递/投影，以及既有基础加固（管理面 auth fail-closed、admin/member 会话 kind 隔离、邀请接受事务、对账 apply 重复 409、Bedrock/MCP/webhook 出站 SSRF 拨号校验、HTTP handler 与 provider worker recover、`POST /api/providers/{provider}/keys/{key_id}/rotate`、`GET /api/governance/virtual-keys/unsafe-team-keys` 只读排查端点、启动加密守卫、`encryption_salt`、`admin re-encrypt`）。

基于五要素分析报告（`docs/team/analysis/goal-5-security.md`）确认的核心缺口：

- **P0 — S3**：`SecretVar.GoString()` 只对 `%#v` 生效，`%v/%+v` 仍打印明文，与「调试路径不再吐明文」承诺直接冲突。
- **P1 — S1/T3**：加密姿态在产品内不可见，`GET /api/config` 无加密状态，安全设置页无存储加密卡片/明文警示，启动失败引导只在日志，部署示例未提必配加密字段。
- **P1 — S2/V2**：`encryption_salt` 变更会让既有 `salt_version=1` 密文不可解却无警告；`rotate-key` 仍是 reserved；schema 含内部阶段代号、`16 bytes (256 bits)` 数值错误、`allow_plaintext_storage` 优先级注释与实现相反。
- **P1 — T1**：`admin re-encrypt --confirm` 的确认闸门与「正常启动即自动迁移明文」矛盾，帮助里的六步升级流程已过期且含不可执行的「明文备份」步骤。
- **P1 — R1（R9）**：`POST /api/member/virtual-keys` 201 仍返回完整 `TableVirtualKey`（`provider_configs[].keys` 元数据、`mcp_configs`、`config_hash` 等），与成员端不暴露 provider key 元数据的既定边界冲突。
- **P1 — S4/K2**：成员邀请接受/重置接受/自助改密后端只校验非空/8 位，弱于管理员 `GetPasswordPolicyFailures`；重置密码接受事务不撤销既有 member 会话、停用用户不删会话导致重新启用旧 cookie 复活、停用用户走重置令牌会被静默激活。
- **P1 — R2/T2/K3/V3**：存量 `allow_all_keys` 团队密钥横幅「打开密钥」只打开只读详情、无编辑入口；只取前 5 条、无查看全部/团队过滤、失败态被吞掉；详情对危险状态显示绿色 success 徽标；团队详情共享密钥区无风险提示。
- **P1 — K1**：`core/mcp` 五个 goroutine（启动连接、连接检查器重连、toolmanager 后台重连、agent 并行工具执行、codemode）与 `providers/utils/stream.go`、`server.FetchAndStoreLiveForKey` goroutine 无 panic recover，子 goroutine panic 可崩整个进程。
- **P2 — R3/R4/K4/V4**：Provider 凭证轮换不展示凭证来源（plain/env/vault），轮换可能把 env/vault 引用静默替换为落库明文；轮换 Dialog 没有 `ConfigSyncAlert`；`OnKeyUpdated` 失败只 Warn 却仍返回 200 成功；无爆炸半径/刷新结果反馈；轮换错误文案英文直出中文 UI。
- **P2 — K5/S5/R5/V1/S6/R6**：登录 cookie `Secure` 漏掉直连 TLS；安全操作缺少可统一检索的 actor 结构化日志；MCP 严格 SSRF 阻断无运营者说明/路径；官网缺安全专题且 `dashboard-auth.mdx` 有 bcrypt/Argon2id、HTTP Basic 等事实错误；无登录防爆破/2FA/多管理员（日志/文档记录为后续立项）；目标 5 新增面缺 Go/vitest/E2E 回归护栏。

### 目标

按 **P0 → P1 → P2** 分阶段补齐，使目标 5 的安全加固可用、可信、可解释、可运营：

1. **P0 脱敏修复**：`SecretVar` 值与指针在 `%v/%+v/%#v/%s` 等 `fmt` 打印下全部脱敏，保留 `GetValue()` 内部取明文；补 Go 红绿测试。
2. **P1 安全运营闭环**：
   - `GET /api/config` additive 暴露只读加密姿态（不含密钥/salt 内容），安全设置页增加「存储加密」卡片与明文模式/明文行警示及下一步命令/文档引导。
   - 加密语义护栏与文案对齐：自定义 salt 不可更换、修正 128 bits 文案与内部阶段代号、统一 `allow_plaintext_storage` env 覆盖 config 的真实优先级说明、`re-encrypt` 帮助与启动守卫对齐「重启自动迁移 + dry-run/confirm 受控迁移」，部署文档补齐必配字段。
   - 成员创建 VK 201 响应收窄为一次性 `value` + 基础字段（移除 provider key 元数据），UI 类型与发布说明同步。
   - 成员密码策略统一复用 `GetPasswordPolicyFailures`（后端强制 + UI 同校验文案）；重置接受事务撤销既有 member 会话；停用用户撤销 member 会话且重新启用不复活；停用用户不接受重置令牌静默激活。
   - 存量 `allow_all_keys` 团队密钥修复闭环：横幅可错误态/加载态/查看全部/按团队过滤，直接进入编辑 Sheet；详情团队危险状态改警告态并补 Edit 入口；团队详情共享密钥区只读风险提示；复用既有 VK 更新端点，不提供批量自动修复。
   - MCP/后台 goroutine 外层 panic recover + 堆栈日志 + channel/waitgroup 收尾。
   - Provider 凭证轮换体验加固：展示来源与环境/库引用、`config_hash` 同步提示、后果文案；`OnKeyUpdated` 失败以轮换结果/警告暴露不再静默成功；错误/提示本地化。
3. **P2 打磨与护栏**：cookie `Secure` 统一 `ctx.IsTLS()`；安全操作补结构化 actor 日志（不新增审计表）；MCP SSRF 错误/文档给出严格阻断与代理/allowlist 运维路径（不新增 `allow_private_network` 字段）；官网安全专题文档与 `dashboard-auth` 事实修正；Gap S5/S6/R5/R6 回归测试补齐（Go/vitest/E2E），显式说明 provider-harness 豁免理由。
4. 在 `local` 环境完成 hooks 运行时验证（含 prepare_env 明文模式警示验证、CLI dry-run 临时 SQLite 验证），并同步 `docs/team/status.md`、`docs/team/README.md` 与官网文档。

### 非目标

- **不新增 `config.json` 字段、不新增 `BIFROST_*` 环境变量、不新增 feature flag / A-B / 回退/产品行为开关**（详见「配置面增量」）。不允许把兼容/回退做成配置或环境变量。
- **默认零新增数据库迁移**：复用现有 `sessions.user_id`、`config_keys.config_hash`、`encryption_status`、`governance_virtual_keys` 等列与表；不新增审计表/审计中心、不新增 salt 元数据表。
- **不实现 `rotate-key` / key/salt 轮换工具**（保持 reserved/unsupported，明确自定义 salt 不可更换；如未来需要另立 additive 迁移/元数据评审）。
- **不新增 MCP `allow_private_network` 配置字段**（保持严格 SSRF 阻断；未来若确需，按 schema 唯一事实来源另立评审；本轮仅在错误提示/文档说明运维路径）。
- **不实现登录失败锁定/限流、2FA/TOTP、多管理员/RBAC 新资源**；不实现成员端/团队 owner 告警中心；不实现团队 owner 标准账单只读视图（均留待独立安全立项/后续评审）。
- **不提供 unsafe-team-keys 批量自动修复端点**，保持「逐键显式选择 provider key」的人工确认语义。
- **不重复实现目标 1–4 已完成内容**（身份/成员门户/邀请事务/团队套餐/审批/分账/对账/价簿/定价档/告警闭环）。
- **不修改 `core/` 下任何 provider 推理请求/响应 wire 行为；不新增依赖**；不修改分析报告。

## 配置面增量

**本次不新增配置项 / 环境变量**（`config.json` 无新键，不新增任何 `BIFROST_*` 环境变量、feature flag、A-B/回退/兼容开关）。行为由现有运行时状态/数据自动推导：`encrypt.IsEnabled()`/`AllowPlaintextStorage()`/`State()`、`CountPlaintextRows`、既有 `sessions.user_id`/`kind`、既有 API 查询参数与响应；不引入新的行为开关。

仅修订**既有字段的 schema 描述文案**（字段名/类型/default 均不变；遵守 `transports/config.schema.json` 为唯一事实来源，按「schema → handlers/CLI/docs」同步）：

| 既有字段名 | 类型 | 默认值 | 谁改 | 不配/变更会怎样（语义不变） | 与现有字段关系 |
|---|---|---|---|---|---|
| `encryption_key` | `string`（支持 `env.<VAR>` 引用） | 无默认（未配置） | 部署期运维在 `config.json` 或 `BIFROST_ENCRYPTION_KEY` 配置 | 未配置且 `allow_plaintext_storage=false` 时服务拒绝启动（现状）；配置后重启会自动加密存量明文行（现状，文案纠正） | 与 `BIFROST_ENCRYPTION_KEY` 引用方式不变；本次只改描述（去内部阶段代号、说明重启自动迁移与 `admin re-encrypt --dry-run/--confirm` 受控迁移、`--confirm` 仍为离线迁移确认闸门） |
| `encryption_salt` | `string`（base64） | 无默认（未配置则用历史 `DefaultSalt`） | 部署期运维在 `config.json` 或 `BIFROST_ENCRYPTION_SALT` 配置 | 仅影响新写密文的 `salt_version=1` 派生；**设置后不可更换**（更换会使既有 `salt_version=1` 密文不可解，现状行为不变，文案明确警告） | config.json 优先于 env（现状不变）；schema 修正「minimum 16 bytes (256 bits)」→「16 bytes = 128 bits，推荐 32 bytes」；加密盐内容不写入 API/日志 |
| `allow_plaintext_storage` | `boolean` | `false` | 部署期运维在 `config.json` 或 `BIFROST_ALLOW_PLAINTEXT_STORAGE` 配置 | `false` 且无 key 时拒绝启动；显式 `true` 才允许明文存储并打警告（现状不变） | **当前实际优先级为 env 覆盖 config**（测试锁定），本次保持行为不反转，仅修正 schema/handler 注释与测试注释使三者一致；不再声称 config 覆盖 env |

环境变量：**本次不新增环境变量**（仅文档/文案对齐既有变量，无新增变量名/默认值/生命周期）：

| 既有环境变量 | 默认值 | 修改场景 | 不配的后果 | 与现有项的关系 | 生命周期 |
|---|---|---|---|---|---|
| `BIFROST_ENCRYPTION_KEY` | 未设置 | 无 `config.json`/希望用环境注入密钥时 | 无 key 且未 opt-in 明文 → 拒绝启动 | 作为 `encryption_key` 的 env 来源（`env.BIFROST_ENCRYPTION_KEY` 引用机制现状不变） | 进程启动时读取 |
| `BIFROST_ENCRYPTION_SALT` | 未设置 | 需要每部署独立 salt 时 | 使用历史 `DefaultSalt` | 仅当 `config.json` 的 `encryption_salt` 为空时生效（config 优先） | 进程启动时读取；设置后不可更换 |
| `BIFROST_ALLOW_PLAINTEXT_STORAGE` | 未设置（默认 false） | 本地开发显式接受明文存储时 | 遵循 config.json 值；均未配置则拒绝启动 | **env 覆盖 config.json**（现状，保留并写进 schema/文档） | 进程启动时读取 |

- **兼容/回退/产品行为策略不得做成环境变量或配置开关**；加密状态、会话撤销、危险徽标、警告态均由现有数据/运行时状态自动推导。
- **API additive 字段不是配置开关**：`GET /api/config` 新增只读 `storage_encryption` 状态对象（不含密钥/salt 值）；provider key 轮换响应 additive 返回刷新结果/警告；这些属于接口响应，不改变任何配置面。
- 不涉及 `NetworkConfig` 等 `time.Duration` 字段与新增 map 字段；不新增存储迁移；如未来新增字段（如 `mcp.client_configs[].allow_private_network`）须停止并从 schema 唯一事实来源另立评审。

## 兼容性变更与决策

以下采用分析报告 [`docs/team/analysis/goal-5-security.md`](../../analysis/goal-5-security.md) §五的推荐默认值；用户已授权自主决策，不再阻塞提问。

| 项 | 决策（采用推荐默认值） | 兼容性 / 影响 |
|---|---|---|
| 配置面 | 不新增 `config.json` 字段、不新增 `BIFROST_*` 环境变量、feature flag 或兼容开关；只修订既有 `encryption_key`/`encryption_salt`/`allow_plaintext_storage` schema 文案（类型/default/字段名不变） | 旧配置继续有效；`allow_plaintext_storage` 保持 env 覆盖 config（测试锁定）并在 schema/文档写明；无配置面扩大 |
| 存储/迁移 | 默认零新增迁移：复用现有 `sessions.user_id`、`kind`、`config_keys.config_hash`、`encryption_status`、`governance_virtual_keys` 等列与表；不新增审计表、不新增 salt 元数据表 | 无 schema 破坏；旧数据继续兼容；若后续要做 key/salt 轮换或持久化审计，另立 additive 迁移评审 |
| 加密行为（re-encrypt / salt） | ① 保留现有启动自动加密行为（新建/打开 config store 默认执行 `EncryptPlaintextRows`），不改变拒绝条件；② `rotate-key` 保持 reserved/unsupported，本目标不实现 key/salt 轮换；schema/CLI/文档明确自定义 salt 设置后不可更换并修正 128 bits 文案；③ 启动守卫/帮助补 `--dry-run`、重启自动迁移说明与文档链接；④ 修正 `TestInitEncryption_PlaintextPolicyPrecedence` 注释与实现矛盾（明确 env 覆盖 config） | 不破坏依赖「配置 key 重启即迁移」的部署；避免运营者误换 salt 造成不可逆数据不可读；轮换缺口在文档诚实标注；无行为回退 |
| 加密姿态 API | `GET /api/config` additive 返回只读 `storage_encryption` 对象（由 `encrypt.IsEnabled()`、`AllowPlaintextStorage()`、`State().CustomKey != nil`、`CountPlaintextRows` 推导；不返回密钥/salt 值；计数 best-effort，失败不影响 200）；旧客户端忽略即可 | additive 兼容；不使用配置/env 开关；安全设置页只读展示，不放编辑开关；明文计数失败时 UI 显示「未知」而非假装 0 |
| API 兼容性（成员 VK 201） | `POST /api/member/virtual-keys` 201 `virtual_key` **收窄**为 `memberVirtualKeySecretView`（一次性 `value` + `id/name/team_id/scope_team_id/team_name/is_active/expires_at/updated_at`），移除 `provider_configs[].keys`、`mcp_configs`、`config_hash` 等内部/元数据字段；admin API 保持原样 | **唯一需要显式公告的响应收窄**，属目标 5 安全修复（R9）；当前 UI `MemberVirtualKeyCreated` 已按裁剪 shape 消费；列表/轮换/停用契约不变 |
| API 兼容性（其余安全端点） | 安全端点保持既有 shape，仅 additive 响应字段（如轮换 `refresh_status`/`warnings`、加密姿态）与错误文案本地化/可读化；unsafe-team-keys 既有 `note` 字段在 UI 类型补齐并展示（后端已返回） | 不破坏旧消费者；错误仅在 UI 侧做已知消息映射/本地化，不删除既有字段 |
| 成员密码与会话策略 | 成员邀请接受、管理员重置密码令牌接受、成员自助改密统一复用 `framework/auth.GetPasswordPolicyFailures`（12 位 + 大写/小写/数字/特殊字符）并在后端强制校验；UI 复用同一校验文案与行内错误；**只约束新设置密码**，既有 bcrypt hash 继续可登录。密码重置接受事务内撤销该用户既有 member 会话；停用用户（disable 端点与 updateUser status=disabled 路径）撤销 member 会话、重新启用不复用旧会话；停用用户不接受重置令牌（拒绝而非静默激活）；旧 `sessions.user_id IS NULL` 旧成员会话无法按用户撤销，保留自然过期并在文档/发布说明标注 | 无需新增配置/迁移；收紧新凭证安全基线；重置/停用撤销旧会话与拒绝停用账号重置属有意行为变更，在发布说明/文档标注；admin 会话不受影响 |
| unsafe-team-keys 修复交互 | 不新增批量自动修复端点；横幅「打开密钥」直接进入编辑 Sheet（`VirtualKeySheet` 编辑态），详情 Sheet 增加 Edit 入口与团队危险状态警告徽标（非绿色 success）；横幅支持加载态、错误态（不再静默返回 null）、查看全部/分页与按团队筛选（复用 `limit/offset/team_id`）、展示服务端修复说明（本地化）；团队详情共享密钥区增加同源只读风险提示 | 复用现有 API/表单，无新配置/迁移；保持「不冒然批量改写导致误停业务」的设计取舍 |
| Provider 凭证轮换来源与刷新结果 | 轮换仍接受粘贴新值并写入存储（`SecretTypePlainText`，存储层是否加密由部署决定），但 UI 展示 `value.type/ref` 来源、`config_hash` 同步提示（`ConfigSyncAlert`）与明确后果（替换 env/vault 引用、旧值立即失效、不自动回滚）；`OnKeyUpdated` 失败/刷新结果通过 additive `refresh_status`（`refreshed|failed|skipped`）+ `warnings` 返回并提示，不再静默成功；轮换历史只强化结构化进程日志（含 actor/key/provider/时间） | 不扩配置面；避免 env/vault 引用被静默破坏；无审计表/schema 变更；不自动回滚（原值不可恢复符合安全语义） |
| MCP SSRF / panic recovery | ① Panic recovery：直接给现有 MCP/后台 goroutine 外层加 recover + 堆栈日志 + channel/waitgroup 收尾，不新增配置；② SSRF：本轮不新增 MCP `allow_private_network` 字段，保持严格阻断（loopback/私有/CGNAT/元数据全拒绝）；在 MCP 连接错误提示与官网文档说明严格阻断与代理/allowlist 运维路径；若未来确需内网 HTTP/SSE MCP，须按 schema 唯一事实来源新增 additive `mcp.client_configs[].allow_private_network`（boolean，默认 false，不配=保持严格阻断，与 provider/webhook 同名语义对齐，link-local/元数据始终阻断），另立评审后实施 | 本轮不扩大安全面与配置面；SSRF 仅澄清错误/文档，不改拨号策略 |
| 认证基线（2FA/登录限流/多管理员） | 本目标不实现 2FA、登录失败锁定/限流、多管理员 RBAC，也不新增配置项；仅在官网部署/安全文档与 `docs/team/README.md` 建议部署层反代限流/网络隔离，并将「成员/管理员统一认证基线」列为后续独立安全立项；本目标只做密码策略对齐、会话撤销、cookie `Secure` 修复、结构化 actor 日志 | 避免引入新配置/env 与较大 auth 架构变更；不阻塞目标 1–4 |
| 范围取舍 | 纳入：S3、S1/S2、S4/K2、R1、R2、K1、T1、S5（结构化日志）、K5、R5（提示/文档）、V1–V4 相关文案/文档/徽标、R6 回归与 E2E；延后：持久化审计中心、key/salt 轮换工具、MCP 内网放行字段、2FA/登录限流、团队 owner 标准账单只读视图、成员端/团队 owner 告警中心 | 保持目标 5 聚焦「安全可用性 + 可理解性 + 不回退」，不把后续功能需求塞入安全加固 |
| 运行时验证 | 统一 `local` + `prepare_env`；环境生命周期只通过 `.pg/skills/src/runtime/bin/pg-invoke-hook.py`（`stop`/`start`/`health_check`，禁止直接 `bash .pg/hooks/*.sh`）；一次任务复用同一 session：`PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-goal5-sec"`（keyword `goal5-sec` = 9 字符 ASCII ≤12；分析报告建议的 `goal5-security` 为 14 字符超出限制，不采用）；`prepare_env` 有意设置 `allow_plaintext_storage=true`，运行时验证安全页正确显示明文模式警示；加密开启/守卫/salt 行为复用 Go 测试与 CLI `--dry-run` 对临时 SQLite 验证（不改 prepare_env 默认） | 不新增环境变量；不污染其他环境；覆盖 UI 可见警示与后端守卫两条路径 |
| provider harness | 本计划不修改 core/ 下任何 provider 推理请求/响应 wire 行为。改动集中在 `core/schemas`（SecretVar 格式化）、`core/mcp`/`core/providers/utils/stream.go`（仅 panic recover）、`framework/configstore`、`framework/encrypt`、`cmd/admin`、`transports/celer-route-http`、`ui/`、`tests/e2e`、`website/`、`docs/`、`transports/config.schema.json`。**显式豁免** `tests/e2e/api/collections/provider-harness.json` 用例：SecretVar 格式化只影响 Go 调试打印、不改变 JSON 序列化/wire 字节；MCP/后台 goroutine recover 只防止进程崩溃并在异常时关闭 channel/返回既有错误，不改变正常 provider wire 请求/响应；MCP SSRF 仅改错误提示，不改拨号策略或 provider wire；admin/member 安全端点不属于 provider wire harness。若实现中实际改动了 provider 请求/响应/错误 wire 行为（如 stream 错误 chunk 语义或 provider 错误文案），必须在本计划外补充对应 harness 用例并重新评审 | 以 Go 单测 + configstore/encrypt/auth/handler 回归 + UI vitest + E2E smoke + local 运行时验作为护栏；显式豁免理由写入各相关阶段/最终提交说明 |
| 文档同步 | 更新 `docs/team/status.md`、`docs/team/README.md`（移除「成员创建 VK 201 暂不裁剪（R9 留作目标 5）」边界，写入目标 5 收口状态、salt 不可更换、成员 201 收窄、重置/停用会话撤销、明文模式提示、旧 NULL `user_id` 会话自然过期、未实现边界）；更新官网 `website/docs/**` 与 `website/sidebars.js`；不修改分析报告 | 与代码一致；发布说明标注 201 收窄、密码策略收紧、重置/停用撤销会话等行为变更 |

## 范围（包含 / 不包含）

**包含**

- P0：S3（SecretVar 全 `fmt` verb 脱敏 + Go 红绿测试）。
- P1：S1/T3 最小面（`GET /api/config` 只读加密姿态 additive 字段 + 安全设置页「存储加密」卡片/明文警示/命令与文档引导）；S2/V2/T1（加密语义护栏、salt 不可更换说明、128 bits 文案修正、去内部阶段代号、`allow_plaintext_storage` 优先级注释修正、`re-encrypt` 帮助与启动守卫对齐真实自动迁移行为、部署文档必配字段）；R1/R9（成员 VK 201 响应裁剪 + UI 类型/测试/发布说明）；R2/T2/K3/V3（unsafe 团队密钥横幅错误/加载态、查看全部、团队过滤、直达编辑 Sheet、详情危险态警告徽标 + Edit 入口、团队详情共享密钥区风险提示）；S4/K2（成员密码策略统一 + 重置/停用撤销 member 会话 + 停用账号拒绝重置激活 + 重新启用不复活旧会话）；K1（MCP/后台 goroutine panic recover + 堆栈日志 + channel/waitgroup 收尾）；R3/R4/K4（Provider 轮换来源/`config_hash` 提示/后果文案/刷新结果警告与错误本地化）。
- P2：K5（admin/member cookie `Secure` 统一 `ctx.IsTLS()` + Set-Cookie 测试）；S5（安全操作统一结构化 actor 日志，复用既有 handler/store 不新增表/API）；R5（MCP 严格 SSRF 错误提示与运维路径说明/文档，不新增字段）；V1（官网新增静态加密/凭证轮换/成员安全/unsafe 团队密钥页面，修正 `dashboard-auth.mdx` 哈希算法与认证方式事实，部署文档补齐）；V2/V4（清理内部代号/文案/错误本地化映射与下一步动作）；R6（Go/vitest/E2E 回归补齐与 provider-harness 豁免说明）；S6（文档/README 记录登录限流/2FA/多管理员为后续基线，不实现）。
- `local` 环境 hooks 运行时验证（prepare_env、两角色重启/健康检查、安全页明文警示、成员密码/会话/201 裁剪/轮换/unsafe 修复/CLI dry-run 临时 SQLite 验证）；E2E smoke（安全页明文警示、provider 轮换、unsafe 修复路径、受影响 flows）；`docs/team` 与官网文档同步；最终全量回归。

**不包含**

- 新增配置字段/环境变量/feature flag/兼容或回退开关；新增数据库迁移/审计表/salt 元数据表。
- `rotate-key` / key/salt 轮换工具实现；MCP `allow_private_network` 字段；2FA/TOTP、登录失败锁定/限流、多管理员/RBAC 新资源实现。
- 团队 owner 标准账单只读视图；成员端/团队 owner 告警中心；unsafe-team-keys 批量自动修复端点。
- `core/` provider 推理 wire 行为变更与 provider-harness 用例（显式豁免，理由见上；若实际越界则重审）；新增依赖、新测试基础设施；性能压测/大规模容量优化。

## 全局约定

### 分支与提交

- 直接在当前分支 `main` 按阶段提交；**不切新分支、不 merge、不 push**。
- 每阶段默认 **1 个 commit**；commit message 用中文，格式 `<type>: <简短描述>`（`feat` / `fix` / `refactor` / `test` / `docs` / `chore`），可带正文说明原因。
- **禁止** `--force-push`、`--no-verify`、交互式 `-i`、对失败 commit 使用 `--amend`、创建空 commit。
- 只提交本阶段相关文件；禁止提交密钥/敏感信息/临时日志/验证脚本/无关文件；每次提交前执行 `git status`、`git diff`、`git log --oneline -10` 确认范围；不要修改 git config。
- 涉及 `ui/` 的改动，提交前必须先执行 `cd ui && npm run format`（oxfmt），并执行 `cd ui && npm run i18n:check`。

### 验证命令 SSOT

验证命令以 `.pg/project.yaml` 为唯一事实来源，先用 `pg-parse-config.py --resolve-module-*` 查询，再在对应模块根目录执行（计划中已展开为可直接从仓库根目录执行的命令）：

| 场景 | 查询命令 |
|---|---|
| core 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build core`、`--resolve-module-test core unit`、`--resolve-module-lint core` |
| framework 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`、`--resolve-module-test framework unit`、`--resolve-module-lint framework` |
| transports 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`、`--resolve-module-test transports unit`、`--resolve-module-lint transports` |
| plugins 构建 / 单测 / lint | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`、`--resolve-module-test plugins unit`、`--resolve-module-lint plugins` |
| ui 构建 / 单测 / lint / e2e | `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`、`--resolve-module-test ui unit`、`--resolve-module-lint ui`、`--resolve-module-test ui e2e` |

- 对应可执行命令（module/test_key 已补齐）：
  - core：`cd core && go build ./...` / `cd core && go test ./... -short -count=1` / `cd core && go vet ./...`
  - framework：`cd framework && go build ./...` / `cd framework && go test ./... -short -count=1` / `cd framework && go vet ./...`
  - transports：`cd transports && go build ./...` / `cd transports/celer-route-http && go test ./... -short -count=1` / `cd transports && go vet ./...`
  - plugins：`cd plugins && for d in */; do (cd "$d" && go build ./...); done` / `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done` / `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`
  - ui：`cd ui && npm run build` / `cd ui && npx vitest run` / `cd ui && npm run lint` / `cd ui && npm run format && npm run i18n:check`；E2E 用 `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=<feature>`（或 `make run-e2e FLOW=<feature>`）
  - `cmd/admin` 不在 `.pg/project.yaml` modules 中，按既有 Makefile 目标验证：`make build-admin` / `make test-admin`（等价的定向命令：`cd cmd/admin && go build ./...`、`cd cmd/admin && go test ./... -short -count=1`）
  - 官网文档：`cd website && npm run build`（用于验证 MDX/侧栏/链接不报错）
- 针对性回归补充：`cd framework && go test ./configstore -run '<Pattern>' -short -count=1`、`cd framework && go test ./encrypt -run '<Pattern>' -short -count=1`、`cd core && go test ./schemas -run 'Test.*SecretVar' -short -count=1`、`cd core && go test ./mcp/... -short -count=1`、`cd core && go test ./providers/utils -short -count=1`、`cd transports/celer-route-http && go test ./handlers -run '<Pattern>' -short -count=1`、`cd ui && npx vitest run <path>`。
- **framework 测试**：跑完整 framework suite 前先执行 `docker compose -f tests/docker-compose.yml up -d`（**不要**用 `framework/docker-compose.yml`）。本计划新增的 configstore/encrypt 测试优先用内存 SQLite / 单元测试（无需 docker），但完整 suite 仍按上述命令拉起。
- **bug fix 遵循 red before green**：先补/改能复现 bug 的测试并确认按预期原因失败（错误的断言/行为，而非编译错误或无关 panic），再实现修复并确认同一测试通过。各阶段任务中凡标「red before green」均按此执行。
- **provider-harness 规则**：本计划显式豁免 `tests/e2e/api/collections/provider-harness.json` 用例；理由：`core/` 改动仅为 SecretVar 的 `fmt` 调试打印脱敏、MCP/后台 goroutine panic recover（不改变正常 wire 路径）、MCP SSRF 错误提示（不改拨号策略/provider wire），其余改动不在 `core/` 或为 admin/member 管理端点；provider 推理请求/响应 wire 字节未变。若某阶段实际触碰 provider wire 行为，必须补 harness 用例（参考 `.claude/skills/harness-test-writer/SKILL.md`）并在提交说明中写明，不得默默跳过。
- UI 规范（每个 UI 阶段适用）：前端代码只写进 `ui/`；路由目录结构 `ui/app/<route>/{layout.tsx,page.tsx,views/}`；实体选择器必须走 `ui/components/entitySelectors/`（禁止手写 picker，编辑已有行时传 `fallbackOption/fallbackOptions`）；状态优先级 query params（nuqs）→ 本地 state → Redux；API 用 RTK Query + 细粒度 tags；表单用 `react-hook-form` + `zod v4`，schema 放 `ui/lib/types/schemas.ts`，错误用行内提示；不随意加依赖，必须加时精确版本（无 `^`/`~`）；i18n 同时补 `ui/locales/en/` 与 `ui/locales/zh-CN/`（LLM token 译「词元」，auth token 译「令牌」）；新增/修改交互元素带 `data-testid`，**不重命名或删除已有 `data-testid`**，提交前检查 `tests/e2e/` 引用；提交前跑 `cd ui && npm run format && npm run i18n:check`。

### 环境与 hooks 约定（仅运行时验证阶段使用）

- 用户已选定环境：`local`，需要 `prepare_env`（若 `describe_env` 确认环境已就绪，可在确认后跳过重复 prepare）。
- 生命周期唯一入口：`.pg/skills/src/runtime/bin/pg-invoke-hook.py`（**禁止直接 `bash .pg/hooks/*.sh`**）；环境/角色/实例名通过 `.pg/project.yaml` / `pg-parse-config.py pg-agent` 查询。
- 一次任务复用同一个 session：`export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-goal5-sec"`（keyword `goal5-sec` ≤ 12 字符 ASCII）。
- 角色/实例：`celer-route-api` / `celer-route-api-1`（端口 9080，`start` 若缺 go PATH 时补 `PATH=/usr/local/go/bin:$PATH`）、`ui-dev` / `ui-dev-1`（端口 3008）。
- 所有 hook 调用统一带 `--caller pg-agent --session "$PG_AGENT_SESSION"`；改代码后必须 `stop` + `start`（或 `restart`）→ `health_check` → 再验证，不可跳过重启；禁止直接 `bash .pg/hooks/*.sh`。
- `prepare_env` 有意在 `config.json` 设置 `allow_plaintext_storage=true`（本地开发），运行时验证安全设置页正确显示「明文模式」警示，不要改 prepare_env 默认或新增环境变量；加密开启/守卫/salt 行为通过 Go 测试与 `celer-route-admin admin re-encrypt --dry-run/--confirm` 对临时 SQLite 验证。

---

## 阶段计划

### Phase 1：SecretVar 调试打印脱敏（P0 · S3）

- [x] 1.1 **red before green**：在 `core/schemas/secretvar_test.go` 补/改可复现测试并先确认按预期失败（修改前 `%v/%+v` 输出明文）：
  - 断言 `fmt.Sprintf("%v", v)`、`%+v`、`%#v`、`%s`、`%q`、`fmt.Errorf` 等对 `SecretVar` **值**与 `*SecretVar` **指针**均不包含明文，且包含脱敏占位/保留 `ref`/`SecretType` 语义；
  - 覆盖短值（≤8，如 `abcdefgh`）、长值（如 `sk-secret-1234567890`）、env/vault 引用（`SecretTypeEnv`/`SecretTypeVault`）、`Redacted()`/`FullyRedacted()` 结果；
  - 覆盖嵌套结构体（如 `schemas.Key{Value: ...}`、含 `SecretVar` 字段的 provider/MCP 配置结构）在 `%+v`/`%#v` 下不泄露明文；
  - 覆盖 nil `*SecretVar` 打印不 panic；
  - 断言 `GetValue()` 仍返回原始明文，内部调用不受影响。
- [x] 1.2 实现脱敏：在 `core/schemas/secretvar.go` 为 `SecretVar` 实现 `fmt.Formatter`（或调整 `String()`/`GoString()` + `Format()` 组合）使 `fmt` 对值和指针的所有 verb 均走脱敏表示（保留 `SecretType`/`ref` 可见、值使用 `Redacted` 或固定占位），不要改变 `MarshalJSON`/`UnmarshalJSON`/`Scan`/`GetValue()` 的语义与 JSON wire 输出；修正误导性注释（原注释声称 `%v/%+v/%#v` 都脱敏）。
- [x] 1.3 回归检查：检索 `SecretVar` 的 `fmt`/`String()` 使用点（日志、测试断言、错误信息），确认没有依赖 `fmt` 打印明文取值的内部逻辑；如有必要改为显式 `GetValue()`；确保 `secretvar_test.go` 既有测试全部通过。
- [x] 1.4 **provider-harness 显式豁免**：本阶段仅改变 Go 格式化输出、不改变 JSON/HTTP wire 字节；在阶段完成说明/提交说明写明豁免理由（若发现任何 wire 变化则改走 harness 用例）。

**涉及文件**：
- `core/schemas/secretvar.go`
- `core/schemas/secretvar_test.go`

**实现要点**：
- 目标是「调试/日志/测试断言路径不再吐明文」，不是移除明文存储；`GetValue()` 保持内部读取原文。
- `MarshalJSON`（API/SQLite/streaming 依赖）行为必须保持不变；可用 `json.Marshal` 测试锁定。
- 不新增配置/依赖；不改 provider wire 行为。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build core`
- `cd core && go build ./...`
- `cd core && go test ./schemas -run 'Test.*SecretVar|Test.*Redact|Test.*Format' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test core unit`
- `cd core && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint core`
- `cd core && go vet ./...`

**验收标准（DoD）**：
- 红绿测试成立：修复前 `%v/%+v` 泄明文失败，修复后值/指针/嵌套结构在所有 `fmt` verb 下均不含明文且保留引用/类型信息。
- `GetValue()`、JSON 序列化、既有 `secretvar` 测试不回归；core build/test/vet 全绿；无新增配置/依赖；provider-harness 豁免理由已记录。

---

### Phase 2：MCP 与后台 goroutine panic 恢复（P1 · K1）

- [x] 2.1 **red before green（最小可测 helper）**：先补/改恢复测试（如新增可注入 panic 的 helper 单测或为可触发的 goroutine helper 写失败用例），断言 panic 被 recover、记录堆栈日志、等待方/channel 得到收尾（不挂起、不向外 panic）；先确认按预期失败（当前无 recover）。
- [x] 2.2 为 `core/mcp` 五个 goroutine 最外层加 recover + `runtime/debug.Stack()` 日志 + 必要清理，注意 defer 顺序与永不二次 panic：
  - `core/mcp/mcp.go` 启动连接 goroutine（`connectConfiguredClients` 内）：recover 后确保 `wg.Done()` 仍执行，记录 client 配置名（绝不打印凭证）；
  - `core/mcp/connectionchecker.go` 重连 goroutine：recover 记录 client 名/ID，不向外 panic；
  - `core/mcp/toolmanager.go` `triggerBackgroundReconnect` goroutine：recover 后必须向 buffered `result` channel 发送一个错误（或关闭/回传错误）避免调用方阻塞，日志含错误；
  - `core/mcp/agent.go` 并行工具执行 goroutine：recover 后向 `channelToolResults` 发送对应失败工具结果消息，保证 `wg.Done()` 与结果数量匹配，避免 agent 循环等待/死锁；
  - `core/mcp/codemode/starlark/executecode.go` 超时/取消 watcher goroutine：recover 记录日志，不影响 Starlark 执行取消语义。
- [x] 2.3 为后台 goroutine 补 recover：
  - `core/providers/utils/stream.go` 两个转发/排空 goroutine：recover 后确保 `close(done)` / `close(wrapped)` / source drain 正常收尾，日志记录堆栈（不改变正常 chunk 转发顺序与错误语义）；
  - `transports/celer-route-http/server/server.go` `FetchAndStoreLiveForKey` 的 filtered/unfiltered 两个 list-models goroutine：recover 记录 provider/key ID 与堆栈，确保 `wg.Done()` 执行、不阻塞 catalog 刷新等待；检查同函数附近其它未保护 goroutine（`go func` 审计），按同一模式补最小保护（仅处理目标范围内会影响请求/进程安全的）。
- [x] 2.4 补测试与走查：
  - 对新增 recovery helper/关键 goroutine 写最小单测（panic 注入或 helper 直接调用），验证不挂起、不泄露凭证、日志包含堆栈摘要；
  - 检索 `core/mcp` 与 `server.FetchAndStoreLiveForKey` 范围内所有新增 `go func` 确认均在执行体最外层有 recover；
  - **provider-harness 显式豁免**：仅崩溃保护/日志/channel 收尾，正常 provider 推理 wire 行为不变；异常情况下也不引入新 wire 字段（若复用既有错误响应则说明）；写明理由。

**涉及文件**：
- `core/mcp/mcp.go`、`core/mcp/connectionchecker.go`、`core/mcp/toolmanager.go`、`core/mcp/agent.go`、`core/mcp/codemode/starlark/executecode.go`
- `core/mcp/*_test.go`（最小恢复测试/helper 测试）
- `core/providers/utils/stream.go`（及对应测试如可测）
- `transports/celer-route-http/server/server.go`（`FetchAndStoreLiveForKey` goroutine；必要时最小测试）

**实现要点**：
- recover 放 goroutine 最外层，用独立 `defer func(){ if r := recover(); ... }()` 并保证 `wg.Done()`/channel 发送不会因 panic 被跳过；绝不在 recover 中重新 panic 或关闭已关闭 channel。
- 日志只记录标识（provider/key ID/name）与堆栈摘要，不打印 SecretVar/凭证。
- 不改变 MCP 连接/工具执行/SSRF 行为，不新增配置；`stream.go` 正常路径转发顺序与错误传播不变。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build core`
- `cd core && go build ./...`
- `cd core && go test ./mcp/... -short -count=1`
- `cd core && go test ./providers/utils -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test core unit`
- `cd core && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint core`
- `cd core && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`

**验收标准（DoD）**：
- 分析报告列出的 5 个 MCP goroutine 与 `stream.go`、`FetchAndStoreLiveForKey` 两个 goroutine 均在执行体最外层有 recover + 堆栈日志 + 收尾逻辑；channel/waitgroup 不会因 panic 挂起或二次 panic。
- 最小恢复测试红转绿；core/transports build、定向测试、模块测试、vet 全绿；无新增配置；provider-harness 豁免理由已记录。

---

### Phase 3：加密姿态可见性与安全设置页「存储加密」卡片（P1 · S1 + T3 最小面）

- [x] 3.1 **red before green**：在 `transports/celer-route-http/handlers/config_test.go` 新增/扩展 `GET /api/config` 测试（先失败）：
  - 响应包含 additive `storage_encryption` 对象：`enabled`、`plaintext_storage_allowed`、`custom_salt_configured`、明文行总数/分表（有 store 且计数成功时），且**不包含**任何 `encryption_key`/`encryption_salt` 值或密钥 bytes/base64；
  - 覆盖 `encrypt` 启用/未启用 + 明文 opt-in、带/不带自定义 salt、CountPlaintextRows 成功（返回非零表）/失败（不使 `GET /api/config` 失败、省略计数或标明不可用）、ConfigStore=nil 场景；
  - 覆盖 `from_db=true` 与默认路径均带 `storage_encryption`；
  - 使用现有 stub store/type assertion 方式，保持既有 config handler 测试不回归。
- [x] 3.2 `transports/celer-route-http/handlers/config.go`：实现只读姿态提取（建议 helper 如 `buildStorageEncryptionView(ctx)`）：
  - `enabled = encrypt.IsEnabled()`；`plaintext_storage_allowed = encrypt.AllowPlaintextStorage()`；`custom_salt_configured = st := encrypt.State(); st != nil && len(st.CustomKey) > 0`；
  - 仅当 `h.store.ConfigStore != nil` 且支持 `CountPlaintextRows(context.Context) (configstore.PlaintextRowCounts, error)`（接口断言或既有接口方法，nil-safe）时 best-effort 计数：成功则输出 `plaintext_row_count`（总数）与 `plaintext_rows_by_table`（仅非零表）；失败则 warn 日志并省略计数（不返回 500）；
  - 响应字段命名固定为 `storage_encryption` 顶层对象（与 `is_db_connected` 等同级）：`enabled` / `plaintext_storage_allowed` / `custom_salt_configured` optional(nullable) / 可选 `plaintext_row_count`、`plaintext_rows_by_table`；**绝不返回 key/salt 内容**；不修改 `PUT /api/config` 或 `CoreConfig` 的 client_config。
- [x] 3.3 UI 类型与安全页卡片：
  - `ui/lib/types/config.ts` 新增 `StorageEncryptionStatus` 接口与 `BifrostConfig.storage_encryption?: StorageEncryptionStatus`（字段与后端一致，计数可选）；
  - `ui/app/workspace/config/views/securityView.tsx` 在页面顶部/现有卡片前新增只读「存储加密（Storage Encryption）」Card（不改动既有表单保存逻辑与既有 testid）：
    - 状态徽标/文本：已启用（加密）/ 已启用但保留明文 opt-in / 明文模式 / 未知/异常；展示是否配置自定义 salt（不显示值）；
    - 警示 `Alert`：`!enabled && plaintext_storage_allowed`（明文模式警示，提示本地/开发供用、生产应配置 `encryption_key` 并用 `admin re-encrypt` 迁移）、`plaintext_row_count > 0`（列出分表计数并提示运行 `celer-route-admin admin re-encrypt --dry-run` 核对与 `--confirm` 迁移/或配置 key 后重启自动迁移）、`enabled && plaintext_storage_allowed`（建议移除 opt-in）、`!enabled && !plaintext_storage_allowed`（启动守卫异常说明）；
    - 说明这些字段属于部署期 `config.json`/CLI，不能在此页编辑（只读）；给出下一步命令与文档链接（链接目标为 Phase 10 落的官网安全/部署文档路径；若站点链接 helper 已有则复用）；
    - 新增 `data-testid`：`security-encryption-card`、`security-encryption-status`、`security-encryption-warning`、`security-encryption-plaintext-count`、`security-encryption-docs-link`；保留全部既有 testid。
- [x] 3.4 i18n：`ui/locales/en/config.json`、`ui/locales/zh-CN/config.json` 补齐存储加密卡片/状态/警示/命令/文档链接文案，en/zh 键集一致（LLM token 译「词元」，auth token 译「令牌」）。
- [x] 3.5 vitest：新增 `ui/src/__tests__/components/config/securityViewEncryption.test.tsx`（目录不存在则创建），覆盖：
  - 加载显示加密卡片与状态（enabled、custom salt）；
  - `allow_plaintext_storage=true` / `!enabled` 时显示明文模式警示与 `admin re-encrypt --dry-run/--confirm` 命令文案；
  - `plaintext_row_count>0` 显示分表计数/警示；
  - `storage_encryption` 缺失/计数省略时显示未知/降级不崩溃；
  - 既有安全页用例（若存在）不回归。
- [x] 3.6 **provider-harness 豁免说明**：仅 admin API/UI 展示，无 `core/` 或 provider wire 改动。

**涉及文件**：
- `transports/celer-route-http/handlers/config.go`、`transports/celer-route-http/handlers/config_test.go`
- `ui/lib/types/config.ts`
- `ui/app/workspace/config/views/securityView.tsx`
- `ui/locales/en/config.json`、`ui/locales/zh-CN/config.json`
- `ui/src/__tests__/components/config/securityViewEncryption.test.tsx`（新增）

**实现要点**：
- 不新增 `config.json` 字段/环境变量；`storage_encryption` 是 `GET /api/config` 的 additive 只读派生字段，绝不返回密钥/salt 内容；`CountPlaintextRows` 仅 admin 可访问且 best-effort，避免阻塞/500。
- 安全页卡片只读、不参与保存 dirty 检查，不改变既有 `PUT /api/config` 提交内容；状态优先级：本地 state（表单既有）→ RTK Query cache，无新 Redux slice。
- `prepare_env` 的 `allow_plaintext_storage=true` 会在本地运行时显示明文模式警示（Phase 10 验证）。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Config' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run src/__tests__/components/config/securityViewEncryption.test.tsx`
- `cd ui && npx vitest run`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- `GET /api/config` 在默认与 `from_db` 路径 additive 返回只读 `storage_encryption`（enabled/plaintext_storage_allowed/custom_salt_configured + 可选明文行计数），不含任何密钥/salt 值，计数失败降级不 500，有红绿测试。
- 安全设置页显示「存储加密」卡片、明文模式/明文行警示与下一步命令/文档链接；vitest 覆盖各状态，build/lint/vitest/format/i18n 全绿；既有 testid 未破坏。

---

### Phase 4：加密语义护栏、`re-encrypt` 文案对齐与部署文档（P1 · S2 + T1 + V2）

- [x] 4.1 **red before green**：先补/改失败测试：
  - `framework/configstore/encryption_test.go`：新增 salt 变更回归测试——用自定义 salt A（及固定 key）加密一行（版本字节应为 `salt_versionCustom`），随后以同一 key + 自定义 salt B 重新 `InitWithSalt`，断言解密旧行失败（不可读）且不静默返回乱码/空串；同时断言未带版本头的 legacy 行在配置自定义 salt 后仍可用 `DefaultSalt` 解密（既有行为回归）；更新 `TestEncryptionNotConfiguredError_Message` 断言（新引导文案含自动迁移/`--dry-run`/`--confirm`，不再含内部阶段代号，拒绝条件不变）。
  - `transports/celer-route-http/lib/config_test.go`：修正 `TestInitEncryption_PlaintextPolicyPrecedence` 的注释与断言矛盾（保留实际行为：env 覆盖 config.json，断言与注释一致）；补 `resolveEncryptionSalt` 长度不足错误文案测试断言「16 bytes (128 bits)」且不再出现「256 bits」；检查 `initEncryption` 注释与真实优先级一致。
  - `cmd/admin/admin_reencrypt_test.go`：更新 help/错误文案测试断言——帮助说明「配置 encryption_key 后重启会自动加密存量明文；`--dry-run` 用于核对计数、`--confirm` 用于离线/受控迁移」，移除不可执行的「Export a plaintext backup」旧步骤，保留 dry-run/confirm/unsupported rotate-key 断言。
- [x] 4.2 加密代码/错误文案与注释修正（不改行为/API）：
  - `framework/encrypt/encrypt.go`：清理 `Phase 6 / D9`、`Phase 7 / G7` 等内部阶段代号（注释/警告/错误），明确 `salt_version=1` 绑定当前自定义 salt、更换 salt 会使既有 `salt_version=1` 行不可解、`rotate-key` 暂不支持；不修改加密算法/格式/默认行为；
  - `framework/configstore/errors.go`：`EncryptionNotConfiguredError.Error()` 改为面向运营者的可执行引导：保持拒绝条件不变，说明配置 key（config.json 或 `BIFROST_ENCRYPTION_KEY`）或显式 `allow_plaintext_storage`；配置 key 后**重启服务会自动迁移明文行**，可用 `celer-route-admin admin re-encrypt --dry-run` 先核对计数、`--confirm` 用于离线/受控窗口迁移；保留分表计数与确定性排序；
  - `transports/celer-route-http/lib/config.go`：修正 salt 长度错误文案为 `minimum is 16 bytes (128 bits) ... recommended 32 bytes`（去掉 256 bits 错误）；修正 `initEncryption` 的优先级注释（明确 `allow_plaintext_storage` 当前 env 覆盖 config；`encryption_salt` config 优先于 env）；清理 D9/G7/Phase 代号；
  - `cmd/admin/main.go`（及 `cmd/admin/admin_reencrypt.go` 提示文案如需）：重写 `reencryptUsage` 升级流程与帮助，与真实行为一致（去掉明文备份不可能步骤；说明重启自动加密、dry-run 计数核对、`--confirm` 闸门用途、`rotate-key` reserved unsupported、salt 不可更换）；`ErrReencryptModeUnsupported` 返回信息清晰面向用户。
- [x] 4.3 **schema 唯一事实来源（schema → handlers/CLI → docs）**：修订 `transports/config.schema.json` 中既有三字段描述（字段名/类型/default/enum 不变）：
  - `encryption_key`：去内部阶段代号；保留 `env.<VAR>`/`BIFROST_ENCRYPTION_KEY` 说明；说明未配置且 `allow_plaintext_storage=false` 拒绝启动；配置后重启会自动加密存量明文行，`admin re-encrypt --dry-run/--confirm` 用于受控/离线迁移；保留 `once set cannot be changed unless clean up database` 警告；
  - `encryption_salt`：去 `Phase 7 / G7 (C-1)`；base64、最小 16 bytes = 128 bits、推荐 32 bytes（`head -c 32 /dev/urandom | base64`）；明确**设置后不可更换**（更换会使既有 `salt_version=1` 密文不可解）；说明 config.json 优先于 `BIFROST_ENCRYPTION_SALT`；
  - `allow_plaintext_storage`：去 `Phase 6 / D9`；明确当前优先级 **`BIFROST_ALLOW_PLAINTEXT_STORAGE` env 覆盖 config.json**、默认 false；未配置 key 且 false 拒绝启动、true 明文存储并警告；生产应配置 key 并迁移；
  - 校验 JSON 语法有效；不新增/删除/改类型字段。
- [x] 4.4 部署文档补齐必配项（`website/docs/deployment/binary.mdx`、`sqlite.mdx`、`postgres.mdx`）：加入「存储加密（必读）」小节，给出最小 config.json 示例含 `encryption_key`（或 `BIFROST_ENCRYPTION_KEY`）、可选 `encryption_salt` 生成命令与不可更换警告、`allow_plaintext_storage` 仅本地开发/优先级说明；说明启动守卫失败时按提示配置 key、重启自动迁移与 `admin re-encrypt --dry-run/--confirm` 受控迁移流程、备份建议；同步示例配置（若有）避免新用户按文档启动直接失败。
- [x] 4.5 **provider-harness 豁免说明**：仅 framework/CLI/schema/docs 文案与测试，无 provider wire 改动。

**涉及文件**：
- `framework/encrypt/encrypt.go`
- `framework/configstore/errors.go`、`framework/configstore/encryption_test.go`、`framework/configstore/encryption.go`（仅注释/错误文案如需）
- `transports/celer-route-http/lib/config.go`、`transports/celer-route-http/lib/config_test.go`
- `cmd/admin/main.go`、`cmd/admin/admin_reencrypt.go`、`cmd/admin/admin_reencrypt_test.go`
- `transports/config.schema.json`
- `website/docs/deployment/binary.mdx`、`sqlite.mdx`、`postgres.mdx`（以及 `examples/configs/*` 中相关示例如需，避免必配字段缺失误导）

**实现要点**：
- **行为不变**：保留启动时自动 `EncryptPlaintextRows`（避免破坏既有升级路径）；不反转 `allow_plaintext_storage` 的 env 覆盖 config 行为；不改变启动守卫拒绝条件；`rotate-key` 保持 unsupported；不新增配置字段/环境变量/迁移。
- schema 文案先改 schema，再使 handlers/CLI/测试断言与之一致，最后更新部署文档；错误/文案不暴露内部阶段代号。
- 明确告知「重启会自动批量加密」与「CLI dry-run/confirm 用于离线/受控迁移」，消除 T1 矛盾；自定义 salt 不可更换写入 schema/CLI/部署文档。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Encrypt|Test.*Reencrypt|Test.*Plaintext|Test.*Decrypt|Test.*Salt' -short -count=1`
- `cd framework && go test ./encrypt -run 'Test.*' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint framework`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./lib -run 'Test.*Encryption|Test.*Salt|Test.*Plaintext' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`
- `make build-admin`
- `make test-admin`
- `python3 -m json.tool transports/config.schema.json > /dev/null`

**验收标准（DoD）**：
- salt 变更后旧 `salt_version=1` 密文不可解有红绿回归测试；legacy 密文仍可解；启动守卫拒绝条件与自动迁移行为不变。
- schema 三字段仅描述修订（无内部阶段代号、128 bits 修正、salt 不可更换、env 覆盖 config 明确），`config_test`/`admin_reencrypt_test` 断言与新文案一致；部署文档含必配加密字段与迁移/防御流程。
- framework/transports/cmd-admin build/test/vet/lint 全绿；无新增配置/迁移；provider-harness 豁免说明已记录。

---

### Phase 5：成员密码策略对齐与重置/停用的会话撤销（P1 · S4 + K2）

- [x] 5.1 **red before green**：先补/改失败测试并确认按预期失败：
  - `transports/celer-route-http/handlers/invitations_test.go`：邀请接受/重置密码令牌接受提交弱密码（如 `"a"`、8 位字母+数字）返回 400 且不创建/不更新用户；符合 `GetPasswordPolicyFailures`（12 位 + 大写 + 小写 + 数字 + 特殊字符）的密码接受成功；
  - `transports/celer-route-http/handlers/memberaccount_test.go`：成员自助改密弱密码（含原 8 位混编）返回 400、强密码成功且撤销该用户 member 会话（既有测试保持）；
  - 重置接受事务：已有 active 用户通过重置令牌接受新密码时，既有 member 会话在事务内被删除（旧 cookie 后续请求 401），admin 会话与其他用户的 member 会话不受影响；重置令牌对 `status=disabled` 用户返回 409 且用户保持 disabled、密码/成员关系/邀请状态不被静默改写；
  - `transports/celer-route-http/handlers/usermanagement_test.go`（无则作为新测试文件补入）：`disableUser` 删除该用户 member 会话（旧 cookie 失效）；重新启用用户后旧 cookie 仍失效（不复活）；`updateUser` 将状态改为 `disabled` 同样撤销 member 会话；`resetPasswordToken` 对 disabled 用户返回 409 不创建邀请；
  - `framework/configstore` 测试：`AcceptInvitationTx` 撤销仅目标用户的 `kind=member` 会话、保留 admin 会话与其他用户会话；disabled 用户返回新 sentinel error 且事务无副作用（邀请未被消耗/标记 accepted）；停用用户事务同时删除会话。
- [x] 5.2 后端密码策略：
  - `transports/celer-route-http/handlers/invitations.go` `acceptInvitation`：在 hash 前调用 `auth.GetPasswordPolicyFailures(payload.Password)`，非空返回 400（错误消息列出可读策略失败项或统一可本地化消息，含下一步提示）；保留空密码校验与 token 事务校验；
  - `transports/celer-route-http/handlers/memberaccount.go` `changePassword`：移除 `memberPasswordMinLength=8` 的单独最小长度限制，改用 `auth.GetPasswordPolicyFailures(payload.NewPassword)` 返回 400；保留当前密码校验、会话撤销顺序（先删 session 再存 hash，失败安全语义保持）；
  - 复用 `framework/auth.GetPasswordPolicyFailures`（不另建第二套校验）。
- [x] 5.3 后端会话/账号生命周期：
  - `framework/configstore/rdb.go` `AcceptInvitationTx`：解析已有用户时若 `user.Status == tables.UserStatusDisabled`，返回新 sentinel error（如 `ErrUserDisabled`，在 `framework/configstore/errors.go` 定义并映射/处理），不修改用户/成员/邀请；对新建/pending/active 用户按现状设置 hash、active、成员关系、burn token 后，在同一事务内删除该用户既有 `kind=member` 会话（复用/抽取 `deleteMemberSessionsByUserIDTx` 逻辑，与 `DeleteMemberSessionsByUserID` 一致；不删 admin 行、不触碰 user_id NULL 旧行）；
  - `framework/configstore` 增加/扩展原子停用方法（如 `DisableUserAndRevokeSessions(ctx, userID, now)`，更新 status=disabled 与删除该用户 member 会话在同一事务；若扩展 `ConfigStore` 接口需同步所有实现/测试 fake）；`transports/celer-route-http/handlers/usermanagement.go`：
    - `disableUser` 使用原子方法（disabled 状态与撤销会话一起成功/失败）；
    - `updateUser` 当 `payload.Status` 设置为 `disabled` 时同样撤销 member 会话（与 disable 语义一致）；状态设为 active（重新启用）不改/不恢复旧会话；
    - `resetPasswordToken` 对 `user.Status == tables.UserStatusDisabled` 返回 409 并说明需先重新启用用户，不创建邀请；
  - handlers 映射 `configstore.ErrUserDisabled`（在 acceptInvitation 等路径）为 409 可读消息；不新增迁移。
- [x] 5.4 UI 密码策略与行内错误：
  - `ui/lib/utils/validation.ts` 复用 `getPasswordPolicyFailures`（已存在 12 位+四类字符），为 zod 提供统一校验 helper/文案键（不重复实现规则）；
  - `ui/lib/types/schemas.ts`：`inviteAcceptFormSchema.password` 与 `memberPasswordFormSchema.new_password` 升级为 12 位 + 大写 + 小写 + 数字 + 特殊字符（复用共享校验规则与本地化错误消息）；保留 confirm 匹配校验、行内错误路径；注释更新（不再写「backend only rejects empty」）；
  - `ui/app/invite/$token/views/invitationAcceptView.tsx`、`ui/app/member/settings/views/memberSettingsView.tsx`：更新密码提示文案/行内错误展示（覆盖重置密码同一 `/invite/$token` 页面）；保留既有 testid，新增密码策略错误 testid（如 `invite-password-error`、`member-settings-password-error`）；
  - `ui/locales/en/governance-ui.json`、`zh-CN/governance-ui.json`：更新 inviteAccept/memberSettings 密码策略提示与错误文案（en/zh 键集一致；token 语境注意「令牌/词元」）。
- [x] 5.5 vitest：更新 `ui/src/__tests__/components/invitationAcceptView.test.tsx`、`ui/src/__tests__/components/memberPortal/memberSettingsView.test.tsx`（及受影响测试）：弱密码（8 位混编、缺大写/特殊等）显示行内错误且不提交；强密码提交成功；重置/邀请页面提示 12 位策略与后端一致；既有测试更新不删有效覆盖。
- [x] 5.6 **provider-harness 豁免说明**：仅 admin/member 端点、framework auth/configstore、UI，无 provider wire 改动（若发现需要 wire 变更则重审）。

**涉及文件**：
- `transports/celer-route-http/handlers/invitations.go`、`invitations_test.go`
- `transports/celer-route-http/handlers/memberaccount.go`、`memberaccount_test.go`
- `transports/celer-route-http/handlers/usermanagement.go`、`usermanagement_test.go`（新增/扩展）
- `framework/configstore/rdb.go`、`framework/configstore/errors.go`（新增 sentinel/映射）、`framework/configstore` 接口与实现/测试 fake 同步、相关测试文件
- `framework/configstore/encryption_test.go` 或新建 `framework/configstore` 会话撤销回归测试（如 `sessions_test.go` / 既有测试文件）
- `ui/lib/utils/validation.ts`、`ui/lib/types/schemas.ts`
- `ui/app/invite/$token/views/invitationAcceptView.tsx`、`ui/app/member/settings/views/memberSettingsView.tsx`
- `ui/locales/en/governance-ui.json`、`zh-CN/governance-ui.json`
- `ui/src/__tests__/components/invitationAcceptView.test.tsx`、`ui/src/__tests__/components/memberPortal/memberSettingsView.test.tsx`

**实现要点**：
- 复用 `framework/auth.GetPasswordPolicyFailures`（管理员/成员/CLI 同一基线），后端在 hash 前校验；既有 bcrypt hash 继续可登录，不强制旧密码立即改。
- 会话撤销一律 `kind=member AND user_id=?`，不删 admin 会话、不删其他用户；`sessions.user_id IS NULL` 旧成员会话保留自然过期（不迁移/不回填）。
- `AcceptInvitationTx` 事务化：disabled 拒绝不 burn token、不改用户/成员；active/pending 重置接受同事务撤销旧 member 会话；停用用户原子更新状态 + 撤销会话；重新启用仅翻转状态不复活旧会话（因旧行已删除）。
- UI 只改校验规则/文案/行内错误；不新增依赖；保留既有 testid。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `cd framework && go test ./configstore -run 'Test.*Invitation|Test.*User|Test.*Session' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint framework`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Invitation|Test.*Member|Test.*User|Test.*Password|Test.*Session' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run src/__tests__/components/invitationAcceptView.test.tsx`
- `cd ui && npx vitest run src/__tests__/components/memberPortal/memberSettingsView.test.tsx`
- `cd ui && npx vitest run`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 成员邀请接受、重置密码令牌接受、自助改密后端均强制管理员同级密码策略，弱密码 400；UI 同一规则行内提示，既有测试更新且 vitest 全绿。
- 重置密码接受同事务撤销该用户 member 会话（旧 cookie 401），admin/其他用户会话不受影响；停用用户撤销 member 会话且重新启用不复活；停用用户重置令牌返回 409 且保持 disabled。
- framework/transports/ui build/test/lint/format/i18n 全绿；无新增配置/迁移；provider-harness 豁免说明已记录。

---

### Phase 6：成员创建 VK 201 响应裁剪（P1 · R1 / R9）

- [x] 6.1 **red before green**：在 `transports/celer-route-http/handlers/membervirtualkeys_test.go` 先补/改失败测试：
  - `POST /api/member/virtual-keys` 201 响应 `virtual_key` 仅含裁剪字段（`id`、`name`、`value`、`team_id`、`scope_team_id`、`team_name`、`is_active`、`expires_at`、`updated_at`），**不包含** `provider_configs`、`keys`、`mcp_configs`、`config_hash`、`budgets` 等元数据/内部字段，递归断言不存在 provider key 的 id/name/模型等；
  - 仍包含一次性明文 `value` 且与创建后可认证使用/数据库中的值一致；
  - 列表/轮换/停用既有裁剪契约不回归、仍返回一次值（轮换）或 public view（停用）。
- [x] 6.2 `transports/celer-route-http/handlers/membervirtualkeys.go` `createVirtualKey`：把 201 的 `"virtual_key"` 从 `loaded` 改为 `memberVirtualKeySecretView(vk, teamName)`（teamName 复用与列表/轮换一致的 `memberVKTeamName`/已加载团队解析逻辑）；保留顶层 `{ "virtual_key": ..., "message": "Virtual key created successfully" }` 与 201 状态；更新注释说明成员端边界与一次性明文；确认不误删 governance reload/持久化逻辑。
- [x] 6.3 UI 类型与消费方对齐：
  - `ui/lib/store/apis/sessionApi.ts` `MemberVirtualKeyCreated` 对齐裁剪字段（补齐/可选说明 `team_name?`、`is_active?`、`updated_at?`，保留 `value/id/name/team_id/scope_team_id/expires_at`），更新注释去除「包含 provider 元数据」旧描述（若存在）；
  - 检查 `ui/app/member/keys/views/createMemberKeySheet.tsx`、`rotateMemberKeySheet.tsx`、`myKeysView.tsx` 等消费方只用裁剪字段，无对 `provider_configs`/`keys` 的隐式依赖；必要时收窄类型；
  - `ui/src/__tests__/components/memberPortal/createMemberKeySheet.test.tsx`（及 `myKeysView.test.tsx`）补/调测试：创建响应为裁剪 shape 时正常展示一次性 `value` 且不依赖移除字段。
- [x] 6.4 文档/发布说明准备：本阶段完成说明记录「201 响应收窄为安全修复（R9），admin API 保持可查 provider 元数据；发布说明标注」；Phase 10 同步 `docs/team/status.md` / `README.md` 移除 R9 未实现边界并在安全专题文档说明成员响应边界。
- [x] 6.5 **provider-harness 豁免说明**：仅 member/admin HTTP API 与 UI 类型/测试，不涉及 `core/` provider wire。

**涉及文件**：
- `transports/celer-route-http/handlers/membervirtualkeys.go`
- `transports/celer-route-http/handlers/membervirtualkeys_test.go`
- `ui/lib/store/apis/sessionApi.ts`
- `ui/app/member/keys/views/createMemberKeySheet.tsx`、`rotateMemberKeySheet.tsx`、`myKeysView.tsx`（仅按需收窄/检查）
- `ui/src/__tests__/components/memberPortal/createMemberKeySheet.test.tsx`、`myKeysView.test.tsx`（及受影响测试）

**实现要点**：
- 复用现有 `memberVirtualKeySecretView` / `memberVirtualKeyPublicView`，不新增字段/端点/配置；201 仍一次性返回 `value`，不改变轮换/停用/列表既有行为。
- 裁剪是本目标唯一显式公告的响应收窄；`admin` API 不改。
- 不删除既有 testid；UI 不新增依赖。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*MemberVirtualKey' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run src/__tests__/components/memberPortal/createMemberKeySheet.test.tsx`
- `cd ui && npx vitest run src/__tests__/components/memberPortal/myKeysView.test.tsx`
- `cd ui && npx vitest run`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 成员创建 VK 201 响应仅含裁剪后的基础字段 + 一次性 `value`，无任何 provider key/元数据/内部字段；红绿回归测试成立。
- 成员 UI 按裁剪 shape 正常工作，rotation/disable/list 契约不回归；transports/ui build/test/lint/format/i18n 全绿；发布说明/文档记录收窄。

---

### Phase 7：存量 `allow_all_keys` 团队密钥修复闭环（P1 · R2 + T2/K3/V3）

- [x] 7.1 **red before green（vitest）**：先补/改失败测试：
  - `ui/src/__tests__/components/governance/unsafeTeamKeysBanner.test.tsx`（新增）：正常加载渲染风险行与总数；`isLoading` 显示加载占位而非消失；`isError` 显示错误态/重试按钮（仍可见，不返回 null）；`total > rows` 可查看全部/展开并请求 `limit/offset/team_id`；按团队筛选使用 `TeamSelector`（或既有实体选择器）并带 `team_id` 查询参数；行内「打开密钥」链接包含直达编辑参数（`edit=1`/`edit_vk` 约定）；展示本地化修复指引（不直接裸露英文 `note`）；先确认失败。
  - `ui/src/__tests__/components/governance/virtualKeyDetailsSheetUnsafe.test.tsx`（新增或扩展已有）：团队归属 VK 且 `provider_configs[].allow_all_keys=true` 时显示警告/危险态徽标（非 `success` 绿色）及本地化风险文案；有更新权限时显示 Edit 入口并触发回调；非团队/非危险 `allow_all_keys` 保持既有语义；先确认失败。
  - `ui/src/__tests__/components/governance/teamDetailView.test.tsx`：扩展团队详情共享密钥区在存在 unsafe 密钥时显示只读风险提示/数量/修复链接（含错误态不伪装正常）；先确认失败。
  - `ui/src/__tests__/components/governance/apiKeysCreatePrefill.test.tsx` 或新增页面测试：api-keys 页解析 `edit`/`edit_vk`（或所采用约定参数）并传给 VirtualKeysTable / 关闭时清除，不破坏既有 create prefill 与 `selected_vk`。
- [x] 7.2 后端（仅必要小改 + 测试确认，不新增端点/批量写）：
  - 检查 `GET /api/governance/virtual-keys/unsafe-team-keys` 已支持 `team_id/offset/limit/note`；在 `transports/celer-route-http/handlers/governanceunsafekeys_test.go` 确认/补充测试断言：team_id 过滤、分页 total_count/limit/offset、`note` 字段、响应不含 provider key 值/元数据、非 admin 拒绝；
  - 如后端存在与 UI 约定不一致的小问题（例如 `note` 或分页边界）在本阶段修正并测试，不新增字段/批量修复端点。
- [x] 7.3 UI 横幅与查询：
  - `ui/lib/types/governance.ts`：`UnsafeTeamVirtualKeysResponse` 补 additive `note?: string`；
  - `ui/lib/store/apis/governanceApi.ts`：`getUnsafeTeamVirtualKeys` 参数/响应类型保持 `limit/offset/team_id` 并暴露 `isError/error/refetch` 使用路径；tags 维持细粒度（修复 VK 更新后 invalidate `VirtualKeys` 会刷新）；
  - `ui/app/workspace/virtual-keys/views/unsafeTeamKeysBanner.tsx`：
    - 区分 loading/error/empty：加载态显示占位（保留容器 testid）；错误态显示可重试错误 Card/Alert（不返回 null）；空态仍不展示或显示简洁安全状态（与现有页面期望兼容）；
    - 展示前 `limit` 行并支持「查看全部/收起」或分页（调用既有 `limit/offset/team_id` 参数，不依赖仅前 5 条）；支持按团队筛选（使用 `ui/components/entitySelectors/` 中的 `TeamSelector`，编辑/预选时传 `fallbackOption`；筛选状态可用 nuqs/local state，保持 query params 优先）；
    - 修复指引优先展示 i18n 本地化文案（可结合/说明服务端 `note`，不把英文原文作为唯一提示）；行内「打开密钥」链接指向 api-keys 页直达编辑参数（如 `search={{ selected_vk: vk.virtual_key_id, edit: "1" }}`，具体参数名与 7.4 统一）而非只读详情；保留既有 `data-testid`，新增必要 testid（如 banner error、view-all、team-filter、remediation）。
- [x] 7.4 直达编辑与详情入口：
  - `ui/app/workspace/config/api-keys/page.tsx`：nuqs 查询参数增加直达编辑约定（如 `edit: parseAsString.withDefault("")` 或 `edit_vk`），传给 `VirtualKeysTable` 并在编辑 Sheet 关闭/消费后清除（保留现有 `create` prefill、`selected_vk` 行为与既有测试）；
  - `ui/app/workspace/virtual-keys/views/virtualKeysTable.tsx`：接收 `editVkId`（或等价 prop），按 id 加载目标 VK（复用 `useGetVirtualKeyQuery`/现有列表查找回退）并以 `VirtualKeySheet` 编辑态打开；关闭时通知清除参数；`VirtualKeyDetailSheet` 收到 `onEdit` 回调（有更新权限时显示 Edit 按钮，点击关闭详情并进入编辑 Sheet）；不破坏现有 `selected_vk` 详情打开、分页、testid；
  - `ui/app/workspace/virtual-keys/views/virtualKeyDetailsSheet.tsx`：计算团队归属且存在任一 `allow_all_keys` 的 provider config（`virtualKey.team_id`/`virtualKey.team` 或 `scope_team_id` 团队归属），渲染警告/危险态徽标（如 `variant="destructive"` 或 amber 样式，附本地化「不安全：全部密钥」/风险说明）替代绿色 `Badge variant="success"`；新增 `data-testid="vk-detail-allow-all-keys-unsafe"` 与 Edit 入口 `data-testid="vk-detail-edit"`；非团队/安全场景保持既有展示。
- [x] 7.5 团队详情共享密钥区风险提示：
  - `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx` `TeamSharedKeysSection`：复用 `useGetUnsafeTeamVirtualKeysQuery({ team_id: teamId, limit: 100 })`（或等价只读查询，nil/error 安全），在共享密钥区域顶部渲染只读风险提示（计数、受影响 provider 摘要/提示、修复跳转 api-keys 对应键编辑）；处理 loading/error 不伪装正常；新增 `data-testid="team-shared-keys-unsafe-notice"`；保持既有 `team-shared-keys` 及子元素 testid 不变。
- [x] 7.6 i18n：`ui/locales/en/governance-ui.json`、`zh-CN/governance-ui.json` 补齐横幅 loading/error/view-all/team-filter/remediation、危险徽标/Edit 文案、团队共享密钥风险提示、api-keys 直达编辑参数相关文案；en/zh 键集一致（token 译法规范）。
- [x] 7.7 **provider-harness 豁免说明**：仅 admin API 小改/UI，无 `core/` provider wire 改动。

**涉及文件**：
- `transports/celer-route-http/handlers/governance.go`（仅必要时小改）、`governanceunsafekeys_test.go`
- `ui/lib/types/governance.ts`、`ui/lib/store/apis/governanceApi.ts`
- `ui/app/workspace/virtual-keys/views/unsafeTeamKeysBanner.tsx`
- `ui/app/workspace/config/api-keys/page.tsx`、`ui/app/workspace/virtual-keys/views/virtualKeysTable.tsx`、`virtualKeyDetailsSheet.tsx`、`virtualKeySheet.tsx`（仅复用/必要 prop 调整）
- `ui/app/workspace/governance/teams/$teamId/views/teamDetailView.tsx`
- `ui/locales/en/governance-ui.json`、`zh-CN/governance-ui.json`
- `ui/src/__tests__/components/governance/unsafeTeamKeysBanner.test.tsx`（新增）、`virtualKeyDetailsSheetUnsafe.test.tsx`（新增/扩展）、`teamDetailView.test.tsx`、`apiKeysCreatePrefill.test.tsx`（或新增页面测试）、其它受影响 governance 测试

**实现要点**：
- 复用既有 unsafe 端点（`limit/offset/team_id/note`）与 `VirtualKeySheet` 编辑态、既有 VK 更新端点；**不新增批量修复端点**、不自动改写存量配置。
- 横幅失败/加载不静默消失；详情危险状态语义与横幅一致（警告而非绿色 success）；团队详情提供同源只读提示。
- 状态优先级：筛选/分页 query params（nuqs）→ 本地 state → RTK cache；实体筛选走 `ui/components/entitySelectors/TeamSelector`，禁止手写 picker；不新增依赖；保留既有 testid。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Unsafe|Test.*Team' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run src/__tests__/components/governance/unsafeTeamKeysBanner.test.tsx`
- `cd ui && npx vitest run src/__tests__/components/governance/virtualKeyDetailsSheetUnsafe.test.tsx`
- `cd ui && npx vitest run src/__tests__/components/governance/teamDetailView.test.tsx`
- `cd ui && npx vitest run src/__tests__/components/governance/apiKeysCreatePrefill.test.tsx`
- `cd ui && npx vitest run`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- 横幅可加载/可报错重试/可查看全部与按团队筛选，修复指引本地化；「打开密钥」直达编辑 Sheet，可完成显式选择 provider key 后保存；详情团队危险状态显示警告徽标而非绿色 success，并可进入编辑；团队详情共享密钥区显示同源只读风险提示。
- 不新增批量修复端点/配置/迁移；既有 testid 未破坏；transports/ui build/test/lint/format/i18n 全绿；provider-harness 豁免说明已记录。

---

### Phase 8：Provider 凭证轮换体验加固与刷新结果（P2 · R3 + R4/K4 + V4 轮换文案）

- [x] 8.1 **red before green**：先补/改失败测试：
  - `transports/celer-route-http/handlers/provider_keys_test.go`：扩展 rotate handler 测试（用现有 `rotateTestStore`/modelsManager stub）——`OnKeyUpdated` 成功时响应 200 且 `refresh_status="refreshed"`（无失败 warning）；`OnKeyUpdated` 返回错误时响应仍 200（值已落库）但 additive `refresh_status="failed"` 且 `warnings` 包含可读刷新失败信息（不静默成功）；`keyless/skip` 语义确定（如 `refresh_status="skipped"`）；保留 `key` 脱敏与不返回明文、旧值不改、非不同值/空值/占位符拒绝等既有断言（更新消息断言如需）；先确认失败。
  - `ui/src/__tests__/components/providers/keysTabRotate.test.tsx`（新增，目录不存在则创建）：KeysTab 行展示凭证来源（plain/env/vault + ref，绝不展示明文）；轮换 Dialog 展示来源、后果警告（替换 env/vault 引用、旧凭证立即失效、不可自动回滚）与 `ConfigSyncAlert`（当目标 key 有 `config_hash`）；提交后按 `refresh_status` 展示成功/警告 toast（失败时不用纯成功文案），API 错误映射为中文本地化文案；先确认失败。
- [x] 8.2 后端 rotate 结果与文案（`transports/celer-route-http/handlers/provider_keys.go`）：
  - 保留现有校验/原地更新 KeyID/Name/回滚语义；将 `OnKeyUpdated` 结果记录为变量（不再只 Warn 丢弃），响应 additive 返回：
    - `refresh_status`: `"refreshed" | "failed" | "skipped"`（按 modelsManager 调用结果；错误时 `failed`）；
    - `warnings?: []string`（刷新失败原因的可读提示；不包含新/旧凭证明文）；
    - 保留 `message` 与 `key`（脱敏）既有字段；HTTP 状态仍 200（凭证已写入）但前端据此提示异常；
  - 结构化/可读日志保留 actor/key/provider/时间（为 Phase 9 统一审计日志打基础），失败日志包含错误但不含凭证；
  - 错误消息面向用户、明确下一步（`value is required`/掩码/新旧相同等），避免内部术语；配合 UI 映射中文化（见 8.3）。
- [x] 8.3 前端类型、KeysTab、API 与 i18n：
  - `ui/lib/store/apis/providersApi.ts`：`rotateProviderKey` 响应类型及缓存更新逻辑（`data.key` 仍更新 key 缓存；新增 `refresh_status`/`warnings` 可选字段）；保留细粒度 invalidation；
  - `ui/lib/types/config.ts`：确认 `ModelProviderKey.value` 类型包含 `value/ref/type`（必要时补 `type?: string`/`ref?: string` 与后端脱敏响应一致），供来源展示；
  - `ui/app/workspace/providers/$id/views/KeysTab.tsx`：
    - key 行展示凭证来源徽标/文本：`plain_text`（明文/已存储）、`env`（环境变量 `ref`）、`vault`（Vault `ref`）或 `value.ref` 推断，明确不展示明文值；避免破坏现有列宽/分页/选中与既有 testid；
    - 轮换 Dialog：显示当前 key 的凭证来源/ref；明确提示「新凭证将写入存储，若当前来自 env/vault 将替换为存储值（存储层是否加密由部署决定）」「旧凭证立即失效」「不支持自动回滚」；有 `config_hash` 时渲染复用 `ConfigSyncAlert`（与 `providerKeyForm.tsx` 一致）；
    - `handleRotateKey`：成功后按 `refresh_status`（缺失时按默认成功兼容）展示 success 或 warning toast（含 warnings/刷新失败说明）；错误 toast/行内使用本地化映射（覆盖 value is required、masked placeholder、new value must differ、keyless、not found 等已知消息），保留未知错误 fallback；保留现有 testid `provider-key-rotate-*` 并新增来源/警告/错误 testid（如 `provider-key-source-${key.id}`、`provider-key-rotate-warning`、`provider-key-rotate-refresh-warning`）；
  - `ui/locales/en/providers.json`、`zh-CN/providers.json`：补来源标签、替换引用/立即失效/不可回滚后果、刷新失败警告、已知轮换错误本地化文案；更新现有 rotate 文案使其完整准确（en/zh 一致；token 译法注意 auth/LLM 语境）。
- [x] 8.4 回归：更新受影响既有 providers vitest/Go 测试；确保既有 `data-testid` 未删改；确认轮换成功时 key 缓存/列表刷新仍正常。
- [x] 8.5 **provider-harness 豁免说明**：admin provider key 端点与 UI，无 provider 推理 wire 改动（若修改 provider 错误响应体则重审）。

**涉及文件**：
- `transports/celer-route-http/handlers/provider_keys.go`、`provider_keys_test.go`
- `ui/lib/store/apis/providersApi.ts`、`ui/lib/types/config.ts`
- `ui/app/workspace/providers/$id/views/KeysTab.tsx`
- `ui/locales/en/providers.json`、`zh-CN/providers.json`
- `ui/src/__tests__/components/providers/keysTabRotate.test.tsx`（新增）及受影响 providers 测试

**实现要点**：
- 轮换行为（原地写值、保留 KeyID/Name、拒绝掩码/空/相同）不变；新增只是 additive 结果字段与 UI 展示/本地化；不自动回滚（原值不可恢复符合安全语义）。
- 不新增配置/迁移；不记录凭证明文；`ConfigSyncAlert` 复用既有组件；状态优先级：Dialog open/value 本地 state → RTK Query cache。
- 保留既有 testid，新增必要 testid；UI 提交前格式化 + i18n 双闸门。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Rotate|Test.*ProviderKey' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run src/__tests__/components/providers/keysTabRotate.test.tsx`
- `cd ui && npx vitest run`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- KeysTab 与轮换 Dialog 展示凭证来源（plain/env/vault+ref）、`config_hash` 同步提示与明确后果文案；轮换后按真实 `refresh_status`/warnings 反馈，`OnKeyUpdated` 失败不再静默成功；已知错误本地化。
- Go handler 与 UI vitest 红绿回归通过；transports/ui build/test/lint/format/i18n 全绿；无新增配置/迁移；provider-harness 豁免说明已记录。

---

### Phase 9：P2 安全基线打磨——Cookie Secure、结构化 actor 日志与 MCP SSRF 说明（P2 · K5 + S5 + R5 + V4 收口）

- [x] 9.1 **red before green（cookies `Secure`）**：先补/改失败测试：
  - `transports/celer-route-http/handlers/session_test.go`（无则新增/扩展）、`member_auth_test.go`：设置 `X-Forwarded-Proto: https` 时 Set-Cookie 含 `Secure`；**直连 TLS（`ctx.IsTLS()` 为真、无转发头）** 时 admin 登录/登出与 member 登录/清除 cookie 均含 `Secure`；纯 HTTP 时不带 `Secure`；先确认直连 TLS 用例失败。
- [x] 9.2 统一 HTTPS 判定：抽取共享 helper（放在既有 handlers 文件如 `middlewares.go` 或新 `httpshelpers.go`——Go 文件名不带下划线，遵循 AGENTS.md 命名规则），判断 `X-Forwarded-Proto == "https" || ctx.IsTLS()`，供 `session.go`（login/logout cookie）与 `member_auth.go`（`MemberLoginCookie`/`MemberClearCookie`）复用，与 `SecurityHeadersMiddleware` 一致；保留 cookie 其他属性（HttpOnly/SameSite/Path/Expire）不变；补 helper 与 handler Set-Cookie 测试。
- [x] 9.3 **结构化 actor 审计日志（S5，不新增表/API）**：
  - 新增/复用统一操作日志 helper（如 handlers `audithelpers.go`，handler 侧 + 需要时 configstore/agent 可复用；日志字段建议 `event=<action>`、`actor_type=admin|member`、`actor_id`、目标标识（`vk_id`/`key_id`/`provider`/`team_id`/`user_id`/`invitation_id`/`role`）、UTC 时间；绝不包含密钥/明文/邀请 token/密码）；
  - 覆盖关键安全写操作：provider key rotate（现有 operator 日志对齐 helper）、成员自助 VK rotate/disable（成功与失败都记录 actor=member user id）、管理员重置密码令牌、停用用户（disable/disable-vks）、重新启用/角色变更/移除成员、邀请吊销/重发/拒绝等（复用 `adminUserIDFromContext`/现有 operator 解析；在对应 handlers 中记录）；若 handler/日志测试基础设施支持捕获 logger，补最小日志字段测试；否则至少为 helper 写单元测试并保证编译/调用点覆盖审计清单（不新增表、不新增端点）。
- [x] 9.4 **MCP SSRF 错误提示与运营路径（R5，不新增字段）**：
  - `core/mcp/clientmanager.go`（及必要时 `core/network/ssrf.go` 错误文本仅扩展上下文，不改变阻断策略）：当拨号因 SSRF 策略被拒绝（loopback/私有/CGNAT/link-local/元数据）时，连接错误包含可读指导：目标被严格 SSRF 策略阻断，内网/本机 MCP server 需通过部署层受控代理/allowlist/公开入口运维路径接入，当前版本不提供放开开关；不泄露敏感信息/不新增配置；
  - 抽取可单测的错误格式化 helper 并补 `core/mcp` 测试（拒绝内网主机时的错误包含指导文案，正常目标行为不变）；检查 MCP 相关公开错误/日志不暴露内部 IP 列表策略细节以外的新信息（保持可诊断）；
  - UI 说明与文案：在 `ui/app/workspace/mcp-registry/views/mcpClientForm.tsx`（网络连接类型/URL 字段附近或帮助文案）及 MCP 相关 i18n（`ui/locales/{en,zh-CN}/mcp.json`，若存在）补充「严格 SSRF 阻断，内网/本地服务请走代理/allowlist/公开入口」提示，不新增开关字段；补/更新 vitest（如有表单测试）；官网详细说明在 Phase 10 文档中落地；
  - **provider-harness 豁免说明**：仅 MCP 连接错误提示与 UI/文档，不改变 provider 推理 wire 与拨号策略。
- [x] 9.5 **文案/错误本地化收口（V4）**：
  - 检索并清理内部阶段代号/技术文案残留：`grep -rn "Phase [0-9]\|D9\|G7" transports/config.schema.json core/schemas framework/encrypt framework/configstore transports/celer-route-http/handlers transports/celer-route-http/lib cmd/admin ui/locales`，确保目标 5 相关文案无内部代号；
  - 对新增/调整的安全端点错误（provider rotate、成员密码/邀请、启动守卫/CLI、MCP SSRF、encryption salt）确保后端消息有可读原因/下一步，UI 对已知消息做 i18n 映射（复用 Phase 5/8 已补映射；补齐遗留项，如成员密码/邀请/unsafe/VK 更新/用户停用等），未知错误 fallback `getErrorMessage`；不吞真实错误；
  - 补/更新受影响 vitest 错误展示断言（本地化后不回退英文技术句裸奔）；不删改既有 testid。
- [x] 9.6 回归检查：确认 cookie helper 不改 auth 中间件 401 分流与 kind 隔离逻辑；确认审计日志不泄露新值/旧值/token；确认 MCP SSRF 拨号仍拒绝所有私网/元数据目标（既有 SSRF 测试不回归）。

**涉及文件**：
- `transports/celer-route-http/handlers/session.go`、`member_auth.go`、`middlewares.go`（或共享 helper 文件 `httpshelpers.go`）
- `transports/celer-route-http/handlers/provider_keys.go`、`membervirtualkeys.go`、`usermanagement.go`、`invitations.go`、`governance.go`（按审计清单）、`audithelpers.go`（新增，命名遵循无下划线 Go 文件名规则）
- 对应 handlers `*_test.go`（session/member_auth/audit/unsafe/invitations/usermanagement/provider_keys 等）
- `core/mcp/clientmanager.go`、`core/mcp/*_test.go`（SSRF 错误 helper 测试）
- `ui/app/workspace/mcp-registry/views/mcpClientForm.tsx`（文案提示）及对应测试（如有）
- `ui/locales/en/*.json`、`zh-CN/*.json`（mcp/providers/governance-ui/common 相关错误/提示键）
- `ui/src/__tests__/**`（受影响断言更新/新增）

**实现要点**：
- Cookie `Secure` 判定统一为 `X-Forwarded-Proto https || ctx.IsTLS()`；不改变 cookie 名称/生命周期/401 分流。
- 结构化日志仅进程日志，不建审计表/审计 API/迁移；字段统一、绝不打印凭证/token。
- MCP SSRF 策略保持严格阻断，不新增 `allow_private_network`/任何开关；仅增强错误提示/文档/UI 说明。
- 错误文案本地化在 UI 层映射（后端保留可读 canonical message），不返回内部代号；保留既有 testid；不新增依赖。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build core`
- `cd core && go build ./...`
- `cd core && go test ./mcp/... -short -count=1`
- `cd core && go test ./network -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test core unit`
- `cd core && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint core`
- `cd core && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `cd transports/celer-route-http && go test ./handlers -run 'Test.*Session|Test.*Cookie|Test.*MemberAuth|Test.*Audit|Test.*ProviderKey|Test.*Member' -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `cd ui && npm run format && npm run i18n:check`

**验收标准（DoD）**：
- admin/member cookie 在 `X-Forwarded-Proto: https` 与直连 TLS 下均带 `Secure`，红绿测试成立（含 helper 与 Set-Cookie 断言）。
- 列出的安全写操作均有统一结构化 actor/目标/时间日志且不含凭证/token；无新增审计表/端点。
- MCP 内网/元数据目标仍被严格阻断，连接错误与 UI/文档说明给出代理/allowlist/公开入口运维路径，无新增配置字段；有 helper 单测。
- 目标 5 相关文案无内部阶段代号，已知安全端点错误本地化可读；core/transports/ui build/test/lint/format/i18n 全绿；provider-harness 豁免说明已记录。

---

### Phase 10：官网安全文档、E2E 扩展、`local` 运行时验证与文档同步

- [x] 10.1 **官网安全文档（V1 + S6 边界）**：
  - 新增页面（按 `website/docs/features/` 现有命名与 Docusaurus frontmatter 风格；中文为主并与站点一致）：
    - `website/docs/features/encryption.mdx`：静态加密与 re-encrypt——默认 `allow_plaintext_storage=false`/无 key 拒绝启动；`encryption_key`（config/env 引用）；`encryption_salt`（base64、最小 16 bytes=128 bits、推荐 32 bytes 生成命令、设置后不可更换致 `salt_version=1` 不可解的警告）；`allow_plaintext_storage`（仅本地开发、env 覆盖 config 的现有优先级）；启动守卫失败处理；「配置 key 后重启自动加密存量明文」与「`admin re-encrypt --dry-run/--confirm` 用于离线/受控迁移与计数核对」；`rotate-key` reserved 不支持；备份与最小示例；
    - `website/docs/features/provider-key-rotation.mdx`：`POST /api/providers/{provider}/keys/{key_id}/rotate` 原地替换 Value/保留 KeyID/Name、拒绝空/掩码/新旧相同；UI 展示 plain/env/vault 来源与 `config_hash` 同步提示；替换 env/vault 引用与旧值立即失效/不自动回滚；刷新结果 `refresh_status`/warnings 可见；结构化审计日志（无持久化审计中心）；
    - `website/docs/features/member-security.mdx`：成员登录与管理员隔离、邀请/重置令牌 `/invite/<token>`、统一密码策略（12 位+大小写+数字+特殊字符）、重置/停用/改密/退出所有设备的会话撤销行为、停用账号拒绝重置并需显式重新启用、旧 `sessions.user_id IS NULL` 会话自然过期兼容边界、cookie `Secure` 行为；明确 2FA/登录限流/多管理员暂未实现，建议部署层反代限流/网络隔离与后续基线；
    - `website/docs/features/unsafe-team-keys.mdx`：团队归属 VK `allow_all_keys=true` 回落全局 key 池的风险与写路径禁止；只读排查端点 `GET /api/governance/virtual-keys/unsafe-team-keys`（`team_id/offset/limit/note`）与 UI 横幅/团队详情只读提示/详情警告徽标/直达编辑 Sheet 修复流程；不提供批量自动修复的取舍；成员创建 VK 201 响应裁剪边界（不含 provider key 元数据）与一次明文展示；
    - MCP 严格 SSRF 说明纳入上述安全文档或 `features/mcp-ssrf` 小节/页面：列出阻断范围（loopback/私有/CGNAT/link-local/元数据）、运维路径（受控代理/allowlist/公网入口）、不新增 `allow_private_network` 字段的现状与未来 schema 变更方式。
  - 修正 `website/docs/features/dashboard-auth.mdx`：密码哈希实际为 **bcrypt**（`framework/encrypt` `encrypt.Hash`，非 Argon2id）；认证方式不仅是 HTTP Basic，还支持 cookie 会话/Bearer/temp token（按 `middlewares.go` 现状如实说明）；同步安全设置页存储加密卡片与部署加密必配链接；
  - 更新 `website/docs/deployment/{binary,sqlite,postgres}.mdx`：与 Phase 4 一致/交叉引用安全专题与必配加密字段（确保无遗漏/无矛盾）；
  - `website/sidebars.js`：在「功能」或新增「安全」分类注册新文档 ID（保持已有条目不变，确保 ID 与文件路径一致）；验证 `cd website && npm run build` 通过（无断链/无效 sidebar id）。
- [x] 10.2 **E2E 扩展（R6）**：
  - 安全设置页加密警示：扩展 `tests/e2e/features/config/config.spec.ts`（或新增 `security-encryption.spec.ts` 并沿用现有 config page object/fixture）：admin 登录 → 安全设置页显示 `security-encryption-card`、明文模式警示（local prepare_env `allow_plaintext_storage=true`）、状态文本与命令/文档链接，无白屏/console error/误跳转；保留既有 testid 断言。
  - Provider 凭证轮换：扩展 `tests/e2e/features/providers/`（如新增 spec 或扩展 `providers.spec.ts` + `providers.data.ts`/page object）：创建/选择 provider key → 打开轮换 Dialog 断言 `provider-key-rotate-dialog` 展示来源/后果提示/（如可构造 `config_hash` key 则断言 `ConfigSyncAlert`）→ 输入新值确认轮换 → 成功反馈与 key 行仍存在/KeyID 不变；弱校验（相同值/空值）显示本地化错误；清理创建资源；payload 用对象字面量，禁止 marshal map 重排字段。
  - unsafe 团队密钥修复路径：扩展 `tests/e2e/features/virtual-keys/` 或 `governance`（复用现有 fixture/seed 工具；存量 `allow_all_keys` 无法通过当前创建/更新 API 产生，需复用/最小扩展现有测试 seed/fixture 机制准备一条 team-owned `allow_all_keys=true` VK，不修改 `prepare_env` 默认配置、不新增环境变量）：断言 `unsafe-team-keys-banner` 可见、点击打开直达编辑 Sheet（而非只读详情卡住）、详情/团队详情 `team-shared-keys-unsafe-notice` 与警告徽标可见、可完成显式选择 key 编辑保存后风险行消失；若 seed 机制不可用则仅通过既有 E2E seed/fixture 扩展实现，不新增测试基础设施；保留既有 `virtual-keys` testid 与覆盖。
  - 成员密码策略/会话相关 smoke：扩展/补充 `tests/e2e/features/member-portal/invitation-accept.spec.ts`（或 `member-portal.spec.ts`）：邀请接受页弱密码显示行内策略错误不提交、符合策略文案可见；如现有 fixture 可管理重置/停用流程则断言核心 UI 状态（其余用 Go/运行时验证覆盖）。
  - 串行/锁定注意事项：沿用既有 fixture；如涉及 SQLite 单写者（借鉴 alerting spec）保持 serial 与写重试 helper，避免并行写入 `database is locked`。
- [x] 10.3 **`local` 运行时验证（hooks 唯一入口）**：
  - `export PG_AGENT_SESSION="$(date -u +%Y-%m-%d)-goal5-sec"`（keyword `goal5-sec` ≤12 ASCII）；
  - 执行 prepare_env（若 `describe_env` 确认已就绪可确认后跳过重复 prepare）：
    `python3 .pg/skills/src/runtime/bin/pg-invoke-hook.py --caller pg-agent --session "$PG_AGENT_SESSION" --env local --action prepare_env --wait-for-completion`
  - 代码已在前面阶段改完，按 hooks 协议重启两个角色并健康检查（全部经 `pg-invoke-hook.py`，禁止直接 `bash .pg/hooks/*.sh`）：
    - `celer-route-api` / `celer-route-api-1`：`stop` → `start` → `health_check`（必要时 `PATH=/usr/local/go/bin:$PATH`）；
    - `ui-dev` / `ui-dev-1`：`stop` → `start` → `health_check`。
  - 运行时冒烟（不提交临时脚本/日志，结果写入阶段完成说明）：
    - admin 登录 → `GET /api/config` 返回 `storage_encryption`（`plaintext_storage_allowed=true`、`enabled=false`、无 key/salt 值）→ 安全设置页渲染存储加密卡片与明文模式警示/命令/文档链接；
    - 成员密码策略与生命周期：弱密码邀请/重置接受返回 400、UI 行内错误；强密码成功；成员自助改密/管理员重置密码令牌接受后旧 member 会话失效（旧 cookie 401），admin 会话不受影响；停用用户后旧 member 会话失效、重新启用旧 cookie 仍失效；disabled 用户重置令牌返回 409 保持 disabled；管理员停用/重置 token 的 actor 日志含操作者字段；
    - 成员创建 VK：201 响应只含裁剪字段 + 一次性 `value`（无 `provider_configs`/`keys`/`mcp_configs`/`config_hash`），新 key 可正常用于推理鉴权/成员列表显示，列表/轮换/停用契约正常；
    - Provider 凭证轮换：创建/轮换 provider key，响应带 `refresh_status`；UI 展示来源/后果/有 `config_hash` 时同步提示；空值/相同值错误本地化；刷新失败场景以 stub/测试覆盖（运行时若 modelsManager 失败可观察 warning 不伪成功）；轮换后旧凭证不再使用（必要时用 moke/fixture provider）；
    - unsafe 团队密钥（用 seed/fixture 或已存在 unsafe 数据）：横幅渲染/错误态/查看全部/团队过滤可用，点击行打开编辑 Sheet，详情危险徽标为警告而非绿色 success，团队详情共享密钥区显示只读风险提示；
    - 加密守卫/CLI：对**临时 SQLite + 临时 config.json** 验证 `celer-route-admin admin re-encrypt --dry-run`（只计数不改行）与 `--confirm`（迁移后计数为 0），并验证「无 key 且 allow_plaintext=false 重启会拒绝启动、配置 key 后正常打开 store 会按现状自动加密」；验证自定义 salt 变更后旧版本 1 行不可解（用 Go 测试或临时库复现，结果记录）；不修改 `prepare_env` 默认；
    - Cookie Secure：HTTP 响应模拟 `X-Forwarded-Proto: https` 时 Set-Cookie 含 `Secure`；直连 TLS 以 Go handler 测试覆盖；
    - MCP SSRF：通过 admin API 配置内网/loopback MCP URL 得到严格阻断且错误文案包含代理/allowlist/公开入口引导（不新增 `allow_private_network` 字段/开关）；页面无 404/401 误跳转/白屏/console error。
- [x] 10.4 **跑 E2E**：在 local 环境运行受影响 flows：
  - `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=config`（安全加密警示）
  - `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=providers`（轮换 smoke + 既有 providers）
  - `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=virtual-keys`（unsafe 修复路径 + 既有 VK）
  - `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=member-portal`（邀请接受密码策略/成员 smoke）
  - 如改动影响 `governance` 团队详情/用户管理，补跑 `FLOW=governance`；确认新旧用例全绿（发现环境性既有失败需说明，不掩盖本计划引入失败）。
- [x] 10.5 **文档同步（`docs/team`）**：
  - 更新 `docs/team/status.md`：
    - 数据表/写路径现状：provider key rotate 响应 refresh 结果、加密姿态只读 API、成员创建 VK 201 裁剪（移除 R9 未实现行）、成员密码策略/会话撤销（重置/停用/重新启用/disabled 重置拒绝）、unsafe 团队密钥 UI 修复闭环（仍无批量端点）、MCP panic recover、provider rotate 结构化日志、cookie Secure；
    - 地雷清单新增/校正：自定义 `encryption_salt` 设置后不可更换；`allow_plaintext_storage` env 覆盖 config（schema/测试一致）；成员创建 VK 201 裁剪（发布说明/兼容边界）；重置/停用撤销 member 会话、disabled 用户不接受重置激活、旧 `sessions.user_id IS NULL` 会话自然过期；Provider 轮换替换 env/vault 引用、旧值不可回滚、`refresh_status` 语义；unsafe 端点仅只读、无批量修复；加密启动自动迁移与 CLI dry-run/confirm 分工；无审计表（仅结构化日志）；未实现边界（key/salt 轮换、MCP allow_private_network、2FA/登录限流/多管理员、团队 owner 账单视图、成员/团队告警中心）；
    - 已知风险/待观察更新加密启动守卫与实际迁移流程、明文模式警示。
  - 更新 `docs/team/README.md`：目标 5 章节写入实际收口内容与边界（移除「成员创建 VK 201 暂不裁剪（R9 留作目标 5）」的未纳入边界，改为已裁剪并说明一次性 `value`；补加密姿态/明文模式警示、salt 不可更换、re-encrypt 真实流程、成员密码/会话策略、unsafe 修复闭环、MCP recover/SSRF 运维路径、Provider 轮换；记录后续边界 2FA/登录限流/多管理员、key/salt 轮换、MCP 内网字段、持久化审计、团队 owner 账单视图等）；阶段演进表补充目标 5 收口阶段；不修改分析报告。
  - 确保官网文档（10.1）与 `docs/team` 文档内容一致（尤其中文运营指引/命令/边界）。
- [x] 10.6 **最终回归与收尾**：
  - ui 双闸门：`cd ui && npm run format && npm run i18n:check`；检查 `grep 令牌 ui/locales/zh-CN/` 仅 auth 语境（LLM token 为「词元」）；确认新/旧 testid 未破坏；
  - 全量/定向回归（需要时先 `docker compose -f tests/docker-compose.yml up -d`）：core/framework/transports/plugins/ui 模块 build+test+lint/vet 与 cmd/admin 测试；记录既有环境性失败（若有）并说明与本计划无关；
  - 检查工作区无未提交临时日志/脚本/无关文件；按阶段规范提交最后 1 个 commit。

> **Phase 10 验证记录（2026-12-26）**
>
> - 官网文档：新增 `encryption` / `provider-key-rotation` / `member-security` / `unsafe-team-keys` / `mcp-ssrf`，修正 `dashboard-auth`（zh + en）事实与部署文档交叉引用；`cd website && npm run build` 通过（zh-CN + en）。
> - E2E 新增/修复：`config.spec.ts` 存储加密卡片断言、`providers/provider-key-rotation.spec.ts`、`virtual-keys/unsafe-team-keys.spec.ts`、`member-portal/invitation-accept.spec.ts` 密码策略 smoke；修复既有成员 fixture 弱密码常量（`MemberPass123!` 等）；`features/member-portal` 全绿（17 passed）；新增 3 个目标用例单独运行均通过。
> - 既有环境性失败（与本计划改动无关，不掩盖）：`features/config/config.spec.ts` 的 Pricing Config `should set and save datasheet URL`（保存按钮 disabled，serial 模式下后续用例被跳过；存储加密用例用 `--no-deps --grep` 单独验证 PASS）；`features/providers` 旧版 providers/refreshModels 用例（新 providers2 UI 选择器不匹配）；`features/virtual-keys` 旧版用例（sheet overlay/选择器时序）；`features/governance/governance.spec.ts` 的 teams/customers “display create button” 旧 testid 断言。均非目标 5 新增用例。
> - `local` 运行时（hooks 唯一入口，session `2026-12-24-team-ux`）：`prepare_env` 完成；`celer-route-api`/`ui-dev` stop → start → health_check 完成（start 需 `PATH=/usr/local/go/bin:$PATH`）。
> - 运行时冒烟：`GET /api/config.storage_encryption`（enabled=false / plaintext_storage_allowed=true / 无 key/salt）；X-Forwarded-Proto=https 的 login Set-Cookie 含 `Secure`；弱密码邀请/重置接受 400；强密码接受 201；重置令牌接受后旧 member cookie 401、admin 会话保持 200；停用后旧 member cookie 401、重新启用仍 401；disabled 用户重置令牌 409；成员创建 VK 201 裁剪字段（无 provider_configs/keys/mcp_configs/config_hash）+ 一次性 `sk-bf-...` value、列表/轮换/停用正常；provider rotate 400 同值拒绝、200 返回 `refresh_status=refreshed` 且响应不含新明文；MCP loopback（`per_user_headers` 验证路径）422 返回严格 SSRF 阻断 + reverse proxy/allowlist/public entrypoint 指引；UI 安全页存储加密卡片/明文警示/命令/文档链接已由 config E2E 验证。
> - 临时 SQLite + config.json：`re-encrypt --dry-run` 只计数不改行；无 `--confirm` 拒绝（exit 1）；`--confirm` 迁移后明文行 `(none)`；无 key + allow_plaintext=false 对含明文行的库启动拒绝（exit 1 且文案含自动迁移/`--dry-run`/`--confirm` 引导）；配置 key 后启动自动加密（config_keys plain_text 8 → 0，encrypted 8）；salt 变更后旧 salt_version=1 不可解由 `TestCustomSaltChange_MakesSaltVersion1RowsUnreadable` 覆盖通过。
> - 回归：`cd ui && npm run format && npm run i18n:check` 通过；`npm run build` 通过；`make test-admin` 通过；`python3 -m json.tool transports/config.schema.json` 通过；core schemas/mcp/providers/utils/network 定向测试 + vet 通过；framework configstore/encrypt 通过（一次全套 configstore 受磁盘满影响后重跑通过，已清理临时构建产物）；transports build + handlers 定向测试 + vet 通过。

**涉及文件**：
- `website/docs/features/encryption.mdx`、`provider-key-rotation.mdx`、`member-security.mdx`、`unsafe-team-keys.mdx`（新增），`website/docs/features/dashboard-auth.mdx`、`website/docs/deployment/{binary,sqlite,postgres}.mdx`、`website/sidebars.js`
- `tests/e2e/features/config/*`、`tests/e2e/features/providers/*`、`tests/e2e/features/virtual-keys/*`、`tests/e2e/features/member-portal/*`（新增/扩展 spec、page object、helper/fixture；仅复用/最小新增，不新增测试基础设施）
- `docs/team/status.md`、`docs/team/README.md`
- 必要的 `tests/e2e/core/` fixture/helper（仅复用/最小新增）

**实现要点**：
- 官网文档事实准确：bcrypt、cookie/Bearer/temp token、加密优先级/自动迁移/CLI、salt 不可更换、成员响应裁剪、2FA/限流建议；sidebar ID 与文件匹配，`cd website && npm run build` 通过。
- E2E 断言真实契约与无白屏/无 4xx 误跳转；payload 用对象字面量避免字段重排；保留既有 testid；unsafe seed 不污染 prepare_env 默认、不新增环境变量；SQLite 单写者注意串行。
- 运行时统一 `local` + `prepare_env`，hooks 唯一入口 `pg-invoke-hook.py`，改代码后必须 `stop`+`start`（或 `restart`）→ `health_check` → 验证；session keyword `goal5-sec`（≤12 ASCII）；禁止直接 `bash .pg/hooks/*.sh`。
- 文档同步后确保 README/status/官网与代码一致，不修改分析报告；不提交临时验证脚本/日志；不提交未跟踪的无关分析报告/文件。

**验证命令**：
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build core`
- `cd core && go build ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test core unit`
- `cd core && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint core`
- `cd core && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build framework`
- `cd framework && go build ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test framework unit`
- `docker compose -f tests/docker-compose.yml up -d`（仅跑完整 framework suite 时）
- `cd framework && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint framework`
- `cd framework && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build transports`
- `cd transports && go build ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test transports unit`
- `cd transports/celer-route-http && go test ./... -short -count=1`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint transports`
- `cd transports && go vet ./...`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build plugins`
- `cd plugins && for d in */; do (cd "$d" && go build ./...); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test plugins unit`
- `cd plugins && for d in */; do (cd "$d" && go test ./... -short -count=1); done`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint plugins`
- `cd plugins && for d in */; do (cd "$d" && go vet ./...); done`
- `make build-admin`
- `make test-admin`
- `python3 -m json.tool transports/config.schema.json > /dev/null`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-build ui`
- `cd ui && npm run build`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-lint ui`
- `cd ui && npm run lint`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui unit`
- `cd ui && npx vitest run`
- `cd ui && npm run format && npm run i18n:check`
- `python3 .pg/skills/src/core/workflows/scripts/pg-parse-config.py --resolve-module-test ui e2e`
- `cd website && npm run build`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=config`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=providers`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=virtual-keys`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=member-portal`
- `BASE_URL=http://localhost:3008 SKIP_WEB_SERVER=1 make run-e2e FLOW=governance`（如影响团队详情/用户管理）
- 最终全量回归（需要时先 `docker compose -f tests/docker-compose.yml up -d`）：core/framework/transports/plugins/ui 模块 build+test+vet/lint 全部通过（命令同上）

**验收标准（DoD）**：
- 官网新增静态加密/provider 凭证轮换/成员安全/unsafe 团队密钥（含 MCP SSRF 说明）页面，修正 `dashboard-auth.mdx` bcrypt/认证方式事实，部署文档与 schema 一致，`cd website && npm run build` 通过，sidebars 注册正确。
- 新增/更新 E2E smoke 在 local 环境全绿（安全页明文警示、provider 轮换、unsafe 团队密钥修复路径、邀请/成员密码策略），受影响 config/providers/virtual-keys/member-portal/governance flows 全绿。
- local 运行时冒烟覆盖 prepare_env 明文警示、加密姿态 API、成员密码/会话撤销/停用重置、成员 201 裁剪、provider 轮换结果/来源/警告、unsafe 修复 UI、CLI dry-run/confirm 临时 SQLite、cookie Secure（模拟头+单测）、MCP SSRF 引导，结果无 404/401 误跳转/白屏/console error，并写入阶段完成说明（不提交临时文件）。
- `docs/team/status.md` 与 `docs/team/README.md` 与代码一致（含目标 5 收口状态、201 裁剪、salt 不可更换、会话撤销/禁用重置边界、无审计表/无轮换工具/无 MCP 内网字段/无 2FA 与登录限流等未实现边界）；ui format/i18n 双闸门通过；工作区无未提交临时文件/日志；按阶段规范提交最后 1 个 commit。
