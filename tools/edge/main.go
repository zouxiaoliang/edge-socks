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
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// Agent连接管理
type agentManager struct {
	controlConn net.Conn
	mu          sync.RWMutex
	connected   bool
	lastSeen    time.Time
}

// 等待中的数据连接
type pendingConnection struct {
	sessionId  string
	clientConn net.Conn
	timestamp  time.Time
}

// 全局状态
type edgeServer struct {
	agent           *agentManager
	pendingConns    map[string]*pendingConnection
	pendingMu       sync.RWMutex
	cleanupInterval time.Duration
	sessionTimeout  time.Duration
}

func main() {
	var (
		publicListen    string
		tunnelListen    string
		sharedToken     string
		sessionTimeout  time.Duration
		cleanupInterval time.Duration
	)

	flag.StringVar(&publicListen, "public", env("EDGE_PUBLIC", ":1080"), "客户端连接的 SOCKS 端口（对外）")
	flag.StringVar(&tunnelListen, "tunnel", env("EDGE_TUNNEL", ":7000"), "agent 连接的隧道端口")
	flag.StringVar(&sharedToken, "token", env("EDGE_TOKEN", "changeme"), "双端一致的认证 token")
	flag.DurationVar(&sessionTimeout, "session-timeout", 30*time.Second, "session超时时间")
	flag.DurationVar(&cleanupInterval, "cleanup-interval", 10*time.Second, "清理间隔时间")
	flag.Parse()

	log.Printf("[edge] starting TCP-over-TCP mode")
	log.Printf("[edge] public=%s tunnel=%s", publicListen, tunnelListen)

	// 创建服务器实例
	server := &edgeServer{
		agent:           &agentManager{},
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
		// 控制连接
		receivedToken := line[5 : len(line)-1] // 去掉换行符
		if receivedToken != token {
			conn.Write([]byte("ERROR\n"))
			log.Printf("[edge] invalid token from %s", conn.RemoteAddr())
			return
		}

		conn.Write([]byte("OK\n"))
		log.Printf("[edge] agent control connection established from %s", conn.RemoteAddr())

		s.handleControlConnection(ctx, conn)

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

func (s *edgeServer) handleControlConnection(ctx context.Context, conn net.Conn) {
	s.agent.mu.Lock()
	s.agent.controlConn = conn
	s.agent.connected = true
	s.agent.lastSeen = time.Now()
	s.agent.mu.Unlock()

	// 启动心跳goroutine
	go s.heartbeatRoutine(ctx)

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
				log.Printf("[edge] control connection lost: %v", err)
				s.agent.mu.Lock()
				s.agent.connected = false
				s.agent.controlConn = nil
				s.agent.mu.Unlock()
				return
			}

			line = line[:len(line)-1] // 去掉换行符
			if line == "PONG" {
				s.agent.mu.Lock()
				s.agent.lastSeen = time.Now()
				s.agent.mu.Unlock()
			}
		}
	}
}

func (s *edgeServer) heartbeatRoutine(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.agent.mu.Lock()
			if s.agent.controlConn != nil {
				s.agent.controlConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				_, err := s.agent.controlConn.Write([]byte("PING\n"))
				s.agent.controlConn.SetWriteDeadline(time.Time{})
				if err != nil {
					log.Printf("[edge] heartbeat failed: %v", err)
					s.agent.connected = false
					s.agent.controlConn = nil
					s.agent.mu.Unlock()
					return
				}
			}
			s.agent.mu.Unlock()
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

	defer pending.clientConn.Close()

	log.Printf("[edge] bridging session %s", sessionId)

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

	// 检查agent是否连接
	s.agent.mu.RLock()
	agentConnected := s.agent.connected && s.agent.controlConn != nil
	s.agent.mu.RUnlock()

	if !agentConnected {
		log.Printf("[edge] no agent connected, rejecting client")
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
	}

	s.pendingMu.Lock()
	s.pendingConns[sessionId] = pending
	s.pendingMu.Unlock()

	// 通知agent建立新连接
	s.agent.mu.Lock()
	if s.agent.controlConn != nil {
		connectMsg := fmt.Sprintf("CONNECT %s\n", sessionId)
		s.agent.controlConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, err = s.agent.controlConn.Write([]byte(connectMsg))
		s.agent.controlConn.SetWriteDeadline(time.Time{})
	}
	s.agent.mu.Unlock()

	if err != nil {
		log.Printf("[edge] failed to notify agent: %v", err)
		s.pendingMu.Lock()
		delete(s.pendingConns, sessionId)
		s.pendingMu.Unlock()
		clientConn.Close()
		return
	}

	log.Printf("[edge] created session %s, waiting for agent", sessionId)

	// 启动超时清理goroutine
	go func() {
		time.Sleep(s.sessionTimeout)
		s.pendingMu.Lock()
		if pending, exists := s.pendingConns[sessionId]; exists {
			log.Printf("[edge] session %s timeout, closing client connection", sessionId)
			pending.clientConn.Close()
			delete(s.pendingConns, sessionId)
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
			s.pendingMu.Lock()
			for sessionId, pending := range s.pendingConns {
				if now.Sub(pending.timestamp) > s.sessionTimeout {
					log.Printf("[edge] cleaning up expired session %s", sessionId)
					pending.clientConn.Close()
					delete(s.pendingConns, sessionId)
				}
			}
			s.pendingMu.Unlock()
		}
	}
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
