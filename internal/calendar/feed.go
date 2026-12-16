package calendar

import (
	"net/http"

	"donetick.com/core/config"
	chRepo "donetick.com/core/internal/chore/repo"
	cRepo "donetick.com/core/internal/circle/repo"
	"donetick.com/core/internal/utils"
	"github.com/gin-gonic/gin"
	limiter "github.com/ulule/limiter/v3"
)

type feedHandler struct {
	circleRepo *cRepo.CircleRepository
	choreRepo  *chRepo.ChoreRepository
	publicHost string
}

// getFeed serves a circle's family chores as an unauthenticated .ics feed, gated only
// by knowledge of the feed token in the URL - the same shared-secret-in-URL model
// Google Calendar and Home Assistant's calendar integrations expect, since neither can
// send a custom Authorization header when polling a subscribed feed.
func (h *feedHandler) getFeed(c *gin.Context) {
	token := c.Param("token")
	targetCircle, err := h.circleRepo.GetCircleByICalToken(c, token)
	if err != nil {
		c.String(http.StatusNotFound, "Calendar feed not found")
		return
	}

	// userID 0 matches no real user, so privacyPredicate's "is_private=false OR
	// owned/assigned to this user" clause keeps only non-private chores - exactly
	// what an unauthenticated, whole-family feed should expose.
	chores, err := h.choreRepo.GetChores(c, targetCircle.ID, 0, false, nil, false)
	if err != nil {
		c.String(http.StatusInternalServerError, "Error building calendar feed")
		return
	}

	members, err := h.circleRepo.GetCircleUsers(c, targetCircle.ID)
	if err != nil {
		c.String(http.StatusInternalServerError, "Error building calendar feed")
		return
	}
	memberNames := make(map[int]string, len(members))
	for _, m := range members {
		memberNames[m.UserID] = m.DisplayName
	}

	ics := buildICS(targetCircle.Name, chores, memberNames, h.publicHost)
	c.Header("Content-Disposition", `inline; filename="family-chores.ics"`)
	c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte(ics))
}

// FeedAPI registers the unauthenticated, token-gated .ics feed route. Mirrors the
// existing eapi/v1/shared/:token pattern (filter.ShareAPIs) rather than sitting under
// the JWT-authenticated api/v1 group, since subscribers (Google Calendar, Home
// Assistant) fetch this on their own schedule with no credentials beyond the URL.
func FeedAPI(cfg *config.Config, r *gin.Engine, rateLimiter *limiter.Limiter, circleRepo *cRepo.CircleRepository, choreRepo *chRepo.ChoreRepository) {
	h := &feedHandler{circleRepo: circleRepo, choreRepo: choreRepo, publicHost: cfg.Server.PublicHost}

	feedGroup := r.Group("eapi/v1/calendar/:token")
	feedGroup.Use(
		utils.TimeoutMiddleware(cfg.Server.WriteTimeout),
		utils.RateLimitMiddleware(rateLimiter),
	)
	{
		feedGroup.GET("/feed.ics", h.getFeed)
	}
}
