package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	plan "github.com/mhsanaei/3x-ui/v3/internal/trafficplan"
)

func persistPlan(tx *gorm.DB, c *model.ClientRecord, row *model.ClientPlan, closed []plan.PlanPeriod, batch *trafficMutationBatch, now int64) error {
	for _, p := range closed {
		if err := tx.Create(&model.ClosedPlanPeriod{ClientID: c.Id, Period: p}).Error; err != nil {
			return fmt.Errorf("archive period for %q: %w", c.Email, err)
		}
	}
	row.State.Refresh(now)
	p := row.State.Current
	row.Dirty = false
	row.NextAt = 0
	if now < p.Start {
		row.NextAt = p.Start
	} else if now < p.End {
		row.NextAt = p.End
	}
	indexPlan(row, now)
	if err := tx.Save(row).Error; err != nil {
		return fmt.Errorf("store plan for %q: %w", c.Email, err)
	}
	var links []model.ClientInbound
	if err := tx.Where("client_id = ?", c.Id).Find(&links).Error; err != nil {
		return fmt.Errorf("plan links for %q: %w", c.Email, err)
	}
	byID := map[int]model.ClientInbound{}
	lines := map[int]*plan.PlanLine{}
	for _, link := range links {
		byID[link.InboundId] = link
		lines[link.InboundId] = nil
	}
	for i := range p.Lines {
		lines[p.Lines[i].Rule.InboundID] = &p.Lines[i]
	}
	var inbounds []model.Inbound
	if err := tx.Where("id IN ?", sortedInboundIds(lines)).Order("id").Find(&inbounds).Error; err != nil {
		return fmt.Errorf("load plan inbounds: %w", err)
	}
	client := c.ToClient()
	client.TotalGB, client.ExpiryTime, client.DownLimit = 0, 0, 0
	client.Reset, client.ResetDay, client.ResetWeekday, client.ResetMax = 0, 0, 0, 0
	client.TrafficReset, client.TrafficResetDay = "never", 1
	if client.SubID == "" {
		client.SubID = uuid.NewString()
	}
	for i := range inbounds {
		ib := &inbounds[i]
		if lines[ib.Id] != nil {
			if err := (&ClientService{}).fillProtocolDefaultsAgainstExisting(client, ib, nil, c.Email); err != nil {
				return fmt.Errorf("plan credentials on %d: %w", ib.Id, err)
			}
		}
	}
	for i := range inbounds {
		ib := &inbounds[i]
		link := byID[ib.Id]
		line := lines[ib.Id]
		if line == nil {
			if !slices.Contains([]model.Protocol{model.VLESS, model.VMESS, model.Trojan}, ib.Protocol) {
				return fmt.Errorf("detach unsupported membership %d (%s) before enrollment", ib.Id, ib.Protocol)
			}
			if err := tx.Delete(&link).Error; err != nil {
				return fmt.Errorf("detach inbound %d: %w", ib.Id, err)
			}
		} else {
			if link.ClientId == 0 {
				link = model.ClientInbound{ClientId: c.Id, InboundId: ib.Id, FlowOverride: clientWithInboundFlow(*client, ib).Flow}
			}
			link.DownLimit, link.TotalGB, link.PlanUntil = line.Rule.Speed, 0, p.End
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "client_id"}, {Name: "inbound_id"}}, DoUpdates: clause.AssignmentColumns([]string{"down_limit", "total_gb", "plan_until"})}).Create(&link).Error; err != nil {
				return fmt.Errorf("set plan membership %d: %w", ib.Id, err)
			}
		}
		if err := projectPlanLine(tx, batch, *ib, *client, link, line); err != nil {
			return fmt.Errorf("project %q on %d: %w", c.Email, ib.Id, err)
		}
	}
	if err := tx.Model(c).Updates(map[string]any{"uuid": client.ID, "password": client.Password, "sub_id": client.SubID, "total_gb": 0, "expiry_time": 0, "down_limit": 0, "reset": 0, "reset_day": 0, "reset_weekday": 0, "reset_max": 0, "traffic_reset": "never", "traffic_reset_day": 1}).Error; err != nil {
		return fmt.Errorf("transfer lifecycle for %q: %w", c.Email, err)
	}
	return (&InboundService{}).AddClientStat(tx, p.Lines[0].Rule.InboundID, client)
}

func projectPlanLine(tx *gorm.DB, batch *trafficMutationBatch, ib model.Inbound, c model.Client, link model.ClientInbound, line *plan.PlanLine) error {
	var settings map[string]json.RawMessage
	if err := json.Unmarshal([]byte(ib.Settings), &settings); err != nil {
		return err
	}
	if settings == nil {
		return errors.New("empty inbound settings")
	}
	var clients []json.RawMessage
	if raw := settings["clients"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &clients); err != nil {
			return err
		}
	}
	var previous model.Client
	pos := -1
	for i, raw := range clients {
		var item model.Client
		if err := json.Unmarshal(raw, &item); err != nil {
			return fmt.Errorf("read member %d: %w", i, err)
		}
		if item.Email == c.Email {
			previous, pos = item, i
			continue
		}
		if line != nil && ((ib.Protocol == model.Trojan && item.Password == c.Password) || (ib.Protocol != model.Trojan && item.ID == c.ID)) {
			return fmt.Errorf("credentials conflict with %q", item.Email)
		}
	}
	if line == nil {
		if pos < 0 {
			return nil
		}
		clients = slices.Delete(clients, pos, pos+1)
	} else {
		c.Flow, c.DownLimit, c.PlanUntil = link.FlowOverride, link.DownLimit, link.PlanUntil
		c = clientWithInboundFlow(c, &ib)
		c.QuotaBlocked = c.Enable && line.Blocked != ""
		c.Enable = c.Enable && !c.QuotaBlocked
		if pos >= 0 && previous.PlanUntil == c.PlanUntil && previous.QuotaBlocked == c.QuotaBlocked && previous.Enable == c.Enable && previous.DownLimit == c.DownLimit {
			return nil
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if pos < 0 {
			clients = append(clients, raw)
		} else {
			clients[pos] = raw
		}
	}
	raw, err := json.Marshal(clients)
	if err != nil {
		return err
	}
	settings["clients"] = raw
	raw, err = json.Marshal(settings)
	if err != nil {
		return err
	}
	old := ib
	ib.Settings = string(raw)
	if err := commitInboundClientSettings(tx, &ib, old.Settings); err != nil {
		return err
	}
	if ib.NodeID != nil {
		batch.remotePlans = append(batch.remotePlans, trafficInboundUpdatePlan{old, ib})
		batch.addNode(*ib.NodeID)
		return nil
	}
	if !ib.Enable {
		return nil
	}
	active := line != nil && c.Enable
	changed := previous.DownLimit != c.DownLimit
	if previous.Enable && (!active || changed) {
		batch.localPlans = append(batch.localPlans, trafficLocalApplyPlan{action: trafficRemoveUser, inbound: ib, email: c.Email})
	}
	if active && (!previous.Enable || changed) {
		user := map[string]any{"email": c.Email, "id": c.ID, "password": c.Password, "flow": c.Flow, "security": c.Security, "downLimit": c.DownLimit}
		batch.localPlans = append(batch.localPlans, trafficLocalApplyPlan{action: trafficAddUser, inbound: ib, email: c.Email, client: user})
	}
	return nil
}

func syncDuePlans(tx *gorm.DB, batch *trafficMutationBatch, now int64) error {
	var rows []model.ClientPlan
	if err := tx.Where("dirty = ? OR (next_at > 0 AND next_at <= ?)", true, now).Find(&rows).Error; err != nil {
		return fmt.Errorf("load due plans: %w", err)
	}
	for i := range rows {
		row := &rows[i]
		var c model.ClientRecord
		if err := tx.First(&c, row.ClientID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if err := tx.Delete(row).Error; err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("read plan client %d: %w", row.ClientID, err)
		}
		closed := row.State.Advance(now)
		if err := persistPlan(tx, &c, row, closed, batch, now); err != nil {
			return err
		}
	}
	return nil
}

type planSamples map[string]map[int]int64

func (m planSamples) add(email string, id int, up, down int64) {
	if id <= 0 || up+down <= 0 {
		return
	}
	if m[email] == nil {
		m[email] = map[int]int64{}
	}
	m[email][id] += up + down
}

func (m planSamples) settle(tx *gorm.DB) error {
	if len(m) == 0 {
		return nil
	}
	emails := make([]string, 0, len(m))
	for email := range m {
		emails = append(emails, email)
	}
	now := time.Now().UnixMilli()
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var clients []model.ClientRecord
		if err := tx.Model(&model.ClientRecord{}).Select("clients.id, clients.email").Joins("JOIN client_plans p ON p.client_id = clients.id").Where("clients.email IN ?", batch).Find(&clients).Error; err != nil {
			return fmt.Errorf("resolve billing clients: %w", err)
		}
		if len(clients) == 0 {
			continue
		}
		byID := map[int]string{}
		for _, c := range clients {
			byID[c.Id] = c.Email
		}
		var rows []model.ClientPlan
		if err := tx.Where("client_id IN ?", sortedInboundIds(byID)).Find(&rows).Error; err != nil {
			return fmt.Errorf("read billing meters: %w", err)
		}
		for i := range rows {
			row := &rows[i]
			if row.State.Current.Start > now {
				continue
			}
			charged := false
			for id, raw := range m[byID[row.ClientID]] {
				charged = row.State.Charge(id, raw) || charged
			}
			if !charged {
				continue
			}
			row.Dirty = row.State.Refresh(now) || row.Dirty
			indexPlan(row, now)
			if err := tx.Save(row).Error; err != nil {
				return fmt.Errorf("store plan usage for client %d: %w", row.ClientID, err)
			}
		}
	}
	return nil
}

func syncPlanLinks(tx *gorm.DB, inbound int, clients []model.Client, ids map[string]int) error {
	for _, c := range clients {
		if c.PlanUntil <= 0 {
			continue
		}
		if err := tx.Model(&model.ClientInbound{}).Where("inbound_id = ? AND client_id = ? AND (plan_until <> ? OR down_limit <> ?)", inbound, ids[c.Email], c.PlanUntil, c.DownLimit).Updates(map[string]any{"plan_until": c.PlanUntil, "down_limit": c.DownLimit, "total_gb": 0}).Error; err != nil {
			return fmt.Errorf("sync plan on inbound %d for %q: %w", inbound, c.Email, err)
		}
	}
	return nil
}
