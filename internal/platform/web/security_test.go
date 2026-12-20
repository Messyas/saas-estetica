package web

import (
	"database/sql"
	"github.com/pquerna/otp/totp"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestFactors(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("banco ausente")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(q string) {
		if _, e := db.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
	exec("CREATE SCHEMA studio_factors")
	defer exec("DROP SCHEMA studio_factors CASCADE")
	exec("SET search_path=studio_factors")
	if e = Migrate(db); e != nil {
		t.Fatal(e)
	}
	const pass = "minha frase de teste forte"
	const email = "ana@example.org"
	if Create(db, "A", email, strings.Repeat("a", 18)) == nil {
		t.Fatal("senha repetitiva aceita")
	}
	if e = Create(db, "A", email, pass); e != nil {
		t.Fatal(e)
	}
	t.Setenv("MFA_KEY", strings.Repeat("01", 32))
	t.Setenv("GOOGLE_CLIENT_ID", "local-test")
	t.Setenv("GOOGLE_CLIENT_SECRET", "fake")
	t.Setenv("APP_URL", "https://crm.test")
	h := New(db, slog.Default(), true)
	jar := map[string]*http.Cookie{}
	call := func(path string, data url.Values, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := "POST"
		if data == nil {
			method = "GET"
		}
		r := httptest.NewRequest(method, "https://crm.test"+path, strings.NewReader(data.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range jar {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s retornou %d, esperado %d", path, w.Code, status)
		}
		for _, c := range w.Result().Cookies() {
			jar[c.Name] = c
		}
		return w
	}
	inbox := testInbox(t)
	form := url.Values{"email": {email}, "password": {pass}}
	call("/login", form, 303)
	call("/seguranca/senha", url.Values{"password": {pass}, "new": {"outra frase muito longa"}, "confirm": {"diferente"}}, 400)
	idApp := app{db: db, secure: true}
	identity := func(link bool, sub string, status int) {
		r := httptest.NewRequest("GET", "https://crm.test/google/callback", nil)
		r.AddCookie(jar["studio"])
		var key []byte
		if link {
			key = token(r)
		}
		w := httptest.NewRecorder()
		idApp.googleIdentity(w, r, key, sub, email)
		if w.Code != status {
			t.Fatalf("google %d esperado %d", w.Code, status)
		}
		for _, c := range w.Result().Cookies() {
			jar[c.Name] = c
		}
	}
	call("/email/enviar", url.Values{}, 303)
	verify := url.Values{"ticket": {inbox()}}
	call("/email/confirmar", verify, 303)
	call("/email/confirmar", verify, 401)
	identity(false, "subject-1", 401)
	identity(true, "subject-1", 303)
	identity(false, "subject-2", 401)
	start := call("/seguranca/ativar", form, 200)
	secret := regexp.MustCompile("<code>([A-Z2-7]+)</code>").FindStringSubmatch(start.Body.String())
	if len(secret) != 2 {
		t.Fatal("chave ausente")
	}
	code, _ := totp.GenerateCode(secret[1], time.Now())
	otp := url.Values{"code": {code}}
	res := call("/seguranca/confirmar", otp, 200)
	codes := regexp.MustCompile("<li><code>([A-Z2-7]+)</code>").FindAllStringSubmatch(res.Body.String(), -1)
	if len(codes) != 8 {
		t.Fatal("reservas")
	}
	call("/", nil, 303)
	call("/login", form, 303)
	call("/", nil, 303)
	call("/segundo-fator", otp, 401)
	backup := url.Values{"code": {codes[0][1]}}
	call("/segundo-fator", backup, 303)
	call("/", nil, 200)
	call("/logout", form, 303)
	call("/login", form, 303)
	call("/segundo-fator", backup, 401)
	identity(false, "subject-1", 303)
	call("/", nil, 303)
	call("/segundo-fator", url.Values{"code": {codes[1][1]}}, 303)
	call("/conta", nil, 200)
	call("/seguranca/senha", url.Values{"password": {pass}, "new": {"outra frase muito longa"}, "confirm": {"outra frase muito longa"}, "code": {codes[2][1]}}, 303)
	call("/", nil, 303)
	call("/login", form, 401)
	w := call("/google", nil, 303)
	u, _ := url.Parse(w.Header().Get("Location"))
	for _, k := range []string{"state", "nonce", "code_challenge"} {
		if u.Query().Get(k) == "" {
			t.Fatal(k)
		}
	}
	call("/google/callback?state=errado&code=falso", nil, 400)
	call("/recuperar", form, 200)
	reset := url.Values{"ticket": {inbox()}, "new": {"terceira senha longa forte"}, "confirm": {"terceira senha longa forte"}}
	call("/recuperar/confirmar", reset, 303)
	call("/recuperar/confirmar", reset, 401)
	form.Set("password", reset.Get("new"))
	call("/login", form, 303)
	call("/", nil, 303)
	call("/segundo-fator", url.Values{"code": {codes[3][1]}}, 303)
	call("/", nil, 200)
}

// testInbox aceita somente SMTP local descartável. Não entrega mensagens externas.
func testInbox(t *testing.T) func() string {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { l.Close() })
	t.Setenv("APP_ENV", "local")
	t.Setenv("MAILPIT_ADDR", l.Addr().String())
	messages := make(chan string, 2)
	go func() {
		for {
			conn, e := l.Accept()
			if e != nil {
				return
			}
			c := textproto.NewConn(conn)
			conn.SetDeadline(time.Now().Add(4 * time.Second))
			c.PrintfLine("220 localhost")
			for {
				line, e := c.ReadLine()
				if e != nil {
					break
				}
				if line == "QUIT" {
					c.PrintfLine("221 bye")
					break
				}
				if line == "DATA" {
					c.PrintfLine("354 send")
					data, e := c.ReadDotBytes()
					if e != nil {
						break
					}
					messages <- string(data)
				}
				c.PrintfLine("250 ok")
			}
			c.Close()
		}
	}()
	return func() string {
		select {
		case msg := <-messages:
			m := regexp.MustCompile("minutos: ([A-Z2-7]+)").FindStringSubmatch(msg)
			if len(m) != 2 {
				t.Fatal("mensagem sem código")
			}
			return m[1]
		case <-time.After(5 * time.Second):
			t.Fatal("SMTP sem resposta")
			return ""
		}
	}
}
