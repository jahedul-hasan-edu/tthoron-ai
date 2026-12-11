package user

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/pkg/ids"
	"tthoron/backend/internal/platform/httpx"
)

// Device registration for push notifications. The apps call PUT /v1/devices after sign-in and
// whenever the push token changes; the call is idempotent per (platform, device_id).
type Device struct {
	ID        uuid.UUID `json:"id"`
	Platform  string    `json:"platform"`
	DeviceID  string    `json:"device_id"`
	IsActive  bool      `json:"is_active"`
	Primary   bool      `json:"primary"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type registerReq struct {
	Platform string `json:"platform"`  // android | ios
	DeviceID string `json:"device_id"` // Android ID / iOS identifierForVendor
	Token    string `json:"token"`     // FCM / APNs token; may be empty until the user allows notifications
}

func (r *registerReq) normalize() error {
	r.Platform = strings.ToLower(strings.TrimSpace(r.Platform))
	r.DeviceID = strings.TrimSpace(r.DeviceID)
	r.Token = strings.TrimSpace(r.Token)
	if r.Platform != "android" && r.Platform != "ios" {
		return apperr.New(apperr.Validation, "platform must be android or ios")
	}
	if r.DeviceID == "" || len(r.DeviceID) > 200 {
		return apperr.New(apperr.Validation, "device_id is required (at most 200 characters)")
	}
	if len(r.Token) > 4096 {
		return apperr.New(apperr.Validation, "token is too long")
	}
	return nil
}

func (s *Service) registerDevices(authed *gin.RouterGroup) {
	// Register or refresh this device. It becomes active and the user's primary device, and the
	// same push token is removed from any other device (a token belongs to one install).
	authed.PUT("/devices", httpx.Handle(func(c *gin.Context) (Device, error) {
		var req registerReq
		if !httpx.Bind(c, &req) {
			return Device{}, httpx.ErrHandled
		}
		if err := req.normalize(); err != nil {
			return Device{}, err
		}
		p := httpx.P(c)
		var ip *string
		if v := c.ClientIP(); net.ParseIP(v) != nil {
			ip = &v
		}
		ctx := c.Request.Context()
		var d Device
		err := s.db.WithTx(ctx, func(ctx context.Context) error {
			conn := s.db.Conn(ctx)
			if err := conn.Raw(`INSERT INTO app.devices (id, user_id, token, platform, device_id, is_active, user_ip)
				VALUES (?, ?, ?, ?, ?, true, CAST(? AS inet))
				ON CONFLICT (user_id, platform, device_id) DO UPDATE SET
					token = EXCLUDED.token, is_active = true, user_ip = EXCLUDED.user_ip, updated_at = now()
				RETURNING id, platform, device_id, is_active, created_at, updated_at`,
				ids.New(), p.UserID, req.Token, req.Platform, req.DeviceID, ip).Scan(&d).Error; err != nil {
				return err
			}
			if req.Token != "" {
				if err := conn.Exec(`UPDATE app.devices SET token = '', updated_at = now() WHERE token = ? AND id <> ?`, req.Token, d.ID).Error; err != nil {
					return err
				}
			}
			d.Primary = true
			return conn.Exec(`UPDATE app.users SET device_id = ?, updated_at = now() WHERE id = ?`, d.ID, p.UserID).Error
		})
		return d, err
	}))

	// List the signed-in user's devices.
	authed.GET("/devices", httpx.Handle(func(c *gin.Context) (gin.H, error) {
		p := httpx.P(c)
		items := []Device{}
		err := s.db.Conn(c.Request.Context()).Raw(`SELECT d.id, d.platform, d.device_id, d.is_active, (u.device_id = d.id) AS "primary", d.created_at, d.updated_at
			FROM app.devices d JOIN app.users u ON u.id = d.user_id WHERE d.user_id = ? ORDER BY d.updated_at DESC`, p.UserID).Scan(&items).Error
		return gin.H{"items": items}, err
	}))

	// Stop notifications to one of the user's devices (call on sign-out). The push token is
	// removed; the next PUT /devices turns it back on.
	authed.DELETE("/devices/:id", httpx.Handle(func(c *gin.Context) (gin.H, error) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return nil, apperr.New(apperr.NotFound, "not found")
		}
		p := httpx.P(c)
		ctx := c.Request.Context()
		err = s.db.WithTx(ctx, func(ctx context.Context) error {
			conn := s.db.Conn(ctx)
			res := conn.Exec(`UPDATE app.devices SET is_active = false, token = '', updated_at = now() WHERE id = ? AND user_id = ?`, id, p.UserID)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return apperr.New(apperr.NotFound, "not found")
			}
			// Same rule as the admin console: the primary moves to the newest active device, if any.
			return conn.Exec(`UPDATE app.users SET device_id = (
					SELECT id FROM app.devices WHERE user_id = ? AND is_active ORDER BY updated_at DESC LIMIT 1), updated_at = now()
				WHERE id = ? AND device_id = ?`, p.UserID, p.UserID, id).Error
		})
		return gin.H{"ok": err == nil}, err
	}))
}
