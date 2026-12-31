package v2

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"order-service/internal/entity"
	"order-service/internal/usecase/flash"
)

// 场次和买家共同标识一次购买意图。商品、数量、身份、价格不能由请求体指定。
func registerFlash(group *gin.RouterGroup, s *flash.Service, fail func(*gin.Context, error)) {
	handle := func(c *gin.Context) {
		actor := c.MustGet("actor").(entity.Actor)
		if !actor.Allows("place") {
			fail(c, entity.ErrForbidden)
			return
		}
		if s == nil {
			fail(c, entity.ErrFlashUnavailable)
			return
		}
		var claim entity.FlashClaim
		var err error
		if c.Request.Method == http.MethodGet {
			claim, err = s.Status(c.Request.Context(), actor)
		} else {
			var body struct {
				Round string `json:"round"`
			}
			if !runBody(c, &body) || body.Round == "" {
				fail(c, entity.ErrInvalid)
				return
			}
			claim, err = s.Join(c.Request.Context(), actor, body.Round)
		}
		if err != nil {
			if errors.Is(err, entity.ErrFlashRate) {
				c.Header("Retry-After", "1")
			}
			fail(c, err)
			return
		}
		code := http.StatusOK
		if c.Request.Method == http.MethodPost && claim.Phase == "queued" {
			code = http.StatusAccepted
		}
		c.JSON(code, claim)
	}
	group.GET("/flash", handle)
	group.POST("/flash", handle)
}
