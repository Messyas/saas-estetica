// Package catalog owns clinic professionals, services, products, packages, and BRL cent arithmetic.
package catalog

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"estetica/internal/platform/fault"
)

const (
	KindService = "service"
	KindProduct = "product"
	KindPackage = "package"
)

type Professional struct {
	ID              int64
	ClinicID        int64
	MemberAccountID int64
	Name            string
	Active          bool
}

type Item struct {
	ID              int64
	ClinicID        int64
	Kind            string
	Name            string
	PriceCents      int64
	DurationMinutes int
	SessionCount    int
	Active          bool
}

type ItemInput struct {
	Kind            string
	Name            string
	PriceCents      int64
	DurationMinutes int
	SessionCount    int
}

func validKind(kind string) bool {
	return kind == KindService || kind == KindProduct || kind == KindPackage
}

func ValidateItem(in ItemInput) (ItemInput, error) {
	const op = "catalog.validate_item"
	in.Kind = strings.TrimSpace(in.Kind)
	in.Name = strings.TrimSpace(in.Name)
	if !validKind(in.Kind) {
		return ItemInput{}, fault.New(fault.CodeInvalidCatalogItem, op, 400, nil)
	}
	if in.Name == "" || len(in.Name) > 160 {
		return ItemInput{}, fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	if in.PriceCents < 0 {
		return ItemInput{}, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	if in.DurationMinutes < 0 || in.SessionCount < 0 {
		return ItemInput{}, fault.New(fault.CodeInvalidCatalogItem, op, 400, nil)
	}
	if in.Kind == KindService && in.DurationMinutes <= 0 {
		return ItemInput{}, fault.New(fault.CodeInvalidCatalogItem, op, 400, nil)
	}
	if in.Kind == KindPackage && in.SessionCount <= 0 {
		return ItemInput{}, fault.New(fault.CodeInvalidCatalogItem, op, 400, nil)
	}
	return in, nil
}

// ParseMoneyBRL parses a non-negative BRL string into exact int64 cents without floating-point math.
func ParseMoneyBRL(raw string) (int64, error) {
	const op = "catalog.parse_money"
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	s = strings.TrimSpace(strings.TrimPrefix(s, "R$"))
	if s == "" || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	intPart, fracPart, hasComma := strings.Cut(s, ",")
	if strings.Contains(fracPart, ",") || strings.Contains(fracPart, ".") {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	intPart = strings.ReplaceAll(intPart, ".", "")
	if intPart == "" {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	for _, ch := range intPart {
		if ch < '0' || ch > '9' {
			return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
		}
	}
	reais, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil || reais < 0 || reais > math.MaxInt64/100 {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, err)
	}
	var cents int64
	if hasComma {
		if len(fracPart) == 0 || len(fracPart) > 2 {
			return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
		}
		for _, ch := range fracPart {
			if ch < '0' || ch > '9' {
				return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
			}
		}
		if len(fracPart) == 1 {
			fracPart += "0"
		}
		cents, err = strconv.ParseInt(fracPart, 10, 64)
		if err != nil {
			return 0, fault.New(fault.CodeInvalidMoney, op, 400, err)
		}
	}
	if reais*100 > math.MaxInt64-cents {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	return reais*100 + cents, nil
}

// FormatMoneyBRL formats exact int64 cents using Brazilian thousand/decimal separators.
func FormatMoneyBRL(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	reais := cents / 100
	rem := cents % 100
	digits := strconv.FormatInt(reais, 10)
	var b strings.Builder
	for i, ch := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(ch)
	}
	prefix := "R$ "
	if neg {
		prefix = "-R$ "
	}
	return fmt.Sprintf("%s%s,%02d", prefix, b.String(), rem)
}
