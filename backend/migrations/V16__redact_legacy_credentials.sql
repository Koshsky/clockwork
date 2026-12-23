-- Remove credentials from completed legacy receipts while retaining their keys,
-- status and other acknowledgement data. Never replay a credential a second time.
UPDATE idempotency_keys
SET response_body = response_body #- '{data,password}'
WHERE method = 'POST'
  AND (path = '/api/v1/user' OR path ~ '^/api/v1/user/[^/]+/reset-password$')
  AND jsonb_typeof(response_body->'data') = 'object'
  AND response_body->'data' ? 'password';

UPDATE idempotency_keys
SET response_body = jsonb_set(response_body, '{data,items}', (
    SELECT jsonb_agg(item - 'password_hash' ORDER BY ord)
    FROM jsonb_array_elements(response_body #> '{data,items}') WITH ORDINALITY AS rows(item, ord)
))
WHERE method = 'GET'
  AND path IN ('/api/v1/user', '/api/v1/user/accounts')
  AND jsonb_typeof(response_body #> '{data,items}') = 'array'
  AND jsonb_path_exists(response_body, '$.data.items[*].password_hash');
