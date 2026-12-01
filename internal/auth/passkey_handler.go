package auth

import (
	"net/http"
	"strconv"

	waService "donetick.com/core/internal/webauthn"
	"donetick.com/core/logging"
	"github.com/gin-gonic/gin"
)

func parsePasskeyID(c *gin.Context) (int, error) {
	return strconv.Atoi(c.Param("id"))
}

// PasskeyHandler exposes the WebAuthn ceremonies as HTTP endpoints. Registration endpoints
// require an authenticated session (adding a passkey to your own account); login endpoints
// are intentionally public, the same as password login - that's the whole point.
type PasskeyHandler struct {
	service      *waService.Service
	tokenService *TokenService
}

func NewPasskeyHandler(service *waService.Service, tokenService *TokenService) *PasskeyHandler {
	return &PasskeyHandler{service: service, tokenService: tokenService}
}

// BeginRegistration handles POST /users/passkeys/register/begin (authenticated).
func (h *PasskeyHandler) BeginRegistration(c *gin.Context) {
	currentUser, ok := CurrentUser(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication failed"})
		return
	}

	creation, sessionToken, err := h.service.BeginRegistration(c.Request.Context(), currentUser.ID)
	if err != nil {
		logging.FromContext(c).Errorw("Failed to begin passkey registration", "error", err, "userID", currentUser.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start passkey registration"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"sessionToken": sessionToken,
		"options":      creation,
	})
}

// FinishRegistration handles POST /users/passkeys/register/finish?session_token=...
// (authenticated). The request body is the raw PublicKeyCredential.toJSON() result from
// navigator.credentials.create() - the library parses it directly off the request.
func (h *PasskeyHandler) FinishRegistration(c *gin.Context) {
	currentUser, ok := CurrentUser(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication failed"})
		return
	}

	sessionToken := c.Query("session_token")
	if sessionToken == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session_token is required"})
		return
	}
	name := c.Query("name")

	if err := h.service.FinishRegistration(c.Request.Context(), currentUser.ID, sessionToken, name, c.Request); err != nil {
		logging.FromContext(c).Errorw("Failed to finish passkey registration", "error", err, "userID", currentUser.ID)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Could not verify passkey: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Passkey added"})
}

// BeginLoginPasskey handles POST /auth/passkey/login/begin (unauthenticated). No username is
// requested - the authenticator itself supplies which stored credential/user to use.
func (h *PasskeyHandler) BeginLoginPasskey(c *gin.Context) {
	assertion, sessionToken, err := h.service.BeginLogin(c.Request.Context())
	if err != nil {
		logging.FromContext(c).Errorw("Failed to begin passkey login", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start passkey login"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"sessionToken": sessionToken,
		"options":      assertion,
	})
}

// FinishLoginPasskey handles POST /auth/passkey/login/finish?session_token=...
// (unauthenticated). On success it issues the same access/refresh token pair as password
// login, skipping any MFA step - passkey possession plus on-device user verification is
// already strong authentication.
func (h *PasskeyHandler) FinishLoginPasskey(c *gin.Context) {
	logger := logging.FromContext(c)
	sessionToken := c.Query("session_token")
	if sessionToken == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session_token is required"})
		return
	}

	user, err := h.service.FinishLogin(c.Request.Context(), sessionToken, c.Request)
	if err != nil {
		logger.Errorw("Passkey login failed", "error", err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Passkey login failed"})
		return
	}

	userDetails, err := h.tokenService.userRepo.GetUserByUsername(c.Request.Context(), user.Username)
	if err != nil {
		logger.Errorw("Failed to load user after passkey login", "error", err, "userID", user.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Authentication failed"})
		return
	}

	tokenResponse, err := h.tokenService.GenerateTokens(c.Request.Context(), userDetails)
	if err != nil {
		logger.Errorw("Failed to generate tokens after passkey login", "error", err, "userID", user.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate tokens"})
		return
	}
	c.SetCookie("refresh_token", tokenResponse.RefreshToken, int(h.tokenService.refreshTokenExpiry.Seconds()), "/", "", true, true)
	c.JSON(http.StatusOK, tokenResponse)
}

// ListPasskeys handles GET /users/passkeys (authenticated).
func (h *PasskeyHandler) ListPasskeys(c *gin.Context) {
	currentUser, ok := CurrentUser(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication failed"})
		return
	}
	passkeys, err := h.service.ListPasskeys(c.Request.Context(), currentUser.ID)
	if err != nil {
		logging.FromContext(c).Errorw("Failed to list passkeys", "error", err, "userID", currentUser.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list passkeys"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"res": passkeys})
}

// RenamePasskey handles PUT /users/passkeys/:id (authenticated).
func (h *PasskeyHandler) RenamePasskey(c *gin.Context) {
	currentUser, ok := CurrentUser(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication failed"})
		return
	}
	id, err := parsePasskeyID(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid passkey ID"})
		return
	}
	var req struct {
		Name string `json:"name" binding:"required,min=1,max=100"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}
	if err := h.service.RenamePasskey(c.Request.Context(), currentUser.ID, id, req.Name); err != nil {
		logging.FromContext(c).Errorw("Failed to rename passkey", "error", err, "userID", currentUser.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to rename passkey"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Passkey renamed"})
}

// DeletePasskey handles DELETE /users/passkeys/:id (authenticated).
func (h *PasskeyHandler) DeletePasskey(c *gin.Context) {
	currentUser, ok := CurrentUser(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication failed"})
		return
	}
	id, err := parsePasskeyID(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid passkey ID"})
		return
	}
	if err := h.service.DeletePasskey(c.Request.Context(), currentUser.ID, id); err != nil {
		logging.FromContext(c).Errorw("Failed to delete passkey", "error", err, "userID", currentUser.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete passkey"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Passkey deleted"})
}
