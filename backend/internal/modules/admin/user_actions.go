package admin

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tthoron/backend/internal/modules/auth"
	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/platform/db"
)

// User and device management. Plan and balance are not stored on the user: they come from the
// subscription and the credit wallet, and change through the subscription and credit actions.

// UserWriteP creates or edits a user. Absent fields are left as they are.
type UserWriteP struct {
	UserID   uuid.UUID      `json:"user_id"`
	Name     *string        `json:"name,omitempty"`
	Email    opt[string]    `json:"email,omitzero"` // null or "" clears
	Phone    opt[string]    `json:"phone,omitzero"`
	RiskTier *string        `json:"risk_tier,omitempty"`
	Status   *string        `json:"status,omitempty"`
	DeviceID opt[uuid.UUID] `json:"device_id,omitzero"` // primary device: devices.id, null clears
}

// DeviceP creates or edits a device. DeviceID is the platform's identifier; ID is ours.
type DeviceP struct {
	ID       uuid.UUID   `json:"id"`
	UserID   uuid.UUID   `json:"user_id,omitempty"`
	Token    *string     `json:"token,omitempty"`
	Platform *string     `json:"platform,omitempty"`
	DeviceID *string     `json:"device_id,omitempty"`
	IsActive *bool       `json:"is_active,omitempty"`
	UserIP   opt[string] `json:"user_ip,omitzero"`
	Primary  *bool       `json:"primary,omitempty"`
}

type deviceRow struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	Token     string    `json:"token"`
	Platform  string    `json:"platform"`
	DeviceID  string    `json:"device_id"`
	IsActive  bool      `json:"is_active"`
	UserIP    string    `json:"user_ip"`
	Primary   bool      `json:"primary"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const deviceSelect = `SELECT d.id, d.user_id, d.token, d.platform, d.device_id, d.is_active, COALESCE(host(d.user_ip),'') AS user_ip,
	(u.device_id = d.id) AS "primary", d.created_at, d.updated_at
	FROM app.devices d JOIN app.users u ON u.id = d.user_id`

var editableStatus = map[string]bool{"active": true, "restricted": true, "suspended": true}

func (p *UserWriteP) validate(create bool) error {
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if len(n) > 60 {
			return apperr.New(apperr.Validation, "name must be at most 60 characters")
		}
		p.Name = &n
	}
	norm := func(o *opt[string], channel string) error {
		if !o.Set || o.V == nil {
			return nil
		}
		if strings.TrimSpace(*o.V) == "" {
			o.V = nil
			return nil
		}
		v, err := auth.Normalize(channel, *o.V)
		if err != nil {
			return err
		}
		o.V = &v
		return nil
	}
	if err := norm(&p.Email, "email"); err != nil {
		return err
	}
	if err := norm(&p.Phone, "sms"); err != nil {
		return err
	}
	if p.RiskTier != nil && *p.RiskTier != "trusted" && *p.RiskTier != "standard" && *p.RiskTier != "limited" {
		return apperr.New(apperr.Validation, "risk must be trusted, standard or limited")
	}
	if p.Status != nil && !editableStatus[*p.Status] {
		return apperr.New(apperr.Validation, "status must be active, restricted or suspended (use delete to remove a user)")
	}
	if create {
		if p.Email.V == nil && p.Phone.V == nil {
			return apperr.New(apperr.Validation, "give an email or a phone number (the user signs in with it)")
		}
		if p.DeviceID.Set {
			return apperr.New(apperr.Validation, "add devices after creating the user")
		}
	}
	return nil
}

func (p *DeviceP) validate(create bool) error {
	if p.Platform != nil {
		v := strings.ToLower(strings.TrimSpace(*p.Platform))
		if v != "android" && v != "ios" {
			return apperr.New(apperr.Validation, "platform must be android or ios")
		}
		p.Platform = &v
	}
	if p.DeviceID != nil {
		v := strings.TrimSpace(*p.DeviceID)
		if v == "" || len(v) > 200 {
			return apperr.New(apperr.Validation, "device ID is required (at most 200 characters)")
		}
		p.DeviceID = &v
	}
	if p.Token != nil {
		v := strings.TrimSpace(*p.Token)
		if len(v) > 4096 {
			return apperr.New(apperr.Validation, "push token is too long")
		}
		p.Token = &v
	}
	if p.UserIP.Set && p.UserIP.V != nil {
		v := strings.TrimSpace(*p.UserIP.V)
		if v == "" {
			p.UserIP.V = nil
		} else if net.ParseIP(v) == nil {
			return apperr.New(apperr.Validation, "user IP must be an IPv4 or IPv6 address")
		} else {
			p.UserIP.V = &v
		}
	}
	if create && (p.Platform == nil || p.DeviceID == nil) {
		return apperr.New(apperr.Validation, "platform and device ID are required")
	}
	return nil
}

// contactConflict turns a unique violation on email/phone into a readable error.
func contactConflict(err error) error {
	switch {
	case db.IsUnique(err, "users_email_key"):
		return apperr.New(apperr.Conflict, "Another user already has this email")
	case db.IsUnique(err, "users_phone_e164_key"):
		return apperr.New(apperr.Conflict, "Another user already has this phone number")
	}
	return err
}

func deviceConflict(err error) error {
	if db.IsUnique(err, "") {
		return apperr.New(apperr.Conflict, "This user already has a device with this platform and device ID")
	}
	return err
}

// repairPrimary keeps users.device_id on an active device: when it is empty or points at an
// inactive device, the most recently updated active device (or none) becomes primary.
func (s *Service) repairPrimary(ctx context.Context, userID uuid.UUID) error {
	return s.db.Conn(ctx).Exec(`UPDATE app.users u SET device_id = (
			SELECT id FROM app.devices WHERE user_id = u.id AND is_active ORDER BY updated_at DESC LIMIT 1), updated_at = now()
		WHERE u.id = ? AND (u.device_id IS NULL OR EXISTS (
			SELECT 1 FROM app.devices d WHERE d.id = u.device_id AND NOT d.is_active))`, userID).Error
}

func (s *Service) userActions(m map[string]action) {
	userTarget := target("user", func(p UserWriteP) string { return p.UserID.String() })
	devTarget := target("device", func(p DeviceP) string { return p.ID.String() })

	m["users.create"] = action{Perm: PermUsersWrite, Target: userTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[UserWriteP](raw)
			if err != nil {
				return nil, err
			}
			if err := p.validate(true); err != nil {
				return nil, err
			}
			name := ""
			if p.Name != nil {
				name = *p.Name
			}
			if name == "" {
				if p.Email.V != nil {
					name = strings.SplitN(*p.Email.V, "@", 2)[0]
				} else {
					name = *p.Phone.V
				}
			}
			risk, status := "standard", "active"
			if p.RiskTier != nil {
				risk = *p.RiskTier
			}
			if p.Status != nil {
				status = *p.Status
			}
			if err := s.db.Conn(ctx).Exec(`INSERT INTO app.users (id, display_name, email, phone_e164, risk_tier, status) VALUES (?, ?, ?, ?, ?, ?)`,
				p.UserID, name, p.Email.V, p.Phone.V, risk, status).Error; err != nil {
				return nil, contactConflict(err)
			}
			ws, err := s.auth.Bootstrap(ctx, p.UserID, name)
			if err != nil {
				return nil, err
			}
			return map[string]any{"user_id": p.UserID, "workspace_id": ws}, nil
		}}

	m["users.update"] = action{Perm: PermUsersWrite, Target: userTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[UserWriteP](raw)
			if err != nil {
				return nil, err
			}
			if err := p.validate(false); err != nil {
				return nil, err
			}
			var cur struct {
				Status string
				Email  *string
				Phone  *string
			}
			res := s.db.Conn(ctx).Raw(`SELECT status, email::text AS email, phone_e164 AS phone FROM app.users WHERE id = ? FOR UPDATE`, p.UserID).Scan(&cur)
			if res.Error != nil {
				return nil, res.Error
			}
			if res.RowsAffected == 0 || cur.Status == "deleted" {
				return nil, apperr.New(apperr.NotFound, "not found")
			}
			email, phone := cur.Email, cur.Phone
			if p.Email.Set {
				email = p.Email.V
			}
			if p.Phone.Set {
				phone = p.Phone.V
			}
			if email == nil && phone == nil {
				return nil, apperr.New(apperr.Validation, "a user needs an email or a phone number to sign in")
			}
			if p.DeviceID.V != nil {
				var active bool
				r := s.db.Conn(ctx).Raw(`SELECT is_active FROM app.devices WHERE id = ? AND user_id = ?`, *p.DeviceID.V, p.UserID).Scan(&active)
				if r.Error != nil {
					return nil, r.Error
				}
				if r.RowsAffected == 0 {
					return nil, apperr.New(apperr.Validation, "the primary device must be one of this user's devices")
				}
				if !active {
					return nil, apperr.New(apperr.Validation, "activate the device before making it primary")
				}
			}
			devSet, devVal := p.DeviceID.arg()
			err = s.db.Conn(ctx).Exec(`UPDATE app.users SET
				display_name = COALESCE(?, display_name),
				email = ?, phone_e164 = ?,
				risk_tier = COALESCE(?, risk_tier),
				status = COALESCE(?, status),
				suspended_until = CASE WHEN COALESCE(?, status) = 'suspended' THEN suspended_until ELSE NULL END,
				device_id = CASE WHEN ? THEN CAST(? AS uuid) ELSE device_id END,
				updated_at = now()
				WHERE id = ?`,
				p.Name, email, phone, p.RiskTier, p.Status, p.Status, devSet, devVal, p.UserID).Error
			if err != nil {
				return nil, contactConflict(err)
			}
			out := map[string]any{}
			if p.Status != nil && *p.Status == "suspended" && cur.Status != "suspended" {
				n, err := s.revokeUserSessions(ctx, p.UserID)
				if err != nil {
					return nil, err
				}
				out["sessions_revoked"] = n
			}
			return out, nil
		}}

	// Delete is a soft delete: the user keeps their ID for the ledger and payments history, but
	// contact details are removed (freeing the email/phone), sessions end and devices are deleted.
	m["users.delete"] = action{Perm: PermUsersWrite, Target: userTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[UserWriteP](raw)
			if err != nil {
				return nil, err
			}
			if err := s.exec(ctx, `UPDATE app.users SET status = 'deleted', deleted_at = now(), email = NULL, phone_e164 = NULL,
				device_id = NULL, suspended_until = NULL, updated_at = now() WHERE id = ? AND status <> 'deleted'`, p.UserID); err != nil {
				return nil, err
			}
			res := s.db.Conn(ctx).Exec(`DELETE FROM app.devices WHERE user_id = ?`, p.UserID)
			if res.Error != nil {
				return nil, res.Error
			}
			n, err := s.revokeUserSessions(ctx, p.UserID)
			return map[string]any{"sessions_revoked": n, "devices_deleted": res.RowsAffected}, err
		}}

	m["devices.create"] = action{Perm: PermUsersWrite, Target: devTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[DeviceP](raw)
			if err != nil {
				return nil, err
			}
			if err := p.validate(true); err != nil {
				return nil, err
			}
			var status string
			if r := s.db.Conn(ctx).Raw(`SELECT status FROM app.users WHERE id = ? FOR UPDATE`, p.UserID).Scan(&status); r.Error != nil {
				return nil, r.Error
			} else if r.RowsAffected == 0 || status == "deleted" {
				return nil, apperr.New(apperr.NotFound, "user not found")
			}
			token, active := "", true
			if p.Token != nil {
				token = *p.Token
			}
			if p.IsActive != nil {
				active = *p.IsActive
			}
			if err := s.db.Conn(ctx).Exec(`INSERT INTO app.devices (id, user_id, token, platform, device_id, is_active, user_ip)
				VALUES (?, ?, ?, ?, ?, ?, CAST(? AS inet))`,
				p.ID, p.UserID, token, *p.Platform, *p.DeviceID, active, p.UserIP.V).Error; err != nil {
				return nil, deviceConflict(err)
			}
			if p.Primary != nil && *p.Primary {
				if !active {
					return nil, apperr.New(apperr.Validation, "an inactive device can't be primary")
				}
				if err := s.exec(ctx, `UPDATE app.users SET device_id = ?, updated_at = now() WHERE id = ?`, p.ID, p.UserID); err != nil {
					return nil, err
				}
			}
			return map[string]any{"device_id": p.ID}, s.repairPrimary(ctx, p.UserID)
		}}

	m["devices.update"] = action{Perm: PermUsersWrite, Target: devTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[DeviceP](raw)
			if err != nil {
				return nil, err
			}
			if err := p.validate(false); err != nil {
				return nil, err
			}
			var row struct{ UserID uuid.UUID }
			if r := s.db.Conn(ctx).Raw(`SELECT user_id FROM app.devices WHERE id = ? FOR UPDATE`, p.ID).Scan(&row); r.Error != nil {
				return nil, r.Error
			} else if r.RowsAffected == 0 {
				return nil, apperr.New(apperr.NotFound, "not found")
			}
			owner := row.UserID
			ipSet, ipVal := p.UserIP.arg()
			if err := s.db.Conn(ctx).Exec(`UPDATE app.devices SET
				token = COALESCE(?, token), platform = COALESCE(?, platform), device_id = COALESCE(?, device_id),
				is_active = COALESCE(?, is_active),
				user_ip = CASE WHEN ? THEN CAST(? AS inet) ELSE user_ip END,
				updated_at = now() WHERE id = ?`,
				p.Token, p.Platform, p.DeviceID, p.IsActive, ipSet, ipVal, p.ID).Error; err != nil {
				return nil, deviceConflict(err)
			}
			if p.Primary != nil {
				if *p.Primary {
					if p.IsActive != nil && !*p.IsActive {
						return nil, apperr.New(apperr.Validation, "an inactive device can't be primary")
					}
					var active bool
					if err := s.db.Conn(ctx).Raw(`SELECT is_active FROM app.devices WHERE id = ?`, p.ID).Row().Scan(&active); err != nil {
						return nil, err
					}
					if !active {
						return nil, apperr.New(apperr.Validation, "activate the device before making it primary")
					}
					if err := s.exec(ctx, `UPDATE app.users SET device_id = ?, updated_at = now() WHERE id = ?`, p.ID, owner); err != nil {
						return nil, err
					}
				} else if err := s.db.Conn(ctx).Exec(`UPDATE app.users SET device_id = NULL, updated_at = now() WHERE id = ? AND device_id = ?`, owner, p.ID).Error; err != nil {
					return nil, err
				} else {
					return nil, nil // explicitly no primary: don't pick another one
				}
			}
			return nil, s.repairPrimary(ctx, owner)
		}}

	m["devices.delete"] = action{Perm: PermUsersWrite, Target: devTarget,
		Exec: func(ctx context.Context, _ *Actor, raw json.RawMessage, _ string) (any, error) {
			p, err := dec[DeviceP](raw)
			if err != nil {
				return nil, err
			}
			var row struct{ UserID uuid.UUID }
			if r := s.db.Conn(ctx).Raw(`DELETE FROM app.devices WHERE id = ? RETURNING user_id`, p.ID).Scan(&row); r.Error != nil {
				return nil, r.Error
			} else if r.RowsAffected == 0 {
				return nil, apperr.New(apperr.NotFound, "not found")
			}
			return nil, s.repairPrimary(ctx, row.UserID) // primary was cleared by the foreign key
		}}
}

// userDevices lists a user's devices, primary first.
func (s *Service) userDevices(c *gin.Context, _ *Actor) (any, error) {
	id, err := pathUUID(c, "id")
	if err != nil {
		return nil, err
	}
	return runList[deviceRow](c, s.db, listing{from: deviceSelect + ` WHERE d.user_id = ?`, args: []any{id}, sort: "updated_at", cols: []col{
		txt("platform"), txt("device_id").searchable(), boo("is_active"), boo("primary"), txt("user_ip").searchable(),
		txt("token").searchable().noSort(), tim("created_at"), tim("updated_at"),
	}})
}
