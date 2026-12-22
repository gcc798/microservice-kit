package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/gcc798/microservice-kit/internal/registry"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	grpc_health_v1 "google.golang.org/grpc/health/grpc_health_v1"
)

// GRPCServer 封装 gRPC 服务端及其监听器。
type GRPCServer struct {
	server   *grpc.Server // gRPC 服务端。
	listener net.Listener // 网络监听器。
}

// NewGRPCServer 创建 gRPC 服务端并监听指定地址。
func NewGRPCServer(address string) (*GRPCServer, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen for grpc: %w", err)
	}
	server := grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))
	grpc_health_v1.RegisterHealthServer(server, health.NewServer())
	return &GRPCServer{server: server, listener: listener}, nil
}

// Server 返回底层 gRPC 服务端，用于注册服务实现。
func (s *GRPCServer) Server() *grpc.Server { return s.server }

// Address 返回监听器实际绑定的地址。
func (s *GRPCServer) Address() string { return s.listener.Addr().String() }

// Serve 阻塞运行 gRPC 服务端。
func (s *GRPCServer) Serve() error { return s.server.Serve(s.listener) }

// GracefulStop 优雅停止 gRPC 服务端。
func (s *GRPCServer) GracefulStop() { s.server.GracefulStop() }

// RPCTimeout 限制服务发现及单次内部 RPC 的总耗时。
const RPCTimeout = 3 * time.Second

// servicePool 为每个被调用服务维护一份实例快照，连接按地址复用。
type servicePool struct {
	ready     chan struct{}
	instances []registry.ServiceInstance
	err       error
	conns     map[string]*grpc.ClientConn
	retired   map[string]time.Time
}

// ClientPool 按需启动服务监听，Close 负责取消监听并回收连接。
type ClientPool struct {
	registry registry.Registry
	selector *registry.Selector
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	services map[string]*servicePool
	workers  sync.WaitGroup
}

// NewClientPool 创建与进程同生命周期的 gRPC 连接池。
func NewClientPool(reg registry.Registry) *ClientPool {
	ctx, cancel := context.WithCancel(context.Background())
	return &ClientPool{registry: reg, selector: registry.NewSelector(), ctx: ctx, cancel: cancel, services: make(map[string]*servicePool)}
}

// Conn 首次等待服务快照，后续请求直接使用监听结果。请求取消不影响其他调用方。
func (p *ClientPool) Conn(ctx context.Context, service string) (*grpc.ClientConn, error) {
	p.mu.Lock()
	if err := p.ctx.Err(); err != nil {
		p.mu.Unlock()
		return nil, err
	}
	pool := p.services[service]
	if pool == nil {
		watcher, err := p.registry.Watch(p.ctx, service)
		if err != nil {
			p.mu.Unlock()
			return nil, fmt.Errorf("监听服务 %s: %w", service, err)
		}
		pool = &servicePool{ready: make(chan struct{}), conns: make(map[string]*grpc.ClientConn), retired: make(map[string]time.Time)}
		p.services[service] = pool
		p.workers.Go(func() { p.watch(pool, watcher) })
	}
	p.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.ctx.Done():
		return nil, p.ctx.Err()
	case <-pool.ready:
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	if pool.err != nil {
		return nil, pool.err
	}
	instance, err := p.selector.Pick(service, pool.instances)
	if err != nil {
		return nil, err
	}
	address := instance.Endpoints[registry.EndpointGRPC]
	if address == "" {
		return nil, fmt.Errorf("服务 %s 的实例 %s 未提供 gRPC 地址", service, instance.ID)
	}
	if conn := pool.conns[address]; conn != nil {
		return conn, nil
	}
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithStatsHandler(otelgrpc.NewClientHandler()))
	if err != nil {
		return nil, fmt.Errorf("连接服务 %s: %w", service, err)
	}
	pool.conns[address] = conn
	return conn, nil
}

// watch 首次发现失败也会唤醒等待者。监听由注册中心控制刷新间隔，下线连接等待在途调用结束后回收。
func (p *ClientPool) watch(pool *servicePool, watcher registry.Watcher) {
	defer watcher.Stop()
	first := true
	for p.ctx.Err() == nil {
		instances, err := watcher.Next(p.ctx)
		p.mu.Lock()
		pool.instances, pool.err = instances, err
		if err == nil {
			pool.reap(time.Now())
		}
		if first {
			close(pool.ready)
			first = false
		}
		p.mu.Unlock()
		if errors.Is(err, registry.ErrWatcherStopped) {
			return
		}
	}
}

// reap 在快照刷新时回收已下线至少一个 RPC 超时周期的地址，重新上线则继续复用。
func (s *servicePool) reap(now time.Time) {
	live := make(map[string]bool, len(s.instances))
	for _, instance := range s.instances {
		live[instance.Endpoints[registry.EndpointGRPC]] = true
	}
	for address, conn := range s.conns {
		if live[address] {
			delete(s.retired, address)
			continue
		}
		since, ok := s.retired[address]
		if !ok {
			s.retired[address] = now
			continue
		}
		if now.Sub(since) >= RPCTimeout {
			// 地址已从服务发现移除，关闭失败也不再分配此连接。
			_ = conn.Close()
			delete(s.conns, address)
			delete(s.retired, address)
		}
	}
}

// Close 停止接收请求，等待所有监听退出并关闭连接。
func (p *ClientPool) Close() error {
	p.mu.Lock()
	p.cancel()
	p.mu.Unlock()
	p.workers.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	var err error
	for _, pool := range p.services {
		for _, conn := range pool.conns {
			err = errors.Join(err, conn.Close())
		}
	}
	clear(p.services)
	return err
}
