// Package session 管理单进程演示会话。重启后签名密钥和所有会话一起失效。
package session

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"order-service/internal/entity"
)

const (
	accessLifetime  = 5 * time.Minute
	sessionLifetime = 8 * time.Hour
	capacity        = 1024
	issuer          = "shiwu"
	audience        = "order-api"
)

var ErrInvalid = errors.New("invalid session")
var ErrFull = errors.New("session limit reached")

type Pair struct {
	Access  string      `json:"access_token"`
	Refresh string      `json:"refresh_token"`
	Expires int64       `json:"expires_at"`
	Role    entity.Role `json:"role"`
}

type entry struct {
	actor   entity.Actor
	until   time.Time
	refresh [32]byte
	current string
}

type Manager struct {
	mu     sync.Mutex
	active map[string]entry
	key    []byte
	now    func() time.Time
}

func New() *Manager {
	key := make([]byte, 32)
	rand.Read(key)
	return &Manager{active: make(map[string]entry), key: key, now: time.Now}
}

type claims struct {
	Session string `json:"sid"`
	jwt.RegisteredClaims
}

func (m *Manager) Start(actor entity.Actor) (Pair, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if len(m.active) >= capacity {
		for id, e := range m.active {
			if !now.Before(e.until) {
				delete(m.active, id)
			}
		}
		if len(m.active) >= capacity {
			return Pair{}, ErrFull
		}
	}
	return m.issue(rand.Text(), entry{actor: actor, until: now.Add(sessionLifetime)}, now)
}

// issue 在锁内生成一对凭证。仅保留刷新令牌的摘要和当前访问令牌的编号。
func (m *Manager) issue(id string, e entry, now time.Time) (Pair, error) {
	end := now.Add(accessLifetime)
	if end.After(e.until) {
		end = e.until
	}
	e.current = rand.Text()
	c := claims{id, jwt.RegisteredClaims{Issuer: issuer, Audience: jwt.ClaimStrings{audience}, Subject: e.actor.ID, ID: e.current, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(end)}}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(m.key)
	if err != nil {
		return Pair{}, err
	}
	refresh := id + "." + rand.Text()
	e.refresh = sha256.Sum256([]byte(refresh))
	m.active[id] = e
	return Pair{Access: access, Refresh: refresh, Expires: end.Unix(), Role: e.actor.Role}, nil
}

// Refresh 把校验旧值和写入新值放在同一个临界区，两个请求同时刷新时只有一个能成功。
func (m *Manager) Refresh(token string) (Pair, error) {
	id, _, ok := strings.Cut(token, ".")
	if !ok {
		return Pair{}, ErrInvalid
	}
	sum := sha256.Sum256([]byte(token))
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.active[id]
	now := m.now()
	if !ok || !now.Before(e.until) || subtle.ConstantTimeCompare(sum[:], e.refresh[:]) != 1 {
		return Pair{}, ErrInvalid
	}
	return m.issue(id, e, now)
}

// Verify 先验证签名、算法、有效期、签发方和受众，再查询会话，确保退出后立即失效。
func (m *Manager) Verify(raw string) (entity.Actor, string, error) {
	var c claims
	token, err := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return m.key, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(issuer), jwt.WithAudience(audience),
		jwt.WithExpirationRequired(), jwt.WithTimeFunc(m.now))
	if err != nil || !token.Valid {
		return entity.Actor{}, "", ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.active[c.Session]
	if !ok || e.current != c.ID || e.actor.ID != c.Subject || !m.now().Before(e.until) {
		return entity.Actor{}, "", ErrInvalid
	}
	return e.actor, c.Session, nil
}

func (m *Manager) Revoke(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.active, id)
}
