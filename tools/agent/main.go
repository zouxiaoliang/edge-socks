package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	var (
		edgeAddr       string
		token          string
		connectTimeout time.Duration
		maxRetries     int
		agentId        string
		region         string
	)

	flag.StringVar(&edgeAddr, "edge", env("AGENT_EDGE", "127.0.0.1:7000"), "edge 的隧道地址")
	flag.StringVar(&token, "token", env("AGENT_TOKEN", "changeme"), "认证 token，需与 EDGE_TOKEN 一致")
	flag.DurationVar(&connectTimeout, "connect-timeout", 10*time.Second, "连接超时时间")
	flag.IntVar(&maxRetries, "max-retries", 5, "最大重试次数")
	flag.StringVar(&agentId, "agent-id", env("AGENT_ID", ""), "agent唯一标识符，为空时自动生成")
	flag.StringVar(&region, "region", env("AGENT_REGION", "default"), "agent所在区域标识")
	flag.Parse()

	// 如果没有指定agent ID，自动生成一个
	if agentId == "" {
		hostname, _ := os.Hostname()
		if hostname == "" {
			hostname = "unknown"
		}
		agentId = fmt.Sprintf("%s_%d", hostname, time.Now().Unix())
	}

	log.Printf("[agent] starting TCP-over-TCP mode with multi-agent support")
	log.Printf("[agent] agent ID: %s", agentId)
	log.Printf("[agent] region: %s", region)
	log.Printf("[agent] edge address: %s", edgeAddr)
	log.Printf("[agent] connect timeout: %v", connectTimeout)

	// 创建context用于优雅关闭
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 处理信号
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		log.Printf("[agent] received shutdown signal")
		cancel()
	}()

	// 启动agent服务
	retry := 2 * time.Second
	retryCount := 0

	for {
		select {
		case <-ctx.Done():
			log.Printf("[agent] shutting down")
			return
		default:
			err := runAgent(ctx, edgeAddr, token, connectTimeout, agentId, region)
			if err != nil {
				retryCount++
				if retryCount > maxRetries {
					log.Printf("[agent] max retries exceeded, exiting")
					return
				}

				log.Printf("[agent] error: %v, retry %d/%d in %v", err, retryCount, maxRetries, retry)

				select {
				case <-ctx.Done():
					return
				case <-time.After(retry):
					if retry < 30*time.Second {
						retry *= 2
					}
				}
			} else {
				// 成功运行后重置重试计数
				retryCount = 0
				retry = 2 * time.Second
			}
		}
	}
}

func runAgent(ctx context.Context, edgeAddr, token string, connectTimeout time.Duration, agentId, region string) error {
	log.Printf("[agent] connecting to edge %s", edgeAddr)

	// 连接到edge的控制端口
	dialer := &net.Dialer{
		Timeout: connectTimeout,
	}

	controlConn, err := dialer.DialContext(ctx, "tcp", edgeAddr)
	if err != nil {
		return fmt.Errorf("failed to connect to edge: %w", err)
	}
	defer controlConn.Close()

	// 发送认证token、agent ID和区域信息
	err = sendAuth(controlConn, token, agentId, region)
	if err != nil {
		return fmt.Errorf("authentication failed: %w", err)
	}

	log.Printf("[agent] authenticated successfully as %s in region %s", agentId, region)

	// 监听来自edge的连接请求
	return handleControlConnection(ctx, controlConn, edgeAddr, token, connectTimeout)
}

func sendAuth(conn net.Conn, token, agentId, region string) error {
	// 发送认证消息: AUTH <token> <agent_id> <region>\n
	authMsg := fmt.Sprintf("AUTH %s %s %s\n", token, agentId, region)
	_, err := conn.Write([]byte(authMsg))
	if err != nil {
		return err
	}

	// 读取响应
	reader := bufio.NewReader(conn)
	response, err := reader.ReadString('\n')
	if err != nil {
		return err
	}

	if response != "OK\n" {
		return fmt.Errorf("authentication rejected: %s", response)
	}

	return nil
}

func handleControlConnection(ctx context.Context, controlConn net.Conn, edgeAddr, token string, connectTimeout time.Duration) error {
	reader := bufio.NewReader(controlConn)

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
			// 设置读取超时
			controlConn.SetReadDeadline(time.Now().Add(30 * time.Second))

			// 读取来自edge的请求
			line, err := reader.ReadString('\n')
			if err != nil {
				if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
					continue // 超时继续等待
				}
				return fmt.Errorf("control connection error: %w", err)
			}

			// 解析请求
			line = line[:len(line)-1] // 去掉换行符

			if len(line) > 8 && line[:8] == "CONNECT " {
				sessionId := line[8:]
				go handleNewConnection(ctx, sessionId, edgeAddr, token, connectTimeout)
			} else if line == "PING" {
				// 响应心跳
				controlConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				controlConn.Write([]byte("PONG\n"))
				controlConn.SetWriteDeadline(time.Time{})
			}
		}
	}
}

func handleNewConnection(ctx context.Context, sessionId, edgeAddr, token string, connectTimeout time.Duration) {
	log.Printf("[agent] handling new connection: %s", sessionId)

	// 建立新的TCP连接到edge的数据端口
	dataAddr := edgeAddr // 使用相同地址，但会通过session_id区分

	dialer := &net.Dialer{
		Timeout: connectTimeout,
	}

	dataConn, err := dialer.DialContext(ctx, "tcp", dataAddr)
	if err != nil {
		log.Printf("[agent] failed to connect for session %s: %v", sessionId, err)
		return
	}
	defer dataConn.Close()

	// 发送数据连接认证: DATA <token> <session_id>\n
	dataAuth := fmt.Sprintf("DATA %s %s\n", token, sessionId)
	_, err = dataConn.Write([]byte(dataAuth))
	if err != nil {
		log.Printf("[agent] failed to send data auth for session %s: %v", sessionId, err)
		return
	}

	// 读取确认
	reader := bufio.NewReader(dataConn)
	response, err := reader.ReadString('\n')
	if err != nil || response != "OK\n" {
		log.Printf("[agent] data auth failed for session %s: %v", sessionId, err)
		return
	}

	// 现在这个连接就是一个SOCKS5连接，直接处理
	handleSocks5(dataConn)
}

// =============== SOCKS5 处理（NO-AUTH + CONNECT） ===============

func handleSocks5(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)

	// 1) 握手：VER NMETHODS METHODS...
	ver, _ := br.ReadByte()
	if ver != 0x05 {
		return
	}
	nm, err := br.ReadByte()
	if err != nil {
		return
	}
	methods := make([]byte, int(nm))
	if _, err := io.ReadFull(br, methods); err != nil {
		return
	}
	// 选择 0x00 无认证
	if _, err := c.Write([]byte{0x05, 0x00}); err != nil {
		return
	}

	// 2) 请求：VER CMD RSV ATYP DST.ADDR DST.PORT
	header := make([]byte, 4)
	if _, err := io.ReadFull(br, header); err != nil {
		return
	}
	cmd := header[1]
	atyp := header[3]

	if cmd != 0x01 { // CONNECT
		replySocks5(c, 0x07, nil, 0) // command not supported
		return
	}

	dstAddr, err := readAddr(br, atyp)
	if err != nil {
		replySocks5(c, 0x08, nil, 0) // addr error
		return
	}

	var portBuf [2]byte
	if _, err := io.ReadFull(br, portBuf[:]); err != nil {
		replySocks5(c, 0x01, nil, 0)
		return
	}
	port := binary.BigEndian.Uint16(portBuf[:])
	target := fmt.Sprintf("%s:%d", dstAddr, port)

	// 3) 连接目标 (使用超时)
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
	}
	dst, err := dialer.Dial("tcp", target)
	if err != nil {
		log.Printf("[agent] failed to connect to %s: %v", target, err)
		replySocks5(c, 0x05, nil, 0) // connection refused
		return
	}
	defer dst.Close()

	// 4) 回复成功
	if err := replySocks5(c, 0x00, net.IPv4zero, 0); err != nil {
		return
	}

	// 5) 开始转发
	pipe(c, dst)
}

func readAddr(r *bufio.Reader, atyp byte) (string, error) {
	switch atyp {
	case 0x01: // IPv4
		ip := make([]byte, 4)
		if _, err := io.ReadFull(r, ip); err != nil {
			return "", err
		}
		return net.IP(ip).String(), nil
	case 0x03: // DOMAIN
		l, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		b := make([]byte, int(l))
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		return string(b), nil
	case 0x04: // IPv6
		ip := make([]byte, 16)
		if _, err := io.ReadFull(r, ip); err != nil {
			return "", err
		}
		return net.IP(ip).String(), nil
	default:
		return "", errors.New("bad atyp")
	}
}

func replySocks5(c net.Conn, rep byte, bndIP net.IP, bndPort uint16) error {
	resp := []byte{0x05, rep, 0x00}
	if bndIP == nil || len(bndIP) == 0 {
		resp = append(resp, 0x01, 0, 0, 0, 0, 0, 0)
		_, err := c.Write(resp)
		return err
	}
	if ip4 := bndIP.To4(); ip4 != nil {
		resp = append(resp, 0x01)
		resp = append(resp, ip4...)
	} else {
		resp = append(resp, 0x04)
		resp = append(resp, bndIP.To16()...)
	}
	var p [2]byte
	binary.BigEndian.PutUint16(p[:], bndPort)
	resp = append(resp, p[:]...)
	_, err := c.Write(resp)
	return err
}

func pipe(a, b net.Conn) {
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

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
