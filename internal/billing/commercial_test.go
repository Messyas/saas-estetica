package billing

import (
	"context"
	"errors"
	"testing"
	"time"

	"estetica/internal/catalog"
	"estetica/internal/platform/fault"
)

func TestProposalsLifecycleExpiryConversionAndIsolation(t *testing.T) {
	f := openBillingFixture(t, "studio_billing_proposals")
	ctx := context.Background()
	now := time.Date(2026, 6, 10, 15, 0, 0, 0, time.UTC)
	store := NewStore(f.db, func() time.Time { return now })

	propID, err := store.CreateProposal(ctx, f.clinicA, f.actorA, CreateProposalInput{
		ClientID:       f.clientA,
		ProfessionalID: f.profA,
		Title:          "Plano Revitalização",
		Notes:          "Inclui retorno em 15 dias.",
		Items:          []SaleItemInput{{CatalogItemID: f.svcA, Quantity: 2}},
		DiscountCents:  5000,
		Installments:   2,
		ValidUntil:     "2026-06-20",
	})
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}
	detail, err := store.GetProposal(ctx, f.clinicA, f.tz, propID)
	if err != nil {
		t.Fatalf("GetProposal: %v", err)
	}
	if detail.Status != ProposalStatusSent || detail.NetCents != detail.GrossCents-5000 || detail.Expired {
		t.Fatalf("unexpected proposal detail: %+v", detail.Proposal)
	}

	// Tenant isolation: clinic B cannot read or cancel clinic A's proposal.
	if _, err := store.GetProposal(ctx, f.clinicB, f.tz, propID); err == nil {
		t.Fatal("expected cross-clinic GetProposal to fail")
	}
	if err := store.CancelProposal(ctx, f.clinicB, f.actorB, propID); err == nil {
		t.Fatal("expected cross-clinic CancelProposal to fail")
	}

	// Public view exposes plan items without leaking client PII.
	pub, err := store.GetPublicProposalByToken(ctx, detail.PublicToken)
	if err != nil {
		t.Fatalf("GetPublicProposalByToken: %v", err)
	}
	if pub.Title != "Plano Revitalização" || len(pub.Items) != 1 || pub.NetCents != detail.NetCents {
		t.Fatalf("unexpected public proposal: %+v", pub)
	}

	// Approve proposal idempotently.
	if err := store.ApprovePublicProposal(ctx, detail.PublicToken, "Mariana Souza"); err != nil {
		t.Fatalf("ApprovePublicProposal: %v", err)
	}
	if err := store.ApprovePublicProposal(ctx, detail.PublicToken, "Mariana Souza"); err != nil {
		t.Fatalf("idempotent ApprovePublicProposal: %v", err)
	}

	// Convert to sale idempotently (same sale ID on replay).
	saleID1, inst1, err := store.ConvertProposalToSale(ctx, f.clinicA, f.actorA, propID, "2026-06-15")
	if err != nil || saleID1 <= 0 || inst1 <= 0 {
		t.Fatalf("ConvertProposalToSale #1: sale=%d inst=%d err=%v", saleID1, inst1, err)
	}
	saleID2, inst2, err := store.ConvertProposalToSale(ctx, f.clinicA, f.actorA, propID, "2026-06-15")
	if err != nil || saleID2 != saleID1 || inst2 != inst1 {
		t.Fatalf("expected idempotent convert (%d,%d), got (%d,%d) err=%v", saleID1, inst1, saleID2, inst2, err)
	}

	// Cannot cancel a converted proposal.
	if err := store.CancelProposal(ctx, f.clinicA, f.actorA, propID); err == nil {
		t.Fatal("expected cancelling converted proposal to fail")
	} else {
		var fe *fault.Error
		if !errors.As(err, &fe) || fe.Status != 409 {
			t.Fatalf("expected 409 conflict, got %v", err)
		}
	}

	// Expired proposal cannot be approved.
	expID, err := store.CreateProposal(ctx, f.clinicA, f.actorA, CreateProposalInput{
		ClientID:       f.clientA,
		ProfessionalID: f.profA,
		Title:          "Plano Vencido",
		Items:          []SaleItemInput{{CatalogItemID: f.svcA, Quantity: 1}},
		Installments:   1,
		ValidUntil:     "2026-06-05",
	})
	if err != nil {
		t.Fatal(err)
	}
	expDetail, _ := store.GetProposal(ctx, f.clinicA, f.tz, expID)
	if !expDetail.Expired {
		t.Fatal("expected proposal to be marked expired")
	}
	if err := store.ApprovePublicProposal(ctx, expDetail.PublicToken, "Mariana Souza"); err == nil {
		t.Fatal("expected approving expired proposal to fail")
	}
}

func TestCommissionsRulesBasisAntiDuplicationAndClosing(t *testing.T) {
	f := openBillingFixture(t, "studio_billing_commissions")
	ctx := context.Background()
	now := time.Date(2026, 7, 10, 15, 0, 0, 0, time.UTC)
	store := NewStore(f.db, func() time.Time { return now })

	// Create a second catalog item (product) priced at R$ 100,00 and a second professional.
	prodID, err := f.catStore.CreateItem(ctx, f.clinicA, f.actorA, catalog.ItemInput{
		Kind: catalog.KindProduct, Name: "Sérum", PriceCents: 10000,
	})
	if err != nil {
		t.Fatal(err)
	}
	prof2, err := f.catStore.CreateProfessional(ctx, f.clinicA, f.actorA, "Dra. Bia", 0)
	if err != nil {
		t.Fatal(err)
	}

	// Prof A: default 30% accrual, override fixed R$ 25,00 on prodID.
	if _, err := store.UpsertCommissionRule(ctx, f.clinicA, f.actorA, CommissionRuleInput{
		ProfessionalID: f.profA, CalcMode: CommissionModePercent, Basis: CommissionBasisAccrual, RateBps: 3000,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertCommissionRule(ctx, f.clinicA, f.actorA, CommissionRuleInput{
		ProfessionalID: f.profA, CatalogItemID: prodID, CalcMode: CommissionModeFixed, Basis: CommissionBasisAccrual, FixedCents: 2500,
	}); err != nil {
		t.Fatal(err)
	}
	// Prof B (prof2): default 50% received basis.
	if _, err := store.UpsertCommissionRule(ctx, f.clinicA, f.actorA, CommissionRuleInput{
		ProfessionalID: prof2, CalcMode: CommissionModePercent, Basis: CommissionBasisReceived, RateBps: 5000,
	}); err != nil {
		t.Fatal(err)
	}

	// Sale 1 (Prof A, accrual): 1x svcA (R$ 200,00 -> 30% = R$ 60,00) + 1x prodID (R$ 100,00 -> fixed R$ 25,00) = R$ 300,00 net, R$ 85,00 commission.
	svcDetail, err := f.catStore.ListItems(ctx, f.clinicA, true)
	if err != nil {
		t.Fatal(err)
	}
	var svcPrice int64
	for _, it := range svcDetail {
		if it.ID == f.svcA {
			svcPrice = it.PriceCents
		}
	}
	sale1, err := store.CreateAndConfirmSale(ctx, f.clinicA, f.actorA, CreateSaleInput{
		ClientID: f.clientA, ProfessionalID: f.profA,
		Items:             []SaleItemInput{{CatalogItemID: f.svcA, Quantity: 1}, {CatalogItemID: prodID, Quantity: 1}},
		Installments:      1,
		SettleImmediately: true,
		PaymentMethod:     "pix",
		ConfirmedAt:       now,
		IdempotencyKey:    "comm-sale-1",
	})
	if err != nil {
		t.Fatalf("sale1: %v", err)
	}
	// Return 100% of already-paid Sale 1 -> creates BOTH kind='return' AND kind='refund'!
	// Accrual commission MUST subtract ONLY 'return', netting to exactly 0 (never negative / double-counted).
	sale1Detail, _ := store.GetDetail(ctx, f.clinicA, sale1)
	if err := store.RecordReturn(ctx, f.clinicA, f.actorA, sale1, sale1Detail.NetCents, now, "Desistência", "ret-sale-1"); err != nil {
		t.Fatalf("RegisterReturn sale1: %v", err)
	}
	expectedZeroCheck, err := store.PreviewCommissions(ctx, f.clinicA, f.tz, "2026-07")
	if err != nil {
		t.Fatalf("PreviewCommissions after full return: %v", err)
	}
	for _, ln := range expectedZeroCheck.Lines {
		if ln.ProfessionalID == f.profA && ln.CommissionCents != 0 {
			t.Fatalf("double-counting detected on accrual return+refund: want 0, got %d (base=%d, adj=%d)", ln.CommissionCents, ln.GrossBaseCents, ln.AdjustmentCents)
		}
	}

	// Sale 2 (Prof A, accrual): 1x svcA (no return) -> 30% of svcPrice.
	if _, err := store.CreateAndConfirmSale(ctx, f.clinicA, f.actorA, CreateSaleInput{
		ClientID: f.clientA, ProfessionalID: f.profA,
		Items:          []SaleItemInput{{CatalogItemID: f.svcA, Quantity: 1}},
		Installments:   1,
		ConfirmedAt:    now,
		IdempotencyKey: "comm-sale-2",
	}); err != nil {
		t.Fatal(err)
	}

	// Sale 3 (prof2, received): R$ 100,00 prodID settled in full -> 50% = R$ 50,00; partial refund R$ 40,00 -> net R$ 30,00.
	sale3, err := store.CreateAndConfirmSale(ctx, f.clinicA, f.actorA, CreateSaleInput{
		ClientID: f.clientA, ProfessionalID: prof2,
		Items:             []SaleItemInput{{CatalogItemID: prodID, Quantity: 1}},
		Installments:      1,
		SettleImmediately: true,
		PaymentMethod:     "card",
		ConfirmedAt:       now,
		IdempotencyKey:    "comm-sale-3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordReturn(ctx, f.clinicA, f.actorA, sale3, 4000, now, "Ajuste parcial", "ret-sale-3"); err != nil {
		t.Fatal(err)
	}

	report, err := store.PreviewCommissions(ctx, f.clinicA, f.tz, "2026-07")
	if err != nil {
		t.Fatal(err)
	}
	var gotA, gotB int64
	for _, ln := range report.Lines {
		if ln.ProfessionalID == f.profA {
			gotA = ln.CommissionCents
		} else if ln.ProfessionalID == prof2 {
			gotB = ln.CommissionCents
		}
	}
	wantA := roundHalfUpRatio(svcPrice*3000, 10000)
	if gotA != wantA {
		t.Fatalf("Prof A accrual commission: want %d, got %d", wantA, gotA)
	}
	if gotB != 3000 {
		t.Fatalf("Prof B received commission after R$40 refund: want 3000, got %d", gotB)
	}

	// Close month and reject duplicate closing.
	closingID, err := store.CloseCommissionMonth(ctx, f.clinicA, f.actorA, f.tz, "2026-07")
	if err != nil || closingID <= 0 {
		t.Fatalf("CloseCommissionMonth: %d %v", closingID, err)
	}
	if _, err := store.CloseCommissionMonth(ctx, f.clinicA, f.actorA, f.tz, "2026-07"); err == nil {
		t.Fatal("expected duplicate closing to fail with 409")
	}
	if err := store.MarkCommissionClosingPaid(ctx, f.clinicA, f.actorA, closingID); err != nil {
		t.Fatalf("MarkCommissionClosingPaid: %v", err)
	}
	closings, err := store.ListCommissionClosings(ctx, f.clinicA)
	if err != nil || len(closings) != 1 || closings[0].Status != CommissionStatusPaid {
		t.Fatalf("unexpected closings: %+v err=%v", closings, err)
	}
}
