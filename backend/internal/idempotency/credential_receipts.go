package idempotency

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

// credentialReceiptBody removes credentials from account acknowledgements while
// leaving the original response buffer untouched for the first successful call.
func credentialReceiptBody(c *gin.Context, body json.RawMessage) (json.RawMessage, error) {
	switch c.Request.Method + " " + c.FullPath() {
	case http.MethodPost + " /api/v1/user", http.MethodPost + " /api/v1/user/:id/reset-password",
		http.MethodGet + " /api/v1/user", http.MethodGet + " /api/v1/user/accounts":
	default:
		return body, nil
	}
	if len(body) == 0 {
		return body, nil
	}

	// UseNumber preserves large integer identifiers in the stored acknowledgement.
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var payload any
	if !json.Valid(body) || decoder.Decode(&payload) != nil {
		return nil, errors.New("invalid credential response")
	}
	if !removeReceiptCredentials(payload) {
		return body, nil
	}
	return json.Marshal(payload)
}

func removeReceiptCredentials(value any) bool {
	changed := false
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			if key == "password" || key == "password_hash" {
				delete(node, key)
				changed = true
			} else if removeReceiptCredentials(child) {
				changed = true
			}
		}
	case []any:
		for _, child := range node {
			if removeReceiptCredentials(child) {
				changed = true
			}
		}
	}
	return changed
}
