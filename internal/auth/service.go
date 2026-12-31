package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/observability"
	"portlyn/internal/rate"
	"portlyn/internal/store"
)

type Service struct {
	users                   *store.UserStore
	groups                  *store.GroupStore
	loginTokens             *store.LoginTokenStore
	sessions                *store.SessionStore
	settings                *store.AppSettingsStore
	jwtSigningSecret        []byte
	sessionBridgeSecret     []byte
	oidcStateSecret         []byte
	mfaEncryptionSecret     []byte
	issuer                  string
	tokenTTL                time.Duration
	refreshTokenTTL         time.Duration
	routeAuthTTL            time.Duration
	rateLimit               config.RateLimitConfig
	fallbackFrontendBaseURL string
	fallbackOIDC            config.OIDCConfig
	fallbackOTP             config.OTPConfig
	allowInsecureDevMode    bool
	signInProviders         *store.SignInProviderStore
	providerClients         sync.Map
	providerHTTP            func(allowPrivate bool) *http.Client
	cacheTTL                time.Duration
	cacheMu                 sync.RWMutex
	authCache               map[string]cachedAuthResult
	userTokens              map[uint]map[string]struct{}
	distributedRateLimiter  rate.RateLimiter
	fallbackRateLimiter     *rate.LocalLimiter
	distributedAuthCache    AuthCache
	metrics                 *observability.Metrics
	passkeyChecker          func(ctx context.Context, userID uint) bool
	apiTokens               APITokenStore
	visits                  *store.VisitStore
	serviceKeys             ServiceKeyStore
	wrongServiceKeys        lockouts
	touchedServiceKeys      lockouts
}

func (s *Service) SetPasskeyChecker(fn func(ctx context.Context, userID uint) bool) {
	s.passkeyChecker = fn
}

func (s *Service) userHasPasskey(ctx context.Context, userID uint) bool {
	if s.passkeyChecker == nil {
		return false
	}
	return s.passkeyChecker(ctx, userID)
}

func (s *Service) UserByEmail(ctx context.Context, email string) (*domain.User, error) {
	return s.users.GetByEmail(ctx, strings.ToLower(strings.TrimSpace(email)))
}

func (s *Service) CompletePasskeyLogin(ctx context.Context, userID uint, meta RequestMetadata) (*LoginResult, error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !user.Active {
		return nil, ErrInactiveUser
	}
	result, err := s.completeSuccessfulLogin(ctx, user, meta)
	if err == nil {
		s.observeAuth("passkey", "success")
	}
	return result, err
}

type cachedAuthResult struct {
	user      *domain.User
	groupIDs  []uint
	expiresAt time.Time
}

type Claims struct {
	UserID    uint   `json:"user_id"`
	SessionID uint   `json:"session_id"`
	TokenID   string `json:"token_id"`
	Role      string `json:"role"`
	Email     string `json:"email"`
	jwt.RegisteredClaims
}

type RequestMetadata struct {
	RemoteAddr string
	UserAgent  string
	// ProviderID is the sign-in provider that a session starts with.
	ProviderID *uint
	// Language of the page, for people without a language in their account.
	Language string
}

type LoginResult struct {
	Token             string
	RefreshToken      string
	User              *domain.User
	Session           *domain.Session
	MFARequired       bool
	MFAToken          string
	MFAExpiresAt      time.Time
	BootstrapRequired bool
}

type OTPRequestResult struct {
	ExpiresAt time.Time `json:"expires_at"`
	Token     string    `json:"token,omitempty"`
}

// CodeDelivery sends a code by email.
type CodeDelivery func(ctx context.Context) error

func NewService(
	users *store.UserStore,
	groups *store.GroupStore,
	loginTokens *store.LoginTokenStore,
	sessions *store.SessionStore,
	settings *store.AppSettingsStore,
	jwtSigningSecret, sessionBridgeSecret, oidcStateSecret, mfaEncryptionSecret, issuer, frontendBaseURL string,
	tokenTTL time.Duration,
	refreshTokenTTL time.Duration,
	oidcCfg config.OIDCConfig,
	otpCfg config.OTPConfig,
	routeAuthTTL time.Duration,
	rateLimit config.RateLimitConfig,
	cacheTTL time.Duration,
	allowInsecureDevMode bool,
	metrics *observability.Metrics,
) (*Service, error) {
	return &Service{
		users:                   users,
		groups:                  groups,
		loginTokens:             loginTokens,
		sessions:                sessions,
		settings:                settings,
		jwtSigningSecret:        []byte(jwtSigningSecret),
		sessionBridgeSecret:     []byte(sessionBridgeSecret),
		oidcStateSecret:         []byte(oidcStateSecret),
		mfaEncryptionSecret:     []byte(mfaEncryptionSecret),
		issuer:                  issuer,
		tokenTTL:                tokenTTL,
		refreshTokenTTL:         refreshTokenTTL,
		routeAuthTTL:            routeAuthTTL,
		rateLimit:               rateLimit,
		fallbackFrontendBaseURL: strings.TrimRight(frontendBaseURL, "/"),
		fallbackOIDC:            oidcCfg,
		providerHTTP:            providerHTTPClient,
		fallbackOTP:             otpCfg,
		allowInsecureDevMode:    allowInsecureDevMode,
		distributedRateLimiter:  rate.NewLocalLimiter(),
		fallbackRateLimiter:     rate.NewLocalLimiter(),
		cacheTTL:                cacheTTL,
		authCache:               make(map[string]cachedAuthResult),
		userTokens:              make(map[uint]map[string]struct{}),
		metrics:                 metrics,
	}, nil
}

func (s *Service) SetRateLimiter(limiter rate.RateLimiter) {
	s.distributedRateLimiter = limiter
}

func (s *Service) SetAuthCache(cache AuthCache) {
	s.distributedAuthCache = cache
}

func (s *Service) SeedInitialAdmin(ctx context.Context, email, password string) error {
	count, err := s.users.Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	if strings.TrimSpace(email) == "" || strings.TrimSpace(password) == "" {
		return nil
	}

	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	return s.users.Create(ctx, &domain.User{
		Email:              strings.ToLower(strings.TrimSpace(email)),
		PasswordHash:       hash,
		Role:               domain.RoleAdmin,
		Active:             true,
		MustChangePassword: true,
		AuthProvider:       domain.AuthProviderLocal,
	})
}

func (s *Service) SeedUserIfMissing(ctx context.Context, email, password, role string) error {
	if strings.TrimSpace(email) == "" || strings.TrimSpace(password) == "" {
		return nil
	}

	_, err := s.users.GetByEmail(ctx, email)
	if err == nil {
		return nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}

	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	return s.users.Create(ctx, &domain.User{
		Email:        strings.ToLower(strings.TrimSpace(email)),
		PasswordHash: hash,
		Role:         role,
		Active:       true,
		AuthProvider: domain.AuthProviderLocal,
	})
}

func (s *Service) localLoginDisabled(ctx context.Context) bool {
	if s.settings == nil {
		return false
	}
	settings, err := s.settings.Get(ctx)
	if err != nil || settings == nil {
		return false
	}
	return settings.LocalLoginDisabled
}

func (s *Service) Login(ctx context.Context, email, password string, meta RequestMetadata) (*LoginResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if s.localLoginDisabled(ctx) {
		s.observeAuth("password", "local_login_disabled")
		return nil, ErrLocalLoginDisabled
	}
	limits := s.passwordLimits(email, meta.RemoteAddr)
	if !s.countAttempt(ctx, limits) {
		s.observeAuth("password", "rate_limited")
		return nil, ErrRateLimited
	}

	user, err := s.users.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			burnPasswordCheck(password)
			s.observeAuth("password", "invalid_credentials")
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}

	if user.PasswordHash == "" {
		burnPasswordCheck(password)
		s.observeAuth("password", "invalid_credentials")
		return nil, ErrInvalidCredentials
	}

	if err := CheckPassword(user.PasswordHash, password); err != nil {
		s.observeAuth("password", "invalid_credentials")
		return nil, ErrInvalidCredentials
	}
	s.forgetAttempt(ctx, limits)
	if !user.Active {
		s.observeAuth("password", "inactive")
		return nil, ErrInactiveUser
	}

	result, err := s.completePrimaryLogin(ctx, user, meta)
	if err == nil {
		s.observeAuth("password", "success")
	}
	return result, err
}

func (s *Service) LoginBreakGlass(ctx context.Context, email, password string, meta RequestMetadata) (*LoginResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if s.isRateLimited(ctx, "breakglass:"+email) || s.isRateLimited(ctx, "breakglass-ip:"+rateLimitRemoteAddr(meta.RemoteAddr)) {
		s.observeAuth("break_glass", "rate_limited")
		return nil, ErrRateLimited
	}

	user, err := s.users.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.observeAuth("break_glass", "invalid_credentials")
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if user.Role != domain.RoleAdmin || user.AuthProvider != domain.AuthProviderLocal {
		s.observeAuth("break_glass", "rejected")
		return nil, ErrBreakGlassRejected
	}
	if err := CheckPassword(user.PasswordHash, password); err != nil {
		s.observeAuth("break_glass", "invalid_credentials")
		return nil, ErrInvalidCredentials
	}
	if !user.Active {
		s.observeAuth("break_glass", "inactive")
		return nil, ErrInactiveUser
	}
	result, err := s.completeSuccessfulLogin(ctx, user, meta)
	if err == nil {
		s.observeAuth("break_glass", "success")
	}
	return result, err
}

// RequestOTP answers the same for every address. The delivery is nil when no
// code goes out, and it is left to the caller because it takes long enough to
// tell which addresses have an account.
func (s *Service) RequestOTP(ctx context.Context, email string, meta RequestMetadata) (*OTPRequestResult, CodeDelivery, error) {
	otpCfg := s.currentOTPConfig(ctx)
	if !otpCfg.Enabled {
		return nil, nil, ErrOTPDisabled
	}
	if !s.canSendCodes(ctx) {
		return nil, nil, ErrSMTPNotConfigured
	}

	email = strings.ToLower(strings.TrimSpace(email))
	now := time.Now().UTC()
	result := &OTPRequestResult{ExpiresAt: now.Add(otpCfg.TokenTTL)}
	if s.isRateLimited(ctx, "otp:"+email) {
		s.observeAuth("otp_request", "rate_limited")
		return result, nil, nil
	}

	user, err := s.users.GetByEmail(ctx, email)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !user.Active) {
		return result, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}

	requests, err := s.loginTokens.CountRecentByEmail(ctx, email, now.Add(-otpCfg.RequestWindow))
	if err != nil {
		return nil, nil, err
	}
	if requests >= int64(otpCfg.RequestLimit) {
		s.observeAuth("otp_request", "rate_limited")
		return result, nil, nil
	}

	token := emailCode()
	item := &domain.LoginToken{
		UserID:     &user.ID,
		Email:      email,
		Token:      hashToken(token),
		Scope:      domain.LoginTokenScopeAccountLogin,
		ExpiresAt:  result.ExpiresAt,
		RemoteAddr: meta.RemoteAddr,
		UserAgent:  meta.UserAgent,
	}
	if err := s.loginTokens.Create(ctx, item); err != nil {
		return nil, nil, err
	}
	if otpCfg.ResponseIncludesCode {
		result.Token = token
	}
	return result, func(ctx context.Context) error {
		if err := s.sendOTPEmail(ctx, firstNonEmpty(user.Language, meta.Language), email, token, item.ExpiresAt, false); err != nil {
			s.observeAuth("otp_request", "delivery_failed")
			return err
		}
		s.observeAuth("otp_request", "success")
		return nil
	}, nil
}

func (s *Service) VerifyOTP(ctx context.Context, email, token string, meta RequestMetadata) (*LoginResult, error) {
	if !s.currentOTPConfig(ctx).Enabled {
		return nil, ErrOTPDisabled
	}
	email = strings.ToLower(strings.TrimSpace(email))
	now := time.Now().UTC()
	if s.isRateLimited(ctx, "otp-verify:"+email) || s.isRateLimited(ctx, "otp-verify-ip:"+rateLimitRemoteAddr(meta.RemoteAddr)) {
		s.observeAuth("otp_verify", "rate_limited")
		return nil, ErrRateLimited
	}

	item, err := s.loginTokens.GetValidToken(ctx, email, token)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if item.UsedAt != nil {
		return nil, ErrOTPUsed
	}
	if item.ExpiresAt.Before(now) {
		return nil, ErrOTPExpired
	}
	if item.UserID == nil {
		return nil, ErrInvalidCredentials
	}
	user, err := s.users.GetByID(ctx, *item.UserID)
	if err != nil {
		return nil, err
	}
	if !user.Active {
		return nil, ErrInactiveUser
	}
	if err := s.loginTokens.MarkUsed(ctx, item.ID, now); err != nil {
		return nil, err
	}

	result, err := s.completePrimaryLogin(ctx, user, meta)
	if err == nil {
		s.observeAuth("otp_verify", "success")
	}
	return result, err
}

func (s *Service) GetUser(ctx context.Context, id uint) (*domain.User, error) {
	return s.users.GetByID(ctx, id)
}

func (s *Service) GetUserGroupIDs(ctx context.Context, id uint) ([]uint, error) {
	if s.groups == nil {
		return []uint{}, nil
	}
	return s.groups.ListGroupIDsForUser(ctx, id)
}

func (s *Service) completeSuccessfulLogin(ctx context.Context, user *domain.User, meta RequestMetadata) (*LoginResult, error) {
	now := time.Now().UTC()
	if err := s.users.UpdateLastLogin(ctx, user.ID, now); err != nil {
		return nil, err
	}
	user.LastLoginAt = &now

	session, refreshToken, err := s.createSession(ctx, user, meta)
	if err != nil {
		return nil, err
	}
	if err := s.stillTheSame(ctx, user, session); err != nil {
		return nil, err
	}
	token, err := s.issueToken(user, session)
	if err != nil {
		return nil, err
	}
	return &LoginResult{
		Token:             token,
		RefreshToken:      refreshToken,
		User:              user,
		Session:           session,
		BootstrapRequired: s.BootstrapRequired(ctx, user),
	}, nil
}

// stillTheSame ends a session at once whose account was closed or got another
// password since the old one was checked. That change has already ended all the
// sessions it could see.
func (s *Service) stillTheSame(ctx context.Context, user *domain.User, session *domain.Session) error {
	if session == nil {
		return nil
	}
	current, err := s.users.GetByID(ctx, user.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		err = ErrInvalidCredentials
	case err != nil:
	case !current.Active:
		err = ErrInactiveUser
	case current.PasswordHash != user.PasswordHash:
		err = ErrInvalidCredentials
	}
	if err == nil {
		return nil
	}
	if revoked := s.sessions.Revoke(ctx, session.ID, time.Now().UTC()); revoked != nil && !errors.Is(revoked, store.ErrNotFound) {
		return errors.Join(err, revoked)
	}
	return err
}

func (s *Service) completePrimaryLogin(ctx context.Context, user *domain.User, meta RequestMetadata) (*LoginResult, error) {
	if user.MFAEnabled {
		return s.beginMFAChallenge(ctx, user, meta)
	}
	return s.completeSuccessfulLogin(ctx, user, meta)
}

func (s *Service) CompleteAccountSetup(ctx context.Context, userID uint, email, password string) (*domain.User, error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !user.MustChangePassword {
		return nil, ErrAccountSetupDone
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil, ErrInvalidCredentials
	}
	if existing, err := s.users.GetByEmail(ctx, email); err == nil && existing.ID != user.ID {
		return nil, store.ErrConflict
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	// An admin could give any account another address anyway.
	if user.Email != email && user.Role != domain.RoleAdmin {
		user.EmailSelfChosen = true
	}
	user.Email = email
	user.PasswordHash = hash
	user.MustChangePassword = false
	if err := s.users.UpdateFieldsIf(ctx, user, map[string]any{"must_change_password": true}, "email", "email_self_chosen", "password_hash", "must_change_password"); err != nil {
		if errors.Is(err, store.ErrStale) {
			return nil, ErrAccountSetupDone
		}
		return nil, err
	}
	s.InvalidateUser(user.ID)
	if current, ok := SessionFromContext(ctx); ok && current != nil {
		_ = s.RevokeOtherUserSessions(ctx, user.ID, current.ID)
	} else {
		_ = s.RevokeAllUserSessions(ctx, user.ID)
	}
	return user, nil
}

func (s *Service) ChangeOwnPassword(ctx context.Context, userID uint, currentPassword, newPassword string) error {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if user.AuthProvider != "" && user.AuthProvider != domain.AuthProviderLocal && user.PasswordHash == "" {
		return ErrInvalidCredentials
	}
	if err := CheckPassword(user.PasswordHash, currentPassword); err != nil {
		return ErrInvalidCredentials
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	previousHash := user.PasswordHash
	user.PasswordHash = hash
	user.MustChangePassword = false
	if err := s.users.UpdateFieldsIf(ctx, user, map[string]any{"password_hash": previousHash}, "password_hash", "must_change_password"); err != nil {
		if errors.Is(err, store.ErrStale) {
			return ErrInvalidCredentials
		}
		return err
	}
	s.InvalidateUser(user.ID)
	if current, ok := SessionFromContext(ctx); ok && current != nil {
		_ = s.RevokeOtherUserSessions(ctx, user.ID, current.ID)
	} else {
		_ = s.RevokeAllUserSessions(ctx, user.ID)
	}
	return nil
}

const PasswordHashCost = 12

// passwordHashCost is low in test binaries, where thousands of passwords are hashed.
func passwordHashCost() int {
	if testing.Testing() {
		return bcrypt.MinCost
	}
	return PasswordHashCost
}

func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordHashCost())
	return string(hash), err
}

var (
	dummyPasswordHashOnce sync.Once
	dummyPasswordHash     []byte
)

func burnPasswordCheck(password string) {
	dummyPasswordHashOnce.Do(func() {
		dummyPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("portlyn-dummy-password"), passwordHashCost())
	})
	_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
}

func CheckPassword(hash, password string) error {
	if hash == "" {
		return ErrInvalidCredentials
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return ErrInvalidCredentials
	}
	return nil
}

func randomCode(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(buf)), nil
}

// emailCode has as many characters as the forms of the dashboard have boxes.
func emailCode() string {
	return rand.Text()[:8]
}

func hashToken(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (s *Service) InvalidateUser(userID uint) {
	if s.distributedAuthCache != nil {
		_ = s.distributedAuthCache.InvalidateUser(context.Background(), userID)
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	for tokenKey := range s.userTokens[userID] {
		delete(s.authCache, tokenKey)
	}
	delete(s.userTokens, userID)
}

func (s *Service) InvalidateAll() {
	if s.settings != nil {
		s.settings.Forget()
	}
	if s.distributedAuthCache != nil {
		_ = s.distributedAuthCache.Flush(context.Background())
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	s.authCache = make(map[string]cachedAuthResult)
	s.userTokens = make(map[uint]map[string]struct{})
}

func (s *Service) getCachedAuthResult(ctx context.Context, tokenString string) (*domain.User, []uint, bool) {
	if s.cacheTTL <= 0 {
		if s.distributedAuthCache == nil {
			return nil, nil, false
		}
	}
	tokenKey := hashToken(tokenString)
	now := time.Now().UTC()

	if s.distributedAuthCache != nil {
		entry, ok, err := s.distributedAuthCache.Get(ctx, tokenKey)
		if err == nil && ok {
			userCopy := entry.User
			groupCopy := append([]uint(nil), entry.GroupIDs...)
			return &userCopy, groupCopy, true
		}
		// A missing entry can mean that another hub removed it, the local copy
		// would bring back what was taken away.
		if err == nil {
			return nil, nil, false
		}
	}

	if s.cacheTTL <= 0 {
		return nil, nil, false
	}

	s.cacheMu.RLock()
	cached, ok := s.authCache[tokenKey]
	s.cacheMu.RUnlock()
	if !ok || now.After(cached.expiresAt) {
		if ok {
			s.cacheMu.Lock()
			delete(s.authCache, tokenKey)
			s.cacheMu.Unlock()
		}
		return nil, nil, false
	}

	groupIDs := append([]uint(nil), cached.groupIDs...)
	userCopy := *cached.user
	return &userCopy, groupIDs, true
}

func (s *Service) StartCacheJanitor(ctx context.Context) {
	if s.cacheTTL <= 0 {
		return
	}
	interval := s.cacheTTL
	if interval > 5*time.Minute {
		interval = 5 * time.Minute
	}
	if interval < 30*time.Second {
		interval = 30 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.sweepAuthCache()
			}
		}
	}()
}

const authCacheMaxEntries = 10000

func (s *Service) sweepAuthCache() {
	now := time.Now().UTC()
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	for key, entry := range s.authCache {
		if now.After(entry.expiresAt) {
			delete(s.authCache, key)
			if entry.user != nil {
				if tokens, ok := s.userTokens[entry.user.ID]; ok {
					delete(tokens, key)
					if len(tokens) == 0 {
						delete(s.userTokens, entry.user.ID)
					}
				}
			}
		}
	}
	if len(s.authCache) <= authCacheMaxEntries {
		return
	}
	type ageEntry struct {
		key       string
		userID    uint
		expiresAt time.Time
	}
	entries := make([]ageEntry, 0, len(s.authCache))
	for key, entry := range s.authCache {
		var uid uint
		if entry.user != nil {
			uid = entry.user.ID
		}
		entries = append(entries, ageEntry{key: key, userID: uid, expiresAt: entry.expiresAt})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].expiresAt.Before(entries[j].expiresAt) })
	excess := len(entries) - authCacheMaxEntries
	for i := 0; i < excess; i++ {
		delete(s.authCache, entries[i].key)
		if tokens, ok := s.userTokens[entries[i].userID]; ok {
			delete(tokens, entries[i].key)
			if len(tokens) == 0 {
				delete(s.userTokens, entries[i].userID)
			}
		}
	}
}

func (s *Service) storeCachedAuthResult(tokenString string, user *domain.User, groupIDs []uint, expiresAt *jwt.NumericDate) {
	if s.cacheTTL <= 0 || user == nil {
		return
	}
	cacheExpiry := time.Now().UTC().Add(s.cacheTTL)
	if expiresAt != nil && expiresAt.Time.Before(cacheExpiry) {
		cacheExpiry = expiresAt.Time
	}
	if !cacheExpiry.After(time.Now().UTC()) {
		return
	}

	tokenKey := hashToken(tokenString)
	userCopy := *user
	groupCopy := append([]uint(nil), groupIDs...)

	if s.distributedAuthCache != nil {
		_ = s.distributedAuthCache.Set(context.Background(), tokenKey, CachedAuthEntry{
			User:      userCopy,
			GroupIDs:  groupCopy,
			ExpiresAt: cacheExpiry,
		}, time.Until(cacheExpiry))
	}

	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	s.authCache[tokenKey] = cachedAuthResult{
		user:      &userCopy,
		groupIDs:  groupCopy,
		expiresAt: cacheExpiry,
	}
	if _, ok := s.userTokens[user.ID]; !ok {
		s.userTokens[user.ID] = make(map[string]struct{})
	}
	s.userTokens[user.ID][tokenKey] = struct{}{}
}

func rateLimitRemoteAddr(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(remoteAddr)
}

func (s *Service) isRateLimited(ctx context.Context, key string) bool {
	return s.exceedsLimit(ctx, key, s.rateLimit.LoginAttempts)
}

func (s *Service) exceedsLimit(ctx context.Context, key string, limit int) bool {
	if s.distributedRateLimiter != nil {
		allowed, _, _, err := s.distributedRateLimiter.Allow(ctx, key, limit, s.rateLimit.Window)
		if err != nil {
			if s.fallbackRateLimiter == nil {
				return true
			}
			allowed, _, _, _ = s.fallbackRateLimiter.Allow(ctx, key, limit, s.rateLimit.Window)
		}
		if !allowed && s.metrics != nil {
			namespace := strings.SplitN(key, ":", 2)[0]
			s.metrics.ObserveRateLimit(namespace)
		}
		return !allowed
	}
	return false
}

func (s *Service) observeAuth(method, outcome string) {
	if s.metrics != nil {
		s.metrics.ObserveAuthAttempt(method, outcome)
	}
}
