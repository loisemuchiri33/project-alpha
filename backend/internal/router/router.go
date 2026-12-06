package router

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/zeni-lending/backend/internal/auth"
	"github.com/zeni-lending/backend/internal/handlers"
	"github.com/zeni-lending/backend/internal/middleware"
)

type Dependencies struct {
	AuthHandler    *handlers.AuthHandler
	LoanHandler    *handlers.LoanHandler
	PaymentHandler *handlers.PaymentHandler
	KYCHandler     *handlers.KYCHandler
	UserHandler    *handlers.UserHandler
	AdminHandler   *handlers.AdminHandler
	TokenGen       auth.TokenGenerator
	IPBlock        middleware.IPBlockChecker
	ReferralHandler *handlers.ReferralHandler
}

func Setup(mode string, deps *Dependencies) *gin.Engine {
	gin.SetMode(mode)
	r := gin.New()
	r.Use(gin.Recovery())
	if mode != "release" {
		r.Use(gin.Logger())
	}
	r.Use(middleware.SecurityHeaders())
	r.Use(middleware.RequireHTTPS())
	r.Use(middleware.CORS())
	r.Use(middleware.RequestID())
	r.Use(middleware.MaxBodyBytes(64 << 10)) // 64 KiB JSON default
	// Extreme: reject durable-blocked IPs before any handler work
	r.Use(middleware.BlockedIPMiddleware(deps.IPBlock))
	// Global IP ceiling
	r.Use(middleware.RateLimit(90, time.Minute))

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	r.GET("/ready", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})
	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	})
	r.NoMethod(func(c *gin.Context) {
		c.JSON(http.StatusMethodNotAllowed, gin.H{"error": "method not allowed"})
	})

	v1 := r.Group("/api/v1")
	{
		authG := v1.Group("/auth")
		// Credential endpoints: tight IP limits (defence in depth with progressive lockout).
		authG.Use(middleware.RateLimit(5, time.Minute))
		{
			authG.POST("/register", middleware.RateLimit(2, time.Minute), deps.AuthHandler.Register)
			authG.POST("/login", middleware.RateLimit(4, time.Minute), deps.AuthHandler.Login)
			authG.POST("/staff/verify-email-otp", middleware.RateLimit(4, time.Minute), deps.AuthHandler.VerifyStaffEmailOTP)
			authG.POST("/staff/resend-email-otp", middleware.RateLimit(2, time.Minute), deps.AuthHandler.ResendStaffEmailOTP)
			authG.POST("/otp/send", middleware.RateLimit(2, time.Minute), deps.AuthHandler.SendOTP)
			authG.POST("/otp/verify", middleware.RateLimit(4, time.Minute), deps.AuthHandler.VerifyOTP)
			authG.POST("/refresh", middleware.RateLimit(10, time.Minute), deps.AuthHandler.RefreshToken)
		}

		// M-Pesa callback: IP limited; secret checked in handler
		v1.POST("/payments/callback", middleware.RateLimit(60, time.Minute), deps.PaymentHandler.Callback)

		protected := v1.Group("")
		protected.Use(middleware.AuthRequired(deps.TokenGen))
		// Authenticated: IP + user buckets
		protected.Use(middleware.RateLimitIPUser(100, time.Minute))
		{
			protected.GET("/user/profile", deps.UserHandler.GetProfile)
			if deps.ReferralHandler != nil {
				protected.GET("/user/referral", deps.ReferralHandler.GetMine)
			}
			protected.POST("/auth/change-password", deps.AuthHandler.ChangePassword)

			protected.POST("/loans", deps.LoanHandler.Apply)
			protected.GET("/loans", deps.LoanHandler.List)
			protected.GET("/loans/:id", deps.LoanHandler.Get)

			protected.POST("/payments/stk", middleware.RateLimitIPUser(15, time.Minute), deps.PaymentHandler.STKPush)

			protected.POST("/kyc", middleware.RateLimitIPUser(10, time.Minute), deps.KYCHandler.Submit)
			protected.POST("/kyc/identity", middleware.RateLimitIPUser(5, time.Minute), deps.KYCHandler.SubmitIdentity)
			protected.GET("/kyc/status", deps.KYCHandler.Status)
			protected.GET("/kyc/can-borrow", deps.KYCHandler.CanBorrow)
		}

		// Staff portal: any staff role can VIEW queues/ledger.
		// Writes + ledger DOWNLOADS are limited to admin/superadmin; worker-activity PDF is CEO-only.
		admin := v1.Group("/admin")
		admin.Use(middleware.AuthRequired(deps.TokenGen), middleware.StaffRequired())
		admin.Use(middleware.RateLimitIPUser(90, time.Minute))
		admin.Use(middleware.AuditAdminWrites(deps.AdminHandler))
		{
			admin.GET("/dashboard", deps.AdminHandler.Dashboard)
			admin.GET("/health", deps.AdminHandler.Health)
			admin.GET("/loans", deps.AdminHandler.ListLoans)
			admin.GET("/borrowers", deps.AdminHandler.ListBorrowers)
			admin.GET("/transactions", deps.AdminHandler.ListTransactions)
			admin.GET("/workers", deps.AdminHandler.ListWorkers)
			admin.POST("/logout", deps.AdminHandler.Logout)
			admin.POST("/loans/:id/remind", middleware.RateLimitIPUser(20, time.Minute), deps.AdminHandler.SendPaymentReminder)

			// Approvals & account controls — admin + superadmin only
			mgr := admin.Group("")
			mgr.Use(middleware.AdminRequired())
			{
				mgr.POST("/loans/:id/approve", deps.AdminHandler.ApproveLoan)
				mgr.POST("/loans/:id/reject", deps.AdminHandler.RejectLoan)
				mgr.POST("/loans/:id/disburse", deps.AdminHandler.DisburseLoan)
				mgr.POST("/users/:id/kyc", deps.AdminHandler.ReviewKYC)
				mgr.POST("/users/:id/close", deps.AdminHandler.CloseUserAccount)
				mgr.POST("/users/:id/reopen", deps.AdminHandler.ReopenUserAccount)
				// Ledger downloads (view is above for all staff)
				mgr.GET("/transactions/:id/pdf", deps.AdminHandler.DownloadTransactionPDF)
				mgr.GET("/transactions/export", deps.AdminHandler.ExportTransactions)
			}

			ceo := admin.Group("")
			ceo.Use(middleware.SuperAdminRequired())
			{
				ceo.POST("/workers", middleware.RateLimitIPUser(10, time.Minute), deps.AdminHandler.CreateWorker)
				ceo.POST("/workers/:id/deactivate", deps.AdminHandler.DeactivateWorker)
				ceo.GET("/activity", deps.AdminHandler.ListActivity)
				ceo.GET("/sessions", deps.AdminHandler.ListSessions)
				ceo.GET("/workers/activity.pdf", deps.AdminHandler.ExportWorkerActivityPDF)
			}
		}
	}
	return r
}
