package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"willing/internal/db"
	"willing/internal/hub"
	"willing/webui"
)

type Config struct {
	DB  *db.Store
	Hub *hub.Hub
}

func New(cfg Config) http.Handler {
	r := gin.New()
	r.Use(gin.Recovery())

	// Health check
	r.GET("/api/health", func(c *gin.Context) {
		status := gin.H{
			"ok":   true,
			"time": time.Now().UTC().Format(time.RFC3339Nano),
		}
		if cfg.DB != nil {
			if err := cfg.DB.Ping(c.Request.Context()); err != nil {
				status["db_ok"] = false
				status["db_error"] = err.Error()
				c.JSON(http.StatusServiceUnavailable, status)
				return
			}
			status["db_ok"] = true
		} else {
			status["db_ok"] = nil
		}
		c.JSON(http.StatusOK, status)
	})

	api := r.Group("/api")

	// System config (from template)
	api.GET("/system-config", func(c *gin.Context) {
		if cfg.DB == nil {
			c.JSON(http.StatusOK, gin.H{"items": gin.H{}})
			return
		}
		sc, err := cfg.DB.GetSystemConfig(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"items": map[string]string{
				"warn_text": sc.WarnText,
			},
		})
	})

	type setConfigRequest struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}

	api.PUT("/system-config", func(c *gin.Context) {
		if cfg.DB == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "db not configured"})
			return
		}
		var req setConfigRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		var upd db.SystemConfigUpdate
		switch strings.ToLower(strings.TrimSpace(req.Key)) {
		case "warn_text":
			upd.WarnText = &req.Value
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown key"})
			return
		}

		if _, err := cfg.DB.UpdateSystemConfig(c.Request.Context(), upd); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// Latest prices snapshot (REST fallback)
	api.GET("/latest-prices", func(c *gin.Context) {
		if cfg.Hub == nil {
			c.JSON(http.StatusOK, gin.H{"prices": gin.H{}})
			return
		}
		snap := cfg.Hub.LatestSnapshot()
		if snap == nil {
			c.JSON(http.StatusOK, gin.H{"prices": gin.H{}, "ts": 0})
			return
		}
		c.JSON(http.StatusOK, snap)
	})

	// WebSocket endpoint for frontend
	if cfg.Hub != nil {
		r.GET("/ws", func(c *gin.Context) {
			cfg.Hub.ServeWS(c.Writer, c.Request)
		})
	}

	// Serve SPA frontend
	webui.Register(r)

	return r
}
