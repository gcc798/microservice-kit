package transport

import (
	"context"
	"testing"
	"time"

	"github.com/gcc798/microservice-kit/internal/registry"
	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
)

func TestRegisterService(t *testing.T) {
	reg := registry.NewInProcess()
	defer reg.Close()

	instance, err := RegisterService(context.Background(), reg, "example", "example-test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if instance.ID != "example-test" {
		t.Fatalf("instance ID = %q", instance.ID)
	}
	instances, err := reg.Resolve(context.Background(), "example")
	if err != nil || len(instances) != 1 || instances[0].ID != instance.ID {
		t.Fatalf("instances = %v, err = %v", instances, err)
	}
	if _, err := RegisterService(context.Background(), reg, "example", "", nil); err == nil {
		t.Fatal("RegisterService accepted an empty instance ID")
	}
}

func TestStartRegisteredGRPCRequiresServiceID(t *testing.T) {
	reg := registry.NewInProcess()
	defer reg.Close()
	if _, err := StartRegisteredGRPC(context.Background(), reg, RegisteredGRPCOptions{}, func(*grpc.Server) {}); err == nil {
		t.Fatal("StartRegisteredGRPC accepted an empty service ID")
	}
}

func TestClientPoolReuseAndRetire(t *testing.T) {
	reg := registry.NewInProcess()
	defer reg.Close()
	instance := registry.ServiceInstance{Name: "iam", ID: "first", Endpoints: map[string]string{registry.EndpointGRPC: "127.0.0.1:9101"}}
	if err := reg.Register(t.Context(), instance); err != nil {
		t.Fatal(err)
	}
	pool := NewClientPool(reg)
	first, err := pool.Conn(t.Context(), "iam")
	if err != nil {
		t.Fatal(err)
	}
	next, err := pool.Conn(t.Context(), "iam")
	if err != nil || next != first {
		t.Fatalf("没有复用连接: %v", err)
	}
	pool.mu.Lock()
	service := pool.services["iam"]
	service.instances = nil
	now := time.Now()
	service.reap(now)
	if first.GetState() == connectivity.Shutdown {
		t.Error("过早关闭在途调用")
	}
	service.reap(now.Add(RPCTimeout))
	pool.mu.Unlock()
	if first.GetState() != connectivity.Shutdown {
		t.Error("未回收下线连接")
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Conn(t.Context(), "iam"); err == nil {
		t.Fatal("关闭后仍能创建连接")
	}
}
