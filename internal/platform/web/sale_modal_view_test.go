package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"estetica/internal/billing"
)

func TestSaleDetailUsesWideModalLayout(t *testing.T) {
	w := httptest.NewRecorder()
	renderFragment(w, 200, "sale-detail-card", view{Sale: billing.SaleDetail{
		ID: 3, ClientName: "Client", Installments: []billing.Installment{{ID: 9, AmountCents: 100}},
	}})
	html := w.Body.String()
	for _, element := range []string{`class="sale-sheet stack"`, `aria-label="Resumo da venda"`, `hx-target="#modal-dialog [data-dialog-body]"`} {
		if !strings.Contains(html, element) {
			t.Errorf("sale modal is missing %s", element)
		}
	}
}
