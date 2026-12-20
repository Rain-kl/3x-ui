package controller

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficplan"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

func registerTrafficPlans(g *gin.RouterGroup) {
	svc := service.TrafficPlanService{}
	g.GET("/plans", func(c *gin.Context) {
		out, err := svc.Catalog()
		jsonObj(c, out, err)
	})
	g.GET("/plans/account", func(c *gin.Context) {
		out, err := svc.Account(c.Query("email"))
		normalizeAccount(&out)
		jsonObj(c, out, err)
	})
	g.POST("/plans/save", func(c *gin.Context) {
		var product trafficplan.PlanProduct
		if err := c.ShouldBindJSON(&product); err != nil {
			jsonObj(c, nil, err)
			return
		}
		out, err := svc.Save(product)
		jsonObj(c, out, err)
	})
	order := func(commit bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			var change trafficplan.PlanChange
			if err := c.ShouldBindJSON(&change); err != nil {
				jsonObj(c, nil, err)
				return
			}
			user := session.GetLoginUser(c)
			if user == nil {
				jsonObj(c, nil, errors.New("plan order requires administrator identity"))
				return
			}
			out, err := svc.Checkout(change, user.Username, commit)
			normalizeAccount(&out)
			if commit && err == nil {
				notifyClientsChanged()
			}
			jsonObj(c, out, err)
		}
	}
	g.POST("/plans/preview", order(false))
	g.POST("/plans/commit", order(true))
}

func normalizeAccount(a *trafficplan.PlanAccount) {
	if a.Pending == nil {
		a.Pending = []int{}
	}
	if a.Removed == nil {
		a.Removed = []int{}
	}
	if a.History == nil {
		a.History = []trafficplan.PlanReceipt{}
	}
	if a.Quote.Items == nil {
		a.Quote.Items = []trafficplan.PlanItem{}
	}
	if a.State.Future == nil {
		a.State.Future = []trafficplan.PlanPeriod{}
	}
	if a.State.Current.Items == nil {
		a.State.Current.Items = []trafficplan.PlanItem{}
	}
	if a.State.Current.Lines == nil {
		a.State.Current.Lines = []trafficplan.PlanLine{}
	}
}
