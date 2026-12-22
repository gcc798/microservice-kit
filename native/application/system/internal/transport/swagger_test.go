package transport

import (
	"testing"

	"github.com/gcc798/microservice-kit/application/system/internal/config"
	"github.com/gcc798/microservice-kit/internal/testutil"
)

func TestPublishedRoutesMatchSwagger(t *testing.T) {
	_, routes, err := NewHTTP(HTTPOptions{Config: &config.Config{}})
	if err != nil {
		t.Fatal(err)
	}
	testutil.CheckSwagger(t, "system", routes)
}
