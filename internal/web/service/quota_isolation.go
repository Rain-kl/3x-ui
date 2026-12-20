package service

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func blockedMemberships(settings string) (map[string]bool, error) {
	if !strings.Contains(settings, `"quotaBlocked"`) && !strings.Contains(settings, `"planUntil"`) {
		return nil, nil
	}
	var data struct {
		Clients []struct {
			Email        string
			QuotaBlocked bool
			PlanUntil    int64
		}
	}
	if err := json.Unmarshal([]byte(settings), &data); err != nil {
		return nil, err
	}
	blocked := make(map[string]bool)
	for _, c := range data.Clients {
		if c.QuotaBlocked || c.PlanUntil > 0 && c.PlanUntil <= time.Now().UnixMilli() {
			blocked[c.Email] = true
		}
	}
	return blocked, nil
}

// A later config reconcile must not undo an isolated removal by restarting the core.
func onlyScopedRevocations(diff *xray.HotDiff, version string) bool {
	if len(diff.RemovedUsers) == 0 || len(diff.RemovedInboundTags) > 0 {
		return false
	}
	known := make(map[string]map[string]bool)
	removed := diff.DroppedClients
	if len(removed) == 0 {
		removed = diff.RemovedUsers
	}
	for _, u := range removed {
		tag, email, scoped := xray.ParseScopedEmail(u.Email)
		if !scoped || tag != u.Tag {
			return false
		}
		if xray.SupportsScopedRevocation(version) {
			continue
		}
		if _, ok := known[tag]; !ok {
			var ib model.Inbound
			if err := database.GetDB().Select("settings").Where("tag = ? AND node_id IS NULL", tag).Take(&ib).Error; err != nil {
				return false
			}
			blocked, err := blockedMemberships(ib.Settings)
			if err != nil {
				return false
			}
			known[tag] = blocked
		}
		if !known[tag][email] {
			return false
		}
	}
	return true
}

func coalesceTrafficPlans(plans []trafficInboundUpdatePlan) []trafficInboundUpdatePlan {
	if len(plans) < 2 {
		return plans
	}
	out := plans[:0]
	indices := make(map[int]int, len(plans))
	for _, p := range plans {
		id := p.newInbound.Id
		if i, ok := indices[id]; ok && id > 0 {
			out[i].newInbound = p.newInbound
			continue
		}
		indices[id] = len(out)
		out = append(out, p)
	}
	return out
}
