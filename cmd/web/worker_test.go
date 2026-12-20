package main

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"estetica/internal/messaging"
)

func TestStartWorkerGracefulShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Setenv("WORKER_TICK_SECONDS", "3600")
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	done := startWorker(ctx, nil, logger)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not shut down promptly after context cancellation")
	}
}

func TestConfiguredSenderLocalFallbackAndLoopback(t *testing.T) {
	t.Run("local falls back to MAILPIT_ADDR", func(t *testing.T) {
		t.Setenv("APP_ENV", "local")
		t.Setenv("SMTP_ADDR", "")
		t.Setenv("SMTP_FROM", "")
		t.Setenv("MAILPIT_ADDR", "127.0.0.1:1025")
		s, ok := configuredSender().(messaging.LocalSMTPSender)
		if !ok {
			t.Fatalf("expected LocalSMTPSender, got %T", configuredSender())
		}
		if s.Addr != "127.0.0.1:1025" || s.From != defaultLocalSMTPFrom {
			t.Fatalf("unexpected local sender config: %+v", s)
		}
	})
	t.Run("explicit SMTP_ADDR overrides MAILPIT_ADDR", func(t *testing.T) {
		t.Setenv("APP_ENV", "local")
		t.Setenv("SMTP_ADDR", "127.0.0.1:2525")
		t.Setenv("SMTP_FROM", "clinica@estudio.local")
		t.Setenv("MAILPIT_ADDR", "127.0.0.1:1025")
		s, ok := configuredSender().(messaging.LocalSMTPSender)
		if !ok || s.Addr != "127.0.0.1:2525" || s.From != "clinica@estudio.local" {
			t.Fatalf("unexpected explicit sender config: %+v", configuredSender())
		}
	})
	t.Run("non-local refuses implicit MAILPIT_ADDR", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("SMTP_ADDR", "")
		t.Setenv("SMTP_FROM", "")
		t.Setenv("MAILPIT_ADDR", "127.0.0.1:1025")
		if _, ok := configuredSender().(unconfiguredSender); !ok {
			t.Fatalf("expected unconfiguredSender in non-local env, got %T", configuredSender())
		}
	})
	t.Run("loopback SMTP delivery captures message", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		captured := make(chan string, 1)
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = io.WriteString(conn, "220 localhost ESMTP\r\n")
			rd := bufio.NewReader(conn)
			var data strings.Builder
			inData := false
			for {
				line, err := rd.ReadString('\n')
				if err != nil {
					break
				}
				if inData {
					if line == ".\r\n" {
						_, _ = io.WriteString(conn, "250 OK\r\n")
						inData = false
						captured <- data.String()
						continue
					}
					data.WriteString(line)
					continue
				}
				up := strings.ToUpper(line)
				switch {
				case strings.HasPrefix(up, "EHLO"), strings.HasPrefix(up, "HELO"):
					_, _ = io.WriteString(conn, "250 localhost\r\n")
				case strings.HasPrefix(up, "MAIL FROM:"), strings.HasPrefix(up, "RCPT TO:"):
					_, _ = io.WriteString(conn, "250 OK\r\n")
				case strings.HasPrefix(up, "DATA"):
					_, _ = io.WriteString(conn, "354 End data with <CR><LF>.<CR><LF>\r\n")
					inData = true
				case strings.HasPrefix(up, "QUIT"):
					_, _ = io.WriteString(conn, "221 Bye\r\n")
					return
				default:
					_, _ = io.WriteString(conn, "250 OK\r\n")
				}
			}
		}()

		t.Setenv("APP_ENV", "local")
		t.Setenv("SMTP_ADDR", "")
		t.Setenv("SMTP_FROM", "")
		t.Setenv("MAILPIT_ADDR", ln.Addr().String())
		sender := configuredSender()
		if err := sender.Send(context.Background(), messaging.OutgoingEmail{
			To:      "cliente@example.test",
			Subject: "Lembrete local",
			Body:    "Teste local capturado",
		}); err != nil {
			t.Fatalf("expected loopback send to succeed, got %v", err)
		}
		select {
		case body := <-captured:
			if !strings.Contains(body, "Subject: Lembrete local") || !strings.Contains(body, "Teste local capturado") {
				t.Fatalf("captured unexpected SMTP payload: %q", body)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for fake SMTP payload")
		}
	})
}
