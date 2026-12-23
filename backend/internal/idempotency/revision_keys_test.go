package idempotency //nolint:testpackage // Check the private guarded-transfer field validator.

import "testing"

func TestValidTransferSourceField(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"omitted", `{"user_id":42}`, true},
		{"canonical", `{"user_id":42,"from_resource_id":1}`, true},
		{"alias", `{"user_id":42,"FROM_RESOURCE_ID":1}`, false},
		{"alias and canonical", `{"user_id":42,"From_Resource_ID":2,"from_resource_id":1}`, false},
		{"canonical and alias", `{"user_id":42,"from_resource_id":1,"FROM_RESOURCE_ID":2}`, false},
		{"duplicate canonical", `{"user_id":42,"from_resource_id":1,"from_resource_id":2}`, false},
		{"escaped duplicate", `{"user_id":42,"from_resource_id":1,"from_resource_\u0069d":2}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := validTransferSourceField([]byte(tc.body)); got != tc.valid {
				t.Fatalf("validTransferSourceField = %v, want %v", got, tc.valid)
			}
		})
	}
}
