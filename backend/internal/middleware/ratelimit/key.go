package ratelimit

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"

	"github.com/gin-gonic/gin"
)

// PrivateClientKey creates a scoped pseudonymous IP bucket. Proxies and
// forwarded IP headers are resolved by the server's trusted proxy settings.
func PrivateClientKey(namespace, secret string) KeyFunc {
	secretBytes := []byte(secret)
	return func(c *gin.Context) string {
		address := c.ClientIP()
		if ip, err := netip.ParseAddr(address); err == nil {
			address = ip.Unmap().String()
		}
		mac := hmac.New(sha256.New, secretBytes)
		_, _ = mac.Write([]byte(namespace + ":" + address))
		return namespace + ":" + hex.EncodeToString(mac.Sum(nil))
	}
}
