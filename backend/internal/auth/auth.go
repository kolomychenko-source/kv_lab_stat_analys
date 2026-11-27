// Package auth — аутентификация: локальные пользователи (bcrypt) и LDAP, JWT-токены.
package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

var ErrInvalidCredentials = errors.New("invalid_credentials")
var ErrInactive = errors.New("user_inactive")

// ErrLDAPUnavailable — сервер LDAP недоступен или отклонил сервисную привязку.
var ErrLDAPUnavailable = errors.New("ldap_unavailable")

type User struct {
	ID          int64      `json:"id"`
	Username    string     `json:"username"`
	DisplayName string     `json:"displayName"`
	Email       string     `json:"email"`
	AuthSource  string     `json:"authSource"`
	Role        string     `json:"role"`
	IsActive    bool       `json:"isActive"`
	IsProtected bool       `json:"isProtected"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

const userCols = `id, username, display_name, email, auth_source, role, is_active, is_protected, last_login_at, created_at`

func scanUser(r pgx.Row) (*User, string, error) {
	var u User
	var hash *string
	err := r.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.AuthSource, &u.Role, &u.IsActive, &u.IsProtected, &u.LastLoginAt, &u.CreatedAt, &hash)
	if err != nil {
		return nil, "", err
	}
	h := ""
	if hash != nil {
		h = *hash
	}
	return &u, h, nil
}

type Service struct {
	db       *pgxpool.Pool
	settings *settings.Store
	secret   []byte
	ttl      time.Duration
}

func New(db *pgxpool.Pool, st *settings.Store, jwtSecret string, ttl time.Duration) *Service {
	return &Service{db: db, settings: st, secret: []byte(jwtSecret), ttl: ttl}
}

func HashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), err
}

// EnsureAdmin создаёт защищённого администратора admin, если пользователей-админов нет.
func (s *Service) EnsureAdmin(ctx context.Context, password string) (bool, error) {
	var cnt int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM users WHERE role='admin'`).Scan(&cnt); err != nil {
		return false, err
	}
	if cnt > 0 {
		return false, nil
	}
	if len(password) < 8 {
		return false, fmt.Errorf("ADMIN_INITIAL_PASSWORD не задан или короче 8 символов — администратор не создан")
	}
	h, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO users (username, display_name, auth_source, password_hash, role, is_protected)
		VALUES ('admin', 'Администратор', 'local', $1, 'admin', TRUE)`, h)
	return err == nil, err
}

func (s *Service) GetUser(ctx context.Context, id int64) (*User, error) {
	u, _, err := scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+`, password_hash FROM users WHERE id=$1`, id))
	return u, err
}

// Login проверяет учётные данные: сначала локальная учётка, затем LDAP (если включён).
func (s *Service) Login(ctx context.Context, username, password string) (*User, string, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, "", ErrInvalidCredentials
	}
	u, hash, err := scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+`, password_hash FROM users WHERE lower(username)=lower($1)`, username))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", err
	}
	if u != nil && !u.IsActive {
		return nil, "", ErrInactive
	}
	if u != nil && u.AuthSource == "local" {
		if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
			return nil, "", ErrInvalidCredentials
		}
	} else {
		cfg, err := s.settings.All(ctx)
		if err != nil {
			return nil, "", err
		}
		lc := LDAPConfigFrom(cfg)
		if !lc.Enabled {
			return nil, "", ErrInvalidCredentials
		}
		info, err := LDAPAuthenticate(lc, username, password)
		if err != nil {
			if isLDAPCredentialError(err) {
				return nil, "", ErrInvalidCredentials
			}
			applog.Error("ldap", "ошибка LDAP при входе", "username", username, "host", lc.Host, "err", err)
			return nil, "", ErrLDAPUnavailable
		}
		if u == nil {
			if !settings.Bool(cfg, "ldap_auto_create") {
				return nil, "", ErrInvalidCredentials
			}
			u, _, err = scanUser(s.db.QueryRow(ctx, `INSERT INTO users (username, display_name, email, auth_source, role)
				VALUES ($1, $2, $3, 'ldap', 'user') RETURNING `+userCols+`, password_hash`, username, info.DisplayName, info.Email))
			if err != nil {
				return nil, "", err
			}
		} else {
			_, _ = s.db.Exec(ctx, `UPDATE users SET display_name=COALESCE(NULLIF($2,''), display_name), email=COALESCE(NULLIF($3,''), email) WHERE id=$1`, u.ID, info.DisplayName, info.Email)
		}
	}
	_, _ = s.db.Exec(ctx, `UPDATE users SET last_login_at=now() WHERE id=$1`, u.ID)
	tok, err := s.Issue(u)
	return u, tok, err
}

// isLDAPCredentialError — ошибка относится к учётным данным пользователя, а не к доступности LDAP.
func isLDAPCredentialError(err error) bool {
	return errors.Is(err, errLDAPUserNotFound) || errors.Is(err, errLDAPEmptyPassword)
}

// SourceFor — источник аутентификации и ID пользователя по логину (для статистики входов).
func (s *Service) SourceFor(ctx context.Context, username string) (string, *int64) {
	var src string
	var id int64
	err := s.db.QueryRow(ctx, `SELECT auth_source, id FROM users WHERE lower(username)=lower($1)`, strings.TrimSpace(username)).Scan(&src, &id)
	if err == nil {
		return src, &id
	}
	if cfg, err := s.settings.All(ctx); err == nil && settings.Bool(cfg, "ldap_enabled") {
		return "ldap", nil
	}
	return "unknown", nil
}

type Claims struct {
	UID  int64  `json:"uid"`
	Role string `json:"role"`
	jwt.RegisteredClaims
}

func (s *Service) Issue(u *User) (string, error) {
	c := Claims{UID: u.ID, Role: u.Role, RegisteredClaims: jwt.RegisteredClaims{
		Subject:   u.Username,
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(s.ttl)),
	}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.secret)
}

func (s *Service) Parse(tok string) (*Claims, error) {
	c := &Claims{}
	_, err := jwt.ParseWithClaims(tok, c, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("bad signing method")
		}
		return s.secret, nil
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}
