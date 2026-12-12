package routes

import (
	"net/http"
	"strings"
	"testing"

	"github.com/MaxwellCaron/kamino/internal/handlers/principals"
	"github.com/gin-gonic/gin"
)

func TestPrincipalDirectoryRoutesAreReadOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterRoutes(router, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, &principals.PrincipalsHandler{}, &principals.AuthorizationHandler{}, nil, nil, nil)

	want := map[string]bool{
		"/users":              false,
		"/users/:id/groups":   false,
		"/groups":             false,
		"/groups/:id/members": false,
	}
	for _, route := range router.Routes() {
		path, ok := strings.CutPrefix(route.Path, "/api/v1/principals")
		if !ok || path == "/groups/:id/management-access" {
			continue
		}
		if _, listed := want[path]; !listed || route.Method != http.MethodGet {
			t.Errorf("unexpected directory route %s %s", route.Method, path)
		}
		want[path] = true
	}
	for path, found := range want {
		if !found {
			t.Errorf("missing directory route GET %s", path)
		}
	}
}
