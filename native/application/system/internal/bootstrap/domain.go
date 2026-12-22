package bootstrap

import (
	system "github.com/gcc798/microservice-kit/application/system/internal/domain"
	iamv1 "github.com/gcc798/microservice-kit/internal/api/iam/v1"
	"github.com/gcc798/microservice-kit/internal/logger"
	sharedtransport "github.com/gcc798/microservice-kit/internal/transport"
)

type domainDeps struct {
	security   iamv1.API
	systemAPI  *system.API
	logCleanup system.LogCleanupService
	grpcServer *system.GRPCServer
}

func newDomain(resources *systemResources, pool *sharedtransport.ClientPool, log logger.Logger) domainDeps {
	security := iamv1.NewRemote(pool)
	systemAPI := system.NewAPI(resources.DB, log)
	loginLogs := system.NewLoginLogService(resources.DB, log)
	operationLogs := system.NewOperLogService(resources.DB, log)
	logCleanup := system.NewLogCleanupService(loginLogs, operationLogs)
	return domainDeps{security: security, systemAPI: systemAPI, logCleanup: logCleanup, grpcServer: system.NewGRPCServer(systemAPI)}
}
