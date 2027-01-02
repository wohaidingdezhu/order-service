package agent

import (
	"context"
	"time"
)

// Status 是一次只读检查的快照。模型可选，数据库正常时即使模型掉线也能查订单和走规则。
type Status struct {
	Database bool   `json:"database"`
	Model    string `json:"model"`
}

// Inspect 合并同一进程中同时打开的状态面板。检查与用户数据无关，完成后不缓存。
// 给每个依赖单独的超时，避免一个慢服务吞掉整个请求预算。
func (s *Service) Inspect(ctx context.Context) (Status, error) {
	status, _, err := s.probes.Do(ctx, struct{}{}, func() (Status, error) {
		db, cancel := context.WithTimeout(ctx, time.Second)
		ready := s.Ready(db) == nil
		cancel()
		result := Status{Database: ready, Model: "disabled"}
		if s.Plan != nil && ctx.Err() == nil {
			result.Model = "unavailable"
			if s.ModelReady != nil {
				check, stop := context.WithTimeout(ctx, time.Second)
				if s.ModelReady(check) {
					result.Model = "available"
				}
				stop()
			}
		}
		return result, ctx.Err()
	})
	return status, err
}
