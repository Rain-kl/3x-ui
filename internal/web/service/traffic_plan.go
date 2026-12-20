package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	plan "github.com/mhsanaei/3x-ui/v3/internal/trafficplan"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

type TrafficPlanService struct {
	version string
}

func (s TrafficPlanService) options(db *gorm.DB) (map[int]plan.PlanInbound, error) {
	var nodes []model.Node
	if err := db.Select("id", "name", "xray_version").Find(&nodes).Error; err != nil {
		return nil, fmt.Errorf("read plan nodes: %w", err)
	}
	byID := map[int]model.Node{}
	for _, n := range nodes {
		byID[n.Id] = n
	}
	var rows []model.Inbound
	if err := db.Select("id", "node_id", "protocol", "port", "tag", "remark", "client_down_limit", "traffic_ratio", "exclude_from_sub", "enable").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("read plan inbounds: %w", err)
	}
	if s.version == "" {
		s.version = (&XrayService{}).GetXrayVersion()
	}
	out := make(map[int]plan.PlanInbound)
	for _, ib := range rows {
		name, version := "Local", s.version
		if ib.NodeID != nil {
			node := byID[*ib.NodeID]
			name, version = node.Name, node.XrayVersion
		}
		title := ib.Remark
		if title == "" {
			title = ib.Tag
		}
		opt := plan.PlanInbound{ID: ib.Id, Name: fmt.Sprintf("%s / %s · %s %d", name, title, ib.Protocol, ib.Port), Speed: ib.ClientDownLimit, Ratio: int64(math.Round(ib.TrafficRatio * 1000))}
		switch {
		case ib.Protocol != model.VLESS && ib.Protocol != model.VMESS && ib.Protocol != model.Trojan:
			opt.Unavailable = "requires VLESS, VMess or Trojan"
		case !ib.Enable || ib.ExcludeFromSub:
			opt.Unavailable = "disabled or excluded from subscriptions"
		case !xray.SupportsScopedRevocation(version):
			opt.Unavailable = "requires Xray 26.11.9-feat.6+ (" + version + ")"
		}
		out[ib.Id] = opt
	}
	return out, nil
}

func (s TrafficPlanService) Catalog() (plan.PlanCatalog, error) {
	c := plan.PlanCatalog{Products: []plan.PlanProduct{}, Inbounds: []plan.PlanInbound{}}
	loc, err := (&SettingService{}).GetTimeLocation()
	if err != nil {
		return c, fmt.Errorf("read plan timezone: %w", err)
	}
	c.Today = time.Now().In(loc).Format(time.DateOnly)
	db := database.GetDB()
	options, err := s.options(db)
	if err != nil {
		return c, err
	}
	for _, id := range sortedInboundIds(options) {
		c.Inbounds = append(c.Inbounds, options[id])
	}
	var rows []model.TrafficProduct
	if err := db.Order("id").Find(&rows).Error; err != nil {
		return c, fmt.Errorf("list plan products: %w", err)
	}
	for _, row := range rows {
		c.Products = append(c.Products, row.Product)
	}
	return c, nil
}

func (s TrafficPlanService) Save(product plan.PlanProduct) (plan.PlanProduct, error) {
	if err := product.Validate(); err != nil {
		return product, err
	}
	err := runSerializedTx(func(tx *gorm.DB) error {
		if !product.Stopped {
			opts, err := s.options(tx)
			if err != nil {
				return err
			}
			for _, r := range product.Lines {
				ib, ok := opts[r.InboundID]
				if !ok || ib.Unavailable != "" {
					return fmt.Errorf("cannot sell inbound %d: %s", r.InboundID, ib.Unavailable)
				}
			}
		}
		var row model.TrafficProduct
		if product.ID == 0 {
			if product.Version != 0 {
				return errors.New("new products must start at version zero")
			}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("create product: %w", err)
			}
			product.ID = row.ID
		} else {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, product.ID).Error; err != nil {
				return fmt.Errorf("load product %d: %w", product.ID, err)
			}
			if row.Version != product.Version || row.Product.Kind != product.Kind {
				return errors.New("product version or kind mismatch")
			}
		}
		product.Version++
		row.Version, row.Product = product.Version, product
		return tx.Save(&row).Error
	})
	return product, err
}

func loadPlan(tx *gorm.DB, email string) (model.ClientRecord, model.ClientPlan, error) {
	var c model.ClientRecord
	var row model.ClientPlan
	if err := tx.Where("email = ?", email).First(&c).Error; err != nil {
		return c, row, fmt.Errorf("plan client %q: %w", email, err)
	}
	row.ClientID = c.Id
	if err := tx.Where("client_id = ?", c.Id).Take(&row).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return c, row, fmt.Errorf("read plan for %q: %w", email, err)
	}
	return c, row, nil
}

func (s TrafficPlanService) Account(email string) (plan.PlanAccount, error) {
	db := database.GetDB()
	c, row, err := loadPlan(db, email)
	if err != nil {
		return plan.PlanAccount{}, err
	}
	now := time.Now().UnixMilli()
	row.State.Advance(now)
	row.State.Refresh(now)
	view := plan.PlanAccount{Email: c.Email, Enabled: c.Enable, State: row.State}
	var orders []model.PlanOrder
	if err := db.Where("client_id = ?", c.Id).Order("id DESC").Limit(100).Find(&orders).Error; err != nil {
		return view, fmt.Errorf("plan receipts: %w", err)
	}
	for _, o := range orders {
		view.History = append(view.History, o.Receipt)
	}
	return view, planPending(&view)
}

func planPending(view *plan.PlanAccount) error {
	ids := planLineIDs(view.State.Current)
	if len(ids) == 0 {
		return nil
	}
	var nodes []int
	if err := database.GetDB().Model(&model.Inbound{}).Distinct("node_id").Where("id IN ? AND node_id IS NOT NULL", ids).Pluck("node_id", &nodes).Error; err != nil {
		return fmt.Errorf("read plan sync state: %w", err)
	}
	for _, id := range nodes {
		if (&NodeService{}).IsNodePending(id) {
			view.Pending = append(view.Pending, id)
		}
	}
	return nil
}

func planLineIDs(p plan.PlanPeriod) []int {
	ids := make([]int, 0, len(p.Lines))
	for _, l := range p.Lines {
		ids = append(ids, l.Rule.InboundID)
	}
	return ids
}

func (s TrafficPlanService) Checkout(c plan.PlanChange, actor string, commit bool) (plan.PlanAccount, error) {
	var view plan.PlanAccount
	if commit && (strings.TrimSpace(c.RequestID) == "" || len(c.RequestID) > 128) {
		return view, errors.New("billing request ID required (max 128 bytes)")
	}
	loc, err := (&SettingService{}).GetTimeLocation()
	if err != nil {
		return view, fmt.Errorf("plan timezone: %w", err)
	}
	req, err := json.Marshal(c)
	if err != nil {
		return view, fmt.Errorf("encode plan order: %w", err)
	}
	batch := newTrafficMutationBatch()
	err = runSerializedTx(func(tx *gorm.DB) error {
		client, row, err := loadPlan(tx, c.Email)
		if err != nil {
			return err
		}
		view.Email, view.Enabled = client.Email, client.Enable
		if commit {
			var old model.PlanOrder
			err := tx.Where("request_id = ?", c.RequestID).Take(&old).Error
			if err == nil {
				if old.ClientID != client.Id || old.Request != string(req) {
					return errors.New("request ID already used for a different order")
				}
				view.Quote, view.State = old.Receipt, row.State
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("check duplicate order: %w", err)
			}
		}
		now := time.Now().In(loc)
		closed := row.State.Advance(now.UnixMilli())
		if c.Action == "renew" && row.State.Version > 0 && row.State.Until <= now.UnixMilli() {
			closed = append(closed, row.State.Current)
		}
		var product model.TrafficProduct
		if c.Action != "renew" {
			if c.ProductID <= 0 {
				return errors.New("select a product")
			}
			if err := tx.First(&product, c.ProductID).Error; err != nil {
				return fmt.Errorf("load product %d: %w", c.ProductID, err)
			}
		}
		options, err := s.options(tx)
		if err != nil {
			return err
		}
		view.Quote, err = row.State.Change(c, product.Product, options, now)
		if err != nil {
			return err
		}
		view.Quote.Actor = actor
		view.State = row.State
		var links []model.ClientInbound
		if err := tx.Where("client_id = ?", client.Id).Order("inbound_id").Find(&links).Error; err != nil {
			return fmt.Errorf("read memberships: %w", err)
		}
		ids := planLineIDs(row.State.Current)
		for _, link := range links {
			if !slices.Contains(ids, link.InboundId) {
				view.Removed = append(view.Removed, link.InboundId)
			}
		}
		if !commit {
			return nil
		}
		if !slices.Equal(c.Remove, view.Removed) {
			return errors.New("membership removals changed, preview and confirm again")
		}
		if err := persistPlan(tx, &client, &row, closed, batch, now.UnixMilli()); err != nil {
			return err
		}
		order := model.PlanOrder{ClientID: client.Id, RequestID: c.RequestID, Request: string(req), Receipt: view.Quote}
		if err := tx.Create(&order).Error; err != nil {
			return fmt.Errorf("record %s order %q: %w", c.Action, c.RequestID, err)
		}
		return batch.markNodesTx(tx)
	})
	if err != nil || !commit {
		return view, err
	}
	InvalidateSubData()
	svc := &InboundService{}
	if svc.applyTrafficMutationBatch(batch) {
		(&XrayService{}).SetToNeedReconcile()
		view.Pending = append(view.Pending, 0)
	}
	svc.applyTrafficRemotePlans(batch.remotePlans)
	return view, planPending(&view)
}
