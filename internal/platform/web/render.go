package web

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"

	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

//go:generate sass --style=compressed --no-source-map scss/ui.scss assets/ui.css

//go:embed assets/* templates
var files embed.FS
var tmpl = template.Must(template.New("layout.html").Funcs(template.FuncMap{"stateLabel": stateLabel}).ParseFS(files, "templates/layout.html", "templates/components/*.html", "templates/pages/*.html"))

type view struct {
	Mail, Verified, Recover               bool
	Google, MFA, Linked, Ready, Challenge bool
	Secret                                string
	Continue                              string
	Codes                                 []string
	ClinicID                              int64
	Clinic, Email, Error                  string
	Account, Team, Admin, AdminFinance    bool
	HasClinic                             bool
	Roles                                 identity.Roles
	Clinics                               []identity.ClinicMembership
	Members                               []identity.Member
	Demo                                  bool
	Rows                                  [][4]string
}

func render(w http.ResponseWriter, status int, v view) {
	var b bytes.Buffer
	if err := tmpl.Execute(&b, v); err != nil {
		unavailable(w, fault.CodeTemplateRenderFailed, "html.render", err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(b.Bytes()); err != nil {
		report(w, fault.New(fault.CodeResponseWriteFailed, "html.write", 503, err))
	}
}
