package v1

import (
	"crypto/subtle"
	"errors"
	"strings"

	"github.com/gin-gonic/gin"
	"order-service/internal/entity"
	"order-service/internal/session"
)

// bearer 拒绝多值请求头，避免不同层对同一请求认出的身份不一致。
func bearer(c *gin.Context) string {
	headers := c.Request.Header.Values("Authorization")
	if len(headers) != 1 {
		return ""
	}
	token, ok := strings.CutPrefix(headers[0], "Bearer ")
	if !ok || len(token) > 4096 {
		return ""
	}
	return token
}

func credential(c *gin.Context, tokens map[string]string) (entity.Actor, bool) {
	raw := bearer(c)
	for id, token := range tokens {
		if token == "" || subtle.ConstantTimeCompare([]byte(raw), []byte(token)) != 1 {
			continue
		}
		// 演示账号的角色由服务端配置，忽略客户端提供的角色和用户名。
		switch id {
		case "alice", "bob":
			return entity.Actor{ID: id, Role: entity.Buyer}, true
		case "merchant":
			return entity.Actor{ID: id, Role: entity.Merchant}, true
		case "support":
			return entity.Actor{ID: id, Role: entity.Support}, true
		}
	}
	return entity.Actor{}, false
}

func unauthorized(c *gin.Context) {
	c.Header("WWW-Authenticate", "Bearer")
	fail(c, 401, "unauthorized", "凭证无效或已过期")
}

// registerSessions 只让换取凭证和刷新走独立入口。其余 v2 路由一律验证访问令牌。
func registerSessions(router *gin.Engine, tokens map[string]string) *gin.RouterGroup {
	m := session.New()
	router.POST("/v2/session", func(c *gin.Context) {
		a, ok := credential(c, tokens)
		if !ok {
			unauthorized(c)
			return
		}
		pair, err := m.Start(a)
		if errors.Is(err, session.ErrFull) {
			fail(c, 429, "session_limit", "会话数量已达上限")
			return
		}
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(201, pair)
	})
	router.POST("/v2/session/refresh", func(c *gin.Context) {
		pair, err := m.Refresh(bearer(c))
		if errors.Is(err, session.ErrInvalid) {
			unauthorized(c)
			return
		}
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(200, pair)
	})
	group := router.Group("/v2", func(c *gin.Context) {
		actor, id, err := m.Verify(bearer(c))
		if err != nil {
			unauthorized(c)
			return
		}
		c.Set("actor", actor)
		c.Set("session_id", id)
	})
	group.DELETE("/session", func(c *gin.Context) {
		m.Revoke(c.GetString("session_id"))
		c.Status(204)
	})
	return group
}
