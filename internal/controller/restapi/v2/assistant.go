package v2

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"order-service/internal/entity"
	"order-service/internal/usecase/assistant"
)

func stream(tools assistant.Tools, fail func(*gin.Context, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor := c.MustGet("actor").(entity.Actor)
		var q assistant.Query
		d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1024))
		d.DisallowUnknownFields()
		if c.ContentType() != "application/json" || d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF {
			fail(c, entity.ErrInvalid)
			return
		}
		if err := q.Validate(actor); err != nil {
			fail(c, err)
			return
		}
		c.Header("Content-Type", "text/event-stream; charset=utf-8")
		c.Header("X-Accel-Buffering", "no")
		ctx := c.Request.Context()
		write := func(e assistant.Event) error {
			data, err := json.Marshal(e)
			if err != nil {
				return err
			}
			if _, err = fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
				return err
			}
			c.Writer.Flush()
			return nil
		}
		// 响应已经开始后不能再改 HTTP 状态码。通过终止事件让前端区分失败与完整答案。
		if err := tools.Run(ctx, actor, q, write); err != nil && ctx.Err() == nil {
			_ = write(assistant.Event{Kind: "error", Text: "查询中断，请稍后重试。"})
		}
	}
}
