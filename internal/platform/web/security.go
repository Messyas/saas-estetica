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

	"estetica/internal/identity"
	"estetica/internal/platform/fault"

	"github.com/pquerna/otp/totp"
)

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
func checkCode(tx *identity.Tx, id int64, sealed []byte, code string, backup bool) *fault.Error {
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
		_, err := tx.ConsumeRecovery(id, identity.Digest(code))
		return consume(err)
	}
	now := time.Now()
	for _, shift := range []int{0, -1, 1} {
		t := now.Add(time.Duration(shift) * 30 * time.Second)
		want, err := totp.GenerateCode(string(secret), t)
		if err != nil {
			return fault.New(fault.CodeMFACodeGenerationFailed, op, 503, err)
		}
		if subtle.ConstantTimeCompare([]byte(code), []byte(want)) == 1 {
			_, err := tx.ConsumeStep(id, t.Unix()/30)
			return consume(err)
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
	id, err := a.store.SessionAccount(ctx, key, challenge)
	if err != nil {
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
	tx, e := a.store.Begin(ctx)
	if e != nil {
		unavailable(w, fault.CodeTransactionBeginFailed, "security.update", e)
		return
	}
	defer rollback(w, tx, "security.update")
	salt, hash, email, secret, setup, err := tx.LockSession(key, id, challenge)
	if err != nil {
		queryFailure(w, err, fault.CodeInvalidSession, "security.lock_session", 401)
		return
	}
	get := r.PostForm.Get
	act := r.PathValue("action")
	commit := func() bool {
		if err := tx.ResetAttempts(identity.Digest(limit)); err != nil {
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
		if e = tx.CompleteMFA(identity.Digest(v), key); e != nil {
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
		if subtle.ConstantTimeCompare(identity.Derive(get("password"), salt), hash) != 1 {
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
		if e = tx.StoreSetup(sealed, key); e != nil {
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
		e = tx.EnableMFA(setup, id)
		for i := 0; i < 8 && e == nil; i++ {
			c := rand.Text()
			codes = append(codes, c)
			e = tx.AddRecovery(id, identity.Digest(c))
		}
	case "disable-mfa":
		if secret == nil {
			reject(w, fault.CodeMFANotEnabled, "mfa.disable", 401)
			return
		}
		e = tx.DisableMFA(id)
		if e == nil {
			e = tx.ClearRecovery(id)
		}
	case "password":
		p := get("new")
		if !identity.ValidPassword(p, email) || p == get("password") || p != get("confirm") {
			reject(w, fault.CodePasswordPolicyViolation, "account.change_password", 400)
			return
		}
		rand.Read(salt)
		e = tx.ChangePassword(salt, identity.Derive(p, salt), id)
	case "link-google":
		if commit() {
			a.googleStart(w, r, key)
		}
		return
	case "unlink-google":
		e = tx.UnlinkGoogle(id)
	default:
		reject(w, fault.CodeResourceNotFound, "security.action", 404)
		return
	}
	if e == nil {
		e = tx.IncrementRevision(id)
	}
	if e == nil {
		e = tx.RevokeAccountSessions(id)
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
