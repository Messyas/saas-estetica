ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_method_check;
ALTER TABLE payments ADD CONSTRAINT payments_method_check
    CHECK (method IN ('pix', 'cash', 'card', 'credit_card', 'debit_card', 'transfer', 'other'));
