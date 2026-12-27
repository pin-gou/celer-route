# celer-route

> 基于 Bifrost 裁剪的个人 LLM 接口网关，统一主流 LLM 提供商为 OpenAI 兼容 API。你只需学会一套 API，就能在不同提供商/模型间自由切换、组合、路由。

## 主要功能

- **多提供商统一接入** — 一套 API 访问 OpenAI、Anthropic、AWS Bedrock、Google Gemini、Azure、Cohere、Mistral、Ollama、Groq、DeepSeek、Fireworks 等主流提供商，每个提供商独立 worker 池与队列，单点故障不级联
- **Web 管理界面** — 仪表盘实时监控请求量 / 延迟 / Token 用量，提供请求日志查询与详情追溯，支持中文 / 英文界面
- **智能路由** — 路由规则与权重路由，支持自动故障转移和跨 API Key 负载均衡，一台网关串联所有模型
- **插件系统** — 提供商冷却、语义缓存、请求日志、模拟响应、提示词管理、RTK 上下文压缩等插件按需启停，扩展灵活
- **多 SDK 兼容** — OpenAI / Anthropic / Bedrock / GenAI / LangChain / Cohere / LiteLLM / PydanticAI / Cursor 全兼容，drop-in 替换，无需改一行客户端代码
- **流式响应** — SSE 流式全支持，按 chunk 空闲超时而非整请求超时，长对话不卡死；框架层积累器支持流中 pause / resume
- **虚拟密钥治理** — 虚拟 Key / 团队 / 客户 / 预算 / 限流 / RBAC 全链路治理，每请求鉴权审计
- **团队 owner 工作台与成员邀请收件箱** — 团队 owner/admin 在成员门户内管理本团队成员、邀请、申请审批（join_team/add_vk）与模型策略，非成员/跨团队 404 折叠，最后一名 owner 守卫与平台管理员边界保持；被邀请邮箱已有 active 账号时会收到站内通知，成员可在 `/member/invitations` 收件箱直接接受/拒绝（接受无需重输密码、不撤销既有会话），跨邮箱/不存在统一 404 折叠且不暴露邀请 token
- **持久化审计中心** — 安全敏感写操作写入 append-only `audit_logs`（白名单脱敏、不含密钥/令牌/密码），管理端 `/workspace/audit` 与 `/api/audit-logs` 支持按动作/操作者/目标/团队/时间窗查询
- **多管理员 RBAC 与登录安全** — `admin_users` 多管理员账号（platform-admin / operator / finance / auditor 集中式 RBAC）、兼容旧 AuthConfig 单管理员、管理员与成员登录失败限流、`/workspace/admin-users` 账号管理、`/workspace/sessions` 个人改密/管理员 TOTP 2FA/会话列表与即时撤销（legacy 管理员全权限；不做 SSO/成员 2FA）
- **双数据库后端** — 同一镜像同时支持 SQLite（单机零依赖）与 PostgreSQL（生产 HA），部署时通过 config.json 切换

## Quick Start

```bash
# 拉取并启动服务
docker pull ghcr.io/pin-gou/celer-route:latest
docker run -d \
  --name celer-route \
  --restart unless-stopped \
  --user 0:0 \
  -p 8080:8080 \
  -v ~/celer-route-data:/app/data \
  ghcr.io/pin-gou/celer-route:latest

# 打开 Web 界面，按引导完成配置
open http://localhost:8080

# 调用 API
curl http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "openai/gpt-4o-mini",
    "messages": [{"role": "user", "content": "你好"}]
  }'
```

> 提示：首次启动后先到 Web UI 配置你的 Provider API Key，再调用路由。

## License

Apache 2.0
