package web

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"estetica/internal/platform/fault"

	"github.com/pquerna/otp/totp"
)

func validPassword(p, email string) bool {
	x := normalize(p)
	if !utf8.ValidString(p) || utf8.RuneCountInString(p) < 15 || len(p) > 512 || x == "" || x == email || x == strings.Split(email, "@")[0] {
		return false
	}
	switch x {
	case "123456789012345", "1234567890123456", "passwordpassword", "qwertyuiopasdfgh", "senha1234567890":
		return false
	}
	for n := 1; n <= 8 && n <= len(x)/2; n++ {
		if strings.Repeat(x[:n], len(x)/n) == x {
			return false
		}
	}
	return true
}
func vault() cipher.AEAD {
	key, e := hex.DecodeString(os.Getenv("MFA_KEY"))
	if e != nil || len(key) != 32 {
		return nil
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	v, err := cipher.NewGCMWithRandomNonce(b)
	if err != nil {
		return nil
	}
	return v
}
func checkCode(tx *sql.Tx, id int64, sealed []byte, code string, backup bool) *fault.Error {
	const op = "mfa.verify"
	invalid := func() *fault.Error { return fault.New(fault.CodeInvalidFactor, op, 401, nil) }
	if len(sealed) == 0 {
		return invalid()
	}
	v := vault()
	if v == nil {
		return fault.New(fault.CodeMFAKeyUnavailable, op, 503, nil)
	}
	secret, err := v.Open(nil, nil, sealed, []byte(strconv.FormatInt(id, 10)))
	if err != nil {
		return fault.New(fault.CodeMFASecretDecryptFailed, op, 503, err)
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	consume := func(err error) *fault.Error {
		if errors.Is(err, sql.ErrNoRows) {
			return invalid()
		}
		if err != nil {
			return fault.New(fault.CodeMFAConsumeFailed, op, 503, err)
		}
		return nil
	}
	if backup && len(code) == 26 {
		var ok bool
		return consume(tx.QueryRow("DELETE FROM recovery WHERE account=$1 AND value=$2 RETURNING true", id, digest(code)).Scan(&ok))
	}
	now := time.Now()
	for _, shift := range []int{0, -1, 1} {
		t := now.Add(time.Duration(shift) * 30 * time.Second)
		want, err := totp.GenerateCode(string(secret), t)
		if err != nil {
			return fault.New(fault.CodeMFACodeGenerationFailed, op, 503, err)
		}
		if subtle.ConstantTimeCompare([]byte(code), []byte(want)) == 1 {
			var ok bool
			return consume(tx.QueryRow("UPDATE accounts SET last_step=$2 WHERE id=$1 AND last_step<$2 RETURNING true", id, t.Unix()/30).Scan(&ok))
		}
	}
	return invalid()
}
func (a *app) security(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "security.parse_form", 400)
		return
	}
	if token(r) == nil {
		reject(w, fault.CodeInvalidSession, "security.session", 401)
		return
	}
	ctx := r.Context()
	key := token(r)
	challenge := r.URL.Path == "/second-factor"
	var id int64
	if err := a.db.QueryRowContext(ctx, "SELECT account FROM sessions WHERE token=$1 AND expires>now() AND pending=$2", key, challenge).Scan(&id); err != nil {
		queryFailure(w, err, fault.CodeInvalidSession, "security.session", 401)
		return
	}
	limit := "factor:" + strconv.FormatInt(id, 10)
	if !a.allow(w, r, limit) {
		return
	}
	select {
	case a.slots <- true:
		defer func() { <-a.slots }()
	default:
		unavailable(w, fault.CodeAuthCapacityExceeded, "security.verify", nil)
		return
	}
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		unavailable(w, fault.CodeTransactionBeginFailed, "security.update", e)
		return
	}
	defer rollback(w, tx, "security.update")
	var salt, hash, secret, setup []byte
	var email string
	if err := tx.QueryRow(`SELECT salt,hash,email,factor,CASE WHEN setup_until>now() THEN setup END FROM accounts JOIN sessions ON account=id WHERE token=$1 AND account=$2 AND expires>now() AND pending=$3 FOR UPDATE`, key, id, challenge).Scan(&salt, &hash, &email, &secret, &setup); err != nil {
		queryFailure(w, err, fault.CodeInvalidSession, "security.lock_session", 401)
		return
	}
	get := r.PostForm.Get
	act := r.PathValue("action")
	commit := func() bool {
		if _, err := tx.Exec("DELETE FROM attempts WHERE key=$1", digest(limit)); err != nil {
			unavailable(w, fault.CodeRateLimitResetFailed, "security.update", err)
			return false
		}
		if err := tx.Commit(); err != nil {
			unavailable(w, fault.CodeTransactionCommitFailed, "security.update", err)
			return false
		}
		return true
	}
	if challenge {
		if issue := checkCode(tx, id, secret, get("code"), true); issue != nil {
			if issue.Status == 401 {
				rejected.Add(1)
			}
			renderError(w, issue, view{Challenge: true})
			return
		}
		v := rand.Text()
		if _, e = tx.Exec("UPDATE sessions SET pending=false,token=$1,expires=now()+interval '8 hours' WHERE token=$2", digest(v), key); e != nil {
			unavailable(w, fault.CodeSessionRotationFailed, "mfa.complete", e)
			return
		}
		if commit() {
			a.cookie(w, v, 28800)
			http.Redirect(w, r, "/", 303)
		}
		return
	}
	if act != "confirm-mfa" {
		if subtle.ConstantTimeCompare(derive(get("password"), salt), hash) != 1 {
			reject(w, fault.CodeInvalidCredentials, "security.reauthenticate", 401)
			return
		}
		if secret != nil {
			if issue := checkCode(tx, id, secret, get("code"), true); issue != nil {
				respond(w, issue)
				return
			}
		}
	}
	var codes []string
	switch act {
	case "setup-mfa":
		v := vault()
		if secret != nil {
			reject(w, fault.CodeMFAAlreadyEnabled, "mfa.setup", 401)
			return
		}
		if v == nil {
			unavailable(w, fault.CodeMFAKeyUnavailable, "mfa.setup", nil)
			return
		}
		k, err := totp.Generate(totp.GenerateOpts{Issuer: "Estudio", AccountName: email})
		if err != nil {
			unavailable(w, fault.CodeMFASecretGenerationFailed, "mfa.setup", err)
			return
		}
		sealed := v.Seal(nil, nil, []byte(k.Secret()), []byte(strconv.FormatInt(id, 10)))
		if _, e = tx.Exec("UPDATE sessions SET setup=$1,setup_until=now()+interval '5 minutes' WHERE token=$2", sealed, key); e != nil {
			unavailable(w, fault.CodeMFASetupStoreFailed, "mfa.setup", e)
			return
		}
		if commit() {
			render(w, 200, view{Secret: k.Secret()})
		}
		return
	case "confirm-mfa":
		if secret != nil {
			reject(w, fault.CodeMFAAlreadyEnabled, "mfa.confirm", 401)
			return
		}
		if issue := checkCode(tx, id, setup, get("code"), false); issue != nil {
			respond(w, issue)
			return
		}
		_, e = tx.Exec("UPDATE accounts SET factor=$1 WHERE id=$2", setup, id)
		for i := 0; i < 8 && e == nil; i++ {
			c := rand.Text()
			codes = append(codes, c)
			_, e = tx.Exec("INSERT INTO recovery VALUES($1,$2)", id, digest(c))
		}
	case "disable-mfa":
		if secret == nil {
			reject(w, fault.CodeMFANotEnabled, "mfa.disable", 401)
			return
		}
		_, e = tx.Exec("UPDATE accounts SET factor=NULL,last_step=-1 WHERE id=$1", id)
		if e == nil {
			_, e = tx.Exec("DELETE FROM recovery WHERE account=$1", id)
		}
	case "password":
		p := get("new")
		if !validPassword(p, email) || p == get("password") || p != get("confirm") {
			reject(w, fault.CodePasswordPolicyViolation, "account.change_password", 400)
			return
		}
		rand.Read(salt)
		_, e = tx.Exec("UPDATE accounts SET salt=$1,hash=$2 WHERE id=$3", salt, derive(p, salt), id)
	case "link-google":
		if commit() {
			a.googleStart(w, r, key)
		}
		return
	case "unlink-google":
		_, e = tx.Exec("UPDATE accounts SET google_sub=NULL WHERE id=$1", id)
	default:
		reject(w, fault.CodeResourceNotFound, "security.action", 404)
		return
	}
	if e == nil {
		_, e = tx.Exec("UPDATE accounts SET revision=revision+1 WHERE id=$1", id)
	}
	if e == nil {
		_, e = tx.Exec("DELETE FROM sessions WHERE account=$1", id)
	}
	if e != nil {
		unavailable(w, fault.CodeSecurityUpdateFailed, "security."+act, e)
		return
	}
	if commit() {
		a.cookie(w, "", -1)
		if codes != nil {
			render(w, 200, view{Codes: codes})
			return
		}
		http.Redirect(w, r, "/login", 303)
	}
}
