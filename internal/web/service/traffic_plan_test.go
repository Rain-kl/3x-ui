package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	plan "github.com/mhsanaei/3x-ui/v3/internal/trafficplan"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestTrafficPlanCheckoutAndIsolation(t *testing.T) {
	db := initTrafficTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must((&SettingService{}).setString("xrayTemplateConfig", "{}"))
	useTestRuntimeManager(t).SetLocalRuntimeOverride(&fakeNodeRuntime{})
	svc := TrafficPlanService{version: "26.11.9-feat.6"}
	for i, tag := range []string{"jp", "hk", "us"} {
		ib := model.Inbound{UserId: 1, Port: 44001 + i, Tag: tag, Protocol: model.VLESS, Enable: true, TrafficRatio: 3, Settings: `{"clients":[]}`, StreamSettings: "{}", Sniffing: "{}"}
		must(db.Create(&ib).Error)
	}
	for _, email := range []string{"alice", "bob"} {
		must(db.Create(&model.ClientRecord{Email: email, Enable: true, TotalGB: 1, SubID: "sub" + email}).Error)
	}
	var inbounds []model.Inbound
	must(db.Order("id").Find(&inbounds).Error)
	main, err := svc.Save(plan.PlanProduct{Name: "base", Kind: "main", Price: 3000, Bytes: 200, Speed: 100, Lines: []plan.PlanRule{{InboundID: inbounds[0].Id, Mode: "pool", Ratio: 1000}}})
	must(err)
	pack, err := svc.Save(plan.PlanProduct{Name: "extra", Kind: "nodes", Price: 1500, Speed: 50, Lines: []plan.PlanRule{{InboundID: inbounds[1].Id, Mode: "capped", Limit: 30, Ratio: 1000, Speed: 30}, {InboundID: inbounds[2].Id, Mode: "independent", Limit: 50}}})
	must(err)
	data, err := svc.Save(plan.PlanProduct{Name: "data", Kind: "data", Price: 1000, Bytes: 100})
	must(err)
	open := plan.PlanChange{Action: "open", Email: "alice", ProductID: main.ID, ProductVersion: 1, RequestID: "open"}
	preview, err := svc.Checkout(open, "admin", false)
	must(err)
	if preview.State.Current.Total != 200 || readClientRecord(t, db, "alice").TotalGB != 1 {
		t.Fatal("preview mutated original quota or wrong preview")
	}
	_, err = svc.Checkout(open, "admin", true)
	must(err)
	open.Email, open.RequestID = "bob", "open-b"
	_, err = svc.Checkout(open, "admin", true)
	must(err)
	pack.Lines[0].Ratio = 2000
	extra := plan.PlanChange{Action: "add", Email: "alice", ProductID: pack.ID, ProductVersion: 1, Version: 1, RequestID: "nodes", Lines: pack.Lines}
	_, err = svc.Checkout(extra, "admin", true)
	must(err)
	traffic := func(tag string, n int64) {
		t.Helper()
		restart, disabled, err := (&InboundService{}).AddTraffic(nil, []*xray.ClientTraffic{{Email: "alice", InboundTag: tag, Down: n}})
		must(err)
		if restart || disabled {
			t.Fatalf("shared runtime restart=%t or global disable=%t", restart, disabled)
		}
	}
	traffic("hk", 30)
	traffic("us", 5)
	traffic("jp", 140)
	a, err := svc.Account("alice")
	must(err)
	p := a.State.Current
	if p.Used != 200 || p.Lines[0].Blocked != "pool" || p.Lines[1].Blocked != "cap" || p.Lines[2].Blocked != "" || p.Lines[2].Used != 5 {
		t.Fatalf("meter after depletion: %+v", p)
	}
	for tag, want := range map[string]int{"jp": 1, "hk": 0, "us": 1} {
		entries, _ := emittedClients(t, tag)
		if len(entries.([]any)) != want {
			t.Fatalf("depleted config %s: %v", tag, entries)
		}
	}
	for _, enabled := range []bool{false, true} {
		result, _, err := (&ClientService{}).BulkSetEnable(&InboundService{}, []string{"alice"}, enabled)
		must(err)
		if result.Changed != 1 {
			t.Fatalf("manual switch %+v", result)
		}
	}
	if entries, _ := emittedClients(t, "hk"); len(entries.([]any)) != 0 {
		t.Fatal("manual switch reopened depleted line")
	}
	price := int64(800)
	add := plan.PlanChange{Action: "add", Email: "alice", ProductID: data.ID, ProductVersion: 1, Version: 2, Price: &price, RequestID: "data"}
	_, err = svc.Checkout(add, "admin", true)
	must(err)
	_, err = svc.Checkout(add, "admin", true)
	must(err)
	a, err = svc.Account("alice")
	must(err)
	p = a.State.Current
	if p.Used != 200 || p.Total != 300 || p.Cost != 5300 || p.Lines[0].Blocked != "" || p.Lines[1].Blocked != "cap" || len(a.History) != 3 || p.Lines[2].Rule.Speed != 50 {
		t.Fatalf("incorrect expansion: %+v", a)
	}
	b, err := svc.Account("bob")
	must(err)
	if b.State.Current.Used != 0 || b.State.Current.Total != 200 || b.State.Current.Lines[0].Rule.Speed != 100 {
		t.Fatalf("other customer affected: %+v", b)
	}
	a, err = svc.Checkout(plan.PlanChange{Action: "renew", Email: "alice", Version: 3, RequestID: "renew"}, "admin", true)
	must(err)
	if a.State.Current.Used != 200 || a.Quote.Amount != 4500 || a.Quote.Start != p.End || a.State.Future[0].Total != 200 {
		t.Fatalf("early renewal: %+v", a)
	}
	must(syncDuePlans(db, newTrafficMutationBatch(), p.End))
	a, err = svc.Account("alice")
	must(err)
	if a.State.Current.Start != p.End || a.State.Current.Used != 0 || a.State.Current.Lines[1].Used != 0 {
		t.Fatalf("rollover: %+v", a.State)
	}
}

func TestTrafficPlanRemoteReplay(t *testing.T) {
	db := initTrafficTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	nodeID, _ := setupNodeRuntime(t)
	must(db.Model(&model.Node{}).Where("id = ?", nodeID).Update("xray_version", "26.11.9-feat.6").Error)
	const email = "remote-plan"
	createNodeInboundWithClient(t, db, nodeID, "remote-plan-in", 45799, email)
	var ib model.Inbound
	must(db.Where("tag = ?", "remote-plan-in").First(&ib).Error)
	svc := TrafficPlanService{}
	main, err := svc.Save(plan.PlanProduct{Name: "remote", Kind: "main", Bytes: 1000, Lines: []plan.PlanRule{{InboundID: ib.Id, Mode: "pool", Ratio: 1500}}})
	must(err)
	_, err = svc.Checkout(plan.PlanChange{Action: "open", Email: email, ProductID: main.ID, ProductVersion: 1, RequestID: "remote-open"}, "admin", true)
	must(err)
	must(db.First(&ib, ib.Id).Error)
	for _, up := range []int64{0, 100, 100, 110} {
		snap := &runtime.TrafficSnapshot{Inbounds: []*model.Inbound{{Id: 47, Tag: ib.Tag, Enable: true, Settings: ib.Settings, ClientStats: []xray.ClientTraffic{{InboundId: 47, Email: email, Up: up, Enable: true}}}}}
		_, err := (&InboundService{}).setRemoteTrafficLocked(nodeID, snap, false, false)
		must(err)
	}
	a, err := svc.Account(email)
	must(err)
	if a.State.Current.Used != 165 || a.State.Current.Lines[0].Used != 110 {
		t.Fatalf("remote replay: %+v", a.State.Current)
	}
}
