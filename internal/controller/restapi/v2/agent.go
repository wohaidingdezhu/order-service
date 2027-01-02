package v2

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"order-service/internal/entity"
	"order-service/internal/usecase/agent"
)

func runBody(c *gin.Context, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 512))
	d.DisallowUnknownFields()
	return c.ContentType() == "application/json" && d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

// 只有当前买家可以查看、推进或审批自己的任务，参数里没有身份或工具名。
func registerRuns(group *gin.RouterGroup, s *agent.Service, fail func(*gin.Context, error)) {
	buyers := group.Group("/agent", func(c *gin.Context) {
		if !c.MustGet("actor").(entity.Actor).Allows("list") {
			fail(c, entity.ErrForbidden)
		}
	})
	buyers.GET("/status", func(c *gin.Context) {
		status, err := s.Inspect(c.Request.Context())
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, status)
	})
	runs := buyers.Group("/runs")
	runs.GET("", func(c *gin.Context) {
		rows, err := s.Store.Runs(c.Request.Context(), c.MustGet("actor").(entity.Actor).ID)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, rows)
	})
	// 只回读指定任务。列表仅保留最近十条终态记录，按列表位置猜测容易把其他任务当成本次结果。
	runs.GET("/:id", func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id < 1 {
			fail(c, entity.ErrInvalid)
			return
		}
		// 身份来自已验证的会话。将买家和编号一起交给数据库过滤，跨账号和不存在都返回 404。
		r, err := s.Store.LoadRun(c.Request.Context(), c.MustGet("actor").(entity.Actor).ID, id)
		if err != nil {
			fail(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, r)
	})
	runs.POST("", func(c *gin.Context) {
		var b struct {
			ID int64 `json:"order_id"`
		}
		if !runBody(c, &b) || b.ID < 1 {
			fail(c, entity.ErrInvalid)
			return
		}
		r, err := s.Store.StartRun(c.Request.Context(), c.MustGet("actor").(entity.Actor).ID, b.ID)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, r)
	})
	runs.POST("/:id/:command", func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		var b struct {
			Version *int `json:"version"`
		}
		if err != nil || id < 1 || !runBody(c, &b) || b.Version == nil || *b.Version < 0 || *b.Version > 3 {
			fail(c, entity.ErrInvalid)
			return
		}
		r, err := s.Advance(c.Request.Context(), c.MustGet("actor").(entity.Actor), id, c.Param("command"), *b.Version)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, r)
	})
}
