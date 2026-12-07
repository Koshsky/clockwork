// Package bugreport wires report intake, private support reads and retention.
package bugreport

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/wire"

	"github.com/Koshsky/erp-backend/internal/bugreport/delivery"
	"github.com/Koshsky/erp-backend/internal/bugreport/repository"
	"github.com/Koshsky/erp-backend/internal/bugreport/service"
	"github.com/Koshsky/erp-backend/internal/config"
	"github.com/Koshsky/erp-backend/internal/middleware/ratelimit"
	"github.com/Koshsky/erp-backend/internal/response"
	"github.com/Koshsky/erp-backend/pkg/errors"
)

// AnonymousPath is the module-relative public endpoint for guest submissions.
const AnonymousPath = "/bug-reports/anonymous"

const (
	anonymousBurst     = 5
	anonymousRefill    = 2 * time.Minute
	anonymousExpires   = 10 * time.Minute
	anonymousPerSecond = float64(time.Second) / float64(anonymousRefill)
)

//nolint:gochecknoglobals // Wire provider set.
var ProviderSet = wire.NewSet(
	repository.New,
	wire.Bind(new(service.Repository), new(*repository.Repository)),
	wire.Bind(new(service.RetentionRepository), new(*repository.Repository)),
	service.New,
	service.NewRetention,
	delivery.NewHandler,
	ProvideModule,
)

type Module struct {
	handler    *delivery.Handler
	guestLimit gin.HandlerFunc
}

func ProvideModule(handler *delivery.Handler, limits *ratelimit.Provider, jwt config.JWTConfig) Module {
	return Module{
		handler: handler,
		guestLimit: limits.New(ratelimit.Config{
			RequestsPerSecond: anonymousPerSecond,
			Burst:             anonymousBurst,
			CleanupInterval:   time.Minute,
			Expiration:        anonymousExpires,
			FailClosed:        true,
			Key:               ratelimit.PrivateClientKey("guest-bug-reports", jwt.SecretKey),
		}),
	}
}

// AnonymousOriginGuard checks browser origin before either quota is charged.
func AnonymousOriginGuard() gin.HandlerFunc {
	origin := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if err := origin.Check(c.Request); err != nil {
			response.Forbidden(c, errors.CodeForbidden, "forbidden")
			c.Abort()
			return
		}
		c.Next()
	}
}

func (m Module) RegisterPublicRoutes(r *gin.RouterGroup) {
	r.POST(AnonymousPath, delivery.NoStore, AnonymousOriginGuard(), m.guestLimit, m.handler.CreateAnonymous)
}

func (m Module) RegisterProtectedRoutes(r *gin.RouterGroup) {
	m.handler.RegisterRoutes(r)
}
