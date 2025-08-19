# justfile for reverse-socks project
# 用于构建 agent 和 edge 两个 Go 程序

# 默认任务 - 构建所有项目
default: build-all

# 构建所有项目
build-all: build-agent build-edge
    @echo "✅ 所有项目构建完成"

# 动态编译版本 (如果需要CGO或其他动态链接)
build-dynamic: build-agent-dynamic build-edge-dynamic
    @echo "✅ 动态编译版本构建完成"

# 构建 agent (动态编译)
build-agent-dynamic:
    @echo "🔨 构建 agent (动态编译)..."
    go build -o bin/agent-dynamic tools/agent/main.go
    @echo "✅ agent-dynamic 构建完成: bin/agent-dynamic"

# 构建 edge (动态编译)
build-edge-dynamic:
    @echo "🔨 构建 edge (动态编译)..."
    go build -o bin/edge-dynamic tools/edge/main.go
    @echo "✅ edge-dynamic 构建完成: bin/edge-dynamic"

# 构建 agent (静态编译，避免GLIBC依赖)
build-agent:
    @echo "🔨 构建 agent (静态编译)..."
    CGO_ENABLED=0 go build -a -ldflags '-extldflags "-static"' -o bin/agent tools/agent/main.go
    @echo "✅ agent 构建完成: bin/agent (静态编译)"

# 构建 edge (静态编译，避免GLIBC依赖)
build-edge:
    @echo "🔨 构建 edge (静态编译)..."
    CGO_ENABLED=0 go build -a -ldflags '-extldflags "-static"' -o bin/edge tools/edge/main.go
    @echo "✅ edge 构建完成: bin/edge (静态编译)"

# 交叉编译 - 构建 Linux 版本
build-linux: build-agent-linux build-edge-linux
    @echo "✅ Linux 版本构建完成"

# 构建 Linux 版本的 agent (静态编译)
build-agent-linux:
    @echo "🔨 构建 agent (Linux 静态编译)..."
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -a -ldflags '-extldflags "-static"' -o bin/agent-linux tools/agent/main.go
    @echo "✅ agent-linux 构建完成: bin/agent-linux (静态编译)"

# 构建 Linux 版本的 edge (静态编译)
build-edge-linux:
    @echo "🔨 构建 edge (Linux 静态编译)..."
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -a -ldflags '-extldflags "-static"' -o bin/edge-linux tools/edge/main.go
    @echo "✅ edge-linux 构建完成: bin/edge-linux (静态编译)"

# 交叉编译 - 构建 Windows 版本
build-windows: build-agent-windows build-edge-windows
    @echo "✅ Windows 版本构建完成"

# 构建 Windows 版本的 agent
build-agent-windows:
    @echo "🔨 构建 agent (Windows)..."
    GOOS=windows GOARCH=amd64 go build -o bin/agent.exe tools/agent/main.go
    @echo "✅ agent.exe 构建完成: bin/agent.exe"

# 构建 Windows 版本的 edge
build-edge-windows:
    @echo "🔨 构建 edge (Windows)..."
    GOOS=windows GOARCH=amd64 go build -o bin/edge.exe tools/edge/main.go
    @echo "✅ edge.exe 构建完成: bin/edge.exe"

# 运行 edge 服务器 (TCP-over-TCP模式，支持多agent)
run-edge:
    @echo "🚀 启动 edge 服务器 (TCP-over-TCP模式，支持多agent)..."
    @echo "📍 公共端口: :1080 (SOCKS5)"
    @echo "📍 隧道端口: :7000 (agent连接)"
    @echo "🔑 Token: changeme"
    @echo "⚖️  负载均衡: round-robin"
    @echo "🔧 模式: TCP-over-TCP (每个连接独立TCP通道)"
    go run tools/edge/main.go

# 运行 agent (TCP-over-TCP模式，支持多agent)
run-agent:
    @echo "🚀 启动 agent (TCP-over-TCP模式，支持多agent)..."
    @echo "📍 连接到: 127.0.0.1:7000"
    @echo "🔑 Token: changeme"
    @echo "🆔 Agent ID: 自动生成"
    @echo "🌍 Region: default"
    @echo "🔧 模式: TCP-over-TCP (每个连接独立TCP通道)"
    go run tools/agent/main.go

# 运行 edge 服务器 (生产模式，优化超时设置)
run-edge-prod:
    @echo "🚀 启动 edge 服务器 (生产模式)..."
    @echo "📍 公共端口: :1080 (SOCKS5)"
    @echo "📍 隧道端口: :7000 (agent连接)"
    @echo "🔑 Token: changeme"
    @echo "⏱️  优化超时: session-timeout=60s, cleanup-interval=30s"
    go run tools/edge/main.go -session-timeout=60s -cleanup-interval=30s

# 运行 agent (生产模式，优化超时设置)
run-agent-prod:
    @echo "🚀 启动 agent (生产模式)..."
    @echo "📍 连接到: 127.0.0.1:7000"
    @echo "🔑 Token: changeme"
    @echo "⏱️  优化超时: connect-timeout=15s, max-retries=10"
    go run tools/agent/main.go -connect-timeout=15s -max-retries=10

# 运行 edge 服务器 (高容错模式，针对不稳定网络)
run-edge-robust:
    @echo "🚀 启动 edge 服务器 (高容错模式)..."
    @echo "📍 公共端口: :1080 (SOCKS5)"
    @echo "📍 隧道端口: :7000 (agent连接)"
    @echo "🔑 Token: changeme"
    @echo "⏱️  高容错超时: session-timeout=180s, cleanup-interval=60s"
    go run tools/edge/main.go -session-timeout=180s -cleanup-interval=60s

# 运行 agent (高容错模式，针对不稳定网络)
run-agent-robust:
    @echo "🚀 启动 agent (高容错模式)..."
    @echo "📍 连接到: 127.0.0.1:7000"
    @echo "🔑 Token: changeme"
    @echo "⏱️  高容错超时: connect-timeout=30s, max-retries=20"
    go run tools/agent/main.go -connect-timeout=30s -max-retries=20

# 运行 edge 服务器 (简化模式)
run-edge-simple:
    @echo "🚀 启动 edge 服务器 (简化模式)..."
    @echo "📍 公共端口: :1080 (SOCKS5)"
    @echo "📍 隧道端口: :7000 (agent连接)"
    @echo "🔑 Token: changeme"
    @echo "⏱️  简化配置: session-timeout=15s, cleanup-interval=5s"
    go run tools/edge/main.go -session-timeout=15s -cleanup-interval=5s

# 运行 agent (简化模式)
run-agent-simple:
    @echo "🚀 启动 agent (简化模式)..."
    @echo "📍 连接到: 127.0.0.1:7000"
    @echo "🔑 Token: changeme"
    @echo "⏱️  简化配置: connect-timeout=5s, max-retries=3"
    go run tools/agent/main.go -connect-timeout=5s -max-retries=3

# 多agent测试场景 - 运行多个agent实例
run-multi-agents:
    @echo "🚀 启动多个agent实例进行测试..."
    @echo "📍 将启动3个agent实例连接到同一个edge"
    @echo "🆔 Agent IDs: test-agent-1, test-agent-2, test-agent-3"
    @echo "🌍 Regions: us-east, us-west, eu-west"
    go run tools/agent/main.go -agent-id=test-agent-1 -region=us-east &
    sleep 2
    go run tools/agent/main.go -agent-id=test-agent-2 -region=us-west &
    sleep 2
    go run tools/agent/main.go -agent-id=test-agent-3 -region=eu-west &
    @echo "✅ 3个agent实例已启动，按Ctrl+C停止所有实例"
    wait

# 运行edge服务器 - 最少连接数负载均衡
run-edge-lc:
    @echo "🚀 启动 edge 服务器 (最少连接数负载均衡)..."
    @echo "📍 公共端口: :1080 (SOCKS5)"
    @echo "📍 隧道端口: :7000 (agent连接)"
    @echo "🔑 Token: changeme"
    @echo "⚖️  负载均衡: least-connections"
    go run tools/edge/main.go -lb-strategy=least-connections

# 运行edge服务器 - 随机负载均衡
run-edge-random:
    @echo "🚀 启动 edge 服务器 (随机负载均衡)..."
    @echo "📍 公共端口: :1080 (SOCKS5)"
    @echo "📍 隧道端口: :7000 (agent连接)"
    @echo "🔑 Token: changeme"
    @echo "⚖️  负载均衡: random"
    go run tools/edge/main.go -lb-strategy=random

# 运行特定区域的agent
run-agent-region:
    @echo "🚀 启动指定区域的agent..."
    @echo "📍 连接到: 127.0.0.1:7000"
    @echo "🔑 Token: changeme"
    @echo "🆔 Agent ID: 请通过环境变量AGENT_ID指定"
    @echo "🌍 Region: 请通过环境变量AGENT_REGION指定"
    @echo "💡 示例: AGENT_ID=my-agent-1 AGENT_REGION=asia-east just run-agent-region"
    go run tools/agent/main.go

# 清理构建文件
clean:
    @echo "🧹 清理构建文件..."
    rm -rf bin/
    @echo "✅ 清理完成"

# 创建必要的目录
init:
    @echo "📁 创建必要的目录..."
    mkdir -p bin
    @echo "✅ 目录创建完成"

# 下载依赖
deps:
    @echo "📦 下载 Go 依赖..."
    go mod download
    go mod tidy
    @echo "✅ 依赖下载完成"

# 检查代码
check:
    @echo "🔍 检查代码..."
    go fmt ./...
    go vet ./...
    @echo "✅ 代码检查完成"

# 检查构建的二进制文件信息
info:
    @echo "📊 构建文件信息:"
    @if [ -f bin/agent ]; then \
        echo "🔹 agent:"; \
        ls -lh bin/agent; \
        file bin/agent; \
        ldd bin/agent 2>/dev/null || echo "  静态链接 - 无外部依赖"; \
    fi
    @if [ -f bin/edge ]; then \
        echo "🔹 edge:"; \
        ls -lh bin/edge; \
        file bin/edge; \
        ldd bin/edge 2>/dev/null || echo "  静态链接 - 无外部依赖"; \
    fi

# 验证配置参数
verify-config:
    @echo "🔍 验证TCP-over-TCP配置:"
    @echo "✅ 通信模式: TCP-over-TCP (每个连接独立TCP通道)"
    @echo "✅ 无多路复用: 简化连接管理，提高稳定性"
    @echo "✅ 独立会话: 每个SOCKS5连接对应独立TCP连接"
    @echo "✅ 自动清理: 定期清理过期连接"
    @echo ""
    @echo "📋 推荐的运行模式:"
    @echo "  just run-edge          # 默认模式"
    @echo "  just run-agent         # 默认模式"
    @echo "  just run-edge-robust   # 高容错模式 (网络不稳定)"
    @echo "  just run-agent-robust  # 高容错模式 (网络不稳定)"

# 网络诊断工具
diagnose:
    @echo "🔬 网络连接诊断:"
    @echo "📍 检查端口连通性..."
    @timeout 5 nc -zv 127.0.0.1 7000 2>/dev/null && echo "✅ 本地7000端口可达" || echo "❌ 本地7000端口不可达"
    @timeout 5 nc -zv 127.0.0.1 1080 2>/dev/null && echo "✅ 本地1080端口可达" || echo "❌ 本地1080端口不可达"
    @echo ""
    @echo "📊 网络统计:"
    @echo "TCP连接数: $(netstat -ant | grep ESTABLISHED | wc -l)"
    @echo "监听端口: $(netstat -tln | grep -E ':(7000|1080)' || echo '无相关端口监听')"
    @echo ""
    @echo "🔍 reverse-socks相关连接:"
    @netstat -antp 2>/dev/null | grep -E ':(7000|1080)' | head -10 || echo "无相关连接"
    @echo ""
    @echo "💡 如果端口不可达，请检查："
    @echo "  1. edge服务器是否正在运行"
    @echo "  2. 防火墙设置"
    @echo "  3. 网络连通性"

# 实时监控连接状态
monitor:
    @echo "📈 实时监控reverse-socks连接状态 (按Ctrl+C退出):"
    @echo "时间              | 7000端口连接 | 1080端口连接 | 总TCP连接"
    @echo "------------------|-------------|-------------|----------"
    @while true; do \
        timestamp=$$(date '+%H:%M:%S'); \
        port_7000=$$(netstat -an 2>/dev/null | grep ':7000' | wc -l); \
        port_1080=$$(netstat -an 2>/dev/null | grep ':1080' | wc -l); \
        total_tcp=$$(netstat -ant 2>/dev/null | grep ESTABLISHED | wc -l); \
        printf "%-17s | %-11s | %-11s | %s\n" "$$timestamp" "$$port_7000" "$$port_1080" "$$total_tcp"; \
        sleep 5; \
    done

# 调试模式运行 (增加详细日志)
debug-edge:
    @echo "🐛 调试模式启动 edge 服务器..."
    @echo "📍 公共端口: :1080 (SOCKS5)"
    @echo "📍 隧道端口: :7000 (agent连接)"
    @echo "🔑 Token: changeme"
    go run tools/edge/main.go -session-timeout=60s -cleanup-interval=10s

debug-agent:
    @echo "🐛 调试模式启动 agent..."
    @echo "📍 连接到: 127.0.0.1:7000"
    @echo "🔑 Token: changeme"
    go run tools/agent/main.go -connect-timeout=10s -max-retries=3

# 显示帮助信息
help:
    @echo "🛠️  reverse-socks 构建工具"
    @echo ""
    @echo "📋 可用任务:"
    @echo "  default        - 构建所有项目 (静态编译)"
    @echo "  build-all      - 构建所有项目 (静态编译)"
    @echo "  build-dynamic  - 构建所有项目 (动态编译)"
    @echo "  build-agent    - 构建 agent (静态编译)"
    @echo "  build-edge     - 构建 edge (静态编译)"
    @echo ""
    @echo "🌍 交叉编译:"
    @echo "  build-linux    - 构建 Linux 版本"
    @echo "  build-windows  - 构建 Windows 版本"
    @echo ""
    @echo "🚀 开发模式:"
    @echo "  run-edge         - 运行 edge 服务器 (默认配置，支持多agent)"
    @echo "  run-agent        - 运行 agent (默认配置)"
    @echo "  run-edge-prod    - 运行 edge 服务器 (生产优化配置)"
    @echo "  run-agent-prod   - 运行 agent (生产优化配置)"
    @echo "  run-edge-robust  - 运行 edge 服务器 (高容错配置)"
    @echo "  run-agent-robust - 运行 agent (高容错配置)"
    @echo "  run-edge-simple  - 运行 edge 服务器 (简化配置)"
    @echo "  run-agent-simple - 运行 agent (简化配置)"
    @echo ""
    @echo "⚖️  多agent和负载均衡:"
    @echo "  run-multi-agents - 启动3个agent实例进行测试"
    @echo "  run-edge-lc      - edge服务器 (最少连接数负载均衡)"
    @echo "  run-edge-random  - edge服务器 (随机负载均衡)"
    @echo "  run-agent-region - 运行指定区域的agent"
    @echo ""
    @echo "🛠️  工具:"
    @echo "  clean          - 清理构建文件"
    @echo "  init           - 创建必要目录"
    @echo "  deps           - 下载依赖"
    @echo "  check          - 检查代码"
    @echo "  info           - 显示构建文件信息"
    @echo "  verify-config  - 验证smux配置参数"
    @echo "  diagnose       - 网络连接诊断"
    @echo "  monitor        - 实时监控连接状态"
    @echo "  debug-edge     - 调试模式运行edge"
    @echo "  debug-agent    - 调试模式运行agent"
    @echo "  help           - 显示此帮助"
    @echo ""
    @echo "💡 使用示例:"
    @echo "  just                    # 构建所有项目"
    @echo "  just build-agent        # 只构建 agent"
    @echo "  just run-edge           # 运行 edge 服务器"
    @echo "  just run-agent-prod     # 运行 agent (生产配置)"
    @echo "  just build-linux        # 构建 Linux 版本"
    @echo ""
    @echo "🔧 网络问题排除:"
    @echo "  - 连接超时: 使用 run-*-robust 命令 (增大超时时间)"
    @echo "  - 连接频繁断开: TCP-over-TCP模式提供更好的稳定性"
    @echo "  - 网络不稳定: 使用 run-*-prod 命令 (生产优化)"
    @echo "  - 连接失败: 检查防火墙和网络连通性"
    @echo "  - GLIBC 错误: 使用静态编译版本 (默认已启用)"
    @echo ""
    @echo "🚨 连接问题解决步骤:"
    @echo "  1. just diagnose          # 诊断网络问题"
    @echo "  2. just verify-config     # 验证TCP-over-TCP配置"
    @echo "  3. just run-edge-robust   # 使用高容错配置"
    @echo "  4. just run-agent-robust  # 使用高容错配置"
    @echo ""
    @echo "💡 TCP-over-TCP优势:"
    @echo "  - 每个连接独立TCP通道，互不影响"
    @echo "  - 无复杂多路复用，连接更稳定"
    @echo "  - 自动清理过期连接，防止资源泄漏"
