package sub

import (
	"fmt"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"gorm.io/gorm"
)

func publicPlanLines(db *gorm.DB, subID string) ([]SubNodeLimit, error) {
	var plans []model.ClientPlan
	if err := db.Model(&model.ClientPlan{}).Joins("JOIN clients c ON c.id = client_plans.client_id").Where("c.sub_id = ?", subID).Find(&plans).Error; err != nil {
		return nil, fmt.Errorf("read subscription plans: %w", err)
	}
	var result []SubNodeLimit
	for _, row := range plans {
		now := time.Now().UnixMilli()
		row.State.Advance(now)
		row.State.Refresh(now)
		p := row.State.Current
		ids := make([]int, 0, len(p.Lines))
		for _, l := range p.Lines {
			ids = append(ids, l.Rule.InboundID)
		}
		var inbounds []model.Inbound
		if err := db.Select("id", "remark", "port", "protocol").Where("id IN ? AND enable = ? AND exclude_from_sub = ?", ids, true, false).Find(&inbounds).Error; err != nil {
			return nil, fmt.Errorf("read subscriber line names: %w", err)
		}
		names := map[int]string{}
		for _, ib := range inbounds {
			name := ib.Remark
			if name == "" {
				name = fmt.Sprintf("%s %d", ib.Protocol, ib.Port)
			}
			names[ib.Id] = name
		}
		for _, l := range p.Lines {
			name, ok := names[l.Rule.InboundID]
			if !ok {
				continue
			}
			used, total := l.Used, l.Rule.Limit
			if l.Rule.Mode == "pool" {
				used, total = p.Used, p.Total
			}
			if total <= 0 {
				continue
			}
			result = append(result, SubNodeLimit{Name: name, Used: common.FormatTraffic(used), Total: common.FormatTraffic(total), Remained: common.FormatTraffic(max(total-used, 0)), Percent: 100 * float64(used) / float64(total), Depleted: l.Blocked != "", Mode: l.Rule.Mode, Ratio: float64(l.Rule.Ratio) / 1000, Blocked: l.Blocked, Speed: l.Rule.Speed})
		}
	}
	return result, nil
}
