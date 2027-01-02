// Package v2 用独立的版本路径扩展购物车，保留原有 /v1 教学请求。
package v2

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"
	"order-service/internal/entity"
	"order-service/internal/usecase/agent"
	"order-service/internal/usecase/assistant"
	"order-service/internal/usecase/checkout"
)

func Register(group *gin.RouterGroup, service *checkout.Service, tools assistant.Tools, ready func(context.Context) error, fail func(*gin.Context, error)) {
	group.POST("/assistant/stream", stream(tools, fail))
	registerFlash(group, service.Flash, fail)
	registerRuns(group, &agent.Service{
		Store: service.Repository, Plan: service.Plan, OnPlan: service.OnPlan,
		Ready: ready, ModelReady: service.ModelReady,
	}, fail)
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
	// 下单用户和状态不接受外部指定，工作台的角色从登录会话获取。
	group.GET("/tasks", func(c *gin.Context) {
		q, err := taskQuery(c.Request.URL.RawQuery)
		if err != nil {
			fail(c, err)
			return
		}
		page, err := service.Tasks(c.Request.Context(), c.MustGet("actor").(entity.Actor), q)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, page)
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

// 未知、重复、空参数都明确报错，避免输入错误的单号后意外展示整个队列。
func taskQuery(raw string) (entity.TaskQuery, error) {
	q := entity.TaskQuery{Limit: 20}
	values, err := url.ParseQuery(raw)
	if err != nil || (values.Has("after") && values.Has("id")) {
		return q, entity.ErrInvalid
	}
	for key, vs := range values {
		if len(vs) != 1 {
			return q, entity.ErrInvalid
		}
		n, err := strconv.ParseUint(vs[0], 10, 63)
		if err != nil {
			return q, entity.ErrInvalid
		}
		switch key {
		case "id":
			if n == 0 {
				return q, entity.ErrInvalid
			}
			q.ID = int64(n)
		case "after":
			q.After = int64(n)
		case "limit":
			if n > 50 {
				return q, entity.ErrInvalid
			}
			q.Limit = int(n)
		default:
			return q, entity.ErrInvalid
		}
	}
	return q, nil
}
