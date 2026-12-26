-- BL-08 & BL-10: Add static Pix (EMV BRCode) and Asaas PSP providers.

ALTER TABLE clinic_payment_providers
    DROP CONSTRAINT IF EXISTS clinic_payment_providers_provider_check;
ALTER TABLE clinic_payment_providers
    ADD CONSTRAINT clinic_payment_providers_provider_check
    CHECK (provider IN ('infinitepay', 'asaas', 'pix_static', 'fake'));

ALTER TABLE clinic_payment_providers
    ADD COLUMN IF NOT EXISTS merchant_name text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS merchant_city text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS sandbox boolean NOT NULL DEFAULT false;

ALTER TABLE payment_charges
    DROP CONSTRAINT IF EXISTS payment_charges_provider_check;
ALTER TABLE payment_charges
    ADD CONSTRAINT payment_charges_provider_check
    CHECK (provider IN ('infinitepay', 'asaas', 'pix_static', 'fake'));

ALTER TABLE payment_charges
    ADD COLUMN IF NOT EXISTS pix_emv text NOT NULL DEFAULT '';

ALTER TABLE payment_webhook_events
    DROP CONSTRAINT IF EXISTS payment_webhook_events_provider_check;
ALTER TABLE payment_webhook_events
    ADD CONSTRAINT payment_webhook_events_provider_check
    CHECK (provider IN ('infinitepay', 'asaas', 'pix_static', 'fake'));

