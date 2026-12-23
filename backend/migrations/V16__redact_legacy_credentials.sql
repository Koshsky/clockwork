-- Remove credential fields recursively from account acknowledgements.
CREATE FUNCTION redact_receipt_credentials(value jsonb) RETURNS jsonb LANGUAGE plpgsql IMMUTABLE AS $$
BEGIN
    CASE jsonb_typeof(value)
        WHEN 'object' THEN
            RETURN COALESCE((SELECT jsonb_object_agg(key, redact_receipt_credentials(val))
                FROM jsonb_each(value) AS fields(key, val) WHERE key NOT IN ('password', 'password_hash')), '{}'::jsonb);
        WHEN 'array' THEN
            RETURN COALESCE((SELECT jsonb_agg(redact_receipt_credentials(item) ORDER BY ord)
                FROM jsonb_array_elements(value) WITH ORDINALITY AS rows(item, ord)), '[]'::jsonb);
        ELSE RETURN value;
    END CASE;
END;
$$;

UPDATE idempotency_keys SET response_body = redact_receipt_credentials(response_body)
WHERE response_body IS NOT NULL AND (
    (method = 'POST' AND (path = '/api/v1/user' OR path ~ '^/api/v1/user/[^/]+/reset-password$'))
    OR (method = 'GET' AND path IN ('/api/v1/user', '/api/v1/user/accounts'))
);
DROP FUNCTION redact_receipt_credentials(jsonb);

CREATE INDEX refresh_sessions_replaced_by_idx ON refresh_sessions (replaced_by);
