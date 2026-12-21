package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"server/internal/model"
)

const sendTimeout = 10 * time.Second

func sanitizeHeader(v string) string {
	return strings.ReplaceAll(strings.ReplaceAll(v, "\r", ""), "\n", "")
}

func formatFromHeader(fromName, fromEmail string) string {
	email := sanitizeHeader(strings.TrimSpace(fromEmail))
	name := sanitizeHeader(strings.TrimSpace(fromName))
	if name == "" {
		return email
	}
	return fmt.Sprintf("%s <%s>", mime.QEncoding.Encode("UTF-8", name), email)
}

func buildMessage(cfg model.SMTPConfig, to, subject, body string) []byte {
	to = sanitizeHeader(strings.TrimSpace(to))
	subject = sanitizeHeader(strings.TrimSpace(subject))
	var b strings.Builder
	b.WriteString("From: " + formatFromHeader(cfg.FromName, cfg.FromEmail) + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("UTF-8", subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	return []byte(b.String())
}

// Send 使用 Go 标准库 net/smtp 发送纯文本邮件（支持 TLS 465 / STARTTLS 587 / 明文 25），并支持上下文取消。
func Send(ctx context.Context, cfg model.SMTPConfig, to, subject, body string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	cfg = model.NormalizeSMTPConfig(cfg)
	if err := model.ValidateSMTPConfig(cfg, true); err != nil {
		return err
	}
	to = sanitizeHeader(strings.TrimSpace(to))
	if to == "" {
		return errors.New("收件人邮箱不能为空")
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	dialer := &net.Dialer{Timeout: sendTimeout}
	var conn net.Conn
	var err error
	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}

	if cfg.Security == model.SMTPSecurityTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(sendCtx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(sendCtx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("连接 SMTP 服务器失败: %w", err)
	}
	if deadline, ok := sendCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stopCancel := context.AfterFunc(sendCtx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	defer stopCancel()

	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("创建 SMTP 会话失败: %w", err)
	}
	defer func() {
		_ = client.Quit()
		_ = conn.Close()
	}()

	if cfg.Security == model.SMTPSecurityStartTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("SMTP 服务器不支持 STARTTLS")
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("STARTTLS 握手失败: %w", err)
		}
	}

	if cfg.Username != "" {
		auth := smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 身份验证失败: %w", err)
		}
	}

	if err := client.Mail(cfg.FromEmail); err != nil {
		return fmt.Errorf("设置发件人失败: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("设置收件人失败: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("发送邮件数据失败: %w", err)
	}
	if _, err := w.Write(buildMessage(cfg, to, subject, body)); err != nil {
		_ = w.Close()
		return fmt.Errorf("写入邮件内容失败: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("提交邮件失败: %w", err)
	}
	return nil
}

// SendVerificationCode 发送 6 位数字注册验证码邮件。
func SendVerificationCode(ctx context.Context, cfg model.SMTPConfig, siteName, to, code string) error {
	siteName = strings.TrimSpace(siteName)
	if siteName == "" {
		siteName = "EcoHub"
	}
	subject := fmt.Sprintf("[%s] 注册验证码", siteName)
	body := fmt.Sprintf("您好，\r\n\r\n您正在注册 %s 账号，验证码为：%s\r\n\r\n验证码 10 分钟内有效，请勿泄露给他人。若非本人操作，请忽略此邮件。\r\n", siteName, code)
	return Send(ctx, cfg, to, subject, body)
}
