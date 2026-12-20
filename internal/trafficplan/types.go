// Package trafficplan owns the billing calendar and the per-membership ledger.
package trafficplan

type PlanRule struct {
	InboundID int    `json:"inboundId" example:"1"`
	Mode      string `json:"mode" example:"pool"`
	Limit     int64  `json:"limit" example:"0"`
	Ratio     int64  `json:"ratio" example:"1000"`
	Speed     int    `json:"speed" example:"30"`
}

type PlanProduct struct {
	ID      int        `json:"id" example:"1"`
	Version int        `json:"version" example:"1"`
	Kind    string     `json:"kind" example:"main"`
	Name    string     `json:"name" example:"Standard"`
	Price   int64      `json:"price" example:"3000"`
	Bytes   int64      `json:"bytes" example:"214748364800"`
	Speed   int        `json:"speed" example:"100"`
	Unit    string     `json:"unit" example:"month"`
	Step    int        `json:"step" example:"1"`
	Lines   []PlanRule `json:"lines"`
	Stopped bool       `json:"stopped"`
}

type PlanLine struct {
	Rule        PlanRule `json:"rule"`
	Name        string   `json:"name"`
	Source      string   `json:"source"`
	SpeedSource string   `json:"speedSource"`
	Used        int64    `json:"used"`
	Charged     int64    `json:"charged"`
	Remainder   int64    `json:"remainder"`
	Blocked     string   `json:"blocked"`
}

type PlanItem struct {
	Product  PlanProduct `json:"product"`
	Price    int64       `json:"price"`
	Quantity int         `json:"quantity"`
}

type PlanPeriod struct {
	Start int64      `json:"start"`
	End   int64      `json:"end"`
	Total int64      `json:"total"`
	Used  int64      `json:"used"`
	Cost  int64      `json:"cost"`
	Lines []PlanLine `json:"lines"`
	Items []PlanItem `json:"items"`
}

type PlanState struct {
	Version int          `json:"version"`
	Anchor  string       `json:"anchor"`
	Zone    string       `json:"zone"`
	Step    int          `json:"step"`
	Unit    string       `json:"unit"`
	Paid    int          `json:"paid"`
	Until   int64        `json:"until"`
	Current PlanPeriod   `json:"current"`
	Future  []PlanPeriod `json:"future"`
}

type PlanChange struct {
	Email          string     `json:"email" example:"alice"`
	Version        int        `json:"version"`
	Action         string     `json:"action" example:"open"`
	ProductID      int        `json:"productId" example:"1"`
	ProductVersion int        `json:"productVersion" example:"1"`
	Price          *int64     `json:"price,omitempty"`
	Quantity       int        `json:"quantity" example:"1"`
	Speed          *int       `json:"speed,omitempty"`
	Lines          []PlanRule `json:"lines,omitempty"`
	Start          string     `json:"start,omitempty" example:"2027-01-01"`
	Step           int        `json:"step,omitempty"`
	Unit           string     `json:"unit,omitempty"`
	Replace        bool       `json:"replace,omitempty"`
	Remove         []int      `json:"remove,omitempty"`
	Skip           []int      `json:"skip,omitempty"`
	RequestID      string     `json:"requestId" example:"invoice-20270101-01"`
}

type PlanInbound struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Speed       int    `json:"speed"`
	Ratio       int64  `json:"ratio"`
	Unavailable string `json:"unavailable"`
}

type PlanCatalog struct {
	Today    string        `json:"today"`
	Products []PlanProduct `json:"products"`
	Inbounds []PlanInbound `json:"inbounds"`
}

type PlanReceipt struct {
	RequestID string     `json:"requestId"`
	Action    string     `json:"action"`
	Actor     string     `json:"actor"`
	Created   int64      `json:"created"`
	Amount    int64      `json:"amount"`
	Start     int64      `json:"start"`
	End       int64      `json:"end"`
	Items     []PlanItem `json:"items"`
}

type PlanAccount struct {
	Email   string        `json:"email"`
	Enabled bool          `json:"enabled"`
	State   PlanState     `json:"state"`
	Removed []int         `json:"removed"`
	Pending []int         `json:"pending"`
	History []PlanReceipt `json:"history"`
	Quote   PlanReceipt   `json:"quote"`
}
