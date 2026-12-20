package trafficplan

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	maxBytes = 1<<53 - 1
	maxPrice = 10000000000
)

func validCycle(unit string, step int) bool {
	return step > 0 && step <= 366 && (unit == "day" || unit == "week" || unit == "month")
}

func (p *PlanProduct) Validate() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Lines == nil {
		p.Lines = []PlanRule{}
	}
	if p.Name == "" || len(p.Name) > 180 || p.Price < 0 || p.Price > maxPrice || p.Speed < 0 || p.Speed > 1000000 {
		return errors.New("invalid plan name, price or speed")
	}
	if p.Kind != "main" && p.Kind != "data" && p.Kind != "nodes" {
		return fmt.Errorf("unknown product kind %q", p.Kind)
	}
	if p.Kind == "main" {
		if p.Step == 0 {
			p.Step = 1
		}
		if p.Unit == "" {
			p.Unit = "month"
		}
		if !validCycle(p.Unit, p.Step) {
			return errors.New("invalid plan cycle")
		}
	}
	if p.Bytes < 0 || p.Bytes > maxBytes || (p.Kind == "nodes") != (p.Bytes == 0) {
		return errors.New("main and data products need positive bytes, node bundles cannot grow the pool")
	}
	if (p.Kind == "data") != (len(p.Lines) == 0) || len(p.Lines) > 500 || p.Kind == "data" && p.Speed != 0 {
		return errors.New("main and node products need 1–500 lines, data products cannot set lines or speed")
	}
	seen := make(map[int]bool)
	for _, r := range p.Lines {
		if r.InboundID <= 0 || seen[r.InboundID] {
			return fmt.Errorf("invalid or duplicate inbound %d", r.InboundID)
		}
		seen[r.InboundID] = true
		if r.Speed < 0 || r.Speed > 1000000 || r.Ratio < 0 || r.Ratio > 100000 || r.Limit < 0 || r.Limit > maxBytes {
			return fmt.Errorf("invalid rate or quota on inbound %d", r.InboundID)
		}
		switch r.Mode {
		case "pool":
			if r.Limit != 0 {
				return fmt.Errorf("pool line %d cannot have a cap", r.InboundID)
			}
		case "capped", "independent":
			if r.Limit == 0 || r.Mode == "independent" && r.Ratio != 0 {
				return fmt.Errorf("invalid cap or multiplier on line %d", r.InboundID)
			}
		default:
			return fmt.Errorf("unknown quota mode %q", r.Mode)
		}
	}
	return nil
}

func (s PlanState) boundary(n int) (int64, error) {
	loc, err := time.LoadLocation(s.Zone)
	if err != nil {
		return 0, fmt.Errorf("load billing zone: %w", err)
	}
	start, err := time.ParseInLocation(time.DateOnly, s.Anchor, loc)
	if err != nil {
		return 0, fmt.Errorf("parse plan start: %w", err)
	}
	count := n * s.Step
	switch s.Unit {
	case "day":
		start = start.AddDate(0, 0, count)
	case "week":
		start = start.AddDate(0, 0, count*7)
	case "month":
		last := time.Date(start.Year(), start.Month()+time.Month(count)+1, 0, 0, 0, 0, 0, loc)
		start = last.AddDate(0, 0, min(0, start.Day()-last.Day()))
	}
	if start.Year() > 9999 {
		return 0, errors.New("plan date exceeds year 9999")
	}
	return start.UnixMilli(), nil
}

func (s *PlanState) Refresh(now int64) (changed bool) {
	p := &s.Current
	for i := range p.Lines {
		l := &p.Lines[i]
		reason := ""
		switch {
		case now < p.Start:
			reason = "scheduled"
		case now >= p.End:
			reason = "expired"
		case l.Rule.Limit > 0 && l.Used >= l.Rule.Limit:
			reason = "cap"
		case l.Rule.Mode != "independent" && p.Used >= p.Total:
			reason = "pool"
		}
		changed = changed || reason != l.Blocked
		l.Blocked = reason
	}
	return
}

func (s *PlanState) Advance(now int64) []PlanPeriod {
	var closed []PlanPeriod
	for now >= s.Current.End && len(s.Future) > 0 {
		closed = append(closed, s.Current)
		s.Current, s.Future = s.Future[0], s.Future[1:]
		s.Version++
	}
	return closed
}

func (s *PlanState) Charge(inbound int, raw int64) bool {
	if raw <= 0 {
		return false
	}
	p := &s.Current
	for i := range p.Lines {
		l := &p.Lines[i]
		if l.Rule.InboundID != inbound {
			continue
		}
		l.Used += raw
		if l.Rule.Mode != "independent" {
			fraction := raw%1000*l.Rule.Ratio + l.Remainder
			debit := raw/1000*l.Rule.Ratio + fraction/1000
			l.Remainder = fraction % 1000
			l.Charged += debit
			p.Used += debit
		}
		return true
	}
	return false
}

func (p *PlanPeriod) add(item PlanItem, inbounds map[int]PlanInbound, replace bool) error {
	product := item.Product
	if item.Quantity < 1 || item.Quantity > 100 || item.Quantity > 1 && product.Kind != "data" || item.Price < 0 || item.Price > maxPrice || product.Bytes*int64(item.Quantity) > maxBytes-p.Total {
		return errors.New("invalid order quantity, amount or resulting pool size")
	}
	p.Total += product.Bytes * int64(item.Quantity)
	p.Cost += item.Price * int64(item.Quantity)
	p.Items = append(p.Items, item)
	for _, rule := range product.Lines {
		ib, ok := inbounds[rule.InboundID]
		if !ok || ib.Unavailable != "" {
			return fmt.Errorf("inbound %d unavailable: %s", rule.InboundID, ib.Unavailable)
		}
		if rule.Mode != "independent" && rule.Ratio == 0 {
			if ib.Ratio <= 0 || ib.Ratio > 100000 {
				return fmt.Errorf("inbound %d needs an explicit positive multiplier", ib.ID)
			}
			rule.Ratio = ib.Ratio
		}
		source := "line"
		if rule.Speed == 0 {
			rule.Speed, source = product.Speed, product.Kind
		}
		if rule.Speed == 0 && len(p.Items) > 0 {
			rule.Speed, source = p.Items[0].Product.Speed, "main"
		}
		if rule.Speed == 0 {
			rule.Speed, source = ib.Speed, "inbound"
		}
		line := PlanLine{Rule: rule, Name: ib.Name, Source: product.Name, SpeedSource: source}
		i := slices.IndexFunc(p.Lines, func(l PlanLine) bool { return l.Rule.InboundID == ib.ID })
		if i < 0 {
			p.Lines = append(p.Lines, line)
			continue
		}
		old := p.Lines[i]
		if !replace {
			return fmt.Errorf("inbound %d already included by %s", ib.ID, old.Source)
		}
		if old.Rule.Mode != rule.Mode {
			return fmt.Errorf("cannot switch quota mode on inbound %d within this cycle", ib.ID)
		}
		line.Used, line.Charged, line.Remainder = old.Used, old.Charged, old.Remainder
		p.Lines[i] = line
	}
	return nil
}
