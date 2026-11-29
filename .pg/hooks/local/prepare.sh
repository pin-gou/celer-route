#!/usr/bin/env bash
# local environment prepare_env hook: 启动 celer-route 实例，用 fixture 数据初始化，然后关闭
set -uo pipefail
# .pg/hooks/local → ../../skills = .pg/skills（hook-helpers.sh 就在 src/runtime/lib 下）
SELF_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../skills" && pwd)"
export PG_SKILLS_PATH="${PG_SKILLS_PATH:-$SELF_DIR}"
# 手工执行（未经 pg-invoke-hook.py 注入 PG_SKILLS_PATH）时，路径错会让下面所有
# pg_* 助手变成 "command not found"，脚本却继续跑完并「看起来成功」，最后的症状
# 就是 provider/key 全空。这里直接 fail-fast。
if [[ ! -f "$PG_SKILLS_PATH/src/runtime/lib/hook-helpers.sh" ]]; then
    echo "ERROR: hook-helpers.sh not found under PG_SKILLS_PATH=$PG_SKILLS_PATH" >&2
    echo "       请通过 .pg/skills/src/runtime/bin/pg-invoke-hook.py 调用本 hook" >&2
    exit 1
fi
source "$PG_SKILLS_PATH/src/runtime/lib/hook-helpers.sh"
trap 'pg_fail_on_error $? $LINENO' ERR

HOOK_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"       # .pg/hooks/local/
PARENT_HOOK_DIR="$(cd "$HOOK_DIR/.." && pwd)"                 # .pg/hooks/
PROJECT_ROOT="$(cd "$HOOK_DIR/../../.." && pwd)"               # 项目根
START_TIME=$(date +%s)
if [[ -f "$PARENT_HOOK_DIR/lib/common.sh" ]]; then
    source "$PARENT_HOOK_DIR/lib/common.sh"
    pg_resolve_paths
fi
mkdir -p "$LOG_DIR" "$PID_DIR"

LOCAL_DIR="$HOOK_DIR"
DATA_DIR="$LOCAL_DIR/data"
FIXTURE_DIR="$LOCAL_DIR/fixature"
BIFROST_BIN="${BIFROST_BIN:-$PROJECT_ROOT/tmp/celer-route-http}"
PORT="${BIFROST_PREPARE_PORT:-9080}"
HOST="localhost"

echo "=== prepare_env: 初始化 local 环境 ==="
echo "  data dir: $DATA_DIR"
echo "  fixture:  $FIXTURE_DIR"
echo "  port:     $PORT"
echo "  binary:   $BIFROST_BIN"

mkdir -p "$DATA_DIR"

# 构建 UI 产物（如缺失，供 go:embed 使用）
if [[ ! -d "$PROJECT_ROOT/transports/celer-route-http/ui" ]]; then
    echo "构建 UI 产物..."
    if [[ ! -d "$PROJECT_ROOT/ui/node_modules" ]]; then
        echo "  → 安装 UI 依赖..."
        (cd "$PROJECT_ROOT/ui" && npm ci --prefer-offline) || {
            echo "WARN: 安装 UI 依赖失败，尝试创建空 UI 目录以继续构建"
            mkdir -p "$PROJECT_ROOT/transports/celer-route-http/ui"
        }
    fi
    if [[ -d "$PROJECT_ROOT/ui/node_modules" ]]; then
        (cd "$PROJECT_ROOT/ui" && npm run build && npm run copy-build) || {
            echo "WARN: UI 构建失败，尝试创建空 UI 目录以继续构建"
            mkdir -p "$PROJECT_ROOT/transports/celer-route-http/ui"
        }
    fi
    if [[ -d "$PROJECT_ROOT/transports/celer-route-http/ui" ]]; then
        echo "  → UI 产物就绪"
    fi
fi

# 构建 celer-route-http binary（如缺失）
if [[ ! -x "$BIFROST_BIN" ]]; then
    echo "构建 celer-route-http binary..."
    # 确保 Go workspace 存在（跨模块引用需要）
    if [[ ! -f "$PROJECT_ROOT/go.work" ]]; then
        (cd "$PROJECT_ROOT" && make setup-workspace >/dev/null 2>&1) || true
    fi
    (cd "$PROJECT_ROOT/transports/celer-route-http" && go build -ldflags="-w -s" -o "$BIFROST_BIN" .) || {
        pg_fail --category=dependency_not_ready --code=PG-E-0800 \
            --message="celer-route-http 构建失败" \
            --hint="Run 'make setup-workspace && make build LOCAL=1' in project root" \
            --agent-recoverable=true
    }
fi

# 清理占用端口
if check_port "$PORT"; then
    echo "端口 $PORT 已被占用，清理中..."
    kill_port "$PORT" "bifrost-prepare"
    sleep 1
fi

# 清理旧数据
rm -f "$DATA_DIR"/config.db* "$DATA_DIR"/config.json

# 写入启动配置：本地开发默认允许明文存储敏感字段，避免 D9 启动守卫拒绝启动。
# 生产部署必须配置 encryption_key 并运行 re-encrypt 迁移。
# 仪表盘密码保护默认启用（auth_config.is_enabled=true）：管理面 API 与 UI 均需
# 管理员登录后才能访问。默认管理员 admin / CelerRoute-2026，可用环境变量
# BIFROST_ADMIN_USERNAME / BIFROST_ADMIN_PASSWORD 覆盖（seed.py 读取同一组变量）。
# 明文密码由 lib/config.go 的 loadAuthConfig 在实例启动时 bcrypt 哈希后持久化到
# config.db，config.json 只保留明文引用，不会以明文落库。
ADMIN_USERNAME="${BIFROST_ADMIN_USERNAME:-admin}"
ADMIN_PASSWORD="${BIFROST_ADMIN_PASSWORD:-CelerRoute-2026}"
cat > "$DATA_DIR/config.json" <<EOF
{
  "allow_plaintext_storage": true,
  "auth_config": {
    "is_enabled": true,
    "admin_username": "$ADMIN_USERNAME",
    "admin_password": "$ADMIN_PASSWORD"
  }
}
EOF

# 启动 celer-route
echo "启动 celer-route (port $PORT)..."
if ! pid=$(pg_start_bg "$LOG_DIR/bifrost-prepare.log" "$PID_DIR/bifrost-prepare.pid" \
        "BIFROST_PORT=$PORT" -- \
        "$BIFROST_BIN" -app-dir "$DATA_DIR" -port "$PORT" -host "$HOST" -log-level warn -log-style pretty); then
    pg_fail --category=service_start_failure --code=PG-E-0800 \
        --message="启动 celer-route-api 失败" \
        --hint="Check $LOG_DIR/bifrost-prepare.log" \
        --agent-recoverable=true
fi

# 等待健康检查
echo "等待 celer-route 就绪..."
if ! wait_for_port_with_monitor "$PORT" "bifrost-prepare" 120 \
        "$PID_DIR/bifrost-prepare.pid" "$LOG_DIR/bifrost-prepare.log"; then
    pg_stop_bg "$PID_DIR/bifrost-prepare.pid" "bifrost-prepare" 2>&1 || true
    pg_fail --category=service_start_timeout --code=PG-E-0801 \
        --message="celer-route-api 启动超时 (120s)" \
        --hint="Check $LOG_DIR/bifrost-prepare.log" \
        --agent-recoverable=true
fi

# 用 fixture 数据种子化
echo "种子化环境数据..."
SEED_RESULT=0
python3 "$LOCAL_DIR/seed.py" "$FIXTURE_DIR" "$PORT" "$HOST" || SEED_RESULT=$?

# 种子化失败必须 fail-fast：历史上这里只打 WARN，导致 provider/key 全空的
# 环境被 prepare_env 判定为 pass，直到启动服务才发现数据缺失。
if [ "$SEED_RESULT" -ne 0 ]; then
    pg_stop_bg "$PID_DIR/bifrost-prepare.pid" "bifrost-prepare" 2>&1 || true
    pg_fail --category=dependency_not_ready --code=PG-E-0900 \
        --message="fixture 种子化失败（exit $SEED_RESULT），环境数据不完整" \
        --hint="查看上方 seed.py 输出（✗/ERROR 行）；确认 $FIXTURE_DIR 下的 fixture 与 seed.py 的 API 路由一致" \
        --agent-recoverable=true
fi

# 关闭 celer-route
echo "关闭 celer-route..."
pg_stop_bg "$PID_DIR/bifrost-prepare.pid" "bifrost-prepare" 2>&1 || true
# 额外兜底
pkill -f "celer-route-http.*-app-dir $DATA_DIR" 2>/dev/null || true
sleep 1

echo "=== prepare_env 完成 ==="
echo "  数据目录: $DATA_DIR 已就绪（config.db + logs.db）"
echo "  fixture:  $FIXTURE_DIR 中的配置已写入（provider / key / routing rule / model config）"
echo "  仪表盘:   http://localhost:$PORT （密码保护已启用，管理员 $ADMIN_USERNAME / $ADMIN_PASSWORD）"

pg_exit --status=pass --duration=$(( $(date +%s) - START_TIME )) \
        --metadata="data_dir=\"$DATA_DIR\" port=\"$PORT\" admin_user=\"$ADMIN_USERNAME\""
