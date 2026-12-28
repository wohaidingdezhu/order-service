package v1

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"order-service/internal/entity"
)

func (h handler) products(c *gin.Context) {
	items, err := h.service.Products(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	c.Header("X-Catalog-Source", items.Source)
	c.JSON(200, items.Items)
}

// 从这里跟一次 POST /v1/orders。先读 JSON，再进入业务层，最后根据写入结果选择响应码。
func (h handler) place(c *gin.Context) {
	if c.ContentType() != "application/json" {
		fail(c, 415, "unsupported_type", "请使用 application/json")
		return
	}
	var in entity.Create
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&in)
	// 只允许一份 JSON，避免第二个对象被静默忽略。
	if err == nil {
		var extra json.RawMessage
		if err = decoder.Decode(&extra); err == nil {
			err = entity.ErrInvalid
		} else if errors.Is(err, io.EOF) {
			err = nil
		}
	}
	if err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			fail(c, 413, "too_large", "请求体不能超过 4096 字节")
			return
		}
		fail(c, 400, "bad_json", "只接受包含 sku 和 quantity 的单个 JSON 对象")
		return
	}
	keys := c.Request.Header.Values("Idempotency-Key")
	if len(keys) != 1 {
		fail(c, 400, "invalid_key", "下单必须提供一个 Idempotency-Key")
		return
	}
	o, created, err := h.service.Place(c.Request.Context(), c.GetString("owner"), keys[0], in)
	if err != nil {
		respondError(c, err)
		return
	}
	if created {
		c.Header("Location", "/v1/orders/"+strconv.FormatInt(o.ID, 10))
		c.JSON(http.StatusCreated, o)
		return
	}
	c.JSON(http.StatusOK, o)
}

func (h handler) list(c *gin.Context) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "10"))
	before, parseErr := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
	if err != nil || parseErr != nil {
		respondError(c, entity.ErrInvalid)
		return
	}
	page, err := h.service.List(c.Request.Context(), c.GetString("owner"), before, limit)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(200, page)
}

func (h handler) get(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		respondError(c, entity.ErrInvalid)
		return
	}
	o, err := h.service.Get(c.Request.Context(), c.GetString("owner"), id)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(200, o)
}

// change 由路由指定目标状态，客户端不能随意写入 status。
func (h handler) change(next entity.Status) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			respondError(c, entity.ErrInvalid)
			return
		}
		o, err := h.service.Change(c.Request.Context(), c.GetString("owner"), id, next)
		if err != nil {
			respondError(c, err)
			return
		}
		c.JSON(200, o)
	}
}
