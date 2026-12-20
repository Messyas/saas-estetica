// Package messaging owns plain-text message templates, safe variable rendering,
// manual WhatsApp wa.me URL construction, and contact event persistence.
package messaging

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"estetica/internal/clients"
	"estetica/internal/platform/fault"
)

const MaxTemplateChars = 2000

var placeholderRe = regexp.MustCompile(`\{([^{}]*)\}`)

type TemplateVars struct {
	Name         string
	Professional string
	Date         string
	Time         string
}

var allowedVars = map[string]struct{}{
	"nome":         {},
	"profissional": {},
	"data":         {},
	"hora":         {},
}

// ValidateTemplate ensures plain-text length bounds and allowlisted placeholders only.
func ValidateTemplate(body string) error {
	const op = "messaging.validate_template"
	if strings.TrimSpace(body) == "" {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if utf8.RuneCountInString(body) > MaxTemplateChars {
		return fault.New(fault.CodeTemplateTooLong, op, 400, nil)
	}
	// Reject unmatched braces to prevent broken placeholders.
	cleaned := placeholderRe.ReplaceAllStringFunc(body, func(match string) string {
		return ""
	})
	if strings.ContainsAny(cleaned, "{}") {
		return fault.New(fault.CodeInvalidTemplateVariable, op, 400, nil)
	}
	for _, m := range placeholderRe.FindAllStringSubmatch(body, -1) {
		key := m[1]
		if _, ok := allowedVars[key]; !ok {
			return fault.New(fault.CodeInvalidTemplateVariable, op, 400, nil)
		}
	}
	return nil
}

// RenderTemplate substitutes allowlisted variables and rejects missing/empty required values.
func RenderTemplate(body string, vars TemplateVars) (string, error) {
	const op = "messaging.render_template"
	if err := ValidateTemplate(body); err != nil {
		return "", err
	}
	values := map[string]string{
		"nome":         strings.TrimSpace(vars.Name),
		"profissional": strings.TrimSpace(vars.Professional),
		"data":         strings.TrimSpace(vars.Date),
		"hora":         strings.TrimSpace(vars.Time),
	}
	var missing bool
	out := placeholderRe.ReplaceAllStringFunc(body, func(match string) string {
		key := match[1 : len(match)-1]
		val := values[key]
		if val == "" {
			missing = true
			return match
		}
		return val
	})
	if missing {
		return "", fault.New(fault.CodeInvalidTemplateVariable, op, 400, nil)
	}
	return out, nil
}

// BuildWhatsAppURL builds a validated https://wa.me/<digits>?text=... URL via net/url.
func BuildWhatsAppURL(rawPhone, message string) (string, error) {
	const op = "messaging.build_whatsapp_url"
	digits, err := clients.NormalizePhone(rawPhone)
	if err != nil || digits == "" {
		return "", fault.New(fault.CodeMissingContactPhone, op, 400, err)
	}
	if strings.TrimSpace(message) == "" {
		return "", fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	q := url.Values{}
	q.Set("text", message)
	u := url.URL{
		Scheme:   "https",
		Host:     "wa.me",
		Path:     "/" + digits,
		RawQuery: q.Encode(),
	}
	return u.String(), nil
}
