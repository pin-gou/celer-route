# 目标 5：安全与资产防护 — 用户体验五要素缺口分析

- **分析对象**：`docs/team/README.md`「目标 5：安全与资产防护——让上面这套东西能放心运营」
- **分析基线**：`16adab1a10ae173c135640b9c7a96753aee16228`（`fix: 修复告警投影跨时区快照窗口并补齐 E2E 与运行时验证`，2026-12-25）
- **分析方式**：只读代码走查（以当前代码为准；`docs/team/status.md`、`README.md` 仅作业务对照）。未修改任何代码，仅落盘本报告。
- **主要覆盖范围**：
  - Provider key 轮换与 UI：`transports/celer-route-http/handlers/provider_keys.go`、`providers.go`、`transports/celer-route-http/lib/config.go`、`ui/app/workspace/providers/$id/views/KeysTab.tsx`、`ui/lib/store/apis/providersApi.ts`、`ui/locales/{en,zh-CN}/providers.json`
  - 团队密钥 `allow_all_keys` 排查：`transports/celer-route-http/handlers/governance.go`、`ui/app/workspace/virtual-keys/views/{unsafeTeamKeysBanner,virtualKeyDetailsSheet,virtualKeysTable,virtualKeySheet}.tsx`、`ui/app/workspace/config/api-keys/page.tsx`、`ui/lib/store/apis/governanceApi.ts`
  - 加密与启动守卫：`framework/encrypt/encrypt.go`、`framework/configstore/{encryption,errors,store,sqlite,postgres,rdb}.go`、`cmd/admin/{main,admin_reencrypt,admin_reset}.go`、`transports/celer-route-http/lib/config.go`、`transports/celer-route-http/server/server.go`、`transports/config.schema.json`、`.pg/hooks/local/prepare.sh`、`examples/configs/*`
  - 认证/权限/会话：`transports/celer-route-http/handlers/{session,member_session,member_auth,middlewares,invitations,memberaccount,usermanagement}.go`、`framework/auth/passwordpolicy.go`、`framework/configstore/tables/{sessions,user}.go`、`ui/lib/store/apis/baseApi.ts`、`ui/lib/rbac.ts`、`ui/app/clientLayout.tsx`、`ui/lib/types/schemas.ts`
  - SSRF / panic recovery / 脱敏：`core/network/ssrf.go`、`core/providers/utils/{utils,stream}.go`、`core/providers/bedrock/bedrock.go`、`core/mcp/{clientmanager,mcp,connectionchecker,toolmanager,agent}.go`、`core/mcp/codemode/starlark/executecode.go`、`core/bifrost.go`、`core/schemas/secretvar.go`
  - 成员创建 VK 响应裁剪（README 明示留作目标 5 的 R9）：`transports/celer-route-http/handlers/membervirtualkeys.go`、`framework/configstore/tables/virtualkey.go`
  - 测试与文档：`transports/celer-route-http/handlers/{provider_keys,governanceunsafekeys,member_auth,memberaccount,invitations}_test.go`、`framework/configstore/encryption_test.go`、`cmd/admin/admin_reencrypt_test.go`、`ui/src/__tests__/**`、`tests/e2e/features/**`、`website/docs/**`
- **严重度定义**：
  - **P0**：明确的安全承诺直接失效，或按正常路径即可导致凭证/敏感信息泄露、数据不可用等后果。
  - **P1**：核心运维动线断裂、需要绕过产品（curl/SSH/读日志）才能完成安全操作，或关键防护/权限/会话边界存在实质缺口。
  - **P2**：局部体验、文案、文档一致性、可理解性、边缘场景或验证缺口。
- **已核验在位的防护（不作为缺口重复列出）**：auth 未配置时管理面 fail-closed（`middlewares.go:1100-1135`）；admin/member 会话 `kind` 隔离（`sessions.go:17-25`、`middlewares.go:740-756`、`member_auth.go:147-158`）；401 按路径分流（`baseApi.ts:82-107`）；邀请接受事务与单次使用（`rdb.go:6859-6978`）；对账 apply 事务与重复 apply 409（`framework/configstore/errors.go:34-43`）；Bedrock/MCP/webhook 出站 SSRF 拨号校验（`bedrock.go:96-129`、`clientmanager.go:2398-2420`、`webhooks/client.go:52`）；HTTP handler `RecoverMiddleware` 与 provider worker 循环 recover（`middlewares.go:52-70`、`core/bifrost.go:7083-7100`）；成员 VK rotate/disable 的归属校验（`membervirtualkeys.go:245-258`）。

> 说明：本报告区分「已文档化的设计取舍」（标注「取舍」）与「实现 bug / 缺口」；即使取舍成立，只要 UI/接口/文档没有把后果表达清楚，仍计入体验缺口。

---

## 一、五要素逐层缺口表

### 1. 战略层（Strategy）— 安全目标、运营心智与安全基线是否对齐

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| S1 | **加密姿态在产品内不可见，启动失败引导只存在于原始日志**：安全设置页只覆盖管理员登录、API 访问、CORS/header、路由白名单，没有「静态加密是否开启 / 是否处于 `allow_plaintext_storage=true` 明文模式 / salt 是否配置 / 是否还有明文行」的状态卡片或警示；`GET /api/config` 不返回任何加密状态；website 部署文档与示例均未提 `encryption_key` / `allow_plaintext_storage`，首次按文档启动的新实例会直接撞上 D9 启动守卫。 | `ui/app/workspace/config/views/securityView.tsx:220-430`；`ui/lib/types/config.ts:801-846`（`CoreConfig` 无加密字段）；`transports/celer-route-http/handlers/config.go:117-213`（`getConfig` 无加密状态）；`transports/celer-route-http/lib/config.go:5256-5270`；`website/docs/deployment/{binary,sqlite,postgres}.mdx`（无 `encryption_key`/`allow_plaintext_storage`）；`.pg/hooks/local/prepare.sh:98-103` | 运营者无法从产品确认「数据库现在到底是不是加密的」，无法发现明文模式被遗留开启；新部署按文档操作会在启动阶段失败，只能用 SSH/日志排查；加密验收依赖读日志/查库，安全状态不可复查。 | P1 |
| S2 | **加密 key/salt 没有安全的轮换路径，且变更 `encryption_salt` 会让既有 `salt_version=1` 密文不可解**：密文头只有一个字节，只有 `0=legacy DefaultSalt` / `1=custom salt`，没有 salt 指纹/版本列表；`Decrypt` 对版本 1 只用「当前配置的 custom salt」派生 key，换 salt 后旧版本 1 行全部解密失败。schema 对 `encryption_key` 提示「改了要清库」，但对「每部署可配」的 `encryption_salt` 没有不能变更的警告；`rotate-key` 模式仍是 reserved 并返回 unsupported。 | `framework/encrypt/encrypt.go:33-36,148-150,360-370,389-407`；`transports/config.schema.json:53,55-58`；`cmd/admin/admin_reencrypt.go:36,120-124`；`framework/configstore/errors.go:45-48`；`framework/configstore/encryption.go:201-210` | 密钥泄露时没有无损轮换方案，只能清库/重建数据；运营者把 salt 当作普通「部署参数」调整时会意外把存量凭据/Session/Plugin 配置变成不可解数据，恢复路径只有回滚旧 salt 或清库。 | P1 |
| S3 | **`SecretVar.GoString()` 的「调试路径脱敏」承诺只对 `%#v` 生效；`%v/%+v` 仍打印明文**：Go `fmt` 只在 `%#v` 调用 `GoString()`；`%v/%+v` 对含 `SecretVar` 值字段的结构走反射，对 `*SecretVar` 走 `String()`（而 `String()` 明文返回 `Val`）。注释明确声称「`%v/%+v/%#v` 都脱敏」且举例 `fmt.Sprintf("%+v", key)`，实际该表达式会输出明文；`secretvar_test.go` 也没有任何 `GoString`/格式化测试。 | `core/schemas/secretvar.go:312-323,431-437`；`core/schemas/secretvar_test.go`（无 GoString/fmt 断言）；本报告用最小 Go 程序对同等实现实测：`%v`/`%+v` 均输出 `sk-secret-1234567890` | 这是目标 5「凭证出现在调试日志/打印里 → 不再吐明文」的直接失效：stray debug log、测试断言、第三方库用 `%v/%+v` 打印 `Key`/`ProviderConfig`/`MCPClientConfig` 时会泄露 provider key、VK、OAuth secret。 | P0 |
| S4 | **成员密码安全基线弱于管理员且后端可绕过 UI 护栏**：管理员密码统一走 12 位 + 大写/小写/数字/特殊字符（CLI、Web、handler 共用）；成员邀请/重置密码接受页 UI 只要求 8 位 + 字母+数字（代码注释直接承认「backend only rejects empty passwords」），后端 `acceptInvitation` 只校验非空，成员自助改密后端只校验最小 8 位。 | `framework/auth/passwordpolicy.go:13-56`；`cmd/admin/admin_reset.go:210-212`；`transports/celer-route-http/handlers/invitations.go:574-604`；`transports/celer-route-http/handlers/memberaccount.go:19,133-140`；`ui/lib/types/schemas.ts:1702-1712,1738-1747` | 成员可通过直接调用 API 设置任意非空弱口令（如 `a`）；管理员与成员安全基线不一致，无法向审计解释；被邀请成员首次设密是攻击面最高时点之一。 | P1 |
| S5 | **安全操作缺少持久化、可在产品内复查的审计轨迹**：provider key 轮换仅 `logger.Info` 到进程日志；成员自助轮换/停用 VK 只有失败时 Warn，没有 actor 记录；角色变更/移除/重发邀请写日志但无统一审计 API/表/页面；对账 apply、停用用户等同样只有日志。 | `transports/celer-route-http/handlers/provider_keys.go:527-529`；`transports/celer-route-http/handlers/membervirtualkeys.go:304,354`（仅 failure warn）；`transports/celer-route-http/handlers/invitations.go:240,373,472`；`transports/celer-route-http/handlers/usermanagement.go:242-248`；OSS 无审计日志表/API（`baseApi.ts:199` 仅有未被 OSS 实现的 `AuditLogs` tag） | 安全事件（凭证轮换、成员停用、角色提权、密钥停用）无法回答「谁在何时做了什么」；日志轮转/容器重建后证据丢失；事故复盘与合规审计缺乏可见性。 | P2 |
| S6 | **登录面缺少防爆破/第二因素，管理员仍为单账号**：admin `/api/session/login` 与 member `/api/member/login` 均无失败次数限制/退避/验证码/锁定，也没有 2FA/TOTP；成员会话无管理端「查看/强制踢出某成员会话」入口（改密/退出所有设备仅成员自助，或停用账号使其中断但重新启用会复用旧会话，见 K2）。 | `transports/celer-route-http/handlers/session.go:96-180`；`transports/celer-route-http/handlers/member_session.go:59-131`（两处登录均无失败计数/退避/锁定）；`ui/app/login/layout.tsx`、`ui/app/member/views/memberLoginView.tsx` 无 2FA 流程；`docs/team/status.md:147` 记录「不新增管理员强制踢出成员会话端点」 | 暴露在公网的登录接口可被密码喷洒/暴力猜测；管理面单账号一旦失陷等同于全量凭证与配置失陷，无第二因素。属于 README 风险表之外的基线缺口（取舍/范围需显式记录）。 | P2 |

### 2. 范围层（Scope）— 安全能力是否覆盖「排查 → 修复 → 轮换 → 验收 → 可追溯」

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| R1 | **成员创建 VK 的 201 响应仍携带完整 provider key 元数据（README 明示的 R9 未收口）**：`createVirtualKey` 直接返回 `loaded`（完整 `TableVirtualKey`），带 `provider_configs[].keys[]`（TableKey 的 id/name/key_id/provider/models/weight/aliases 等元数据；敏感值在 AfterFind 被清空，但元数据仍在）及 `mcp_configs`、`config_hash` 等内部字段。列表/轮换/停用接口都已改用裁剪视图，唯独创建 201 例外。 | `transports/celer-route-http/handlers/membervirtualkeys.go:213-217`（返回 `loaded`），对比 `:219-243` 的 public/secret view 与 `:336-360` 停用视图；`framework/configstore/tables/virtualkey.go:31-44,261-262`；`docs/team/README.md:325-326`；`docs/team/status.md:102` | 成员门户/API 消费方能拿到团队共享 provider key 的标识、模型列表、权重等元数据；与「成员端不返回 provider key 元数据」的既定边界冲突，也让 UI 依赖了未声明的宽响应。 | P1 |
| R2 | **存量 `allow_all_keys` 团队密钥的修复动线不闭环**：横幅文案说「打开密钥即可显式选择 provider 密钥」，但「打开密钥」链接到 `?selected_vk=`，实际打开的是只读详情 Sheet；详情 Sheet 没有编辑入口（只有预算 override），用户必须关闭 Sheet 再回列表找编辑按钮。横幅只取前 5 条，剩余只显示「还有 N 个」没有展开/筛选/分页入口；端点已支持的 `team_id` 过滤与 `note` 修复说明都没有被 UI 使用。 | `ui/app/workspace/virtual-keys/views/unsafeTeamKeysBanner.tsx:14-63`（`limit:5`、链接 `?selected_vk=`）；`ui/app/workspace/virtual-keys/views/virtualKeyDetailsSheet.tsx:61-69,308-314`（无编辑入口）；`ui/app/workspace/virtual-keys/views/virtualKeysTable.tsx:659-671`（selected_vk 打开详情）；`transports/celer-route-http/handlers/governance.go:1645-1728`（team_id/offset/note）；`ui/locales/{en,zh-CN}/governance-ui.json:31-36` | 运营者按提示点击「打开密钥」后无法完成文案承诺的修复动作，误以为详情页可编辑；有 5 个以上存量风险键时没有查看全部/按团队定位的入口，只能逐条记 ID 去搜索。 | P1 |
| R3 | **Provider 凭证轮换不识别/不提示凭证来源，可能把 env/vault 引用替换为落库明文；config.json 同步提示缺失**：轮换后端拷贝旧 key 后直接 `SecretTypePlainText` 写入新 Value；KeysTab 行与轮换 Dialog 都不展示 `value.type/ref`（无法看出当前 key 来自 `env.`/`vault.`）；而编辑密钥表单会在 `config_hash` 存在时展示 `ConfigSyncAlert`，轮换 Dialog 没有。 | `transports/celer-route-http/handlers/provider_keys.go:499-503`；`ui/app/workspace/providers/$id/views/KeysTab.tsx:412-440,553-595`；`ui/app/workspace/providers/views/providerKeyForm.tsx:142`；`ui/app/workspace/providers/fragments/apiKeysFormFragment.tsx:327`（编辑支持 SecretVarInput/env/vault） | 使用 env/vault 引用的部署在页面点轮换后，会把新凭证固化进数据库（明文或密文取决于部署），丢失「只改环境变量即可更换」的运维模型；config.json 托管的 key 用户也收不到编辑表单有的同步覆盖提醒。 | P2 |
| R4 | **Provider 凭证轮换缺少「引用面/轮换历史」可见性与轮换后验收反馈**：Dialog 只提示「关联该 provider 的所有团队密钥将立即使用新凭证」，不展示具体影响的 VK/团队/key 数量；成功后无持久化轮换记录（仅 stdout 日志），UI 也没有「上次轮换时间/人」；`OnKeyUpdated` 失败只 Warn 而接口仍返回 200/成功 toast，未把新凭证校验结果作为轮换结果反馈。 | `ui/app/workspace/providers/$id/views/KeysTab.tsx:244-254,563-593`；`transports/celer-route-http/handlers/provider_keys.go:515-534`；`ui/locales/en/providers.json:302-313`；`ui/lib/store/apis/providersApi.ts:304-325` | 运营者在轮换前无法评估爆炸半径；把凭证填错时仍看到「已轮换」成功提示，业务可能在测试/下次刷新前持续失败；事后无法在产品内确认「这个 key 上次是谁什么时候换的」。 | P2 |
| R5 | **MCP 出站 SSRF 只有「全阻断」没有运营者可控的合法内网路径/说明，且与 provider/webhook 能力不对称**：MCP HTTP/SSE client 固定使用 `SSRFSafeDialContext`（loopback/私有/CGNAT/元数据一律拒绝），`MCPClientConfig` 没有 `allow_private_network` 或主机 allowlist 字段；provider `NetworkConfig` 与 webhook endpoint 都有 `allow_private_network` 开关和 UI 文案。MCP client manager 注释提到「via an operator-approved path (proxy/allowlist)」，但 UI/文档没有说明 MCP 如何走代理/放行。 | `core/mcp/clientmanager.go:2398-2420`；`core/schemas/mcp.go:439-507`（无 allowlist/allow_private_network 字段）；`core/schemas/provider.go:77,103,198`；`transports/config.schema.json:5298-5302,1409-1413`；`ui/app/workspace/providers/fragments/networkFormFragment.tsx:464` | 连接内网/本机 HTTP/SSE MCP server 的部署只能得到通用拨号失败，页面无设置可解释/修正；不同出站能力的策略不一致，运营者难以判断是配置错误还是 SSRF 拦截，容易寻找不安全绕过。 | P2 |
| R6 | **目标 5 新增面的自动化护栏不足**：provider key rotate 仅有 Go handler 单元测试（无 UI vitest/E2E）；unsafe-team-keys 仅有一个 mock 横幅的既有用例，没有横幅渲染/跳转/异常态测试；`SecretVar` 无 GoString/fmt 测试；MCP goroutine panic recovery 无测试；成员重置密码/停用与会话撤销、密码策略与 UI 一致性无回归测试；salt 变更后旧密文不可解无测试。 | `transports/celer-route-http/handlers/provider_keys_test.go:523-730`；`transports/celer-route-http/handlers/governanceunsafekeys_test.go:1-249`；`ui/src/__tests__/components/governance/apiKeysCreatePrefill.test.tsx:52`（仅 mock）；`ui/src/__tests__/**` 无 provider rotate/unsafe banner 用例；`core/schemas/secretvar_test.go` 无 GoString 断言；`framework/configstore/encryption_test.go` 无「换 salt 后旧 version=1 行」用例 | 上述安全承诺与 UI 回归没有红绿护栏，后续重构容易再次退化为「看起来有防护、实际失效」。 | P2 |

### 3. 结构层（Structure）— 安全运维的信息架构、入口与流程组织

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| T1 | **`admin re-encrypt --confirm` 的「确认闸门」与实际启动路径矛盾：正常打开 config store 已自动迁移明文行**：`newSqliteConfigStore`/`newPostgresConfigStore` 默认（未传 `WithSkipStartupEncryptionSync`）就会执行 `EncryptPlaintextRows`，`LoadConfig` 末尾还会再 `syncEncryption`；只有 admin CLI 传了 skip。也就是说运营者按启动守卫提示「配置 key 后运行 re-encrypt --confirm」时，仅重启服务就已经自动批量加密，dry-run/confirm 流程被绕过；CLI 帮助的六步升级流程与启动守卫提示未说明这一点。 | `framework/configstore/sqlite.go:65-71`；`framework/configstore/postgres.go:125-135`；`transports/celer-route-http/lib/config.go:1070-1075,5235-5242`；`transports/celer-route-http/server/server.go:3033-3043`；`cmd/admin/admin_reencrypt.go:26-30,83-87,116-118`；`cmd/admin/main.go:130-136` | 运营者无法确定「重启是否已经迁移」「--dry-run 计数是否还有意义」；对需要变更窗口/审批的团队，启动时隐式发生全表重写与加密，没有 dry-run/确认；文档化的升级流程与真实行为不一致，降低安全操作可信度。 | P1 |
| T2 | **存量风险提示只挂在单个页面，缺少团队上下文与全局入口**：`UnsafeTeamKeysBanner` 只出现在 `/workspace/config/api-keys`；团队详情（团队共享密钥/模板配置所在处）没有风险提示或入口；侧栏/导航/首页/命令面板没有风险计数徽标；横幅只显示 5 条且没有按团队过滤/分页 UI。 | `ui/app/workspace/config/api-keys/page.tsx:140`（唯一挂载点）；`ui/app/workspace/governance/teams/$teamId/views/teamBudgetSection.tsx` 等团队详情无 unsafe 组件；`ui/hooks/useNavItems.tsx` 无风险提示；`unsafeTeamKeysBanner.tsx:16,61-63` | 运营者在团队页治理共享套餐（最相关场景）看不到风险；存量风险键较多时只能靠 API 或逐页翻列表排查，告警入口容易被忽略。 | P2 |
| T3 | **安全设置 IA 与「安全运营」目标不匹配**：安全页只承载 dashboard 密码、推理鉴权、allow_direct_keys、CORS/headers/路由白名单；没有静态加密状态、成员会话/设备管理、不安全团队密钥入口、凭证轮换记录/审计入口；也没有把「部署期 config.json 安全字段」与「运行期可改设置」区分说明。 | `ui/app/workspace/config/views/securityView.tsx:220-430`；`ui/app/workspace/config/security/page.tsx:1-8`；`ui/lib/store/apis/baseApi.ts:199`（AuditLogs 无 OSS 端点）；`transports/celer-route-http/handlers/config.go:117-213` | 管理员没有「一眼看清当前实例安全状态」的落点；关键安全面板分散在 providers / api-keys / 命令行日志中，需要记多个入口与命令。 | P2 |

### 4. 骨架层（Skeleton）— 交互、状态、错误处理与核心安全机制

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| K1 | **MCP 与部分后台 goroutine 仍无 panic recover，与「全链路 recover」承诺不符**：commit 4b7e8178 只补了 `core/bifrost` provider worker、部分 provider SSE 与 HTTP `RecoverMiddleware`；`core/mcp` 的启动连接、连接检查器重连、toolmanager 后台重连、agent 并行工具执行、codemode 执行 goroutine 都没有 recover；`core/providers/utils/stream.go` 转发/排空 goroutine 与 `server.go` 的 `FetchAndStoreLiveForKey` 两个 goroutine 也没有 recover。 | `core/mcp/mcp.go:262`；`core/mcp/connectionchecker.go:229`；`core/mcp/toolmanager.go:1019-1041`；`core/mcp/agent.go:292-306`；`core/mcp/codemode/starlark/executecode.go:343`；`core/providers/utils/stream.go:47,59`；`transports/celer-route-http/server/server.go:1932,1966`；对比 `git show 4b7e8178` 文件清单与 `transports/celer-route-http/handlers/middlewares.go:52-70` | 子 goroutine 的 panic 不会被请求级 `RecoverMiddleware` 捕获，会直接终止整个网关进程；MCP tool 执行/健康检查/凭证轮换触发的后台刷新都可能成为全站不可用入口。 | P1 |
| K2 | **成员会话撤销生命周期不完整：重置密码/停用/重新启用会绕过会话失效**：`AcceptInvitationTx`（既用于首次接受也用于管理员重置密码令牌）更新 `password_hash` 与 `status=active`，但同一事务不删除该用户既有 member 会话；`disableUser` 只改 `status=disabled` 不删会话（中间件靠 `IsActive()` 临时拦住，重新启用后旧 cookie 立即复活）；重置令牌也不拒绝 disabled 用户并会将其重新激活。只有成员自助改密和 `logout-all` 会删除 `sessions.user_id` 匹配的 member 会话。 | `framework/configstore/rdb.go:6913-6925`；`transports/celer-route-http/handlers/usermanagement.go:227-248,278-330`；`transports/celer-route-http/handlers/member_auth.go:147-170`；`transports/celer-route-http/handlers/memberaccount.go:177-190`；`framework/configstore/tables/user.go:96-98` | 管理员重置密码（或停用后再重新启用）后，被窃取的旧会话仍可继续访问成员门户（最长 30 天）；重置链接会把已停用账号静默恢复为 active，与「停用即冻结」的预期冲突；离职/失陷响应不彻底。 | P1 |
| K3 | **不安全团队密钥横幅失败/加载态被静默吞掉，且没有完整列表状态**：`useGetUnsafeTeamVirtualKeysQuery` 未取 `error/isError`；加载中或请求失败时 `isLoading || rows.length===0` 直接 `return null`；后端异常/401（若权限收紧）会被呈现为「没有不安全密钥」。 | `ui/app/workspace/virtual-keys/views/unsafeTeamKeysBanner.tsx:16-19,61-63`；`ui/lib/store/apis/governanceApi.ts:95-107` | 接口失败时运营者误以为风险清零；加载态没有占位；也没有加载更多/查看全部，状态不完整。 | P2 |
| K4 | **Provider 轮换的成功反馈只代表「值已写库」，失败/未验证状态被吞**：`rotateProviderKey` 调 `modelsManager.OnKeyUpdated` 失败仅 `logger.Warn` 后仍返回 200；前端 toast 固定成功，不展示新凭证是否通过上游校验、也不自动触发一次验证/测试。旧凭证「立即失效」只在文案中以「关联密钥立即使用新凭证」间接表达。 | `transports/celer-route-http/handlers/provider_keys.go:515-534`；`ui/app/workspace/providers/$id/views/KeysTab.tsx:244-254`；`ui/lib/store/apis/providersApi.ts:304-325`；`ui/locales/en/providers.json:302-313` | 新凭证拼错或过期时用户仍收到成功提示，轮换前后状态不可信；旧值是否立即吊销/能否回滚没有明确说法。 | P2 |
| K5 | **管理员与成员会话 cookie 的 `Secure` 判定漏掉直连 TLS**：登录与成员登录 cookie 只在 `X-Forwarded-Proto: https` 时设置 `Secure`，而同一代码库的 `SecurityHeadersMiddleware` 同时检查 `ctx.IsTLS()`；直连 TLS（无反向代理头）部署下 cookie 不带 `Secure`。 | `transports/celer-route-http/handlers/session.go:161-165`；`transports/celer-route-http/handlers/member_auth.go:193-197`；`transports/celer-route-http/handlers/middlewares.go:43-46` | 直连 HTTPS 部署的会话 cookie 可能被浏览器在 HTTP 降级请求中发送，削弱会话保护；与项目安全头策略不一致。 | P2 |

### 5. 表现层（Surface）— 文案、视觉语义、i18n 与文档同步

| ID | 缺口 / 问题 | 证据 | 影响 | 严重度 |
|---|---|---|---|---|
| V1 | **官网文档缺目标 5 安全主题，且现有认证文档包含事实错误**：`website/docs` 没有加密/`encryption_key`/`encryption_salt`/`allow_plaintext_storage`/re-encrypt、provider key 轮换、成员登录/邀请/密码/会话、unsafe-team-keys 的任何页面；`dashboard-auth.mdx` 说管理员密码用「Argon2id 哈希」，代码实际用 bcrypt（`encrypt.Hash`）；把管理面认证简化为「HTTP Basic」，实际还有 cookie/Bearer/temp token；部署文档配置示例不含必配的加密字段，新用户按文档启动直接失败。 | `website/docs/**`（仅 14 个 mdx，`sidebars.js:9-23` 无安全专题）；`website/docs/features/dashboard-auth.mdx:11,18`；`framework/encrypt/encrypt.go:167-174`（bcrypt）；`transports/celer-route-http/handlers/middlewares.go:1126-1330`；`website/docs/deployment/{binary,sqlite,postgres}.mdx` | 运营者缺少权威安全操作手册，且现有文档给出错误的密码存储/认证事实；按文档部署会在启动守卫处卡住，只能回头猜配置。 | P2 |
| V2 | **加密/轮换相关文案含内部阶段代号、错误数值与过期流程**：`config.schema.json` 面向用户却出现 `Phase 6 / D9`、`Phase 7 / G7 (C-1)`；`encryption_salt` 报错写「minimum is 16 bytes (256 bits)」——16 bytes 是 128 bits；`allow_plaintext_storage` 注释/测试注释声称 config.json 覆盖 env，而实际实现与测试断言是 env 覆盖 config；`admin re-encrypt` 帮助仍写「设 allow_plaintext → 导出明文备份 → 移除 opt-in → 设 key → dry-run → confirm」的旧流程（导出明文备份没有给出具体命令）。轮换文案未说明旧凭证立即失效/env 引用会被替换。 | `transports/config.schema.json:53-62`；`transports/celer-route-http/lib/config.go:5203-5204,5131-5155`；`transports/celer-route-http/lib/config_test.go:21515-21533`（注释与断言相反）；`cmd/admin/main.go:130-136`；`ui/locales/en/providers.json:302-313` | 运营者被内部代号、错误位长和自相矛盾的优先级说明误导；照旧流程准备「明文备份」没有可执行路径；轮换后果（旧值失效/引用被替换）表述不完整。 | P2 |
| V3 | **危险状态被渲染成「成功」绿色徽标**：虚拟密钥详情 Sheet 对 `allow_all_keys` 无条件显示 `Badge variant="success"`（「All keys / 全部密钥」），即使该 VK 属于团队、正处于不安全状态；与页面顶部琥珀色风险横幅语义相反。 | `ui/app/workspace/virtual-keys/views/virtualKeyDetailsSheet.tsx:308-314`；`ui/app/workspace/virtual-keys/views/unsafeTeamKeysBanner.tsx:24-30` | 管理员打开被警告的团队密钥，却看到绿色「成功」徽标，会低估风险；修复前后无法通过视觉区分安全/不安全。 | P2 |
| V4 | **新增安全端点的错误与守卫提示仍是英文技术文案，直接暴露到中文 UI**：provider 轮换的 400/404（`value is required`、`new value must differ...`、`rotation requires the new credential in plaintext`）、成员密码/邀请错误、启动守卫长句与 CLI unsupported mode 提示均为英文，前端只做 `getErrorMessage` 原文 toast/展示；启动守卫不提供分步中文/文档链接，也不提示 `--dry-run`。 | `transports/celer-route-http/handlers/provider_keys.go:459-496`；`framework/configstore/errors.go:61-81`；`transports/celer-route-http/handlers/invitations.go:576-580`；`ui/lib/store/apis/baseApi.ts:254-279`；`ui/app/workspace/providers/$id/views/KeysTab.tsx:251-253` | 中文运营者排查配置/启动错误需理解英文数据库与内部提示；错误提示缺少下一步动作（尤其是启动失败场景）。 | P2 |

---

## 二、严重度汇总

| 严重度 | 数量 | 条目 |
|---|---|---|
| P0 | 1 | S3 |
| P1 | 8 | S1、S2、S4、R1、R2、T1、K1、K2 |
| P2 | 15 | S5、S6、R3、R4、R5、R6、T2、T3、K3、K4、K5、V1、V2、V3、V4 |

---

## 三、与其它目标的依赖 / 重叠提示

- **目标 1（身份与成员体系）**：
  - 成员会话、邀请/重置密码令牌、`/invite/$token`、`sessions.user_id`、成员停用/重新启用都是目标 1 的实现；S4/K2 的密码策略与会话撤销修复直接改 `invitations.go`、`AcceptInvitationTx`、`usermanagement.go`、`memberaccount.go`，不要另建第二套密码校验或会话表，复用 `framework/auth.GetPasswordPolicyFailures` 与 `DeleteMemberSessionsByUserID`。
  - 旧成员会话（`sessions.user_id IS NULL`）无法按用户撤销的兼容边界已在 status 地雷 #10 记录；修复时沿用「旧行自然过期」并明确文案/发布说明，不新增迁移默认。
  - 管理端会话与成员会话隔离、401 分流已到位；不要把成员安全面板塞进 admin `/login` 流程，保持 `/member/*` 与 `/api/member/*` 边界。
- **目标 2（团队共享套餐）**：
  - R1 是 goal-2 明确留给目标 5 的 R9（`docs/team/analysis/goal-2-team-quota.md`、`status.md:102`）；裁剪 201 响应对齐现有 `memberVirtualKeySecretView` 与 UI `MemberVirtualKeyCreated` 类型，不新增字段，也不影响列表已裁剪的契约。
  - R2/T2 的 unsafe 横幅修复应复用 `VirtualKeySheet` 编辑态与既有 `GET /api/governance/virtual-keys/unsafe-team-keys` 的 `team_id/offset/note`，并在团队详情的「共享密钥」区域挂只读提示；不要新建「批量自动修复」端点（原始设计明确刻意不提供批量写）。
  - 成员自助 VK 轮换/停用已有归属校验与一次性展示（`membervirtualkeys.go:265-360`），安全面只需补审计与测试，不要重复实现。
- **目标 3（分账闭环）**：
  - 对账 apply 的事务与重复 409 已具备；加密/凭证轮换修复影响 configstore 的所有敏感列（`config_keys`、VK value、sessions、OAuth、plugin 等），改加密逻辑/文案时要同时跑对账相关 configstore 测试，避免误伤定价/对账行。
  - README/status 里「团队 owner 标准账单只读视图」仍留给目标 5 一起评审；本报告默认**不纳入**（与安全主线无关，避免范围膨胀），列在「待用户决策」默认延后。
- **目标 4（告警闭环）**：
  - Webhook endpoint 已有 `rotate-secret` 与 `allow_private_network`；目标 5 不应新增 Slack/SMTP 或自由 URL 通道，也不破坏既有 webhook 事件订阅/SSRF 保护。
  - 若后续开放成员/团队 owner 告警可见性，需复用成员会话并按目标 5 信息边界裁剪（不暴露 provider key / 实际成本明细）；本报告不新增成员端告警视图。
- **目标 5 内部重叠**：S3（脱敏）与 V2/V4（文案）共享 `core/schemas/secretvar.go`；K1 与 R5 同在 `core/mcp`；T1 与 S1/S2 同在加密启动/CLI 路径；修复时应按「加密状态/引导」「凭证轮换」「成员响应与密码/会话」「panic/SSRF」分批提交，避免混改。
- **与 `core/` provider-harness 的关系**：
  - 本目标改动集中在 `core/schemas`（SecretVar 格式化）、`framework/configstore`、`framework/encrypt`、`core/mcp`、`core/network`、`cmd/admin`、`transports/celer-route-http`、`ui/`；若 SecretVar 脱敏修复与 MCP panic recovery 不改变任何 provider 请求/响应 wire 行为，按规则**显式豁免** provider-harness 用例并在计划/PR 写明理由；若同时触碰 provider 错误文案/SSRF 响应体，则需补对应 harness 用例。管理员 API（provider key rotate / unsafe-team-keys）不属于 provider wire harness。

---

## 四、建议的本目标范围

### P0（必须完成，否则目标 5 核心安全承诺不成立）

1. **修复 `SecretVar` 调试打印脱敏（S3）**
   - 让 `fmt` 的 `%v/%+v/%#v/%s` 对 `SecretVar` 值与 `*SecretVar` 都输出脱敏形式（优先实现 `fmt.Formatter` 或调整 `String()`/`GoString()` 组合，保留 `GetValue()` 供内部取明文；不要破坏需要原始值的内部调用）。
   - 补 Go 测试：`fmt.Sprintf` 各 verb 对值/指针/嵌套结构（含 `schemas.Key`、`ProviderConfig`）均不含明文；同时覆盖短值、env/vault ref、Redacted/FullyRedacted。

### P1（主流程可用性与安全闭环）

2. **加密运营可见性与启动引导（S1 + T3 最小面）**
   - 在现有 `GET /api/config` 响应中**additive**返回只读加密姿态（由运行时 `encrypt.IsEnabled()`、`AllowPlaintextStorage()`、`State().CustomKey != nil` 与 `CountPlaintextRows` 推导，不含密钥/salt 内容）；安全设置页新增「存储加密」卡片 + 明文模式/存在明文行时的警示条，并提供 `admin re-encrypt --dry-run/--confirm` 与部署文档链接。
   - 不新增 config/env 字段或开关；同步更新 `docs/team/README.md`、`website` 部署文档，明确首次启动前必须配置 `encryption_key` 或显式 opt-in。
3. **加密 key/salt 不可逆语义护栏与文档（S2 + V2）**
   - 本目标不实现 `rotate-key`（保持 reserved 并给出明确提示）；在 `config.schema.json`、文档、CLI help 明示：设置自定义 `encryption_salt` 后不可更换（更换会使既有 `salt_version=1` 密文不可解）；修正 16 bytes=128 bits 的报错文案与内部阶段代号。
   - 若产品确需轮换，另立 additive 迁移/元数据评审（例如持久化 salt 标识列表与 key version），不把兼容/回退做成配置开关。
4. **成员创建 VK 201 响应裁剪（R1 / R9）**
   - `createVirtualKey` 改为返回 `memberVirtualKeySecretView`（一次性 `value` + 基础归属字段），不再返回完整 `TableVirtualKey`/`provider_configs`/`keys`；同步更新 UI 类型与回归测试（验证响应不含 provider key 元数据、仍含一次性 value）。
   - 作为安全修复在发布说明中标注 201 响应收窄（admin API 仍可查 provider 元数据）。
5. **存量 `allow_all_keys` 团队密钥修复闭环（R2 + T2/K3/V3 最小面）**
   - 横幅「打开密钥」直接进入编辑 Sheet（或详情 Sheet 增加明确 Edit 入口并回显修复指引）；详情中对团队归属 VK 的 `allow_all_keys` 显示警告态而非绿色 success；横幅请求失败显示错误态，支持查看全部（复用 `limit/offset/team_id` 与 `note`）；在团队详情共享密钥区展示同源只读风险提示。
   - 复用现有 VK 更新端点与陈旧 UI 组件，不提供批量自动修复。
6. **成员密码策略与会话撤销对齐（S4 + K2）**
   - 成员邀请接受、管理员重置密码令牌接受、成员改密统一复用 `framework/auth.GetPasswordPolicyFailures` + UI 同一套校验（12 位+大小写/数字/特殊字符），后端先校验再 hash；旧密码继续可登录，只约束新设置。
   - 密码重置接受事务内撤销该用户既有 member 会话；停用用户时撤销 member 会话；重置令牌不以「重新激活 disabled」作为默认副作用（或管理员明确确认）；旧 NULL `user_id` 会话保留自然过期并在文档标注。
   - 补 handler/configstore 回归测试（弱密码 400、重置后旧会话 401、停用后旧会话失效、重新启用不复活）。
7. **MCP/后台 goroutine panic 恢复（K1）**
   - 为 `core/mcp` 五个 goroutine（启动连接、连接检查器重连、toolmanager 后台重连、agent 并行工具执行、codemode）与 `utils/stream.go`、`server.FetchAndStoreLiveForKey` 的 goroutine 增加 recover + 堆栈日志 + 必要的错误回传/channel 收尾；注意 recover 放 goroutine 最外层，避免关闭 channel 二次 panic。
   - 补最小可复现的 panic 恢复测试（或至少 helper 单测）与 local 运行时冒烟。
8. **Provider 凭证轮换体验加固（R3 + R4/K4 最小面）**
   - KeysTab 展示凭证来源（plain/env/vault）与 `config_hash` 同步提示；轮换 Dialog 明确「新凭证将写入存储（替换 env/vault 引用）」与「旧凭证立即失效」；有 `config_hash` 时展示 `ConfigSyncAlert`。
   - 后端轮换响应保留脱敏结果；将 `OnKeyUpdated` 失败/模型刷新失败作为可感知的 warning/结果返回（不静默成功），前端成功 toast 表述「已写入，正在/已完成模型刷新」；不新增配置字段。
9. **`re-encrypt` 流程与文档一致性（T1 + V2）**
   - 默认保留启动时自动迁移行为（避免破坏现有升级路径），但把 `cmd/admin` help、README、启动守卫错误、`config.schema.json` 对齐为真实行为：说明「配置 key 后重启会自动批量加密；`admin re-encrypt --dry-run/--confirm` 用于离线/受控迁移与计数核对」；修掉注释与 `TestInitEncryption_PlaintextPolicyPrecedence` 注释/实现矛盾（明确 env 覆盖配置的既有行为并写进 schema 文案），不改变已测试行为。

### P2（打磨项，可并行或独立小 PR）

- **V1**：同步官网文档——新增/补齐「静态加密与 `re-encrypt`」「Provider 凭证轮换」「成员登录/邀请/密码/会话」「存量 `allow_all_keys` 排查」页面；修正 `dashboard-auth.mdx` 的哈希算法（bcrypt）与认证方式（cookie/Bearer，非仅 HTTP Basic）；部署文档加入 `encryption_key`/`allow_plaintext_storage` 必配说明。
- **R5**：在 MCP 配置错误提示与文档中说明严格 SSRF 阻断与内网路径；**默认不新增 `allow_private_network` 配置字段**（若后续必须，按 schema 唯一事实来源规则另立 additive 变更）。
- **S5/R4**：为成员自助轮换/停用 VK、管理员重置密码、停用用户、角色变更补统一的 actor 日志字段（复用 `adminUserIDFromContext`/`resolveOperator` 风格）；持久化审计表/审计中心默认留待 additive 迁移评审；若新增，写明字段/表与保留策略。
- **K5**：admin/member 登录 cookie 的 `Secure` 判定与 `SecurityHeadersMiddleware` 统一，补 `ctx.IsTLS()`；补 Set-Cookie 测试。
- **S6**：登录防爆破/2FA/多管理员默认不在本目标实现（避免新增配置面）；先以 README/部署文档建议反代限流/网络隔离并记录为后续安全基线决策；若要实现，优先复用现有 auth/session 表与 UI 流程并单独立项。
- **R6**：补 UI vitest（provider rotate 对话框、unsafe 横幅渲染/错误态/跳转/Edit、安全页加密状态）、E2E smoke（provider rotate、unsafe 修复路径、安全页明文警示）、Go 回归（GoString、会话撤销、密码策略、MCP recover、salt 换值不可解）；明确 provider-harness 豁免理由。
- **V3/V4**：修正危险态徽标色语义，统一新安全端点中文错误/提示与下一步动作；消除 schema 内部阶段代号。

---

## 五、自主决策记录（待用户决策清单默认值）

> 以下为「待用户决策清单」的推荐默认值；计划制定者可直接采用，无需再次阻塞提问。

| 决策项 | 推荐默认值 | 兼容性 / 影响 |
|---|---|---|
| **配置面增量** | **不新增 `config.json` 字段、`BIFROST_*` 环境变量、feature flag 或兼容开关**。加密姿态通过既有 `GET /api/config` 的 additive 只读响应字段暴露（由运行时 `encrypt.IsEnabled()`/`AllowPlaintextStorage()`/salt 状态推导，不返回密钥/salt 值）；仅修订既有 `encryption_key`/`encryption_salt`/`allow_plaintext_storage` 的 schema 文案（`transports/config.schema.json:53-62`）并保持字段名/类型/default 不变（`encryption_salt: string` 无默认；`allow_plaintext_storage: boolean` 默认 false）。**不配置后果**：无 `encryption_key` 且 `allow_plaintext_storage=false` 时服务拒绝启动（现状）；显式 opt-in true 则明文存储并打警告（现状）。与现有字段关系：`encryption_key` 与 `BIFROST_ENCRYPTION_KEY`、`setup_token`/`BIFROST_SETUP_TOKEN` 的引用方式不变；`allow_plaintext_storage` 当前实际为 env 覆盖 config（测试锁定），默认保持该行为不再反转，并在 schema/文档明确优先级；`encryption_salt` 继续 config 优先于 env。 | 不扩大配置面；additive API 字段向后兼容旧 UI/客户端；不引入回退/行为开关。 |
| **存储/迁移变更** | **默认零新增迁移**：复用现有 `sessions.user_id`、`config_keys.config_hash`、`encryption_status`、`governance_virtual_keys` 等列与表；不新增审计表、不新增 salt 元数据表。若后续要做 key/salt 轮换或持久化审计，另立 additive 迁移评审，不在本目标默认实施。 | 无 schema 破坏；旧数据/旧会话继续兼容（NULL `user_id` 旧成员会话自然过期，文档标注）。 |
| **加密行为（re-encrypt / salt）** | ① **保留现有启动自动加密行为**（新建/打开 config store 时 `EncryptPlaintextRows` 自动迁移），避免破坏现有升级路径；只修正 CLI/README/启动守卫/schema 文案，使其与真实行为一致。② `rotate-key` 保持 reserved/unsupported，**本目标不实现 key/salt 轮换**；schema/CLI/文档明确自定义 salt 设置后不可更换（换 salt 会让旧 `salt_version=1` 行不可解），并修正「16 bytes=256 bits」→「16 bytes=128 bits/推荐 32 bytes」的文案。③ 启动守卫提示补充 `--dry-run`、自动迁移说明与文档链接，不改变守卫拒绝条件。 | 不破坏依赖「配置 key 重启即迁移」的部署；避免运营者误换 salt 造成不可逆数据不可读；轮换能力缺口在文档中诚实标注。 |
| **API 兼容性** | ① `POST /api/member/virtual-keys` 201 响应**收窄**为 `memberVirtualKeySecretView`（一次性 `value` + 基础字段），移除 `provider_configs/keys` 元数据——这是目标 5 安全修复（R9），UI 已按裁剪 shape 消费，发布说明标注；admin API 保持原样。② 其余安全端点保持 shape 不变，仅做 additive 响应字段（如轮换 warning/健康状态/加密姿态）与错误文案本地化。③ 密码策略收紧只影响新设置密码，既有 bcrypt hash 继续验证；重置/停用撤销旧会话属于有意行为变更，发布说明标注。④ 加密姿态字段为 additive，旧客户端忽略即可。 | 最小破坏性；成员 201 收窄是唯一需要显式公告的响应变化，原因是跨团队 provider key 元数据泄露边界。 |
| **成员密码与会话策略** | 成员邀请/重置/改密统一采用与管理员相同的 `GetPasswordPolicyFailures`（12 位 + 大小写 + 数字 + 特殊字符）并在后端强制校验；UI 复用同一校验文案。重置密码接受/管理员重置令牌、停用用户时撤销该用户 member 会话；停用/重置令牌默认不静默激活 disabled 用户（如管理员确需恢复需显式重新启用）；旧 `sessions.user_id IS NULL` 行自然过期并在文档/发布说明标注。 | 无需新增配置/迁移；仅收紧新凭证安全基线，旧登录不受影响；修复失陷响应缺口。 |
| **unsafe-team-keys 修复交互** | 不新增批量自动修复端点；横幅「打开密钥」直接打开编辑 Sheet（或在只读详情 Sheet 增加 Edit 按钮）；详情 Sheet 对属于团队的 `allow_all_keys=true` 显示警告态而非成功绿色徽标；横幅支持错误态、查看全部（复用 `limit/offset/team_id`）并在团队详情共享密钥区增加只读风险提示；保留「逐键显式选择」的人工确认语义。 | 复用现有 API 与表单，无新配置/迁移；保持「不冒然批量改写导致误停业务」的设计取舍。 |
| **Provider 凭证轮换来源与审计** | 轮换默认接受粘贴新值并落库，但 UI 展示 `value.type/ref` 来源、`config_hash` 同步提示与明确后果文案（替换 env/vault 引用、旧值立即失效）；后端不新增配置开关；轮换不自动回滚（原值无法恢复，符合安全语义）。`OnKeyUpdated` 失败/刷新结果以 warning/结果字段暴露给前端，不再静默成功。轮换历史本目标只强化结构化进程日志（含 actor/key/provider/时间）并覆盖成员自助动作，不新增审计表/中心；持久化审计留 additive 迁移评审。 | 不扩配置面；避免 env/vault 引用被静默破坏的意外；审计可见性提升但无 schema 变更。 |
| **MCP SSRF / panic recovery** | ① Panic recovery：直接给现有 MCP/后台 goroutine 外层加 recover + 日志 + 清理，不新增配置。② SSRF：**本轮不新增 MCP `allow_private_network` 配置字段**，保持严格阻断；在 MCP 错误提示/文档说明严格阻断与代理/allowlist 运维路径。若后续确需内网 HTTP/SSE MCP，须按 `transports/config.schema.json` 唯一事实来源新增 additive 字段：路径 `mcp.client_configs[].allow_private_network`，类型 `boolean`，默认 `false`，不配置后果=保持当前严格阻断（loopback/私有/CGNAT/link-local 全拒绝），与 provider/webhook 的 `allow_private_network` 同名语义对齐（link-local/元数据始终阻断），并同步后端 struct、UI zod/表单与文档；仅在评审通过后实施。 | 本轮不扩大安全面与配置面；若未来新增字段，字段名/类型/默认/后果/关系已明确，可直接走 schema 变更。 |
| **认证基线（2FA/登录限流/多管理员）** | **本目标不实现 2FA、登录失败锁定/限流、多管理员 RBAC；也不新增配置项**。先在文档建议部署层反代限流/网络隔离，并将「成员/管理员统一认证基线」列为后续独立安全立项；本目标只做密码策略对齐与会话撤销修复。 | 避免引入新配置/env 与较大 auth 架构变更；不阻塞目标 1-4。 |
| **范围取舍** | 纳入：S3、S1/S2、S4/K2、R1、R2、K1、T1 及相关文档/测试。延后：持久化审计中心、key/salt 轮换工具、MCP 内网放行字段、2FA/登录限流、团队 owner 标准账单只读视图（README 提到的目标 3 延后项，与安全主线无关）、成员端告警/团队 owner 告警中心（目标 4 已延后）。 | 保持目标 5 聚焦「安全可用性 + 可理解性 + 不回退」，不把后续功能需求塞入安全加固。 |
| **运行时验证环境** | 统一 `local` + `prepare_env`；环境生命周期只通过 `.pg/skills/src/runtime/bin/pg-invoke-hook.py`（`stop`/`start`/`health_check`），任务 session 复用同一 ID（keyword 建议 `goal5-security`）；不新增环境变量，不直接执行 `.pg/hooks/*.sh`。`prepare_env` 有意设置 `allow_plaintext_storage=true`，运行时冒烟应验证安全页正确显示「明文模式」警示与引导；加密开启/守卫/salt 行为复用现有 Go 测试与 CLI `--dry-run` 对临时 SQLite 验证（不改 prepare_env 默认，不新增环境）。 | 与 AGENTS/README 约定一致；不污染其他环境；覆盖 UI 可见警示与后端守卫两条路径。 |
| **测试与 provider harness** | 修改集中在 `framework/configstore`、`framework/encrypt`、`cmd/admin`、`core/schemas`、`core/mcp`、`transports/celer-route-http`、`ui/`。若 SecretVar 脱敏与 MCP recover 不改变 provider 推理 wire 行为，按规则**显式豁免** provider-harness 用例并在计划/PR 说明；若错误文案/SSRF 响应改动触碰 provider wire，则补 harness 用例。验证覆盖：Go（SecretVar fmt、会话撤销/密码策略、provider rotate、unsafe endpoint、encrypt/salt、MCP recover）、UI vitest（rotate/unsafe/安全页加密态）、E2E smoke（轮换、unsafe 修复路径、加密明文警示）、文档/配置 schema 校验。 | 复用现有 fixture/CI；不新增测试基础设施；安全回归以红绿测试固化。 |
