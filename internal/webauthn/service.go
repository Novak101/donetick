package webauthn

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"donetick.com/core/config"
	uModel "donetick.com/core/internal/user/model"
	uRepo "donetick.com/core/internal/user/repo"
	waModel "donetick.com/core/internal/webauthn/model"
	waRepo "donetick.com/core/internal/webauthn/repo"
	"github.com/go-webauthn/webauthn/protocol"
	webauthnlib "github.com/go-webauthn/webauthn/webauthn"
)

// sessionTTL is generous: a user might take a while to find their security key or get
// prompted by their OS, and a registration ceremony in particular can be interrupted by an
// OS-level "set up Face ID" detour.
const sessionTTL = 5 * time.Minute

// Service wraps the go-webauthn library with Donetick's own storage for credentials and
// in-flight ceremony sessions. It deliberately has no gin/HTTP dependency - the handler layer
// (internal/auth) owns request binding and error responses.
type Service struct {
	wa          *webauthnlib.WebAuthn
	passkeyRepo *waRepo.PasskeyRepository
	userRepo    *uRepo.UserRepository
}

func NewService(cfg *config.Config, passkeyRepo *waRepo.PasskeyRepository, userRepo *uRepo.UserRepository) (*Service, error) {
	publicHost := cfg.Server.PublicHost
	if publicHost == "" {
		publicHost = "http://localhost:2021"
	}
	parsed, err := url.Parse(publicHost)
	if err != nil {
		return nil, fmt.Errorf("invalid server.public_host %q: %w", publicHost, err)
	}

	appName := "Donetick"
	if cfg.Name != "" {
		appName = cfg.Name
	}

	wa, err := webauthnlib.New(&webauthnlib.Config{
		RPID:          parsed.Hostname(),
		RPDisplayName: appName,
		RPOrigins:     []string{publicHost},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize WebAuthn: %w", err)
	}

	return &Service{wa: wa, passkeyRepo: passkeyRepo, userRepo: userRepo}, nil
}

// webauthnUser adapts a Donetick user and their stored passkeys to the library's User
// interface. WebAuthnID is the user's numeric ID as a string - it only needs to be a stable,
// opaque handle (security rests on the credential's key material, not the handle's secrecy),
// and being derivable straight back to a user ID keeps discoverable login simple.
type webauthnUser struct {
	id          int
	username    string
	displayName string
	passkeys    []*waModel.Passkey
}

func (u *webauthnUser) WebAuthnID() []byte          { return []byte(strconv.Itoa(u.id)) }
func (u *webauthnUser) WebAuthnName() string        { return u.username }
func (u *webauthnUser) WebAuthnDisplayName() string { return u.displayName }
func (u *webauthnUser) WebAuthnCredentials() []webauthnlib.Credential {
	creds := make([]webauthnlib.Credential, len(u.passkeys))
	for i, p := range u.passkeys {
		creds[i] = webauthnlib.Credential(p.Credential)
	}
	return creds
}

func (s *Service) loadWebauthnUser(c context.Context, userID int) (*webauthnUser, *uModel.User, error) {
	user, err := s.userRepo.GetUserByID(c, userID)
	if err != nil {
		return nil, nil, err
	}
	passkeys, err := s.passkeyRepo.GetPasskeysByUserID(c, userID)
	if err != nil {
		return nil, nil, err
	}
	return &webauthnUser{id: user.ID, username: user.Username, displayName: user.DisplayName, passkeys: passkeys}, user, nil
}

func generateSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

func (s *Service) storeSession(c context.Context, userID *int, session *webauthnlib.SessionData) (string, error) {
	token, err := generateSessionToken()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	if err := s.passkeyRepo.CreateSession(c, &waModel.Session{
		Token:     token,
		UserID:    userID,
		Data:      data,
		ExpiresAt: time.Now().UTC().Add(sessionTTL),
	}); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) loadSession(c context.Context, token string) (*webauthnlib.SessionData, error) {
	row, err := s.passkeyRepo.GetSession(c, token)
	if err != nil {
		return nil, fmt.Errorf("session expired or not found")
	}
	var session webauthnlib.SessionData
	if err := json.Unmarshal(row.Data, &session); err != nil {
		return nil, err
	}
	// One-time use: whether this finish call succeeds or fails, the challenge shouldn't be
	// replayable.
	_ = s.passkeyRepo.DeleteSession(c, token)
	return &session, nil
}

// BeginRegistration starts adding a new passkey for an already-authenticated user.
func (s *Service) BeginRegistration(c context.Context, userID int) (*protocol.CredentialCreation, string, error) {
	user, _, err := s.loadWebauthnUser(c, userID)
	if err != nil {
		return nil, "", err
	}

	excludeList := make([]protocol.CredentialDescriptor, len(user.passkeys))
	for i, p := range user.passkeys {
		excludeList[i] = protocol.CredentialDescriptor{
			Type:         protocol.PublicKeyCredentialType,
			CredentialID: p.Credential.ID,
		}
	}

	creation, session, err := s.wa.BeginRegistration(user,
		webauthnlib.WithExclusions(excludeList),
		webauthnlib.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthnlib.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		}),
	)
	if err != nil {
		return nil, "", err
	}

	token, err := s.storeSession(c, &userID, session)
	if err != nil {
		return nil, "", err
	}
	return creation, token, nil
}

// FinishRegistration verifies the authenticator's response and stores the new passkey. name
// is a user-chosen label (e.g. "iPhone"); it's cosmetic only, shown back in Settings.
func (s *Service) FinishRegistration(c context.Context, userID int, sessionToken string, name string, request *http.Request) error {
	session, err := s.loadSession(c, sessionToken)
	if err != nil {
		return err
	}
	if session.UserID == nil || string(session.UserID) != strconv.Itoa(userID) {
		return fmt.Errorf("session does not belong to this user")
	}

	user, _, err := s.loadWebauthnUser(c, userID)
	if err != nil {
		return err
	}

	credential, err := s.wa.FinishRegistration(user, *session, request)
	if err != nil {
		return err
	}

	if name == "" {
		name = "Passkey"
	}
	return s.passkeyRepo.CreatePasskey(c, &waModel.Passkey{
		UserID:     userID,
		Name:       name,
		Credential: waModel.CredentialData(*credential),
	})
}

// BeginLogin starts a usernameless ("discoverable") passkey login - the browser's own
// authenticator picks which stored credential/user to use, so there's no username field
// needed on the login screen at all.
func (s *Service) BeginLogin(c context.Context) (*protocol.CredentialAssertion, string, error) {
	assertion, session, err := s.wa.BeginDiscoverableLogin(
		webauthnlib.WithUserVerification(protocol.VerificationRequired),
	)
	if err != nil {
		return nil, "", err
	}
	token, err := s.storeSession(c, nil, session)
	if err != nil {
		return nil, "", err
	}
	return assertion, token, nil
}

// FinishLogin verifies the assertion and returns the resolved user on success.
func (s *Service) FinishLogin(c context.Context, sessionToken string, request *http.Request) (*uModel.User, error) {
	session, err := s.loadSession(c, sessionToken)
	if err != nil {
		return nil, err
	}

	var resolvedUser *uModel.User
	var usedPasskey *waModel.Passkey

	handler := func(rawID, userHandle []byte) (webauthnlib.User, error) {
		id, err := strconv.Atoi(string(userHandle))
		if err != nil {
			return nil, fmt.Errorf("invalid user handle")
		}
		wu, user, err := s.loadWebauthnUser(c, id)
		if err != nil {
			return nil, err
		}
		if user.Disabled {
			return nil, fmt.Errorf("account disabled")
		}
		resolvedUser = user
		for _, p := range wu.passkeys {
			if string(p.Credential.ID) == string(rawID) {
				usedPasskey = p
				break
			}
		}
		return wu, nil
	}

	if _, _, err := s.wa.FinishPasskeyLogin(handler, *session, request); err != nil {
		return nil, err
	}
	if resolvedUser == nil {
		return nil, fmt.Errorf("could not resolve user for this passkey")
	}

	if usedPasskey != nil {
		_ = s.passkeyRepo.UpdateLastUsed(c, usedPasskey.ID)
	}

	return resolvedUser, nil
}

func (s *Service) ListPasskeys(c context.Context, userID int) ([]*waModel.Passkey, error) {
	return s.passkeyRepo.GetPasskeysByUserID(c, userID)
}

func (s *Service) DeletePasskey(c context.Context, userID, passkeyID int) error {
	return s.passkeyRepo.DeletePasskey(c, passkeyID, userID)
}

func (s *Service) RenamePasskey(c context.Context, userID, passkeyID int, name string) error {
	return s.passkeyRepo.RenamePasskey(c, passkeyID, userID, name)
}
