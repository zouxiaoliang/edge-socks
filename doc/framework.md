# Reverse-SOCKS 多Agent架构框架

## 系统架构图

```mermaid
graph TB
    Client1["SOCKS5客户端1"] --> Edge["Edge服务器"]
    Client2["SOCKS5客户端2"] --> Edge
    Client3["SOCKS5客户端3"] --> Edge

    Edge --> AgentMgr["Agent管理器"]
    AgentMgr --> LoadBalancer["负载均衡器"]

    LoadBalancer --> Agent1["Agent-1<br/>健康状态: 正常"]
    LoadBalancer --> Agent2["Agent-2<br/>健康状态: 正常"]
    LoadBalancer --> Agent3["Agent-3<br/>健康状态: 离线"]

    Agent1 --> Target1["目标服务器1"]
    Agent2 --> Target2["目标服务器2"]

    AgentMgr --> HealthMonitor["健康监控器"]
    HealthMonitor --> Agent1
    HealthMonitor --> Agent2
    HealthMonitor --> Agent3

    Edge --> SessionMgr["会话管理器"]
    SessionMgr --> Session1["Session-1 → Agent-1"]
    SessionMgr --> Session2["Session-2 → Agent-2"]
    SessionMgr --> Session3["Session-3 → Agent-1"]

    style Agent3 fill:#ffcccc
    style Agent1 fill:#ccffcc
    style Agent2 fill:#ccffcc
```

## 核心组件说明

### Edge服务器
- 接收SOCKS5客户端连接
- 管理多个Agent连接
- 实现负载均衡和故障转移

### Agent管理器
- 维护所有Agent的连接状态
- 处理Agent注册和注销
- 提供Agent查询接口

### 负载均衡器
支持三种策略：
- **轮询 (Round Robin)**：按顺序分配连接
- **最少连接 (Least Connections)**：选择连接数最少的Agent
- **随机 (Random)**：随机选择可用Agent

### 健康监控器
- 定期发送心跳检测
- 监控Agent响应状态
- 自动清理不健康的连接

### 会话管理器
- 管理客户端会话与Agent的映射
- 处理会话超时和清理
- 维护连接统计信息
