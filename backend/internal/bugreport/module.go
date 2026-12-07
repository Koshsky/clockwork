// Package bugreport wires private bug report intake, support reads and retention.
package bugreport

import (
	"github.com/gin-gonic/gin"
	"github.com/google/wire"

	"github.com/Koshsky/erp-backend/internal/bugreport/delivery"
	"github.com/Koshsky/erp-backend/internal/bugreport/repository"
	"github.com/Koshsky/erp-backend/internal/bugreport/service"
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
	handler *delivery.Handler
}

func ProvideModule(handler *delivery.Handler) Module {
	return Module{handler: handler}
}

func (Module) RegisterPublicRoutes(*gin.RouterGroup) {}

func (m Module) RegisterProtectedRoutes(r *gin.RouterGroup) {
	m.handler.RegisterRoutes(r)
}
