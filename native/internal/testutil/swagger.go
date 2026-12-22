// Package testutil 提供服务契约测试共用的断言。
package testutil

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/gcc798/microservice-kit/internal/registry"
)

// CheckSwagger 将实际发布给 Gateway 的路由与文档双向核对，保留参数名与 HTTP 方法。
func CheckSwagger(t *testing.T, service string, routes []registry.HTTPRoute) {
	t.Helper()
	data, err := os.ReadFile("../../../../internal/openapi/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]json.RawMessage
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		parts := strings.Split(route.Path, "/")
		for i, part := range parts {
			if name, ok := strings.CutPrefix(part, ":"); ok {
				parts[i] = "{" + name + "}"
			}
		}
		path := strings.Join(parts, "/")
		method := strings.ToLower(route.Method)
		if _, ok := doc.Paths[path][method]; !ok {
			t.Errorf("缺少接口 %s %s", route.Method, path)
		}
		delete(doc.Paths[path], method)
	}
	for path, operations := range doc.Paths {
		owner := "iam"
		prefix, _, _ := strings.Cut(strings.TrimPrefix(path, "/api/v1/"), "/")
		switch prefix {
		case "attachment":
			owner = "resource"
		case "config", "dict", "loginLog", "operLog":
			owner = "system"
		}
		if owner == service {
			for method := range operations {
				if method != "parameters" {
					t.Errorf("文档包含未注册接口 %s %s", method, path)
				}
			}
		}
	}
}
