// Package docs embeds the project's OpenAPI 3.0 specification and a
// self-contained Swagger UI page directly into the compiled binary, and
// exposes Gin handlers to serve both.
//
// Why embed instead of shipping a separate swaggo/swag-generated bundle
// or a Node-based doc site: the two files below (openapi.yaml,
// swagger_ui.html) are baked into the binary at build time via
// go:embed, so the interactive docs work from a single self-contained
// binary/Docker image — no extra files need to be copied into the
// runtime container, no extra Go dependency (a full swagger-codegen
// toolchain) is required, and there is nothing that can go missing at
// deploy time. Swagger UI itself is loaded by the browser at
// GET /docs from a CDN (cdnjs) purely as client-side JS/CSS; the Go
// binary only ever serves two static payloads.
package docs

import (
	_ "embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:embed openapi.yaml
var openAPISpec []byte

//go:embed swagger_ui.html
var swaggerUIPage []byte

// ServeSpec handles GET /docs/openapi.yaml, returning the raw OpenAPI
// spec. Swagger UI (served by ServeUI) fetches this URL client-side to
// render the interactive documentation; it's also fetchable directly by
// tooling (e.g. to generate a client SDK) or just to read in a browser.
func ServeSpec(c *gin.Context) {
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", openAPISpec)
}

// ServeUI handles GET /docs, returning a minimal HTML page that boots
// Swagger UI against ServeSpec's output. This is the "Swagger
// documentation" a developer opens in a browser to explore and try out
// every endpoint.
func ServeUI(c *gin.Context) {
	c.Data(http.StatusOK, "text/html; charset=utf-8", swaggerUIPage)
}
