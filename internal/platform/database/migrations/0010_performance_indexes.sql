-- Stage 5: Composite indexes empirically justified by EXPLAIN (ANALYZE, BUFFERS) on TrackMonth.
-- Eliminates repeated per-client Seq Scans across appointments, sales, payments, and adjustments.

CREATE INDEX IF NOT EXISTS appointments_clinic_client_came_idx
    ON appointments (clinic_id, client_id, came_at DESC)
    WHERE came_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS sales_clinic_client_confirmed_idx
    ON sales (clinic_id, client_id, confirmed_at DESC)
    WHERE status = 'confirmed';

CREATE INDEX IF NOT EXISTS payments_clinic_installment_received_idx
    ON payments (clinic_id, installment_id, received_at);

CREATE INDEX IF NOT EXISTS financial_adjustments_clinic_sale_kind_idx
    ON financial_adjustments (clinic_id, sale_id, kind, effective_at);
