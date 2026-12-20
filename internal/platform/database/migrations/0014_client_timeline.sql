-- Narrow access paths for the client timeline, including historical rows.
CREATE INDEX client_timeline_audit ON audit_events (clinic_id,resource_id,created_at DESC,id DESC)
    WHERE resource_type='client';
CREATE INDEX client_timeline_sale_author ON audit_events (clinic_id,resource_id,id)
    WHERE resource_type='sale' AND action='sale.confirmed';
CREATE INDEX client_timeline_appointments ON appointments (clinic_id,client_id,start_at,id);
CREATE INDEX client_timeline_payments ON payments (clinic_id,sale_id,received_at DESC,id DESC);
CREATE INDEX client_timeline_sessions ON package_uses (clinic_id,entitlement_id,used_at DESC,id DESC);
CREATE INDEX client_timeline_visit_order ON appointment_events (clinic_id,occurred_at DESC,id DESC);
