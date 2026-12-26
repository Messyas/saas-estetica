package identity

import (
	"strings"

	"estetica/internal/platform/fault"
)

// Roles represents per-clinic authorization capabilities.
// Owner implies operational and team management access.
type Roles struct {
	Owner    bool
	Operator bool
	Finance  bool
	Clinical bool
}

func (r Roles) Valid() bool {
	return r.Owner || r.Operator || r.Finance || r.Clinical
}

func (r Roles) CanManageTeam() bool {
	return r.Owner
}

func (r Roles) CanOperate() bool {
	return r.Owner || r.Operator
}

func (r Roles) CanAccessFinance() bool {
	return r.Owner || r.Finance
}

// CanAccessClinical is never inherited from commercial Owner.
func (r Roles) CanAccessClinical() bool {
	return r.Clinical
}

// ParseRoles parses a comma-separated list of clinic roles ("owner", "operator", "finance").
func ParseRoles(raw string) (Roles, error) {
	var r Roles
	for _, part := range strings.Split(raw, ",") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "":
			continue
		case "owner":
			r.Owner = true
		case "operator":
			r.Operator = true
		case "finance":
			r.Finance = true
		case "clinical":
			r.Clinical = true
		default:
			return Roles{}, fault.New(fault.CodeInvalidRole, "identity.parse_roles", 400, nil)
		}
	}
	if !r.Valid() {
		return Roles{}, fault.New(fault.CodeInvalidRole, "identity.parse_roles", 400, nil)
	}
	return r, nil
}

// PlatformRoles represents global SaaS administration privileges independent of clinic memberships.
type PlatformRoles struct {
	Admin       bool
	FinanceRead bool
}

// ClinicMembership describes a clinic selectable by an account.
type ClinicMembership struct {
	ClinicID   int64
	ClinicName string
	Timezone   string
	Currency   string
	Roles      Roles
	Active     bool
}

// Member describes an account's membership inside a specific clinic.
type Member struct {
	MembershipID int64
	AccountID    int64
	ClinicID     int64
	Email        string
	Roles        Roles
	Active       bool
}
