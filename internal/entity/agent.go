package entity

import (
	"errors"
	"slices"
	"time"
)

var ErrRun = errors.New("agent run not found")
var ErrCheckpoint = errors.New("agent checkpoint changed")

// Run 不接受客户端传来的快照、步骤或拟执行动作。步骤数同时是单调递增的版本号。
type Run struct {
	ID      int64         `json:"id"`
	Order   Checkout      `json:"order"`
	Phase   string        `json:"phase"`
	Steps   []Observation `json:"steps"`
	Updated time.Time     `json:"updated_at"`
}

// ToolChoice 只接受工具名称和模型返回的计量数据。工具参数、审批权限都由业务层决定。
type ToolChoice struct {
	Tool  string
	Usage *TokenUsage
}

type TokenUsage struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// Inference 只记录实际发起的推理。旧检查点、纯规则和模型忙时该字段为空。
// Usage 为空代表供应端没有完整报告用量，不能当成零消耗。
type Inference struct {
	DurationMS int64       `json:"duration_ms"`
	Usage      *TokenUsage `json:"usage,omitempty"`
}

type Observation struct {
	Inference *Inference `json:"inference,omitempty"`
	Options   []string   `json:"options,omitempty"`
	Tool      string     `json:"tool"`
	Source    string     `json:"source"`
	Result    string     `json:"result"`
}

// Action 只能从发起任务时的订单状态推导，模型和审批请求均不能指定。
func (r Run) Action() string {
	switch r.Order.Status {
	case "pending":
		return "cancel"
	case "completed":
		return "return"
	}
	return ""
}

func (r Run) Has(tool string) bool {
	return slices.ContainsFunc(r.Steps, func(s Observation) bool { return s.Tool == tool })
}

// 查询订单后才能读取相应业务规则。三个检查齐全才能提交人工审批。
func (r Run) Available() []string {
	if r.Phase != "running" || r.Action() == "" {
		return nil
	}
	var next []string
	if !r.Has("inspect_order") {
		next = append(next, "inspect_order")
	} else if rule := "read_" + r.Action() + "_rule"; !r.Has(rule) {
		next = append(next, rule)
	}
	if !r.Has("count_items") {
		next = append(next, "count_items")
	}
	return next
}

func (r Run) Matches(o Checkout, due bool) bool {
	return r.Order.ID == o.ID && r.Order.Status == o.Status && r.Order.Total == o.Total &&
		r.Order.Coupon == o.Coupon && slices.Equal(r.Order.Items, o.Items) && r.Order.Expires.Equal(o.Expires) && !(due && o.Status == "pending")
}

// ValidateCommand 在加锁前后都执行。重复提交同一审批返回原结果，冲突的决定必须重新加载。
func (r Run) ValidateCommand(cmd string, version int) error {
	if (cmd == "approve" && r.Phase == "done" || cmd == "reject" && r.Phase == "rejected" || cmd == "stop" && r.Phase == "stopped") && version == len(r.Steps)-1 {
		return nil
	}
	if version != len(r.Steps) {
		return ErrCheckpoint
	}
	switch cmd {
	case "step", "stop":
		if r.Phase == "running" && len(r.Available()) > 0 {
			return nil
		}
	case "approve", "reject":
		if r.Phase == "review" && r.Action() != "" && r.Has("inspect_order") && r.Has("count_items") && r.Has("read_"+r.Action()+"_rule") {
			return nil
		}
	default:
		return ErrInvalid
	}
	return ErrCheckpoint
}
