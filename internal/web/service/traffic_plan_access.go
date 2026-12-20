package service

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	plan "github.com/mhsanaei/3x-ui/v3/internal/trafficplan"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func plansByEmail(db *gorm.DB, emails []string) (map[string]plan.PlanState, error) {
	out := map[string]plan.PlanState{}
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var clients []model.ClientRecord
		if err := db.Select("clients.id, clients.email").Joins("JOIN client_plans cp ON cp.client_id = clients.id").Where("clients.email IN ?", batch).Find(&clients).Error; err != nil {
			return nil, fmt.Errorf("find plan clients: %w", err)
		}
		if len(clients) == 0 {
			continue
		}
		byID := map[int]string{}
		for _, c := range clients {
			byID[c.Id] = c.Email
		}
		var rows []model.ClientPlan
		if err := db.Where("client_id IN ?", sortedInboundIds(byID)).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("load client plans: %w", err)
		}
		for _, row := range rows {
			out[byID[row.ClientID]] = row.State
		}
	}
	return out, nil
}

func overlayPlanRows(db *gorm.DB, items []ClientSlim) error {
	emails := make([]string, len(items))
	for i := range items {
		emails[i] = items[i].Email
	}
	rows, err := plansByEmail(db, emails)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for i := range items {
		c := &items[i]
		s, ok := rows[c.Email]
		if !ok {
			continue
		}
		s.Advance(now)
		s.Refresh(now)
		p := s.Current
		if len(p.Items) == 0 {
			c.PlanStatus = "invalid"
			continue
		}
		c.PlanName = p.Items[0].Product.Name
		c.TotalGB, c.ExpiryTime = p.Total, s.Until
		if c.Traffic == nil {
			c.Traffic = &xray.ClientTraffic{}
		}
		c.Traffic.Up, c.Traffic.Down, c.Traffic.Total, c.Traffic.ExpiryTime = 0, p.Used, p.Total, s.Until
		c.PlanStatus = planStatus(s, now)
	}
	return nil
}

func rejectPlanMutation(emails ...string) error {
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var found []string
		if err := database.GetDB().Model(&model.ClientRecord{}).Joins("JOIN client_inbounds ci ON ci.client_id = clients.id").Where("clients.email IN ? AND ci.plan_until > 0", batch).Limit(1).Pluck("clients.email", &found).Error; err != nil {
			return fmt.Errorf("check plan ownership: %w", err)
		}
		if len(found) > 0 {
			return fmt.Errorf("use traffic plan management for %q", found[0])
		}
	}
	return nil
}

func protectPlanEdit(id int, c *model.Client, filter []int) (map[int]model.ClientInbound, error) {
	var links []model.ClientInbound
	if err := database.GetDB().Where("client_id = ? AND plan_until > 0", id).Find(&links).Error; err != nil {
		return nil, fmt.Errorf("check managed fields: %w", err)
	}
	if len(links) == 0 {
		return nil, nil
	}
	if c.TotalGB != 0 || c.ExpiryTime != 0 || c.DownLimit != 0 || c.Reset != 0 || c.ResetDay != 0 || c.ResetWeekday != 0 || c.TrafficReset != "" && c.TrafficReset != "never" {
		return nil, errors.New("edit billing, speed and quota through the traffic plan")
	}
	managed := map[int]model.ClientInbound{}
	for _, link := range links {
		if c.TotalGBByInbound[link.InboundId] != 0 || c.DownLimitByInbound != nil && c.DownLimitByInbound[link.InboundId] != link.DownLimit {
			return nil, fmt.Errorf("inbound %d is controlled by its traffic plan", link.InboundId)
		}
		managed[link.InboundId] = link
	}
	c.DownLimitByInbound, c.TotalGBByInbound = map[int]int{}, nil
	for _, link := range links {
		c.DownLimitByInbound[link.InboundId] = link.DownLimit
	}
	for _, id := range filter {
		if _, ok := managed[id]; !ok {
			return nil, fmt.Errorf("inbound %d is outside the plan", id)
		}
	}
	return managed, nil
}

func applyPlanSwitches(emails []string, enabled bool) ([]string, int, error) {
	plans, err := plansByEmail(database.GetDB(), emails)
	if err != nil || len(plans) == 0 {
		return emails, 0, err
	}
	batch := newTrafficMutationBatch()
	remaining := []string{}
	changed := 0
	err = runSerializedTx(func(tx *gorm.DB) error {
		now := time.Now().UnixMilli()
		for _, email := range emails {
			if _, ok := plans[email]; !ok {
				remaining = append(remaining, email)
				continue
			}
			c, row, err := loadPlan(tx, email)
			if err != nil {
				return err
			}
			if c.Enable == enabled {
				continue
			}
			c.Enable = enabled
			if err := tx.Model(&c).Update("enable", enabled).Error; err != nil {
				return fmt.Errorf("toggle plan %q: %w", email, err)
			}
			closed := row.State.Advance(now)
			if err := persistPlan(tx, &c, &row, closed, batch, now); err != nil {
				return err
			}
			changed++
		}
		return batch.markNodesTx(tx)
	})
	if err != nil {
		return nil, 0, err
	}
	svc := &InboundService{}
	if svc.applyTrafficMutationBatch(batch) {
		(&XrayService{}).SetToNeedReconcile()
	}
	svc.applyTrafficRemotePlans(batch.remotePlans)
	return remaining, changed, nil
}

func OverlayPlanTraffic(db *gorm.DB, emails []string, rows []xray.ClientTraffic) error {
	plans, err := plansByEmail(db, emails)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for i := range rows {
		s, ok := plans[rows[i].Email]
		if !ok {
			continue
		}
		s.Advance(now)
		rows[i].Total, rows[i].Up, rows[i].Down, rows[i].ExpiryTime = s.Current.Total, 0, s.Current.Used, s.Until
	}
	return nil
}

func managedDenials(id int) (map[int]bool, error) {
	var row model.ClientPlan
	if err := database.GetDB().Where("client_id = ?", id).Find(&row).Error; err != nil {
		return nil, fmt.Errorf("check paid access: %w", err)
	}
	if row.ClientID == 0 {
		return nil, errors.New("change this managed account on its billing panel")
	}
	row.State.Refresh(time.Now().UnixMilli())
	out := map[int]bool{}
	for _, l := range row.State.Current.Lines {
		out[l.Rule.InboundID] = l.Blocked != ""
	}
	return out, nil
}

func planStatus(s plan.PlanState, now int64) string {
	p := s.Current
	if len(p.Items) == 0 {
		return "invalid"
	}
	n := 0
	for _, l := range p.Lines {
		if l.Blocked != "" {
			n++
		}
	}
	switch {
	case now < p.Start:
		return "scheduled"
	case now >= s.Until:
		return "expired"
	case n == len(p.Lines):
		return "exhausted"
	case n > 0:
		return "partial"
	default:
		return "active"
	}
}

func indexPlan(row *model.ClientPlan, now int64) {
	p := row.State.Current
	row.ProductID, row.Status = p.Items[0].Product.ID, planStatus(row.State, now)
	row.PaidUntil, row.PoolTotal, row.PoolUsed = row.State.Until, p.Total, p.Used
}
