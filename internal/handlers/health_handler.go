package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/hassanterhana/task-management-api/internal/database"
)

// HealthHandler exposes liveness/readiness endpoints consumed by
// orchestrators (Docker healthcheck, Kubernetes probes) and uptime
// monitors.
type HealthHandler struct {
	db *gorm.DB
}

// NewHealthHandler builds a HealthHandler.
func NewHealthHandler(db *gorm.DB) *HealthHandler {
	return &HealthHandler{db: db}
}

// Live handles GET /health/live — reports the process is up, without
// touching any dependency. This should basically never fail.
func (h *HealthHandler) Live(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// Ready handles GET /health/ready — reports whether the service is ready
// to serve real traffic, i.e. whether the database is reachable.
func (h *HealthHandler) Ready(c *gin.Context) {
	if err := database.Health(h.db); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status": "unavailable",
			"reason": "database unreachable",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
