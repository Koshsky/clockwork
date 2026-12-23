package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Koshsky/erp-backend/internal/auth/dto"
	"github.com/Koshsky/erp-backend/internal/auth/repository/sqlc"
	"github.com/Koshsky/erp-backend/internal/security/hasher"
	"github.com/Koshsky/erp-backend/internal/security/jwt"
	tracingpkg "github.com/Koshsky/erp-backend/internal/tracing"
	userdomain "github.com/Koshsky/erp-backend/internal/user/domain"
)

// activeSessionSweepWindow — how long expired sessions are kept before background cleanup.
const activeSessionSweepWindow = 30 * 24 * time.Hour

// sessionSweepInterval — how often the background expired-session sweep runs.
const sessionSweepInterval = 1 * time.Hour

// reuseGraceWindow — a rotated-away refresh token presented again within this
// window is treated as a benign concurrent duplicate (a client retry racing
// its own successful refresh), not as token theft. After the window expires
// the pre-existing theft reaction (whole-family revocation) applies, so a
// genuinely stolen token cannot extend sessions forever.
const reuseGraceWindow = 60 * time.Second

type refreshReuseError struct{}

func (refreshReuseError) Error() string { return "invalid refresh token" }

type AuthService struct {
	logger   *slog.Logger
	users    UserService
	jwt      *jwt.Service
	sessions SessionRepository
	tracer   *tracingpkg.Tracer

	// cleanupOnce guarantees the expired-session sweep loop starts at most once
	// (on the first auth call, see startSweep).
	cleanupOnce sync.Once
}

// NewAuthService builds the auth service.
func NewAuthService(
	logger *slog.Logger,
	users UserService,
	jwtService *jwt.Service,
	sessions SessionRepository,
	tracer *tracingpkg.Tracer,
) *AuthService {
	return &AuthService{
		logger:   logger.With("component", "auth_service"),
		users:    users,
		jwt:      jwtService,
		sessions: sessions,
		tracer:   tracer,
	}
}

func (s *AuthService) Login(ctx context.Context, username, password string) (*dto.SessionResult, error) {
	ctx, end := s.tracer.Start(ctx, "auth.Login")
	defer end(nil)
	s.startSweep()

	// Logins are stored lowercase; normalize the input so case-insensitive
	// login matches the stored value without leaking case sensitivity.
	username = strings.ToLower(strings.TrimSpace(username))

	user, err := s.users.FindUserByUsername(ctx, username)
	if err != nil || user == nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	// Verify the expensive password hash before taking the account lock.
	if hasher.Compare(user.PasswordHash, password) != nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	var result *dto.SessionResult
	err = s.sessions.WithUserSessions(ctx, user.ID, func(ctx context.Context) error {
		// Credentials may have changed while waiting for the account lock.
		current, lookupErr := s.users.FindUserByUsername(ctx, username)
		if lookupErr != nil || current == nil || current.ID != user.ID || current.PasswordHash != user.PasswordHash {
			return fmt.Errorf("invalid credentials")
		}
		result, lookupErr = s.issuePair(ctx, &current.Account, 0)
		return lookupErr
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *AuthService) RefreshToken(ctx context.Context, refreshToken string) (*dto.SessionResult, error) {
	ctx, end := s.tracer.Start(ctx, "auth.RefreshToken")
	defer end(nil)
	s.startSweep()

	session, err := s.findSession(ctx, refreshToken)
	if err != nil {
		return nil, err
	}

	var result *dto.SessionResult
	var reuseRejected bool
	err = s.sessions.WithUserSessions(ctx, session.UserID, func(ctx context.Context) error {
		var rotateErr error
		result, rotateErr = s.refreshLocked(ctx, refreshToken)
		if errors.Is(rotateErr, refreshReuseError{}) {
			reuseRejected = true
			return nil // Persist the revocation before rejecting the request.
		}
		return rotateErr
	})
	if err != nil {
		return nil, err
	}
	if reuseRejected {
		return nil, refreshReuseError{}
	}
	return result, nil
}

func (s *AuthService) refreshLocked(ctx context.Context, refreshToken string) (*dto.SessionResult, error) {
	session, err := s.findSession(ctx, refreshToken)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	if session.RevokedAt.Valid {
		benign, reuseErr := s.isBenignReuse(ctx, session, now)
		if reuseErr != nil {
			return nil, reuseErr
		}
		if !benign {
			return nil, s.rejectReuse(ctx, session.UserID)
		}
	}
	// A revoked token within the grace window is a benign concurrent duplicate
	// (a client retry racing its own successful refresh) and must not revoke
	// the family; its own expiry is irrelevant because it was rotated seconds
	// ago by definition. An unrevolved token must still be unexpired.
	if !session.RevokedAt.Valid && !session.ExpiresAt.After(now) {
		return nil, fmt.Errorf("invalid refresh token")
	}

	user, err := s.users.FindAccountByID(ctx, session.UserID)
	if err != nil {
		return nil, fmt.Errorf("user not found")
	}

	predecessor := session.ID
	if session.RevokedAt.Valid {
		// Benign concurrent duplicate: re-issue a fresh pair in the same
		// family, chained to the rotated-away token like any rotation, so the
		// family keeps working on every leg of the race.
		s.logger.InfoContext(ctx,
			"auth: повторное использование refresh-токена в пределах grace-окна",
			"user_id", session.UserID,
			"session_id", session.ID,
		)
	} else {
		// Rotation: the old session is revoked and a new pair is issued,
		// chaining the new session to the rotated-away one via replaced_by.
		if err = s.sessions.RevokeSession(ctx, session.ID); err != nil {
			return nil, fmt.Errorf("failed to rotate session")
		}
	}
	return s.issuePair(ctx, user, predecessor)
}

// rejectReuse records the theft response; successful revocation must commit
// even though the public refresh request is rejected.
func (s *AuthService) rejectReuse(ctx context.Context, userID int64) error {
	if err := s.sessions.RevokeAllUserSessions(ctx, userID); err != nil {
		s.logger.ErrorContext(ctx, "auth: не удалось отозвать сессии при повторном использовании токена",
			"user_id", userID, "error", err)
		return fmt.Errorf("invalid refresh token")
	}
	return refreshReuseError{}
}

// isBenignReuse reports whether presenting an already-rotated token is a
// benign concurrent duplicate: the token was rotated away within the grace
// window AND its replaced_by chain still resolves to a live session (i.e. it
// was replaced by a rotation, not merely revoked by logout or a revocation).
func (s *AuthService) isBenignReuse(
	ctx context.Context,
	presented sqlc.FindSessionByHashRow,
	now time.Time,
) (bool, error) {
	if presented.RevokedAt.Time.After(now) || now.Sub(presented.RevokedAt.Time) > reuseGraceWindow {
		return false, nil
	}
	next, err := s.sessions.FindSessionByReplacedBy(ctx, presented.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !next.RevokedAt.Valid && next.ExpiresAt.After(now), nil
}

// Logout revokes the session by refresh token (idempotently).
func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	ctx, end := s.tracer.Start(ctx, "auth.Logout")
	defer end(nil)
	s.startSweep()

	if refreshToken == "" {
		return nil
	}
	session, err := s.findSession(ctx, refreshToken)
	if err != nil {
		// Unknown/already revoked token — logout is idempotent, this is not an error.
		return nil
	}
	return s.sessions.WithUserSessions(ctx, session.UserID, func(ctx context.Context) error {
		return s.sessions.RevokeSessionFamily(ctx, session.ID)
	})
}

func (s *AuthService) findSession(ctx context.Context, refreshToken string) (sqlc.FindSessionByHashRow, error) {
	return s.sessions.FindSessionByHash(ctx, hashToken(refreshToken))
}

// issueSession creates an opaque refresh token and stores its SHA-256 hash in
// the DB, chaining the new session to the rotated-away token it replaces
// (replacedBy = 0 for fresh logins, which start a new family).
func (s *AuthService) issueSession(ctx context.Context, userID int64, replacedBy int64) (string, error) {
	refresh, err := generateRefreshToken()
	if err != nil {
		return "", fmt.Errorf("failed to generate refresh token")
	}
	replaced := pgtype.Int8{}
	if replacedBy != 0 {
		replaced = pgtype.Int8{Int64: replacedBy, Valid: true}
	}
	_, err = s.sessions.CreateSession(
		ctx,
		userID,
		hashToken(refresh),
		time.Now().Add(s.jwt.RefreshExpiry()),
		replaced,
	)
	if err != nil {
		return "", fmt.Errorf("failed to create session")
	}
	return refresh, nil
}

// issuePair signs a fresh access token and returns the full session result
// (the new refresh token is created and chained to predecessorID).
func (s *AuthService) issuePair(
	ctx context.Context,
	user *userdomain.Account,
	predecessorID int64,
) (*dto.SessionResult, error) {
	refresh, err := s.issueSession(ctx, user.ID, predecessorID)
	if err != nil {
		return nil, err
	}
	access, err := s.jwt.GenerateAccessToken(user.ID, user.Username)
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token")
	}
	return &dto.SessionResult{
		Auth:         s.newAuthResponse(user, access),
		RefreshToken: refresh,
	}, nil
}

// startSweep launches the background expired-session sweep exactly once (the
// first auth call triggers it): dead sessions older than the sweep window are
// deleted hourly instead of only when a refresh happens.
func (s *AuthService) startSweep() {
	s.cleanupOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(sessionSweepInterval)
			defer ticker.Stop()
			for range ticker.C {
				s.sweepExpired(context.Background())
			}
		}()
	})
}

// sweepExpired — background cleanup of long-expired sessions (best-effort).
func (s *AuthService) sweepExpired(ctx context.Context) {
	if err := s.sessions.DeleteExpiredSessions(ctx, time.Now().Add(-activeSessionSweepWindow)); err != nil {
		s.logger.WarnContext(ctx, "auth: expired session cleanup failed", "error", err)
	}
}

// generateRefreshToken — an opaque 256-bit token (crypto/rand, hex).
func generateRefreshToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// hashToken — SHA-256 of the token; only the hash is stored in the DB.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *AuthService) newAuthResponse(user *userdomain.Account, access string) *dto.AuthResponse {
	return &dto.AuthResponse{
		AccessToken: access,
		TokenType:   "Bearer",
		ExpiresIn:   int(s.jwt.AccessExpiry().Seconds()),
		User: dto.UserInfo{
			ID:         user.ID,
			Name:       user.Name,
			LastName:   user.LastName,
			FirstName:  user.FirstName,
			MiddleName: user.MiddleName,
			Username:   user.Username,
			Preset:     user.Preset,
		},
	}
}
