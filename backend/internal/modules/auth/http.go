package auth

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"tthoron/backend/internal/platform/httpx"
)

func (s *Service) Register(pub, authed *gin.RouterGroup) {
	pub.POST("/auth/otp/send", func(c *gin.Context) {
		var req SendReq
		if !httpx.Bind(c, &req) {
			return
		}
		resp, err := s.SendOTP(c.Request.Context(), c.ClientIP(), req)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusAccepted, resp)
	})
	pub.GET("/auth/otp/channels", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"channels": s.EnabledChannels()})
	})
	pub.POST("/auth/otp/verify", httpx.Handle(func(c *gin.Context) (Tokens, error) {
		var req VerifyReq
		if !httpx.Bind(c, &req) {
			return Tokens{}, httpx.ErrHandled
		}
		return s.VerifyOTP(c.Request.Context(), c.ClientIP(), c.Request.UserAgent(), req)
	}))
	pub.POST("/auth/refresh", httpx.Handle(func(c *gin.Context) (Tokens, error) {
		var req struct {
			RefreshToken string `json:"refresh_token"`
		}
		if !httpx.Bind(c, &req) {
			return Tokens{}, httpx.ErrHandled
		}
		return s.Refresh(c.Request.Context(), c.ClientIP(), c.Request.UserAgent(), req.RefreshToken)
	}))
	authed.POST("/auth/logout", func(c *gin.Context) {
		if err := s.Logout(c.Request.Context(), httpx.P(c)); err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}
