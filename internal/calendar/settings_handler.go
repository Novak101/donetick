package calendar

import (
	"net/http"
	"strings"

	"donetick.com/core/config"
	"donetick.com/core/internal/auth"
	cRepo "donetick.com/core/internal/circle/repo"
	"github.com/gin-gonic/gin"
)

type SettingsHandler struct {
	circleRepo *cRepo.CircleRepository
	publicHost string
}

func NewSettingsHandler(cfg *config.Config, circleRepo *cRepo.CircleRepository) *SettingsHandler {
	return &SettingsHandler{circleRepo: circleRepo, publicHost: cfg.Server.PublicHost}
}

func (h *SettingsHandler) feedURL(token string) string {
	host := strings.TrimRight(h.publicHost, "/")
	return host + "/eapi/v1/calendar/" + token + "/feed.ics"
}

// requireCircleAdmin confirms the current user administers their circle, mirroring
// the existing webhook-URL gate (user.handler.go's setWebhook) - this feed exposes
// every family member's tasks and who they're assigned to, so only an admin should be
// able to turn it on or roll the token.
func (h *SettingsHandler) requireCircleAdmin(c *gin.Context) (int, bool) {
	currentUser, ok := auth.CurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get current user"})
		return 0, false
	}
	admins, err := h.circleRepo.GetCircleAdmins(c, currentUser.CircleID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get circle details"})
		return 0, false
	}
	for _, admin := range admins {
		if admin.ID == currentUser.ID {
			return currentUser.CircleID, true
		}
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "You are not an admin"})
	return 0, false
}

func (h *SettingsHandler) GetStatus(c *gin.Context) {
	currentUser, ok := auth.CurrentUser(c)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get current user"})
		return
	}
	targetCircle, err := h.circleRepo.GetCircleByID(c, currentUser.CircleID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get circle"})
		return
	}
	if targetCircle.ICalToken == nil {
		c.JSON(http.StatusOK, gin.H{"enabled": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"enabled": true, "feedUrl": h.feedURL(*targetCircle.ICalToken)})
}

func (h *SettingsHandler) Enable(c *gin.Context) {
	circleID, ok := h.requireCircleAdmin(c)
	if !ok {
		return
	}
	token, err := h.circleRepo.EnableCalendarFeed(c, circleID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to enable calendar feed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"enabled": true, "feedUrl": h.feedURL(token)})
}

func (h *SettingsHandler) Disable(c *gin.Context) {
	circleID, ok := h.requireCircleAdmin(c)
	if !ok {
		return
	}
	if err := h.circleRepo.DisableCalendarFeed(c, circleID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to disable calendar feed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"enabled": false})
}

func (h *SettingsHandler) Regenerate(c *gin.Context) {
	circleID, ok := h.requireCircleAdmin(c)
	if !ok {
		return
	}
	token, err := h.circleRepo.RegenerateCalendarFeed(c, circleID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to regenerate calendar feed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"enabled": true, "feedUrl": h.feedURL(token)})
}

func Routes(router *gin.Engine, h *SettingsHandler, multiAuthMiddleware *auth.MultiAuthMiddleware) {
	routes := router.Group("api/v1/circles/calendar")
	routes.Use(multiAuthMiddleware.MiddlewareFunc())
	{
		routes.GET("", h.GetStatus)
		routes.POST("/enable", h.Enable)
		routes.POST("/disable", h.Disable)
		routes.POST("/regenerate", h.Regenerate)
	}
}
