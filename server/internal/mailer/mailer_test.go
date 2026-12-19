package mailer

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"

	"server/internal/model"
)

func TestSend_PlainMockSMTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	received := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		_, _ = conn.Write([]byte("220 mock SMTP ready\r\n"))
		var dataBuf strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if strings.TrimSpace(line) == "." {
					inData = false
					received <- dataBuf.String()
					_, _ = conn.Write([]byte("250 OK\r\n"))
					continue
				}
				dataBuf.WriteString(line)
				continue
			}
			upper := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				_, _ = conn.Write([]byte("250 mock\r\n"))
			case strings.HasPrefix(upper, "MAIL FROM:"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(upper, "RCPT TO:"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case upper == "DATA":
				inData = true
				_, _ = conn.Write([]byte("354 Start mail input\r\n"))
			case upper == "QUIT":
				_, _ = conn.Write([]byte("221 Bye\r\n"))
				return
			default:
				_, _ = conn.Write([]byte("250 OK\r\n"))
			}
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	err = SendVerificationCode(context.Background(), model.SMTPConfig{
		Enabled:   true,
		Host:      "127.0.0.1",
		Port:      port,
		Security:  model.SMTPSecurityNone,
		FromEmail: "noreply@example.com",
		FromName:  "EcoHub",
	}, "EcoHub", "alice@example.com", "123456")
	if err != nil {
		t.Fatalf("SendVerificationCode failed: %v", err)
	}
	msg := <-received
	if !strings.Contains(msg, "123456") || !strings.Contains(msg, "To: alice@example.com") {
		t.Fatalf("unexpected email content: %s", msg)
	}
}

func TestSend_ContextCanceled(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	// 模拟不返回任何数据的挂起 SMTP 服务端，验证取消 ctx 可立即中止阻塞。
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 16)
		_, _ = conn.Read(buf)
	}()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	port := ln.Addr().(*net.TCPAddr).Port
	err = Send(ctx, model.SMTPConfig{
		Enabled:   true,
		Host:      "127.0.0.1",
		Port:      port,
		Security:  model.SMTPSecurityNone,
		FromEmail: "noreply@example.com",
	}, "alice@example.com", "subject", "body")
	if err == nil {
		t.Fatal("expected error when context is already canceled")
	}
	_ = ln.Close()
	<-done
}
