package trafficplan

import (
	"testing"
	"time"
)

func TestPrepaidCalendarAndLateRenewal(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	p := PlanProduct{ID: 1, Version: 1, Kind: "main", Name: "test", Bytes: 50, Price: 100, Unit: "month", Step: 1, Lines: []PlanRule{{Mode: "pool", InboundID: 1, Ratio: 500}}}
	ib := map[int]PlanInbound{1: {ID: 1}}
	for _, y := range []int{2027, 2028} {
		var s PlanState
		start := at(y, 1, 31)
		if _, err := s.Change(PlanChange{Action: "open", ProductID: 1, ProductVersion: 1, Start: start.Format(time.DateOnly)}, p, ib, at(y, 1, 1)); err != nil {
			t.Fatal(err)
		}
		if s.Current.End != at(y, 3, 0).UnixMilli() || s.Current.Lines[0].Blocked != "scheduled" {
			t.Fatalf("scheduled period %+v", s.Current)
		}
		s.Refresh(start.UnixMilli())
		s.Charge(1, 1)
		s.Charge(1, 1)
		renew := func(now time.Time) PlanReceipt {
			t.Helper()
			q, err := s.Change(PlanChange{Action: "renew", Version: s.Version}, PlanProduct{}, ib, now)
			if err != nil {
				t.Fatal(err)
			}
			return q
		}
		early := renew(start)
		if early.End != at(y, 3, 31).UnixMilli() || s.Current.Used != 1 || s.Current.Lines[0].Blocked != "" {
			t.Fatalf("month anchor or fractional debit lost: %+v", s)
		}
		if closed := s.Advance(at(y, 3, 31).UnixMilli()); len(closed) != 1 || s.Current.Used != 0 {
			t.Fatalf("rollover: %+v", s)
		}
		late := renew(at(y, 4, 10))
		if late.Start != at(y, 4, 10).UnixMilli() || late.End != at(y, 5, 10).UnixMilli() {
			t.Fatalf("charged gap: %+v", late)
		}
	}
}
