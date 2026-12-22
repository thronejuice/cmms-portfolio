package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/password"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

// Failed sign-ins allowed within the window. The limit per person and address is strict; the wider two
// slow down guessing from many addresses, or many accounts from one, without locking out a shared network.
const (
	attemptWindow = 15 * time.Minute
	maxPerPair    = 5
	maxPerCode    = 20
	maxPerIP      = 60
)

func normalizeCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

func hashToken(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

// Login returns a new session token. Only its hash is stored.
func (s *Service) Login(ctx context.Context, code, pw, ip, userAgent string) (string, Actor, error) {
	code = normalizeCode(code)
	if !codePattern.MatchString(code) || utf8.RuneCountInString(pw) > password.MaxLength {
		return "", Actor{}, ErrBadCredentials
	}
	attempt, err := s.reserveAttempt(ctx, code, ip)
	if err != nil {
		return "", Actor{}, err
	}
	user, err := s.store.UserByCode(ctx, code)
	if err != nil && !errors.Is(err, repo.ErrNotFound) {
		return "", Actor{}, err
	}
	if ok := password.Verify(pw, user.PasswordHash); !ok || user.Status != "active" {
		if err := audit(ctx, s.store, nil, ip, "login", code, "login_failed", nil, nil); err != nil {
			return "", Actor{}, err
		}
		return "", Actor{}, ErrBadCredentials
	}

	token := rand.Text() + rand.Text()
	session := repo.Session{ID: uuid.Must(uuid.NewV7()), UserID: user.ID, TokenHash: hashToken(token), CSRFToken: rand.Text(),
		IP: ip, UserAgent: truncate(userAgent, 300), ExpiresAt: time.Now().Add(s.sessionTTL)}
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		// The account may have been deactivated or reset while the password was being checked.
		now, err := tx.LockUser(ctx, user.ID)
		if err != nil {
			return err
		}
		if now.Status != "active" || now.PasswordHash != user.PasswordHash {
			return ErrBadCredentials
		}
		if err := tx.MarkSucceeded(ctx, attempt); err != nil {
			return err
		}
		if err := tx.CreateSession(ctx, &session); err != nil {
			return err
		}
		return audit(ctx, tx, &Actor{User: user}, ip, "login", code, "login", nil, nil)
	})
	if err != nil {
		return "", Actor{}, err
	}
	actor, err := s.Authenticate(ctx, token, ip)
	return token, actor, err
}

// reserveAttempt counts this attempt as a failure before the password is checked,
// so that many requests sent at once cannot all slip under the limit.
func (s *Service) reserveAttempt(ctx context.Context, code, ip string) (id int64, err error) {
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		if err := tx.Lock(ctx, "login:"+code); err != nil {
			return err
		}
		f, err := tx.RecentFailures(ctx, code, ip, attemptWindow)
		if err != nil {
			return err
		}
		if f.Pair >= maxPerPair || f.Code >= maxPerCode || f.IP >= maxPerIP {
			return ErrTooManyAttempts
		}
		id, err = tx.AddAttempt(ctx, code, ip)
		return err
	})
	return
}

// Authenticate turns a session token into the person behind it.
func (s *Service) Authenticate(ctx context.Context, token, ip string) (Actor, error) {
	session, err := s.store.LiveSession(ctx, hashToken(token))
	if errors.Is(err, repo.ErrNotFound) {
		return Actor{}, ErrUnauthenticated
	}
	if err != nil {
		return Actor{}, err
	}
	a := Actor{SessionID: session.ID, CSRFToken: session.CSRFToken, IP: ip}
	if a.User, err = s.store.UserByID(ctx, session.UserID); err != nil {
		return Actor{}, err
	}
	if a.Roles, err = s.store.Roles(ctx, a.User.ID); err != nil {
		return Actor{}, err
	}
	if a.Permissions, err = s.store.Permissions(ctx, a.User.ID); err != nil {
		return Actor{}, err
	}
	if a.Scopes, err = s.store.Scopes(ctx, a.User.ID); err != nil {
		return Actor{}, err
	}
	if a.OnDuty, err = s.store.OnDuty(ctx, a.User.ID); err != nil {
		return Actor{}, err
	}
	a.Actings, err = actings(ctx, s.store, a.User.ID)
	return a, err
}

func (s *Service) Logout(ctx context.Context, by Actor) error {
	return s.store.Tx(ctx, func(tx *repo.Store) error {
		if err := tx.RevokeSession(ctx, by.SessionID); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "login", by.User.EmployeeCode, "logout", nil, nil)
	})
}

// ChangePassword signs the person out everywhere else.
func (s *Service) ChangePassword(ctx context.Context, by Actor, current, next string) error {
	if !password.Valid(next) {
		return invalid("new_password: ต้องยาว 10–128 ตัวอักษร")
	}
	if current == next {
		return invalid("new_password: ต้องไม่ซ้ำกับรหัสผ่านเดิม")
	}
	// Guessing the current password from a stolen session counts as a failed sign-in.
	attempt, err := s.reserveAttempt(ctx, by.User.EmployeeCode, by.IP)
	if err != nil {
		return err
	}
	if !password.Verify(current, by.User.PasswordHash) {
		return invalid("current_password: ไม่ถูกต้อง")
	}
	hash := password.Hash(next)
	return s.store.Tx(ctx, func(tx *repo.Store) error {
		user, err := tx.LockUser(ctx, by.User.ID)
		if err != nil {
			return err
		}
		if user.PasswordHash != by.User.PasswordHash {
			return ErrUnauthenticated // reset by an administrator in the meantime
		}
		user.PasswordHash, user.MustChangePassword = hash, false
		if err := tx.SaveUser(ctx, &user); err != nil {
			return err
		}
		if err := tx.MarkSucceeded(ctx, attempt); err != nil {
			return err
		}
		if err := tx.RevokeSessions(ctx, user.ID, by.SessionID); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "user", user.ID.String(), "change_password", nil, nil)
	})
}

func truncate(s string, n int) string {
	if r := []rune(strings.ToValidUTF8(s, "")); len(r) > n {
		return string(r[:n])
	} else {
		return string(r)
	}
}
