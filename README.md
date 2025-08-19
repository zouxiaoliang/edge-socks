# 多Agent支持指南

## 概述

reverse-socks 现已支持多个agent连接到同一个edge服务器，提供了高可用性、负载均衡和故障转移功能。

## 主要特性

### 🚀 核心功能
- **多Agent支持**：单个edge可同时管理多个agent
- **负载均衡**：支持轮询、最少连接数、随机三种策略
- **健康监控**：自动检测和清理不健康的agent
- **故障转移**：agent断开时自动路由到其他可用agent
- **区域标识**：支持agent区域标记，便于管理和监控

### ⚖️ 负载均衡策略
1. **Round Robin (轮询)**：默认策略，按顺序分配连接
2. **Least Connections (最少连接)**：优先选择连接数最少的agent
3. **Random (随机)**：随机选择可用的agent

## 快速开始

### 1. 启动Edge服务器
```bash
# 使用默认配置（轮询负载均衡）
just run-edge

# 使用最少连接数负载均衡
just run-edge-lc

# 使用随机负载均衡
just run-edge-random
```

### 2. 启动多个Agent

#### 方法一：快速测试（自动启动3个agent）
```bash
just run-multi-agents
```

#### 方法二：手动启动多个agent
```bash
# 终端1：启动第一个agent
AGENT_ID=agent-1 AGENT_REGION=us-east just run-agent-region

# 终端2：启动第二个agent
AGENT_ID=agent-2 AGENT_REGION=us-west just run-agent-region

# 终端3：启动第三个agent
AGENT_ID=agent-3 AGENT_REGION=eu-west just run-agent-region
```

### 3. 测试连接
```bash
# 使用curl通过SOCKS5代理访问
curl --socks5 127.0.0.1:1080 http://httpbin.org/ip

# 多次请求观察负载均衡效果
for i in {1..10}; do
  curl --socks5 127.0.0.1:1080 http://httpbin.org/ip
  sleep 1
done
```

## 配置参数

### Edge服务器参数
```bash
go run tools/edge/main.go \
  -public=:1080 \                    # SOCKS5端口
  -tunnel=:7000 \                    # Agent隧道端口
  -token=changeme \                  # 认证token
  -lb-strategy=round-robin \         # 负载均衡策略
  -session-timeout=30s \             # 会话超时
  -cleanup-interval=10s              # 清理间隔
```

### Agent参数
```bash
go run tools/agent/main.go \
  -edge=127.0.0.1:7000 \            # Edge地址
  -token=changeme \                  # 认证token
  -agent-id=my-agent \               # Agent ID
  -region=us-east \                  # 区域标识
  -connect-timeout=10s \             # 连接超时
  -max-retries=5                     # 最大重试次数
```

## 环境变量配置

### Edge服务器环境变量
```bash
export EDGE_PUBLIC=":1080"           # 公共端口
export EDGE_TUNNEL=":7000"           # 隧道端口
export EDGE_TOKEN="changeme"         # 认证token
export EDGE_LB_STRATEGY="round-robin" # 负载均衡策略
```

### Agent环境变量
```bash
export AGENT_EDGE="127.0.0.1:7000"  # Edge地址
export AGENT_TOKEN="changeme"        # 认证token
export AGENT_ID="my-agent-1"         # Agent ID
export AGENT_REGION="us-east"        # 区域标识
```

## 监控和管理

### 查看统计信息
Edge服务器会定期打印统计信息：
```
[edge] stats: agents=3/3 connected, total_conns=5, regions=map[eu-west:1 us-east:1 us-west:1]
```

### 网络诊断
```bash
# 检查端口连通性
just diagnose

# 实时监控连接
just monitor
```

## 高级用法

### 1. 生产环境部署
```bash
# Edge服务器（生产配置）
just run-edge-prod

# Agent（生产配置）
just run-agent-prod
```

### 2. 不稳定网络环境
```bash
# Edge服务器（高容错配置）
just run-edge-robust

# Agent（高容错配置）
just run-agent-robust
```

### 3. 自定义负载均衡策略
根据需要修改edge/main.go中的selectAgent方法，可以实现：
- 基于地理位置的路由
- 基于agent性能的选择
- 加权轮询算法

## 故障排除

### 常见问题

1. **Agent连接失败**
   - 检查token是否一致
   - 确认edge服务器正在运行
   - 验证网络连通性

2. **负载不均衡**
   - 检查agent是否都正常连接
   - 确认负载均衡策略设置正确
   - 观察agent连接计数

3. **连接断开**
   - 检查网络稳定性
   - 调整超时参数
   - 使用高容错配置

### 调试模式
```bash
# 调试模式运行edge
just debug-edge

# 调试模式运行agent
just debug-agent
```

## 架构说明

```
SOCKS5客户端 → Edge服务器 → Agent管理器 → 负载均衡器 → 多个Agent实例
                     ↓
              健康监控器 ← → Agent1 (region: us-east)
                     ↓
              会话管理器 ← → Agent2 (region: us-west)
                     ↓
                        → Agent3 (region: eu-west)
```

### 核心组件
- **Agent管理器**：管理所有agent连接和状态
- **负载均衡器**：根据策略选择合适的agent
- **健康监控器**：监控agent健康状态，清理无效连接
- **会话管理器**：管理客户端会话与agent的映射关系

## 性能优势

1. **高可用性**：单个agent故障不影响整体服务
2. **负载分散**：多个agent分担连接压力
3. **地理分布**：可部署在不同区域的agent
4. **弹性扩展**：可动态添加或移除agent

## 最佳实践

1. **合理规划agent数量**：根据预期负载确定agent数量
2. **选择合适的负载均衡策略**：根据使用场景选择策略
3. **监控agent健康状态**：定期检查agent连接状态
4. **配置合适的超时参数**：根据网络环境调整超时设置
5. **使用区域标识**：便于管理和故障定位

通过这些改进，reverse-socks现在具备了企业级的多agent支持能力，可以满足高可用性和负载均衡的需求。
