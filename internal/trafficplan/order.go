package trafficplan

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

func orderItem(c PlanChange, product PlanProduct) (PlanItem, error) {
	if product.Stopped || product.ID != c.ProductID || product.Version != c.ProductVersion {
		return PlanItem{}, errors.New("product changed or stopped, refresh the catalog")
	}
	if c.Speed != nil {
		product.Speed = *c.Speed
	}
	if len(c.Lines) > 0 {
		allowed := map[int]bool{}
		for _, r := range product.Lines {
			allowed[r.InboundID] = true
		}
		if len(c.Lines) != len(allowed) {
			return PlanItem{}, errors.New("order must contain all product lines")
		}
		for _, r := range c.Lines {
			if !allowed[r.InboundID] {
				return PlanItem{}, fmt.Errorf("inbound %d does not belong to the product", r.InboundID)
			}
		}
		product.Lines = c.Lines
	}
	if err := product.Validate(); err != nil {
		return PlanItem{}, err
	}
	item := PlanItem{Product: product, Price: product.Price, Quantity: c.Quantity}
	if c.Price != nil {
		item.Price = *c.Price
	}
	if c.Quantity == 0 {
		item.Quantity = 1
	}
	return item, nil
}

func (s *PlanState) newPeriod() (PlanPeriod, error) {
	start, err := s.boundary(s.Paid)
	if err != nil {
		return PlanPeriod{}, err
	}
	end, err := s.boundary(s.Paid + 1)
	if err != nil {
		return PlanPeriod{}, err
	}
	s.Paid++
	s.Until = end
	return PlanPeriod{Start: start, End: end}, nil
}

func (s *PlanState) renew(c PlanChange, now time.Time, inbounds map[int]PlanInbound) (PlanPeriod, error) {
	if s.Version == 0 {
		return PlanPeriod{}, errors.New("open a main plan before renewal")
	}
	last := s.Current
	if len(s.Future) > 0 {
		last = s.Future[len(s.Future)-1]
	}
	if now.UnixMilli() >= s.Until {
		loc, err := time.LoadLocation(s.Zone)
		if err != nil {
			return PlanPeriod{}, fmt.Errorf("load renewal timezone: %w", err)
		}
		s.Anchor, s.Paid = now.In(loc).Format(time.DateOnly), 0
	}
	p, err := s.newPeriod()
	if err != nil {
		return p, err
	}
	for i, item := range last.Items {
		if item.Product.Kind == "data" || i > 0 && slices.Contains(c.Skip, i) {
			continue
		}
		if err := p.add(item, inbounds, true); err != nil {
			return p, err
		}
	}
	if p.Start <= now.UnixMilli() {
		s.Current = p
	} else {
		s.Future = append(s.Future, p)
	}
	return p, nil
}

// Change runs on a transaction-local copy. Only a successful checkout persists the result.
func (s *PlanState) Change(c PlanChange, product PlanProduct, inbounds map[int]PlanInbound, now time.Time) (PlanReceipt, error) {
	q := PlanReceipt{Action: c.Action, RequestID: c.RequestID, Created: now.UnixMilli()}
	if c.Version != s.Version {
		return q, errors.New("plan version changed, refresh before ordering")
	}
	switch c.Action {
	case "renew":
		p, err := s.renew(c, now, inbounds)
		if err != nil {
			return q, err
		}
		q.Start, q.End, q.Items, q.Amount = p.Start, p.End, p.Items, p.Cost
	case "open", "add":
		item, err := orderItem(c, product)
		if err != nil {
			return q, err
		}
		if c.Action == "open" {
			if s.Version != 0 || product.Kind != "main" {
				return q, errors.New("opening requires one main product and an unassigned client")
			}
			s.Anchor, s.Zone = c.Start, now.Location().String()
			if s.Anchor == "" {
				s.Anchor = now.Format(time.DateOnly)
			}
			s.Step, s.Unit = product.Step, product.Unit
			if c.Step != 0 {
				s.Step = c.Step
			}
			if c.Unit != "" {
				s.Unit = c.Unit
			}
			if !validCycle(s.Unit, s.Step) {
				return q, errors.New("invalid billing cycle")
			}
			s.Current, err = s.newPeriod()
			if err != nil {
				return q, err
			}
			if s.Until <= now.UnixMilli() {
				return q, errors.New("first period already expired")
			}
		} else if s.Version == 0 || now.UnixMilli() >= s.Current.End || product.Kind == "main" {
			return q, errors.New("add-ons need an unexpired main plan")
		}
		if err := s.Current.add(item, inbounds, c.Replace); err != nil {
			return q, err
		}
		q.Start, q.End, q.Items, q.Amount = s.Current.Start, s.Current.End, []PlanItem{item}, item.Price*int64(item.Quantity)
	default:
		return q, fmt.Errorf("unknown plan action %q", c.Action)
	}
	s.Version++
	s.Refresh(now.UnixMilli())
	return q, nil
}
