package bootstrap

import (
	"time"

	resource "github.com/gcc798/microservice-kit/application/resource/internal/domain"
	iamv1 "github.com/gcc798/microservice-kit/internal/api/iam/v1"
	systemv1 "github.com/gcc798/microservice-kit/internal/api/system/v1"
	logging "github.com/gcc798/microservice-kit/internal/logger"
	sharedtransport "github.com/gcc798/microservice-kit/internal/transport"
)

type domainDeps struct {
	security    iamv1.API
	systemAPI   systemv1.API
	attachments resource.AttachmentService
	grpcServer  *resource.GRPCServer
}

func newDomain(resources *resourceResources, pool *sharedtransport.ClientPool, log logging.Logger, temporaryTTLHours int) domainDeps {
	attachments := resource.NewAttachmentService(resources.DB, resources.Storage, log, time.Duration(temporaryTTLHours)*time.Hour)
	return domainDeps{
		security: iamv1.NewRemote(pool), systemAPI: systemv1.NewRemote(pool),
		attachments: attachments, grpcServer: resource.NewGRPCServer(),
	}
}
