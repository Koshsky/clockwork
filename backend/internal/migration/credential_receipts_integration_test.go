package migration //nolint:testpackage // Rehearses the legacy receipt cleanup on an isolated schema.

import "testing"

func TestCredentialReceiptUpgrade(t *testing.T) {
	t.Parallel()
	pool := testPool(t, true)
	runner, err := engine(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err = runner.Migrate(15); err != nil {
		t.Fatal(err)
	}
	if err = closeEngine(runner); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(
		t.Context(),
		`INSERT INTO idempotency_keys(key,user_id,method,path,response_status,response_body,expires_at) VALUES
 ('create',7,'POST','/api/v1/user',201,'{"data":{"user":{"id":42,"password_hash":"fixture"},"password":"fixture"},"error":{}}',now()+interval '1 day'),
 ('reset',7,'POST','/api/v1/user/42/reset-password',200,'{"data":{"password":"fixture"},"error":{}}',now()+interval '1 day'),
 ('list',7,'GET','/api/v1/user/accounts',200,'{"data":{"items":[{"id":42,"password_hash":"fixture"},{"id":43,"password":"fixture"}],"total":2},"error":{}}',now()+interval '1 day'),
 ('other',7,'POST','/api/v1/task',201,'{"data":{"id":99},"error":{}}',now()+interval '1 day'),
 ('pending',7,'POST','/api/v1/user',0,NULL,now()+interval '1 day')`,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = Run(t.Context(), pool, testLogger()); err != nil {
		t.Fatal(err)
	}
	var count int
	err = pool.QueryRow(t.Context(), `SELECT count(*) FROM idempotency_keys WHERE
 (key='create' AND response_status=201 AND response_body='{"data":{"user":{"id":42}},"error":{}}') OR
 (key='reset' AND response_status=200 AND response_body='{"data":{},"error":{}}') OR
 (key='list' AND response_status=200 AND response_body='{"data":{"items":[{"id":42},{"id":43}],"total":2},"error":{}}') OR
 (key='other' AND response_status=201 AND response_body='{"data":{"id":99},"error":{}}') OR
 (key='pending' AND response_status=0 AND response_body IS NULL)`).Scan(&count)
	if err != nil || count != 5 {
		t.Fatalf("unexpected cleaned receipts: %d %v", count, err)
	}
}
