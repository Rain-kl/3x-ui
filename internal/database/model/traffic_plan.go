package model

import "github.com/mhsanaei/3x-ui/v3/internal/trafficplan"

type TrafficProduct struct {
	ID      int `gorm:"primaryKey"`
	Version int
	Product trafficplan.PlanProduct `gorm:"serializer:json;type:text"`
}

type ClientPlan struct {
	ProductID int    `gorm:"index"`
	Status    string `gorm:"index"`
	PaidUntil int64
	PoolTotal int64
	PoolUsed  int64
	ClientID  int                   `gorm:"primaryKey;autoIncrement:false"`
	NextAt    int64                 `gorm:"index"`
	Dirty     bool                  `gorm:"index"`
	State     trafficplan.PlanState `gorm:"serializer:json;type:text"`
}

type PlanOrder struct {
	ID        int                     `gorm:"primaryKey"`
	ClientID  int                     `gorm:"index"`
	RequestID string                  `gorm:"uniqueIndex;size:128"`
	Request   string                  `gorm:"type:text"`
	Receipt   trafficplan.PlanReceipt `gorm:"serializer:json;type:text"`
}

type ClosedPlanPeriod struct {
	ID       int                    `gorm:"primaryKey"`
	ClientID int                    `gorm:"index"`
	Period   trafficplan.PlanPeriod `gorm:"serializer:json;type:text"`
}
