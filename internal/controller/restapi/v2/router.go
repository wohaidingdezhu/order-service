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
		o, created, err := service.Place(c.Request.Context(), c.MustGet("actor").(entity.Actor), keys[0], b)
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
		page, err := service.Page(c.Request.Context(), c.MustGet("actor").(entity.Actor), before, c.Query("status"), limit)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, page)
	})
	// 工作台只返回当前角色能处理的前 20 条任务，不接受外部指定买家或状态。
	group.GET("/tasks", func(c *gin.Context) {
		tasks, err := service.Tasks(c.Request.Context(), c.MustGet("actor").(entity.Actor))
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, gin.H{"items": tasks})
	})
	for _, action := range []string{"pay", "cancel", "ship", "receive", "return", "refund"} {
		group.POST("/orders/:id/"+action, func(c *gin.Context) {
			id, err := strconv.ParseInt(c.Param("id"), 10, 64)
			if err != nil || id < 1 {
				fail(c, entity.ErrInvalid)
				return
			}
			o, err := service.Apply(c.Request.Context(), c.MustGet("actor").(entity.Actor), id, action)
			if err != nil {
				fail(c, err)
				return
			}
			if action == "ship" || action == "refund" {
				c.JSON(200, gin.H{"id": o.ID, "status": o.Status})
				return
			}
			c.JSON(200, o)
		})
	}
}
