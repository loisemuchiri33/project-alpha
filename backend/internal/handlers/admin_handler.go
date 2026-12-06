package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/zeni-lending/backend/internal/auth"
	"github.com/zeni-lending/backend/internal/identity"
	"github.com/zeni-lending/backend/internal/database/repositories"
	"github.com/zeni-lending/backend/internal/loan"
	"github.com/zeni-lending/backend/internal/middleware"
	"github.com/zeni-lending/backend/internal/payment"
	txpdf "github.com/zeni-lending/backend/internal/pdf"
	"github.com/zeni-lending/backend/internal/sms"
	"github.com/zeni-lending/backend/pkg/logger"
)

type AdminStatsRepo interface {
	GetPortfolioStats(ctx context.Context) (map[string]interface{}, error)
	ListByStatus(ctx context.Context, status string, limit int) ([]*loan.Loan, error)
	FindByID(ctx context.Context, id uuid.UUID) (*loan.Loan, error)
}

type AdminUserRepo interface {
	CountActiveUsers(ctx context.Context) (int, error)
	CountPendingKYC(ctx context.Context) (int, error)
	ListStaff(ctx context.Context) ([]repositories.StaffMember, error)
	ListBorrowers(ctx context.Context, filter string, limit int) ([]repositories.BorrowerRow, error)
	DeactivateStaff(ctx context.Context, userID uuid.UUID) error
	CloseAccount(ctx context.Context, userID, actorID uuid.UUID, status, reason string) error
	ReopenAccount(ctx context.Context, userID uuid.UUID) error
	Create(ctx context.Context, user *auth.User) error
	FindByPhone(ctx context.Context, phone string) (*auth.User, error)
	FindByID(ctx context.Context, id uuid.UUID) (*auth.User, error)
	SetLastLogin(ctx context.Context, userID uuid.UUID) error
	Update(ctx context.Context, user *auth.User) error
}

type AdminAuditRepo interface {
	Log(ctx context.Context, e *repositories.AuditEntry) error
	List(ctx context.Context, limit int) ([]repositories.AuditEntry, error)
	ListFiltered(ctx context.Context, f repositories.AuditFilter) ([]repositories.AuditEntry, error)
}

// SessionRevoker invalidates all refresh tokens for a user (deactivate / force logout).
type SessionRevoker interface {
	RevokeUser(ctx context.Context, userID uuid.UUID) error
}

type AdminHandler struct {
	loanRepo  AdminStatsRepo
	userRepo  AdminUserRepo
	auditRepo AdminAuditRepo
	sessions  SessionRevoker
	engine    *loan.Engine
	mpesa     *payment.MpesaService
	sms       *sms.Service
	logger    *logger.Logger

	identity *identity.Service

	txRepo *repositories.TransactionRepo
}

func NewAdminHandler(lr AdminStatsRepo, ur AdminUserRepo, engine *loan.Engine, log *logger.Logger) *AdminHandler {
	return &AdminHandler{loanRepo: lr, userRepo: ur, engine: engine, logger: log}
}


func roleOf(c *gin.Context) string {
	r, _ := c.Get("role")
	s, _ := r.(string)
	return strings.ToLower(strings.TrimSpace(s))
}

func requireLedgerDownload(c *gin.Context) bool {
	r := roleOf(c)
	if r == "admin" || r == "superadmin" {
		return true
	}
	RespondError(c, http.StatusForbidden, "only admin or CEO can download the ledger")
	return false
}


func (h *AdminHandler) SetAuditRepo(a AdminAuditRepo) { h.auditRepo = a }
func (h *AdminHandler) SetMpesa(m *payment.MpesaService) { h.mpesa = m }
func (h *AdminHandler) SetSMS(s *sms.Service) { h.sms = s }
func (h *AdminHandler) SetIdentity(s *identity.Service) { h.identity = s }
func (h *AdminHandler) SetTransactionRepo(r *repositories.TransactionRepo) { h.txRepo = r }
func (h *AdminHandler) SetSessionRevoker(r SessionRevoker) { h.sessions = r }

func (h *AdminHandler) Dashboard(c *gin.Context) {
	if h.loanRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	stats, err := h.loanRepo.GetPortfolioStats(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "stats failed")
		return
	}
	users, _ := h.userRepo.CountActiveUsers(c.Request.Context())
	pendingKYC, _ := h.userRepo.CountPendingKYC(c.Request.Context())
	out := gin.H{
		"users":           users,
		"pending_kyc":     pendingKYC,
		"active_loans":    stats["active_loans"],
		"total_disbursed": stats["total_disbursed"],
		"total_collected": stats["total_collected"],
		"default_rate":    stats["default_rate"],
		"pending_loans":   stats["pending_loans"],
		"overdue_loans":   stats["overdue_loans"],
		"overdue_amount":  stats["overdue_amount"],
		"loans":           stats,
	}
	RespondOK(c, out)
}

func (h *AdminHandler) Health(c *gin.Context) {
	RespondOK(c, gin.H{"status": "healthy", "version": "1.0.0"})
}

func (h *AdminHandler) ListLoans(c *gin.Context) {
	if h.loanRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	status := c.DefaultQuery("status", "pending")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	items, err := h.loanRepo.ListByStatus(c.Request.Context(), status, limit)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to list loans")
		return
	}
	if items == nil {
		items = []*loan.Loan{}
	}
	RespondOK(c, gin.H{"loans": items, "status": status, "count": len(items)})
}

// ApproveLoan underwrites only — does NOT disburse funds.
func (h *AdminHandler) ApproveLoan(c *gin.Context) {
	if h.engine == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid loan id")
		return
	}
	approver := c.MustGet("user_id").(uuid.UUID)
	l, err := h.engine.Approve(c.Request.Context(), id, approver)
	if err != nil {
		RespondError(c, http.StatusBadRequest, err.Error())
		return
	}
	h.logger.Info("admin approved loan", "loan_id", id, "admin", approver)
	h.writeAudit(c, &approver, "approve_loan", "loan", id.String(), nil)
	RespondOK(c, gin.H{"loan": l, "message": "loan approved; call disburse to send funds"})
}

// DisburseLoan triggers B2C for an approved loan (admin/superadmin only).
func (h *AdminHandler) DisburseLoan(c *gin.Context) {
	if h.engine == nil || h.userRepo == nil || h.loanRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid loan id")
		return
	}
	actor := c.MustGet("user_id").(uuid.UUID)
	var body struct {
		Phone string `json:"phone"`
	}
	_ = c.ShouldBindJSON(&body)

	ln, err := h.loanRepo.FindByID(c.Request.Context(), id)
	if err != nil || ln == nil {
		RespondError(c, http.StatusNotFound, "loan not found")
		return
	}
	if ln.Status != "approved" && ln.Status != "disbursement_failed" {
		RespondError(c, http.StatusBadRequest, "loan must be approved before disbursement")
		return
	}
	borrower, err := h.userRepo.FindByID(c.Request.Context(), ln.UserID)
	if err != nil || borrower == nil {
		RespondError(c, http.StatusBadRequest, "borrower not found")
		return
	}
	phone := borrower.Phone
	if body.Phone != "" {
		phone = normalizePhoneDigits(body.Phone)
		if phone != borrower.Phone {
			RespondError(c, http.StatusBadRequest, "disbursement phone must match registered borrower phone")
			return
		}
	}
	if h.mpesa == nil {
		RespondError(c, http.StatusServiceUnavailable, "payment service unavailable")
		return
	}
	// Dual-control: large disbursements require a second approver different from original underwriter.
	const dualControlThreshold = 20000.0 // KES
	if ln.Amount >= dualControlThreshold && ln.ApprovedBy != nil && *ln.ApprovedBy == actor {
		RespondError(c, http.StatusForbidden, "amounts >= KES 20,000 require a different admin to disburse (maker-checker)")
		return
	}

	originatorConversationID := "ZENI" + ln.ID.String()[:8]
	if err := h.mpesa.DisburseFunds(c.Request.Context(), phone, ln.Amount, "ZENI loan "+ln.ID.String()[:8]); err != nil {
		h.logger.Error("b2c disburse failed", "error", err, "loan", id)
		_, _ = h.engine.MarkDisbursementFailed(c.Request.Context(), id, err.Error())
		h.writeAudit(c, &actor, "disburse_loan_failed", "loan", id.String(), map[string]interface{}{"error": err.Error()})
		RespondError(c, http.StatusBadGateway, "disbursement failed")
		return
	}

	// Tala-class: do NOT mark active until B2C ResultURL confirms success.
	// Move to disbursement_pending so callbacks can finalize the ledger.
	pending, err := h.engine.MarkDisbursementPending(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusBadRequest, err.Error())
		return
	}
	h.writeAudit(c, &actor, "disburse_loan_initiated", "loan", id.String(), map[string]interface{}{
		"amount": ln.Amount, "phone": phone, "originator_conversation_id": originatorConversationID,
	})
	RespondOK(c, gin.H{
		"loan":    pending,
		"message": "disbursement initiated; loan becomes active only after M-Pesa B2C success callback",
	})
}

func (h *AdminHandler) RejectLoan(c *gin.Context) {
	if h.engine == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid loan id")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	rejector := c.MustGet("user_id").(uuid.UUID)
	l, err := h.engine.Reject(c.Request.Context(), id, rejector, body.Reason)
	if err != nil {
		RespondError(c, http.StatusBadRequest, err.Error())
		return
	}
	h.logger.Info("admin rejected loan", "loan_id", id, "admin", rejector)
	h.writeAudit(c, &rejector, "reject_loan", "loan", id.String(), map[string]interface{}{"reason": body.Reason})
	RespondOK(c, l)
}

// SendPaymentReminder lets staff SMS a borrower about an outstanding loan.
// Allowed for admin + superadmin. Audited.
func (h *AdminHandler) SendPaymentReminder(c *gin.Context) {
	if h.loanRepo == nil || h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	if h.sms == nil {
		RespondError(c, http.StatusServiceUnavailable, "SMS service unavailable")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid loan id")
		return
	}
	var body struct {
		Message string `json:"message"` // optional custom text
	}
	_ = c.ShouldBindJSON(&body)

	ln, err := h.loanRepo.FindByID(c.Request.Context(), id)
	if err != nil || ln == nil {
		RespondError(c, http.StatusNotFound, "loan not found")
		return
	}
	// Only remind on live or overdue loans
	status := strings.ToLower(ln.Status)
	if status != "active" && status != "overdue" && status != "approved" {
		RespondError(c, http.StatusBadRequest, "reminders only for active, overdue or approved loans")
		return
	}

	borrower, err := h.userRepo.FindByID(c.Request.Context(), ln.UserID)
	if err != nil || borrower == nil {
		RespondError(c, http.StatusBadRequest, "borrower not found")
		return
	}

	amountDue := ln.TotalRepayment - ln.AmountPaid
	if amountDue < 0 {
		amountDue = 0
	}
	name := strings.TrimSpace(borrower.FirstName + " " + borrower.LastName)
	msg := sms.PaymentReminderMessage(name, amountDue, ln.DueDate, strings.TrimSpace(body.Message))

	if err := h.sms.Send(c.Request.Context(), borrower.Phone, msg); err != nil {
		h.logger.Error("payment reminder SMS failed", "loan_id", id, "error", err)
		RespondError(c, http.StatusBadGateway, "failed to send SMS")
		return
	}

	actor := c.MustGet("user_id").(uuid.UUID)
	h.writeAudit(c, &actor, "send_payment_reminder", "loan", id.String(), map[string]interface{}{
		"phone":      borrower.Phone,
		"amount_due": amountDue,
		"custom":     body.Message != "",
	})
	RespondOK(c, gin.H{
		"message":    "reminder sent",
		"loan_id":    id,
		"phone":      borrower.Phone,
		"amount_due": amountDue,
	})
}



func (h *AdminHandler) ListWorkers(c *gin.Context) {
	if h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	items, err := h.userRepo.ListStaff(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to list workers")
		return
	}
	RespondOK(c, gin.H{"workers": items, "count": len(items)})
}

func (h *AdminHandler) CreateWorker(c *gin.Context) {
	if h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	var body struct {
		Phone     string `json:"phone" binding:"required"`
		Password  string `json:"password" binding:"required,min=8"`
		FirstName string `json:"first_name" binding:"required"`
		LastName  string `json:"last_name" binding:"required"`
		Email     string `json:"email" binding:"required,email"`
		Role      string `json:"role"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondValidationError(c, err)
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if email == "" || !strings.Contains(email, "@") {
		RespondError(c, http.StatusBadRequest, "a valid email is required for all staff accounts")
		return
	}
	role := strings.ToLower(strings.TrimSpace(body.Role))
	if role == "" {
		role = "worker"
	}
	// Superadmin may type a custom staff title (e.g. underwriter, collections).
	// Block borrower identity and self-promotion to superadmin via this endpoint.
	if role == "user" || role == "borrower" {
		RespondError(c, http.StatusBadRequest, "role must be a staff title, not a borrower role")
		return
	}
	if role == "superadmin" {
		RespondError(c, http.StatusBadRequest, "cannot create another superadmin from this form")
		return
	}
	if len(role) < 2 || len(role) > 40 {
		RespondError(c, http.StatusBadRequest, "role must be 2–40 characters")
		return
	}
	for _, r := range role {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == ' ' {
			continue
		}
		RespondError(c, http.StatusBadRequest, "role may only contain letters, numbers, spaces, _ or -")
		return
	}
	role = strings.Join(strings.Fields(role), " ") // collapse spaces
	phone := normalizePhoneDigits(body.Phone)
	if existing, err := h.userRepo.FindByPhone(c.Request.Context(), phone); err == nil && existing != nil {
		RespondError(c, http.StatusConflict, "a user with this phone already exists")
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to hash password")
		return
	}
	now := time.Now()
	user := &auth.User{
		ID: uuid.New(), Phone: phone, Email: email,
		FirstName: body.FirstName, LastName: body.LastName,
		PasswordHash: hash, Role: role, KYCStatus: "not_submitted",
		CreditScore: 500, RiskLevel: "medium", IsActive: true,
		IsPhoneVerified: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := h.userRepo.Create(c.Request.Context(), user); err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to create worker")
		return
	}
	actor := c.MustGet("user_id").(uuid.UUID)
	h.writeAudit(c, &actor, "create_worker", "user", user.ID.String(), map[string]interface{}{
		"phone": phone, "role": role, "name": body.FirstName + " " + body.LastName,
	})
	RespondCreated(c, gin.H{"worker": gin.H{
		"id": user.ID, "phone": user.Phone, "first_name": user.FirstName,
		"last_name": user.LastName, "role": user.Role, "email": user.Email,
	}})
}

func (h *AdminHandler) DeactivateWorker(c *gin.Context) {
	if h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid worker id")
		return
	}
	actor := c.MustGet("user_id").(uuid.UUID)
	if id == actor {
		RespondError(c, http.StatusBadRequest, "cannot deactivate your own account")
		return
	}
	if err := h.userRepo.DeactivateStaff(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if h.sessions != nil {
		_ = h.sessions.RevokeUser(c.Request.Context(), id)
	}
	h.writeAudit(c, &actor, "deactivate_worker", "user", id.String(), nil)
	RespondOK(c, gin.H{"message": "worker deactivated; sessions revoked"})
}

func (h *AdminHandler) ListActivity(c *gin.Context) {
	if h.auditRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	f := repositories.AuditFilter{Limit: 200}
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1000 {
			f.Limit = n
		}
	}
	if a := strings.TrimSpace(c.Query("action")); a != "" {
		f.Action = a
	}
	if ip := strings.TrimSpace(c.Query("ip")); ip != "" {
		f.IPAddress = ip
	}
	if uidStr := strings.TrimSpace(c.Query("user_id")); uidStr != "" {
		if uid, err := uuid.Parse(uidStr); err == nil {
			f.UserID = &uid
		}
	}
	// security=1 returns only high-signal intrusion / privilege events
	if c.Query("security") == "1" || strings.EqualFold(c.Query("security"), "true") {
		f.SecurityOnly = true
	}
	if fromStr := strings.TrimSpace(c.Query("from")); fromStr != "" {
		if t, err := time.Parse(time.RFC3339, fromStr); err == nil {
			f.From = &t
		}
	}
	if toStr := strings.TrimSpace(c.Query("to")); toStr != "" {
		if t, err := time.Parse(time.RFC3339, toStr); err == nil {
			f.To = &t
		}
	}

	items, err := h.auditRepo.ListFiltered(c.Request.Context(), f)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to load activity")
		return
	}
	RespondOK(c, gin.H{
		"activity": items,
		"count":    len(items),
		"filters": gin.H{
			"action":    f.Action,
			"ip":        f.IPAddress,
			"user_id":   c.Query("user_id"),
			"security":  f.SecurityOnly,
			"from":      c.Query("from"),
			"to":        c.Query("to"),
			"limit":     f.Limit,
		},
	})
}

// ListSessions returns the latest login/logout events per staff member for the CEO desk.
func (h *AdminHandler) ListSessions(c *gin.Context) {
	if h.auditRepo == nil || h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	staff, err := h.userRepo.ListStaff(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to list workers")
		return
	}
	items, err := h.auditRepo.List(c.Request.Context(), 500)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to load sessions")
		return
	}
	type sess struct {
		UserID       string     `json:"user_id"`
		WorkerName   string     `json:"worker_name"`
		Role         string     `json:"role"`
		Phone        string     `json:"phone"`
		IsActive     bool       `json:"is_active"`
		LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
		LastLogoutAt *time.Time `json:"last_logout_at,omitempty"`
		LastLoginIP  string     `json:"last_login_ip,omitempty"`
		LastLogoutIP string     `json:"last_logout_ip,omitempty"`
		Status       string     `json:"status"` // online | offline | never
	}
	byID := map[string]*sess{}
	for _, w := range staff {
		s := &sess{
			UserID: w.ID.String(), WorkerName: strings.TrimSpace(w.FirstName + " " + w.LastName),
			Role: w.Role, Phone: w.Phone, IsActive: w.IsActive, LastLoginAt: w.LastLogin, Status: "never",
		}
		if w.LastLogin != nil {
			s.Status = "offline"
		}
		byID[w.ID.String()] = s
	}
	for _, a := range items {
		if a.UserID == nil {
			continue
		}
		id := a.UserID.String()
		s, ok := byID[id]
		if !ok {
			continue
		}
		switch a.Action {
		case "login":
			if s.LastLoginAt == nil || a.CreatedAt.After(*s.LastLoginAt) {
				t := a.CreatedAt
				s.LastLoginAt = &t
				s.LastLoginIP = a.IPAddress
			}
		case "logout":
			if s.LastLogoutAt == nil || a.CreatedAt.After(*s.LastLogoutAt) {
				t := a.CreatedAt
				s.LastLogoutAt = &t
				s.LastLogoutIP = a.IPAddress
			}
		}
	}
	out := make([]sess, 0, len(byID))
	for _, s := range byID {
		if s.LastLoginAt != nil && (s.LastLogoutAt == nil || s.LastLoginAt.After(*s.LastLogoutAt)) {
			// Logged in more recently than last logout → treat as online (best-effort).
			s.Status = "online"
		} else if s.LastLoginAt != nil {
			s.Status = "offline"
		} else {
			s.Status = "never"
		}
		out = append(out, *s)
	}
	RespondOK(c, gin.H{"sessions": out, "count": len(out)})
}

func (h *AdminHandler) Logout(c *gin.Context) {
	actor := c.MustGet("user_id").(uuid.UUID)
	// Revoke current access token so stolen copies stop working after sign-out.
	// Uses durable store (Postgres) when configured so revocation survives restarts
	// and applies across all API replicas.
	if jti, ok := c.Get("jti"); ok {
		if j, _ := jti.(string); j != "" {
			exp := time.Now().Add(24 * time.Hour)
			if te, ok := c.Get("token_exp"); ok {
				if t, ok := te.(time.Time); ok {
					exp = t
				}
			}
			middleware.DenyTokenWithReason(c.Request.Context(), j, &actor, exp, "logout")
		}
	}
	h.writeAudit(c, &actor, "logout", "session", "", map[string]interface{}{
		"event": "sign_out",
	})
	RespondOK(c, gin.H{"message": "logged out"})
}

// ListBorrowers returns borrowers for the workers contact desk.
// Query: filter=all|active|pending_kyc|active_loans|overdue|pending_loans  limit=100
func (h *AdminHandler) ListBorrowers(c *gin.Context) {
	if h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	filter := strings.TrimSpace(c.DefaultQuery("filter", "all"))
	limit := 100
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	items, err := h.userRepo.ListBorrowers(c.Request.Context(), filter, limit)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to list borrowers")
		return
	}
	RespondOK(c, gin.H{"borrowers": items, "filter": filter, "count": len(items)})
}

// ReviewKYC lets admin/superadmin set borrower KYC status.
func (h *AdminHandler) ReviewKYC(c *gin.Context) {
	if h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid user id")
		return
	}
	var body struct {
		Status    string  `json:"status" binding:"required"`
		LoanLimit float64 `json:"loan_limit"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondValidationError(c, err)
		return
	}
	status := strings.ToLower(strings.TrimSpace(body.Status))
	switch status {
	case "verified", "approved", "rejected", "pending":
	default:
		RespondError(c, http.StatusBadRequest, "status must be verified, approved, rejected, or pending")
		return
	}
	u, err := h.userRepo.FindByID(c.Request.Context(), id)
	if err != nil || u == nil {
		RespondError(c, http.StatusNotFound, "user not found")
		return
	}
	u.KYCStatus = status
	if body.LoanLimit > 0 {
		u.LoanLimit = body.LoanLimit
	}
	if err := h.userRepo.Update(c.Request.Context(), u); err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to update kyc")
		return
	}
	actor := c.MustGet("user_id").(uuid.UUID)
	if h.identity != nil {
		approve := status == "verified" || status == "approved"
		_ = h.identity.StaffReview(c.Request.Context(), id, actor, approve, status)
	}
	h.writeAudit(c, &actor, "review_kyc", "user", id.String(), map[string]interface{}{"status": status, "loan_limit": u.LoanLimit})
	RespondOK(c, gin.H{"user_id": id, "kyc_status": status, "loan_limit": u.LoanLimit})
}

func (h *AdminHandler) RecordLogin(ctx context.Context, userID uuid.UUID, ip, ua string) {
	if h.userRepo != nil {
		_ = h.userRepo.SetLastLogin(ctx, userID)
	}
	if h.auditRepo == nil {
		return
	}
	details, _ := json.Marshal(map[string]interface{}{"event": "sign_in"})
	_ = h.auditRepo.Log(ctx, &repositories.AuditEntry{
		UserID: &userID, Action: "login", Resource: "session",
		IPAddress: ip, UserAgent: ua, Details: details,
	})
}

// RecordFailedLogin logs failed staff credential attempts (no user id when unknown).
func (h *AdminHandler) RecordFailedLogin(ctx context.Context, identifier, ip, ua string) {
	if h.auditRepo == nil {
		return
	}
	details, _ := json.Marshal(map[string]interface{}{
		"event": "failed_login", "identifier": maskIdentifier(identifier),
	})
	_ = h.auditRepo.Log(ctx, &repositories.AuditEntry{
		Action: "login_failed", Resource: "session",
		IPAddress: ip, UserAgent: ua, Details: details,
	})
}

// RecordStaffOTPSent records that a staff email verification code was issued.
func (h *AdminHandler) RecordStaffOTPSent(ctx context.Context, userID uuid.UUID, ip, ua string) {
	if h.auditRepo == nil {
		return
	}
	details, _ := json.Marshal(map[string]interface{}{"event": "staff_otp_sent"})
	_ = h.auditRepo.Log(ctx, &repositories.AuditEntry{
		UserID: &userID, Action: "staff_otp_sent", Resource: "session",
		IPAddress: ip, UserAgent: ua, Details: details,
	})
}

// RecordStaffOTPVerified records successful second-factor for staff.
func (h *AdminHandler) RecordStaffOTPVerified(ctx context.Context, userID uuid.UUID, ip, ua string) {
	if h.auditRepo == nil {
		return
	}
	details, _ := json.Marshal(map[string]interface{}{"event": "staff_otp_verified"})
	_ = h.auditRepo.Log(ctx, &repositories.AuditEntry{
		UserID: &userID, Action: "staff_otp_verified", Resource: "session",
		IPAddress: ip, UserAgent: ua, Details: details,
	})
}

// RecordStaffOTPFailed records a wrong or expired staff email code (possible brute-force).
func (h *AdminHandler) RecordStaffOTPFailed(ctx context.Context, userID uuid.UUID, ip, ua string) {
	if h.auditRepo == nil {
		return
	}
	details, _ := json.Marshal(map[string]interface{}{"event": "staff_otp_failed"})
	_ = h.auditRepo.Log(ctx, &repositories.AuditEntry{
		UserID: &userID, Action: "staff_otp_failed", Resource: "session",
		IPAddress: ip, UserAgent: ua, Details: details,
	})
}

// RecordPasswordChanged logs when any authenticated user changes their password.
func (h *AdminHandler) RecordPasswordChanged(ctx context.Context, userID uuid.UUID, ip, ua string) {
	if h.auditRepo == nil {
		return
	}
	details, _ := json.Marshal(map[string]interface{}{"event": "password_changed"})
	_ = h.auditRepo.Log(ctx, &repositories.AuditEntry{
		UserID: &userID, Action: "password_changed", Resource: "user",
		ResourceID: userID.String(), IPAddress: ip, UserAgent: ua, Details: details,
	})
}

func maskIdentifier(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "@") {
		parts := strings.SplitN(s, "@", 2)
		local := parts[0]
		if len(local) <= 2 {
			return "**@" + parts[1]
		}
		return local[:2] + "***@" + parts[1]
	}
	if len(s) <= 4 {
		return "****"
	}
	return s[:3] + "****" + s[len(s)-2:]
}

// LogAdminAction satisfies middleware.AdminActionLogger for privileged route auditing.
func (h *AdminHandler) LogAdminAction(c *gin.Context, action, resource, resourceID string, details map[string]interface{}) {
	var uid *uuid.UUID
	if v, ok := c.Get("user_id"); ok {
		if id, ok := v.(uuid.UUID); ok {
			uid = &id
		}
	}
	h.writeAudit(c, uid, action, resource, resourceID, details)
}

func (h *AdminHandler) writeAudit(c *gin.Context, userID *uuid.UUID, action, resource, resourceID string, details map[string]interface{}) {
	if h.auditRepo == nil {
		return
	}
	var raw json.RawMessage
	if details != nil {
		raw, _ = json.Marshal(details)
	}
	_ = h.auditRepo.Log(c.Request.Context(), &repositories.AuditEntry{
		UserID: userID, Action: action, Resource: resource, ResourceID: resourceID,
		IPAddress: c.ClientIP(), UserAgent: c.GetHeader("User-Agent"), Details: raw,
	})
}

func normalizePhoneDigits(phone string) string {
	cleaned := ""
	for _, ch := range phone {
		if ch >= '0' && ch <= '9' {
			cleaned += string(ch)
		}
	}
	if len(cleaned) == 10 && cleaned[0] == '0' {
		cleaned = "254" + cleaned[1:]
	}
	if len(cleaned) == 9 {
		cleaned = "254" + cleaned
	}
	return cleaned
}


// ListTransactions returns ledger rows for ops audit (with PDF availability).
func (h *AdminHandler) ListTransactions(c *gin.Context) {
	if h.txRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	var userFilter *uuid.UUID
	if u := c.Query("user_id"); u != "" {
		if id, err := uuid.Parse(u); err == nil {
			userFilter = &id
		}
	}
	items, err := h.txRepo.List(c.Request.Context(), userFilter, limit)
	if err != nil {
		if h.logger != nil {
			h.logger.Error("list transactions failed", "error", err)
		}
		// Prefer empty ledger over hard 500 when table/columns are mid-migration.
		RespondOK(c, gin.H{"transactions": []interface{}{}, "count": 0, "warning": "ledger query failed — run migration 007"})
		return
	}
	RespondOK(c, gin.H{"transactions": items, "count": len(items)})
}

// DownloadTransactionPDF streams the receipt PDF for a transaction.
func (h *AdminHandler) DownloadTransactionPDF(c *gin.Context) {
	if !requireLedgerDownload(c) {
		return
	}
	if h.txRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid transaction id")
		return
	}
	tx, err := h.txRepo.FindByID(c.Request.Context(), id)
	if err != nil || tx == nil {
		RespondError(c, http.StatusNotFound, "transaction not found")
		return
	}
	if tx.PDFPath == "" {
		// Generate on the fly
		path, err := generateTxPDF(tx)
		if err != nil {
			RespondError(c, http.StatusInternalServerError, "failed to generate pdf")
			return
		}
		_ = h.txRepo.SetPDF(c.Request.Context(), tx.ID, path)
		tx.PDFPath = path
	}
	c.FileAttachment(tx.PDFPath, "zeni-tx-"+tx.ID.String()+".pdf")
}

func generateTxPDF(tx *repositories.Transaction) (string, error) {
	loanID := ""
	if tx.LoanID != nil {
		loanID = tx.LoanID.String()
	}
	return txpdf.GenerateReceipt("data/receipts", txpdf.Receipt{
		TransactionID: tx.ID.String(),
		Type:          tx.Type,
		Status:        tx.Status,
		Amount:        tx.Amount,
		Currency:      "KES",
		Method:        tx.PaymentMethod,
		Reference:     tx.Reference,
		MpesaReceipt:  tx.MpesaReceipt,
		Phone:         firstNonEmpty(tx.PhoneNumber, tx.BorrowerPhone),
		BorrowerName:  tx.BorrowerName,
		LoanID:        loanID,
		Description:   tx.Description,
		CreatedAt:     tx.CreatedAt,
		CompletedAt:   tx.CompletedAt,
	})
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// CloseUserAccount closes or suspends a borrower (fraud / investigation / maintenance).
func (h *AdminHandler) CloseUserAccount(c *gin.Context) {
	if h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid user id")
		return
	}
	var body struct {
		Status string `json:"status"` // closed | suspended
		Reason string `json:"reason" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		RespondValidationError(c, err)
		return
	}
	actor := c.MustGet("user_id").(uuid.UUID)
	u, err := h.userRepo.FindByID(c.Request.Context(), id)
	if err != nil || u == nil {
		RespondError(c, http.StatusNotFound, "user not found")
		return
	}
	if u.Role != "" && u.Role != "user" {
		RespondError(c, http.StatusBadRequest, "can only close borrower accounts")
		return
	}
	status := body.Status
	if status == "" {
		status = "closed"
	}
	if err := h.userRepo.CloseAccount(c.Request.Context(), id, actor, status, body.Reason); err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to close account")
		return
	}
	if h.sessions != nil {
		_ = h.sessions.RevokeUser(c.Request.Context(), id)
	}
	h.writeAudit(c, &actor, "close_user_account", "user", id.String(), map[string]interface{}{
		"status": status, "reason": body.Reason,
	})
	RespondOK(c, gin.H{"user_id": id, "account_status": status, "message": "account "+status})
}

// ReopenUserAccount restores a closed/suspended borrower.
func (h *AdminHandler) ReopenUserAccount(c *gin.Context) {
	if h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "invalid user id")
		return
	}
	actor := c.MustGet("user_id").(uuid.UUID)
	if err := h.userRepo.ReopenAccount(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to reopen account")
		return
	}
	h.writeAudit(c, &actor, "reopen_user_account", "user", id.String(), nil)
	RespondOK(c, gin.H{"user_id": id, "account_status": "active", "message": "account reopened"})
}


// ExportTransactions returns full history as CSV (default) or PDF statement.
// Query: user_id (optional), format=csv|pdf, limit (default 50000, max 200000 for CSV).
// For million-scale audit use format=csv — single PDFs are capped to keep files usable.
func (h *AdminHandler) ExportTransactions(c *gin.Context) {
	if !requireLedgerDownload(c) {
		return
	}
	if h.txRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	format := strings.ToLower(c.DefaultQuery("format", "csv"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50000"))
	if limit <= 0 {
		limit = 50000
	}
	if format == "pdf" && limit > 5000 {
		limit = 5000 // PDF soft cap (~125 pages)
	}
	if format == "csv" && limit > 200000 {
		limit = 200000
	}
	var userFilter *uuid.UUID
	title := "all-accounts"
	if u := c.Query("user_id"); u != "" {
		if id, err := uuid.Parse(u); err == nil {
			userFilter = &id
			title = "user-" + id.String()[:8]
		}
	}
	items, err := h.txRepo.List(c.Request.Context(), userFilter, limit)
	if err != nil {
		if h.logger != nil {
			h.logger.Error("export transactions list failed", "error", err)
		}
		RespondError(c, http.StatusInternalServerError, "failed to list transactions — apply migration 007 (pdf columns)")
		return
	}
	lines := make([]txpdf.StatementLine, 0, len(items))
	for _, t := range items {
		loanID := ""
		if t.LoanID != nil {
			loanID = t.LoanID.String()
		}
		lines = append(lines, txpdf.StatementLine{
			ID: t.ID.String(), CreatedAt: t.CreatedAt, Type: t.Type, Status: t.Status,
			Amount: t.Amount, Method: t.PaymentMethod, Reference: t.Reference, Mpesa: t.MpesaReceipt,
			Phone: firstNonEmpty(t.PhoneNumber, t.BorrowerPhone), LoanID: loanID, Desc: t.Description,
		})
	}
	if format == "pdf" {
		path, err := txpdf.GenerateStatementPDF("data/receipts", title, lines)
		if err != nil {
			RespondError(c, http.StatusInternalServerError, "pdf export failed")
			return
		}
		c.FileAttachment(path, "zeni-statement-"+title+".pdf")
		return
	}
	path, err := txpdf.WriteTransactionsCSV("data/receipts", title, lines)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "csv export failed")
		return
	}
	c.FileAttachment(path, "zeni-transactions-"+title+".csv")
}


// ExportWorkerActivityPDF is CEO-only: workers, login/logout, and their activities.
func (h *AdminHandler) ExportWorkerActivityPDF(c *gin.Context) {
	if h.auditRepo == nil || h.userRepo == nil {
		RespondError(c, http.StatusServiceUnavailable, "database offline")
		return
	}
	if roleOf(c) != "superadmin" {
		RespondError(c, http.StatusForbidden, "only the CEO can download the worker activity report")
		return
	}

	staff, err := h.userRepo.ListStaff(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to list workers")
		return
	}
	items, err := h.auditRepo.List(c.Request.Context(), 2000)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "failed to list activity")
		return
	}

	nameByID := map[string]string{}
	roleByID := map[string]string{}
	var roster []string
	for _, w := range staff {
		nm := strings.TrimSpace(w.FirstName + " " + w.LastName)
		nameByID[w.ID.String()] = nm
		roleByID[w.ID.String()] = w.Role
		status := "active"
		if !w.IsActive {
			status = "inactive"
		}
		roster = append(roster, fmt.Sprintf("%s | %s | %s | %s | %s", nm, w.Role, w.Phone, w.Email, status))
	}

	var activityLines []string
	for _, a := range items {
		who := "system"
		role := ""
		if a.UserID != nil {
			id := a.UserID.String()
			if n := nameByID[id]; n != "" {
				who = n
			} else if a.WorkerName != "" {
				who = a.WorkerName
			} else {
				who = id
			}
			role = roleByID[id]
		} else if a.WorkerName != "" {
			who = a.WorkerName
		}
		detail := a.Resource
		if a.ResourceID != "" {
			if detail != "" {
				detail += ":"
			}
			detail += a.ResourceID
		}
		activityLines = append(activityLines, fmt.Sprintf("%s | %s | %s | %s | %s | %s",
			a.CreatedAt.Format("2006-01-02 15:04:05"), who, role, a.Action, a.IPAddress, detail))
	}

	dir := "data/receipts"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		RespondError(c, http.StatusInternalServerError, "cannot write report directory")
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("zeni-worker-activity-%s.pdf", time.Now().Format("20060102-150405")))
	if err := writeWorkerActivityPDFFile(path, roster, activityLines); err != nil {
		if h.logger != nil {
			h.logger.Error("worker activity pdf failed", "error", err)
		}
		RespondError(c, http.StatusInternalServerError, "failed to build PDF")
		return
	}
	actor := c.MustGet("user_id").(uuid.UUID)
	h.writeAudit(c, &actor, "export_worker_activity_pdf", "report", "", map[string]interface{}{
		"activity_rows": len(activityLines), "workers": len(staff),
	})
	c.FileAttachment(path, "zeni-worker-activity.pdf")
}

func writeWorkerActivityPDFFile(path string, roster, activity []string) error {
	// Simple multi-line text PDF (same approach as transaction receipts).
	lines := []string{
		"ZENI LENDING — WORKER ACTIVITY REPORT",
		"CEO ONLY — Confidential",
		"Generated: " + time.Now().Format(time.RFC3339),
		"====================================",
		"",
		"SECTION A — WORKERS",
		"Name | Role | Phone | Email | Status",
	}
	lines = append(lines, roster...)
	lines = append(lines, "", "SECTION B — LOGIN / LOGOUT / ACTIONS",
		"When | Who | Role | Action | IP | Detail")
	lines = append(lines, activity...)
	lines = append(lines, "", "====================================",
		"End of report. Retain for audit.",
	)
	return writePlainPDF(path, lines)
}

// writePlainPDF builds a minimal single-page-stream PDF from text lines.
func writePlainPDF(path string, lines []string) error {
	// Escape PDF string specials
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "\\", "\\\\")
		s = strings.ReplaceAll(s, "(", "\\(")
		s = strings.ReplaceAll(s, ")", "\\)")
		return s
	}
	var content strings.Builder
	content.WriteString("BT /F1 9 Tf 40 800 Td 12 TL\n")
	for i, ln := range lines {
		if i > 0 {
			content.WriteString("T*\n")
		}
		// paginate roughly: every ~60 lines restart Y (simple continuous flow)
		content.WriteString("(" + esc(ln) + ") Tj\n")
	}
	content.WriteString("ET\n")
	stream := content.String()

	objs := []string{
		"1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj\n",
		"2 0 obj<< /Type /Pages /Kids [3 0 R] /Count 1 >>endobj\n",
		"3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>endobj\n",
		fmt.Sprintf("4 0 obj<< /Length %d >>stream\n%sendstream\nendobj\n", len(stream), stream),
		"5 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>endobj\n",
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for _, o := range objs {
		offsets = append(offsets, b.Len())
		b.WriteString(o)
	}
	xref := b.Len()
	b.WriteString(fmt.Sprintf("xref\n0 %d\n", len(offsets)))
	b.WriteString("0000000000 65535 f \n")
	for i := 1; i < len(offsets); i++ {
		b.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}
	b.WriteString(fmt.Sprintf("trailer<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref))
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
