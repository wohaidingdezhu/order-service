// Package v2 用独立的版本路径扩展购物车，保留原有 /v1 教学请求。
package v2

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"order-service/internal/entity"
	"order-service/internal/usecase/checkout"
)

func Register(group *gin.RouterGroup, service checkout.Service, fail func(*gin.Context, error)) {
	group.POST("/orders", func(c *gin.Context) {
		var b entity.Basket
		keys := c.Request.Header.Values("Idempotency-Key")
		d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8192))
		d.DisallowUnknownFields()
		if c.ContentType() != "application/json" || len(keys) != 1 || d.Decode(&b) != nil || d.Decode(new(any)) != io.EOF {
			fail(c, entity.ErrInvalid)
			return
		}
		o, created, err := service.Place(c.Request.Context(), c.GetString("owner"), keys[0], b)
		if err != nil {
			fail(c, err)
			return
		}
		if created {
			c.JSON(201, o)
			return
		}
		c.JSON(200, o)
	})
	group.GET("/orders", func(c *gin.Context) {
		before, err := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
		if err != nil || before < 0 {
			fail(c, entity.ErrInvalid)
			return
		}
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "50"))
		if err != nil {
			fail(c, entity.ErrInvalid)
			return
		}
		page, err := service.Page(c.Request.Context(), c.GetString("owner"), before, c.Query("status"), limit)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, page)
	})
	// 这里的支付、发货与退款由本人模拟，真实商户回调需要单独认证。
	for _, action := range []string{"pay", "cancel", "ship", "receive", "return", "refund"} {
		group.POST("/orders/:id/"+action, func(c *gin.Context) {
			id, err := strconv.ParseInt(c.Param("id"), 10, 64)
			if err != nil || id < 1 {
				fail(c, entity.ErrInvalid)
				return
			}
			o, err := service.Change(c.Request.Context(), c.GetString("owner"), id, action)
			if err != nil {
				fail(c, err)
				return
			}
			c.JSON(200, o)
		})
	}
}
