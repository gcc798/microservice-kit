package bootstrap

import (
	serviceconfig "github.com/gcc798/microservice-kit/application/system/internal/config"
	systemtransport "github.com/gcc798/microservice-kit/application/system/internal/transport"
	iamv1 "github.com/gcc798/microservice-kit/internal/api/iam/v1"
	systemv1 "github.com/gcc798/microservice-kit/internal/api/system/v1"
	"github.com/gcc798/microservice-kit/internal/httpserver"
	"github.com/gcc798/microservice-kit/internal/logger"
	"github.com/gcc798/microservice-kit/internal/registry"
)

type transportDeps struct {
	httpServer *httpserver.Server
	routes     []registry.HTTPRoute
}

func newTransport(cfg *serviceconfig.Config, resources *systemResources, security iamv1.API, systemAPI systemv1.API, log logger.Logger) (transportDeps, error) {
	server, routes, err := systemtransport.NewHTTP(systemtransport.HTTPOptions{
		Config: cfg, DB: resources.DB, Redis: resources.Redis, RuntimeConfig: resources.RuntimeConfig, Logger: log, Security: security, SystemAPI: systemAPI,
	})
	if err != nil {
		return transportDeps{}, err
	}
	return transportDeps{httpServer: server, routes: routes}, nil
}
