package catalog

import (
	"context"
	"errors"
	"testing"

	"estetica/internal/platform/fault"
)

func TestSuppliesLotsFEFOExpiryIdempotencyAndIsolation(t *testing.T) {
	store, clinicA, clinicB, actorA := openCatalogTestDB(t, "studio_catalog_supplies")
	ctx := context.Background()

	supplyID, err := store.CreateSupply(ctx, clinicA, actorA, SupplyItemInput{
		Name: "Ácido Hialurônico 1ml", Unit: "seringa", MinQuantity: 3,
	})
	if err != nil {
		t.Fatalf("CreateSupply: %v", err)
	}

	// Add an expired lot and two valid lots out of expiry order to verify FEFO ordering.
	expiredLotID, err := store.AddSupplyLot(ctx, clinicA, actorA, supplyID, SupplyLotInput{
		LotCode: "EXP-01", ExpiresOn: "2026-01-10", InitialQuantity: 2, UnitCostCents: 12000,
	})
	if err != nil {
		t.Fatalf("add expired lot: %v", err)
	}
	laterLotID, err := store.AddSupplyLot(ctx, clinicA, actorA, supplyID, SupplyLotInput{
		LotCode: "VAL-LATE", ExpiresOn: "2027-03-01", InitialQuantity: 4, UnitCostCents: 12500,
	})
	if err != nil {
		t.Fatalf("add later lot: %v", err)
	}
	soonLotID, err := store.AddSupplyLot(ctx, clinicA, actorA, supplyID, SupplyLotInput{
		LotCode: "VAL-SOON", ExpiresOn: "2026-07-05", InitialQuantity: 2, UnitCostCents: 13000,
	})
	if err != nil {
		t.Fatalf("add soon lot: %v", err)
	}

	// Duplicate lot code rejected with 409.
	if _, err := store.AddSupplyLot(ctx, clinicA, actorA, supplyID, SupplyLotInput{
		LotCode: "VAL-SOON", InitialQuantity: 1,
	}); err == nil {
		t.Fatal("expected duplicate lot_code to fail")
	}

	// Tenant isolation: clinic B sees zero supplies and cannot consume clinic A's lot.
	bList, err := store.ListSupplies(ctx, clinicB, "2026-06-20", true)
	if err != nil || len(bList) != 0 {
		t.Fatalf("expected clinic B empty supplies, got %d err=%v", len(bList), err)
	}
	if err := store.ConsumeSupplyLot(ctx, clinicB, 0, ConsumeSupplyInput{
		LotID: soonLotID, Quantity: 1, Kind: SupplyMovementConsume, TodayLocal: "2026-06-20",
	}); err == nil {
		t.Fatal("expected cross-clinic consumption to fail")
	}

	// FEFO list omits expired lot and puts soonLot before laterLot.
	avail, err := store.ListAvailableLots(ctx, clinicA, "2026-06-20")
	if err != nil || len(avail) != 2 || avail[0].ID != soonLotID || avail[1].ID != laterLotID {
		t.Fatalf("unexpected FEFO lots: %+v err=%v", avail, err)
	}

	// Consuming expired lot fails with 409, writing it off as 'loss' succeeds.
	if err := store.ConsumeSupplyLot(ctx, clinicA, actorA, ConsumeSupplyInput{
		LotID: expiredLotID, Quantity: 1, Kind: SupplyMovementConsume, TodayLocal: "2026-06-20",
	}); err == nil {
		t.Fatal("expected consuming expired lot to fail")
	} else {
		var fe *fault.Error
		if !errors.As(err, &fe) || fe.Status != 409 {
			t.Fatalf("expected 409 on expired lot consume, got %v", err)
		}
	}
	if err := store.ConsumeSupplyLot(ctx, clinicA, actorA, ConsumeSupplyInput{
		LotID: expiredLotID, Quantity: 2, Kind: SupplyMovementLoss, Reason: "Vencimento", TodayLocal: "2026-06-20",
	}); err != nil {
		t.Fatalf("loss write-off expired lot: %v", err)
	}

	// Idempotent consumption deducts only once.
	for i := 0; i < 2; i++ {
		if err := store.ConsumeSupplyLot(ctx, clinicA, actorA, ConsumeSupplyInput{
			LotID: soonLotID, Quantity: 1, Kind: SupplyMovementConsume, IdempotencyKey: "sup-idem-1", TodayLocal: "2026-06-20",
		}); err != nil {
			t.Fatalf("consume #%d: %v", i+1, err)
		}
	}
	// Over-consumption rejected with 409.
	if err := store.ConsumeSupplyLot(ctx, clinicA, actorA, ConsumeSupplyInput{
		LotID: soonLotID, Quantity: 2, Kind: SupplyMovementConsume, TodayLocal: "2026-06-20",
	}); err == nil {
		t.Fatal("expected over-consumption to fail")
	}

	items, err := store.ListSupplies(ctx, clinicA, "2026-06-20", true)
	if err != nil || len(items) != 1 {
		t.Fatalf("ListSupplies: %+v err=%v", items, err)
	}
	// Remaining: 1 (VAL-SOON) + 4 (VAL-LATE) = 5; expired depleted; VAL-SOON expiring soon.
	if items[0].TotalRemaining != 5 || items[0].ExpiringSoonCount != 1 || items[0].ExpiredCount != 0 || items[0].LowStock {
		t.Fatalf("unexpected supply summary: %+v", items[0])
	}
}

