package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	mathrand "math/rand"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Agent连接管理 - 支持多个agent
type agent struct {
	id          string
	controlConn net.Conn
	connected   bool
	lastSeen    time.Time
	connCount   int    // 当前连接数，用于负载均衡
	region      string // agent所在区域，用于就近路由
}

type agentManager struct {
	agents   map[string]*agent
	mu       sync.RWMutex
	strategy LoadBalanceStrategy // 负载均衡策略
}

// 负载均衡策略
type LoadBalanceStrategy int

const (
	RoundRobin LoadBalanceStrategy = iota
	LeastConnections
	Random
)

// 等待中的数据连接
type pendingConnection struct {
	sessionId  string
	clientConn net.Conn
	timestamp  time.Time
	agentId    string // 负责处理此连接的agent ID
}

// 全局状态
type edgeServer struct {
	agentMgr        *agentManager
	pendingConns    map[string]*pendingConnection
	pendingMu       sync.RWMutex
	cleanupInterval time.Duration
	sessionTimeout  time.Duration
	rrIndex         int // 轮询索引，用于round-robin负载均衡
}

// 创建新的agent管理器
func newAgentManager(strategy LoadBalanceStrategy) *agentManager {
	return &agentManager{
		agents:   make(map[string]*agent),
		strategy: strategy,
	}
}

// 注册新的agent
func (am *agentManager) registerAgent(id string, controlConn net.Conn, region string) {
	am.mu.Lock()
	defer am.mu.Unlock()

	// 如果已存在同ID的agent，先关闭旧连接
	if oldAgent, exists := am.agents[id]; exists {
		log.Printf("[edge] replacing existing agent %s", id)
		if oldAgent.controlConn != nil {
			oldAgent.controlConn.Close()
		}
	}

	am.agents[id] = &agent{
		id:          id,
		controlConn: controlConn,
		connected:   true,
		lastSeen:    time.Now(),
		connCount:   0,
		region:      region,
	}

	log.Printf("[edge] registered agent %s from region %s, total agents: %d", id, region, len(am.agents))
}

// 注销agent
func (am *agentManager) unregisterAgent(id string) {
	am.mu.Lock()
	defer am.mu.Unlock()

	if agent, exists := am.agents[id]; exists {
		if agent.controlConn != nil {
			agent.controlConn.Close()
		}
		delete(am.agents, id)
		log.Printf("[edge] unregistered agent %s, remaining agents: %d", id, len(am.agents))
	}
}

// 获取可用的agent列表
func (am *agentManager) getAvailableAgents() []*agent {
	am.mu.RLock()
	defer am.mu.RUnlock()

	var available []*agent
	for _, agent := range am.agents {
		if agent.connected && agent.controlConn != nil {
			available = append(available, agent)
		}
	}
	return available
}

// 根据负载均衡策略选择agent
func (s *edgeServer) selectAgent() *agent {
	available := s.agentMgr.getAvailableAgents()
	if len(available) == 0 {
		return nil
	}

	switch s.agentMgr.strategy {
	case RoundRobin:
		s.rrIndex = (s.rrIndex + 1) % len(available)
		return available[s.rrIndex]

	case LeastConnections:
		minConn := available[0]
		for _, agent := range available[1:] {
			if agent.connCount < minConn.connCount {
				minConn = agent
			}
		}
		return minConn

	case Random:
		return available[mathrand.Intn(len(available))]

	default:
		return available[0]
	}
}

// 增加agent连接计数
func (am *agentManager) incrementConnCount(agentId string) {
	am.mu.Lock()
	defer am.mu.Unlock()

	if agent, exists := am.agents[agentId]; exists {
		agent.connCount++
	}
}

// 减少agent连接计数
func (am *agentManager) decrementConnCount(agentId string) {
	am.mu.Lock()
	defer am.mu.Unlock()

	if agent, exists := am.agents[agentId]; exists {
		if agent.connCount > 0 {
			agent.connCount--
		}
	}
}

// 更新agent的最后活跃时间
func (am *agentManager) updateLastSeen(agentId string) {
	am.mu.Lock()
	defer am.mu.Unlock()

	if agent, exists := am.agents[agentId]; exists {
		agent.lastSeen = time.Now()
	}
}

// 获取agent状态信息
func (am *agentManager) getAgentStats() map[string]interface{} {
	am.mu.RLock()
	defer am.mu.RUnlock()

	stats := make(map[string]interface{})
	stats["total_agents"] = len(am.agents)

	connected := 0
	totalConnections := 0
	regions := make(map[string]int)

	for _, agent := range am.agents {
		if agent.connected {
			connected++
		}
		totalConnections += agent.connCount
		regions[agent.region]++
	}

	stats["connected_agents"] = connected
	stats["total_connections"] = totalConnections
	stats["regions"] = regions

	return stats
}

func main() {
	var (
		publicListen    string
		tunnelListen    string
		sharedToken     string
		sessionTimeout  time.Duration
		cleanupInterval time.Duration
		lbStrategy      string
	)

	flag.StringVar(&publicListen, "public", env("EDGE_PUBLIC", ":1080"), "客户端连接的 SOCKS 端口（对外）")
	flag.StringVar(&tunnelListen, "tunnel", env("EDGE_TUNNEL", ":7000"), "agent 连接的隧道端口")
	flag.StringVar(&sharedToken, "token", env("EDGE_TOKEN", "changeme"), "双端一致的认证 token")
	flag.DurationVar(&sessionTimeout, "session-timeout", 30*time.Second, "session超时时间")
	flag.DurationVar(&cleanupInterval, "cleanup-interval", 10*time.Second, "清理间隔时间")
	flag.StringVar(&lbStrategy, "lb-strategy", env("EDGE_LB_STRATEGY", "round-robin"), "负载均衡策略: round-robin, least-connections, random")
	flag.Parse()

	// 解析负载均衡策略
	var strategy LoadBalanceStrategy
	switch strings.ToLower(lbStrategy) {
	case "round-robin", "rr":
		strategy = RoundRobin
	case "least-connections", "lc":
		strategy = LeastConnections
	case "random":
		strategy = Random
	default:
		strategy = RoundRobin
		log.Printf("[edge] unknown lb-strategy '%s', using round-robin", lbStrategy)
	}

	log.Printf("[edge] starting TCP-over-TCP mode with multi-agent support")
	log.Printf("[edge] public=%s tunnel=%s", publicListen, tunnelListen)
	log.Printf("[edge] load balance strategy: %s", lbStrategy)

	// 创建服务器实例
	server := &edgeServer{
		agentMgr:        newAgentManager(strategy),
		pendingConns:    make(map[string]*pendingConnection),
		cleanupInterval: cleanupInterval,
		sessionTimeout:  sessionTimeout,
	}

	// 创建context用于优雅关闭
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 处理信号
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		log.Printf("[edge] received shutdown signal")
		cancel()
	}()

	// 启动清理goroutine
	go server.cleanupRoutine(ctx)

	// 启动隧道监听，等待 agent 连接
	go server.acceptTunnel(ctx, tunnelListen, sharedToken)

	// 启动对外端口，接收客户端连接
	server.acceptPublic(ctx, publicListen)
}

func (s *edgeServer) acceptTunnel(ctx context.Context, addr, token string) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("[edge] listen tunnel failed: %v", err)
	}
	defer ln.Close()

	log.Printf("[edge] listening tunnel on %s", addr)

	for {
		select {
		case <-ctx.Done():
			return
		default:
			conn, err := ln.Accept()
			if err != nil {
				log.Printf("[edge] accept tunnel err: %v", err)
				continue
			}
			go s.handleTunnelConnection(ctx, conn, token)
		}
	}
}

func (s *edgeServer) handleTunnelConnection(ctx context.Context, conn net.Conn, token string) {
	defer conn.Close()

	reader := bufio.NewReader(conn)

	// 读取第一行来确定连接类型
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := reader.ReadString('\n')
	if err != nil {
		log.Printf("[edge] failed to read auth from %s: %v", conn.RemoteAddr(), err)
		return
	}

	if len(line) > 5 && line[:5] == "AUTH " {
		// 控制连接认证格式: AUTH <token> [agent_id] [region]
		parts := strings.Fields(line[:len(line)-1]) // 去掉换行符并分割
		if len(parts) < 2 {
			conn.Write([]byte("ERROR invalid auth format\n"))
			return
		}

		receivedToken := parts[1]
		if receivedToken != token {
			conn.Write([]byte("ERROR invalid token\n"))
			log.Printf("[edge] invalid token from %s", conn.RemoteAddr())
			return
		}

		// 获取agent ID和区域信息
		agentId := fmt.Sprintf("agent_%s_%d", conn.RemoteAddr().String(), time.Now().Unix())
		region := "default"

		if len(parts) >= 3 {
			agentId = parts[2]
		}
		if len(parts) >= 4 {
			region = parts[3]
		}

		conn.Write([]byte("OK\n"))
		log.Printf("[edge] agent control connection established: id=%s, region=%s, addr=%s",
			agentId, region, conn.RemoteAddr())

		// 注册agent
		s.agentMgr.registerAgent(agentId, conn, region)

		// 处理控制连接
		s.handleControlConnection(ctx, conn, agentId)

	} else if len(line) > 5 && line[:5] == "DATA " {
		// 数据连接
		parts := make([]string, 0, 3)
		current := ""
		for i := 5; i < len(line)-1; i++ { // 跳过"DATA "和换行符
			if line[i] == ' ' && len(parts) < 2 {
				parts = append(parts, current)
				current = ""
			} else {
				current += string(line[i])
			}
		}
		parts = append(parts, current)

		if len(parts) != 2 {
			conn.Write([]byte("ERROR\n"))
			return
		}

		receivedToken, sessionId := parts[0], parts[1]
		if receivedToken != token {
			conn.Write([]byte("ERROR\n"))
			return
		}

		conn.Write([]byte("OK\n"))
		log.Printf("[edge] data connection for session %s from %s", sessionId, conn.RemoteAddr())

		s.handleDataConnection(conn, sessionId)
	} else {
		log.Printf("[edge] unknown connection type from %s: %s", conn.RemoteAddr(), line)
	}
}

func (s *edgeServer) handleControlConnection(ctx context.Context, conn net.Conn, agentId string) {
	defer func() {
		// 连接断开时注销agent
		s.agentMgr.unregisterAgent(agentId)
	}()

	// 启动心跳goroutine
	go s.heartbeatRoutine(ctx, agentId)

	// 监听来自agent的消息
	reader := bufio.NewReader(conn)
	for {
		select {
		case <-ctx.Done():
			return
		default:
			conn.SetReadDeadline(time.Now().Add(60 * time.Second))
			line, err := reader.ReadString('\n')
			if err != nil {
				if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
					continue
				}
				log.Printf("[edge] control connection lost for agent %s: %v", agentId, err)
				return
			}

			line = line[:len(line)-1] // 去掉换行符
			if line == "PONG" {
				s.agentMgr.updateLastSeen(agentId)
			}
		}
	}
}

func (s *edgeServer) heartbeatRoutine(ctx context.Context, agentId string) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.agentMgr.mu.RLock()
			agent, exists := s.agentMgr.agents[agentId]
			if !exists {
				s.agentMgr.mu.RUnlock()
				return // agent已被注销
			}

			if agent.controlConn != nil && agent.connected {
				agent.controlConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				_, err := agent.controlConn.Write([]byte("PING\n"))
				agent.controlConn.SetWriteDeadline(time.Time{})
				if err != nil {
					log.Printf("[edge] heartbeat failed for agent %s: %v", agentId, err)
					agent.connected = false
					s.agentMgr.mu.RUnlock()
					return
				}
			}
			s.agentMgr.mu.RUnlock()
		}
	}
}

func (s *edgeServer) handleDataConnection(dataConn net.Conn, sessionId string) {
	defer dataConn.Close()

	// 查找对应的客户端连接
	s.pendingMu.Lock()
	pending, exists := s.pendingConns[sessionId]
	if exists {
		delete(s.pendingConns, sessionId)
	}
	s.pendingMu.Unlock()

	if !exists {
		log.Printf("[edge] no pending connection for session %s", sessionId)
		return
	}

	defer func() {
		pending.clientConn.Close()
		// 减少对应agent的连接计数
		if pending.agentId != "" {
			s.agentMgr.decrementConnCount(pending.agentId)
		}
	}()

	log.Printf("[edge] bridging session %s via agent %s", sessionId, pending.agentId)

	// 开始数据转发
	s.pipe(pending.clientConn, dataConn)
}

func (s *edgeServer) acceptPublic(ctx context.Context, addr string) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("[edge] listen public failed: %v", err)
	}
	defer ln.Close()

	log.Printf("[edge] listening public on %s", addr)

	for {
		select {
		case <-ctx.Done():
			return
		default:
			conn, err := ln.Accept()
			if err != nil {
				log.Printf("[edge] accept public err: %v", err)
				continue
			}
			go s.handlePublicConnection(conn)
		}
	}
}

func (s *edgeServer) handlePublicConnection(clientConn net.Conn) {
	// 不要在这里defer close，让handleDataConnection来处理

	// 选择可用的agent
	selectedAgent := s.selectAgent()
	if selectedAgent == nil {
		log.Printf("[edge] no available agents, rejecting client from %s", clientConn.RemoteAddr())
		clientConn.Close()
		return
	}

	// 生成session ID
	sessionId, err := generateSessionId()
	if err != nil {
		log.Printf("[edge] failed to generate session ID: %v", err)
		clientConn.Close()
		return
	}

	// 将客户端连接加入等待队列
	pending := &pendingConnection{
		sessionId:  sessionId,
		clientConn: clientConn,
		timestamp:  time.Now(),
		agentId:    selectedAgent.id,
	}

	s.pendingMu.Lock()
	s.pendingConns[sessionId] = pending
	s.pendingMu.Unlock()

	// 增加agent连接计数
	s.agentMgr.incrementConnCount(selectedAgent.id)

	// 通知选定的agent建立新连接
	s.agentMgr.mu.RLock()
	agent, exists := s.agentMgr.agents[selectedAgent.id]
	if exists && agent.controlConn != nil && agent.connected {
		connectMsg := fmt.Sprintf("CONNECT %s\n", sessionId)
		agent.controlConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, err = agent.controlConn.Write([]byte(connectMsg))
		agent.controlConn.SetWriteDeadline(time.Time{})
	} else {
		err = fmt.Errorf("agent %s not available", selectedAgent.id)
	}
	s.agentMgr.mu.RUnlock()

	if err != nil {
		log.Printf("[edge] failed to notify agent %s: %v", selectedAgent.id, err)
		s.pendingMu.Lock()
		delete(s.pendingConns, sessionId)
		s.pendingMu.Unlock()
		s.agentMgr.decrementConnCount(selectedAgent.id)
		clientConn.Close()
		return
	}

	log.Printf("[edge] created session %s for agent %s (region: %s), waiting for connection",
		sessionId, selectedAgent.id, selectedAgent.region)

	// 启动超时清理goroutine
	go func() {
		time.Sleep(s.sessionTimeout)
		s.pendingMu.Lock()
		if pending, exists := s.pendingConns[sessionId]; exists {
			log.Printf("[edge] session %s timeout, closing client connection", sessionId)
			pending.clientConn.Close()
			delete(s.pendingConns, sessionId)
			if pending.agentId != "" {
				s.agentMgr.decrementConnCount(pending.agentId)
			}
		}
		s.pendingMu.Unlock()
	}()
}

func (s *edgeServer) cleanupRoutine(ctx context.Context) {
	ticker := time.NewTicker(s.cleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()

			// 清理过期的待处理连接
			s.pendingMu.Lock()
			for sessionId, pending := range s.pendingConns {
				if now.Sub(pending.timestamp) > s.sessionTimeout {
					log.Printf("[edge] cleaning up expired session %s", sessionId)
					pending.clientConn.Close()
					delete(s.pendingConns, sessionId)
					if pending.agentId != "" {
						s.agentMgr.decrementConnCount(pending.agentId)
					}
				}
			}
			s.pendingMu.Unlock()

			// 清理不健康的agent
			s.cleanupUnhealthyAgents(now)

			// 打印状态信息
			if s.cleanupInterval >= 30*time.Second {
				s.printStats()
			}
		}
	}
}

// 清理不健康的agent
func (s *edgeServer) cleanupUnhealthyAgents(now time.Time) {
	const maxIdleTime = 120 * time.Second // 2分钟无活动则认为不健康

	s.agentMgr.mu.Lock()
	defer s.agentMgr.mu.Unlock()

	for agentId, agent := range s.agentMgr.agents {
		if agent.connected && now.Sub(agent.lastSeen) > maxIdleTime {
			log.Printf("[edge] agent %s idle for %v, marking as disconnected",
				agentId, now.Sub(agent.lastSeen))
			agent.connected = false
			if agent.controlConn != nil {
				agent.controlConn.Close()
				agent.controlConn = nil
			}
		}

		// 清理长时间断开的agent
		if !agent.connected && now.Sub(agent.lastSeen) > 5*time.Minute {
			log.Printf("[edge] removing stale agent %s", agentId)
			delete(s.agentMgr.agents, agentId)
		}
	}
}

// 打印统计信息
func (s *edgeServer) printStats() {
	stats := s.agentMgr.getAgentStats()
	log.Printf("[edge] stats: agents=%d/%d connected, total_conns=%d, regions=%v",
		stats["connected_agents"], stats["total_agents"],
		stats["total_connections"], stats["regions"])
}

func (s *edgeServer) pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)

	go func() {
		defer func() { done <- struct{}{} }()
		_, _ = io.Copy(b, a)
		if tcpConn, ok := b.(*net.TCPConn); ok {
			tcpConn.CloseWrite()
		}
	}()

	go func() {
		defer func() { done <- struct{}{} }()
		_, _ = io.Copy(a, b)
		if tcpConn, ok := a.(*net.TCPConn); ok {
			tcpConn.CloseWrite()
		}
	}()

	<-done
	<-done
}

func generateSessionId() (string, error) {
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
