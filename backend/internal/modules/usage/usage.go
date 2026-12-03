// Package usage serves the usage summary (01 §4.15). Reads come from usage_events; the
// usage_daily rollup and replica routing arrive with the reporting backlog item.
package usage

import (
	"time"

	"github.com/gin-gonic/gin"

	"tthoron/backend/internal/modules/credit"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/platform/db"
	"tthoron/backend/internal/platform/httpx"
)

type Service struct{ db *db.DB }

func New(d *db.DB) *Service { return &Service{db: d} }

type Row struct {
	Key       string `json:"key"`
	Requests  int    `json:"requests"`
	InTokens  int64  `json:"in_tokens"`
	OutTokens int64  `json:"out_tokens"`
	CreditsMC int64  `json:"credits_mc"`
}

func (s *Service) Register(authed *gin.RouterGroup) {
	authed.GET("/usage/summary", httpx.Handle(func(c *gin.Context) (any, error) {
		days := map[string]int{"7d": 7, "30d": 30, "90d": 90}[c.DefaultQuery("range", "7d")]
		if days == 0 {
			return nil, apperr.New(apperr.Validation, "range must be 7d, 30d or 90d")
		}
		key := map[string]string{
			"day":   "to_char(occurred_at AT TIME ZONE 'Asia/Dhaka', 'YYYY-MM-DD')",
			"model": "model_id",
			"mode":  "mode",
		}[c.DefaultQuery("group_by", "day")]
		if key == "" {
			return nil, apperr.New(apperr.Validation, "group_by must be day, model or mode")
		}
		now := time.Now().In(credit.Dhaka)
		from := time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, credit.Dhaka)
		var rows []Row
		err := s.db.Conn(c.Request.Context()).Raw(`SELECT `+key+` AS key, count(*) AS requests, SUM(in_tokens) AS in_tokens,
			SUM(out_tokens) AS out_tokens, SUM(credits_mc) AS credits_mc
			FROM app.usage_events WHERE user_id = ? AND occurred_at >= ? GROUP BY 1 ORDER BY 1`, httpx.P(c).UserID, from).Scan(&rows).Error
		var total Row
		for _, r := range rows {
			total.Requests += r.Requests
			total.InTokens += r.InTokens
			total.OutTokens += r.OutTokens
			total.CreditsMC += r.CreditsMC
		}
		if rows == nil {
			rows = []Row{}
		}
		return gin.H{"items": rows, "total": total}, err
	}))
}
