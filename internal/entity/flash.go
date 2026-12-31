package entity

import "errors"

// FlashClaim 只公开当前买家的处理结果。消息编号、用户身份由服务端控制。
type FlashClaim struct {
	ID       string `json:"-"`
	Owner    string `json:"-"`
	Round    string `json:"round"`
	Phase    string `json:"phase"`
	OrderID  int64  `json:"order_id,omitempty"`
	Attempts int    `json:"attempts"`
}

const FlashQuota = 5

var (
	ErrFlashFull        = errors.New("flash round full")
	ErrFlashRate        = errors.New("flash rate limited")
	ErrFlashClosed      = errors.New("flash round changed")
	ErrFlashUnavailable = errors.New("flash unavailable")
	ErrFlashUnknown     = errors.New("unknown flash claim")
)
