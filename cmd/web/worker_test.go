package main

import (
	"bufio"
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/campaigns"
	"estetica/internal/messaging"
	"estetica/internal/platform/database"
	_ "github.com/lib/pq"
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

func TestWorkerFairMultiClinicBatching500Clinics(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	const schema = "studio_worker_500"
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx := context.Background()
	_, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })
	u, _ := url.Parse(dsn)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	// Seed 500 active clinics.
	if _, err := db.ExecContext(ctx, `INSERT INTO clinics(name, timezone, active) SELECT 'Clínica ' || g, 'UTC', true FROM generate_series(1, 500) AS g`); err != nil {
		t.Fatal(err)
	}
	// Seed a due scheduled campaign on clinic #51 and clinic #500 (proving no starvation beyond 50).
	var c51, c500 int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM clinics ORDER BY id ASC OFFSET 50 LIMIT 1`).Scan(&c51); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM clinics ORDER BY id ASC OFFSET 499 LIMIT 1`).Scan(&c500); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)
	cpStore := campaigns.NewStore(db, func() time.Time { return now })
	alStore := alerts.NewStore(db, func() time.Time { return now })
	for _, cid := range []int64{c51, c500} {
		campID, err := cpStore.Create(ctx, cid, 0, campaigns.CampaignInput{
			Name: "Auto", Objective: campaigns.ObjectiveFillSlots,
			StartsOn: "2026-04-15", EndsOn: "2026-04-30", Recurrence: campaigns.RecurrenceOnce,
			Channel: "whatsapp",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := cpStore.Transition(ctx, cid, 0, campID, campaigns.StatusScheduled); err != nil {
			t.Fatal(err)
		}
	}

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	// 10 ticks of batch size 50 must advance cleanly across ALL 500 clinics (cursor == 500).
	for tick := 1; tick <= 10; tick++ {
		if _, hadErr, err := processClinicBatch(ctx, db, alStore, cpStore, 50, now, logger); err != nil || hadErr {
			t.Fatalf("tick %d failed: hadErr=%v err=%v", tick, hadErr, err)
		}
	}
	var cursor int64
	if err := db.QueryRowContext(ctx, `SELECT last_clinic_id FROM worker_cursors WHERE worker_name=$1`, clinicCursorWorkerName).Scan(&cursor); err != nil {
		t.Fatal(err)
	}
	if cursor != c500 {
		t.Fatalf("expected worker cursor at clinic #500 (%d) after 10 ticks, got %d", c500, cursor)
	}
	for _, cid := range []int64{c51, c500} {
		var status string
		var materialized bool
		if err := db.QueryRowContext(ctx, `SELECT c.status, o.materialized_at IS NOT NULL FROM campaigns c JOIN campaign_occurrences o ON o.clinic_id=c.clinic_id AND o.campaign_id=c.id WHERE c.clinic_id=$1 LIMIT 1`, cid).Scan(&status, &materialized); err != nil {
			t.Fatal(err)
		}
		if status != campaigns.StatusActive || !materialized {
			t.Fatalf("expected clinic %d campaign active & materialized (including 0-eligible), got status=%s materialized=%v", cid, status, materialized)
		}
	}
	// Tick 11 wraps immediately to process clinics 1..50 (leaving cursor at clinic #50).
	var c50 int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM clinics ORDER BY id ASC OFFSET 49 LIMIT 1`).Scan(&c50); err != nil {
		t.Fatal(err)
	}
	if _, hadErr, err := processClinicBatch(ctx, db, alStore, cpStore, 50, now, logger); err != nil || hadErr {
		t.Fatalf("tick 11 failed: hadErr=%v err=%v", hadErr, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT last_clinic_id FROM worker_cursors WHERE worker_name=$1`, clinicCursorWorkerName).Scan(&cursor); err != nil {
		t.Fatal(err)
	}
	if cursor != c50 {
		t.Fatalf("expected worker cursor to wrap into next cycle at clinic #50 (%d), got %d", c50, cursor)
	}
}

func TestWorkerFairMultiClinicSizesAndWrap(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	cases := []struct {
		name         string
		count        int
		ticksToWrap  int
		expectCursor int64 // 0 means wrapped back to start
	}{
		{"1_clinic", 1, 1, 0},
		{"50_clinics", 50, 1, -1}, // exact batch multiple stays at last clinic until next tick wraps
		{"51_clinics", 51, 2, 0},
		{"100_clinics", 100, 2, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			schema := "studio_worker_" + tc.name
			admin, err := sql.Open("postgres", dsn)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = admin.Close() })
			ctx := context.Background()
			_, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
			if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })
			u, _ := url.Parse(dsn)
			q := u.Query()
			q.Set("search_path", schema)
			u.RawQuery = q.Encode()
			db, err := sql.Open("postgres", u.String())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if err := database.Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO clinics(name, timezone, active) SELECT 'Clínica ' || g, 'UTC', true FROM generate_series(1, $1) AS g`, tc.count); err != nil {
				t.Fatal(err)
			}
			var lastClinicID int64
			if err := db.QueryRowContext(ctx, `SELECT MAX(id) FROM clinics`).Scan(&lastClinicID); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)
			cpStore := campaigns.NewStore(db, func() time.Time { return now })
			alStore := alerts.NewStore(db, func() time.Time { return now })
			campID, err := cpStore.Create(ctx, lastClinicID, 0, campaigns.CampaignInput{
				Name: "Last", Objective: campaigns.ObjectiveFillSlots,
				StartsOn: "2026-04-15", EndsOn: "2026-04-30", Recurrence: campaigns.RecurrenceOnce,
				Channel: "whatsapp",
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := cpStore.Transition(ctx, lastClinicID, 0, campID, campaigns.StatusScheduled); err != nil {
				t.Fatal(err)
			}
			logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
			for tick := 1; tick <= tc.ticksToWrap; tick++ {
				if _, hadErr, err := processClinicBatch(ctx, db, alStore, cpStore, 50, now, logger); err != nil || hadErr {
					t.Fatalf("tick %d failed: hadErr=%v err=%v", tick, hadErr, err)
				}
			}
			var status string
			var materialized bool
			if err := db.QueryRowContext(ctx, `SELECT c.status, o.materialized_at IS NOT NULL FROM campaigns c JOIN campaign_occurrences o ON o.clinic_id=c.clinic_id AND o.campaign_id=c.id WHERE c.clinic_id=$1 AND c.id=$2`, lastClinicID, campID).Scan(&status, &materialized); err != nil {
				t.Fatal(err)
			}
			if status != campaigns.StatusActive || !materialized {
				t.Fatalf("last clinic %d not processed: status=%s materialized=%v", lastClinicID, status, materialized)
			}
			var cursor int64
			if err := db.QueryRowContext(ctx, `SELECT last_clinic_id FROM worker_cursors WHERE worker_name=$1`, clinicCursorWorkerName).Scan(&cursor); err != nil {
				t.Fatal(err)
			}
			want := tc.expectCursor
			if want < 0 {
				want = lastClinicID
			}
			if cursor != want {
				t.Fatalf("expected cursor=%d, got %d", want, cursor)
			}
		})
	}
}
