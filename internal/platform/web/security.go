package web

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"github.com/pquerna/otp/totp"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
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
	b, _ := aes.NewCipher(key)
	v, _ := cipher.NewGCMWithRandomNonce(b)
	return v
}
func invalid(w http.ResponseWriter) {
	rejected.Add(1)
	http.Error(w, "Verificação inválida ou expirada. Volte e tente novamente.", 401)
}
func checkCode(tx *sql.Tx, id int64, sealed []byte, code string, backup bool) bool {
	v := vault()
	if v == nil || len(sealed) < v.Overhead() {
		return false
	}
	secret, e := v.Open(nil, nil, sealed, []byte(strconv.FormatInt(id, 10)))
	if e != nil {
		return false
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if backup && len(code) == 26 {
		var ok bool
		return tx.QueryRow("DELETE FROM recovery WHERE account=$1 AND value=$2 RETURNING true", id, digest(code)).Scan(&ok) == nil
	}
	now := time.Now()
	for _, shift := range []int{0, -1, 1} {
		t := now.Add(time.Duration(shift) * 30 * time.Second)
		want, e := totp.GenerateCode(string(secret), t)
		if e == nil && subtle.ConstantTimeCompare([]byte(code), []byte(want)) == 1 {
			var ok bool
			return tx.QueryRow("UPDATE accounts SET last_step=$2 WHERE id=$1 AND last_step<$2 RETURNING true", id, t.Unix()/30).Scan(&ok) == nil
		}
	}
	return false
}
func (a *app) security(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil || token(r) == nil {
		invalid(w)
		return
	}
	ctx := r.Context()
	key := token(r)
	challenge := r.URL.Path == "/segundo-fator"
	var id int64
	if a.db.QueryRowContext(ctx, "SELECT account FROM sessions WHERE token=$1 AND expires>now() AND pending=$2", key, challenge).Scan(&id) != nil {
		invalid(w)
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
		fail(w)
		return
	}
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w)
		return
	}
	defer tx.Rollback()
	var salt, hash, secret, setup []byte
	var email string
	if tx.QueryRow(`SELECT salt,hash,email,factor,CASE WHEN setup_until>now() THEN setup END FROM accounts JOIN sessions ON account=id WHERE token=$1 AND account=$2 AND expires>now() AND pending=$3 FOR UPDATE`, key, id, challenge).Scan(&salt, &hash, &email, &secret, &setup) != nil {
		invalid(w)
		return
	}
	get := r.PostForm.Get
	act := r.PathValue("action")
	commit := func() bool {
		if _, e := tx.Exec("DELETE FROM attempts WHERE key=$1", digest(limit)); e != nil || tx.Commit() != nil {
			fail(w)
			return false
		}
		return true
	}
	if challenge {
		if !checkCode(tx, id, secret, get("code"), true) {
			render(w, 401, view{Challenge: true, Error: "Código inválido ou já usado."})
			return
		}
		v := rand.Text()
		if _, e = tx.Exec("UPDATE sessions SET pending=false,token=$1,expires=now()+interval '8 hours' WHERE token=$2", digest(v), key); e != nil {
			fail(w)
			return
		}
		if commit() {
			a.cookie(w, v, 28800)
			http.Redirect(w, r, "/", 303)
		}
		return
	}
	if act != "confirmar" {
		if subtle.ConstantTimeCompare(derive(get("password"), salt), hash) != 1 || secret != nil && !checkCode(tx, id, secret, get("code"), true) {
			invalid(w)
			return
		}
	}
	var codes []string
	switch act {
	case "ativar":
		v := vault()
		if secret != nil || v == nil {
			invalid(w)
			return
		}
		k, err := totp.Generate(totp.GenerateOpts{Issuer: "Estudio", AccountName: email})
		if err != nil {
			fail(w)
			return
		}
		sealed := v.Seal(nil, nil, []byte(k.Secret()), []byte(strconv.FormatInt(id, 10)))
		if _, e = tx.Exec("UPDATE sessions SET setup=$1,setup_until=now()+interval '5 minutes' WHERE token=$2", sealed, key); e != nil {
			fail(w)
			return
		}
		if commit() {
			render(w, 200, view{Secret: k.Secret()})
		}
		return
	case "confirmar":
		if secret != nil || !checkCode(tx, id, setup, get("code"), false) {
			invalid(w)
			return
		}
		_, e = tx.Exec("UPDATE accounts SET factor=$1 WHERE id=$2", setup, id)
		for i := 0; i < 8 && e == nil; i++ {
			c := rand.Text()
			codes = append(codes, c)
			_, e = tx.Exec("INSERT INTO recovery VALUES($1,$2)", id, digest(c))
		}
	case "desativar":
		if secret == nil {
			invalid(w)
			return
		}
		_, e = tx.Exec("UPDATE accounts SET factor=NULL,last_step=-1 WHERE id=$1", id)
		if e == nil {
			_, e = tx.Exec("DELETE FROM recovery WHERE account=$1", id)
		}
	case "senha":
		p := get("new")
		if !validPassword(p, email) || p == get("password") || p != get("confirm") {
			http.Error(w, "Confira a nova senha e a confirmação. Evite senhas comuns.", 400)
			return
		}
		rand.Read(salt)
		_, e = tx.Exec("UPDATE accounts SET salt=$1,hash=$2 WHERE id=$3", salt, derive(p, salt), id)
	case "google":
		if commit() {
			a.googleStart(w, r, key)
		}
		return
	case "desvincular":
		_, e = tx.Exec("UPDATE accounts SET google_sub=NULL WHERE id=$1", id)
	default:
		http.NotFound(w, r)
		return
	}
	if e == nil {
		_, e = tx.Exec("UPDATE accounts SET revision=revision+1 WHERE id=$1", id)
	}
	if e == nil {
		_, e = tx.Exec("DELETE FROM sessions WHERE account=$1", id)
	}
	if e != nil {
		fail(w)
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
