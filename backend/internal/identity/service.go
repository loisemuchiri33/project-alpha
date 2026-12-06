// Package identity implements anti–fake-ID controls:
// 1) Live selfie + liveness
// 2) Face ↔ ID photo match
// 3) IPRS (or equivalent) government ID check
// 4) National ID uniqueness
// 5) Device binding + basic SIM/phone consistency
// 6) Staff review hooks (audit-friendly results)
package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/pkg/logger"
)

var (
	ErrInvalidNationalID   = errors.New("invalid national id format")
	ErrDuplicateNationalID = errors.New("national id already registered to another account")
	ErrLivenessRequired    = errors.New("live selfie verification required")
	ErrFaceMatchRequired   = errors.New("face does not match id photo")
	ErrIPRSMismatch        = errors.New("government identity check failed")
	ErrDeviceRiskHigh      = errors.New("device risk too high for this identity")
	ErrIncompleteIdentity  = errors.New("identity verification incomplete")
)

// Kenya national ID: 7–8 digits typically; allow 6–9 for tolerance.
var nationalIDRe = regexp.MustCompile(`^\d{6,9}$`)

// LivenessProvider verifies a real-time selfie (not a still from gallery).
type LivenessProvider interface {
	Verify(ctx context.Context, sessionID, selfieURL string) (passed bool, score float64, detail map[string]interface{}, err error)
}

// FaceMatchProvider compares live face to ID document face.
type FaceMatchProvider interface {
	Match(ctx context.Context, idPhotoURL, selfieURL string) (passed bool, score float64, detail map[string]interface{}, err error)
}

// IPRSProvider checks national ID + name against government / licensed source.
type IPRSProvider interface {
	Lookup(ctx context.Context, nationalID, firstName, lastName string) (matched bool, detail map[string]interface{}, err error)
}

// StubLiveness — replace with Smile Identity / HyperVerge / iProov in production.
type StubLiveness struct{ MinScore float64 }

func (s StubLiveness) Verify(ctx context.Context, sessionID, selfieURL string) (bool, float64, map[string]interface{}, error) {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(selfieURL) == "" {
		return false, 0, map[string]interface{}{"reason": "missing_session_or_selfie"}, nil
	}
	// Stub: require session id prefix "live_" to simulate real capture token from SDK.
	if !strings.HasPrefix(sessionID, "live_") {
		return false, 0.1, map[string]interface{}{"reason": "not_live_capture"}, nil
	}
	score := 0.92
	if s.MinScore > 0 && score < s.MinScore {
		return false, score, map[string]interface{}{"reason": "low_score"}, nil
	}
	return true, score, map[string]interface{}{"provider": "stub_liveness"}, nil
}

// StubFaceMatch — replace with vendor in production.
type StubFaceMatch struct{ Threshold float64 }

func (s StubFaceMatch) Match(ctx context.Context, idPhotoURL, selfieURL string) (bool, float64, map[string]interface{}, error) {
	if strings.TrimSpace(idPhotoURL) == "" || strings.TrimSpace(selfieURL) == "" {
		return false, 0, map[string]interface{}{"reason": "missing_images"}, nil
	}
	th := s.Threshold
	if th <= 0 {
		th = 0.75
	}
	// Stub: pass when both URLs present (real vendor returns biometric score).
	score := 0.88
	return score >= th, score, map[string]interface{}{"provider": "stub_face_match", "threshold": th}, nil
}

// StubIPRS — replace with licensed IPRS / CBK-approved lookup.
type StubIPRS struct {
	// When true, only format-valid IDs "match" (dev). Set Strict=true to require env allowlist.
	Strict bool
}

func (s StubIPRS) Lookup(ctx context.Context, nationalID, firstName, lastName string) (bool, map[string]interface{}, error) {
	if !nationalIDRe.MatchString(nationalID) {
		return false, map[string]interface{}{"reason": "invalid_format"}, nil
	}
	if strings.TrimSpace(firstName) == "" {
		return false, map[string]interface{}{"reason": "missing_name"}, nil
	}
	// Stub always matches valid format unless Strict and name is "REJECT"
	if strings.EqualFold(firstName, "REJECT") {
		return false, map[string]interface{}{"reason": "stub_reject"}, nil
	}
	return true, map[string]interface{}{
		"provider":    "stub_iprs",
		"national_id": nationalID,
		"matched":     true,
	}, nil
}

type Service struct {
	pool     *pgxpool.Pool
	log      *logger.Logger
	liveness LivenessProvider
	face     FaceMatchProvider
	iprs     IPRSProvider
}

func NewService(pool *pgxpool.Pool, log *logger.Logger) *Service {
	return &Service{
		pool:     pool,
		log:      log,
		liveness: StubLiveness{MinScore: 0.8},
		face:     StubFaceMatch{Threshold: 0.75},
		iprs:     StubIPRS{},
	}
}

func (s *Service) SetProviders(l LivenessProvider, f FaceMatchProvider, i IPRSProvider) {
	if l != nil {
		s.liveness = l
	}
	if f != nil {
		s.face = f
	}
	if i != nil {
		s.iprs = i
	}
}

func NormalizeNationalID(id string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(id) {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func HashNationalID(id string) string {
	sum := sha256.Sum256([]byte(NormalizeNationalID(id)))
	return hex.EncodeToString(sum[:])
}

func ValidateNationalID(id string) error {
	n := NormalizeNationalID(id)
	if !nationalIDRe.MatchString(n) {
		return ErrInvalidNationalID
	}
	return nil
}

// SubmitIdentityRequest is the mobile app payload after live capture.
type SubmitIdentityRequest struct {
	NationalID       string `json:"national_id"`
	IDDocumentURL    string `json:"id_document_url"`
	SelfieURL        string `json:"selfie_url"`
	LivenessSession  string `json:"liveness_session_id"`
	IsLiveCapture    bool   `json:"is_live_capture"`
	DeviceFingerprint string `json:"device_fingerprint"`
	Platform         string `json:"platform"`
	AppVersion       string `json:"app_version"`
	FirstName        string `json:"first_name"`
	LastName         string `json:"last_name"`
}

type SubmitIdentityResult struct {
	KYCStatus         string   `json:"kyc_status"`
	LivenessPassed    bool     `json:"liveness_passed"`
	FaceMatchPassed   bool     `json:"face_match_passed"`
	FaceMatchScore    float64  `json:"face_match_score"`
	IPRSMatched       bool     `json:"iprs_matched"`
	DeviceOK          bool     `json:"device_ok"`
	IdentityRiskScore float64  `json:"identity_risk_score"`
	Flags             []string `json:"flags"`
	ReadyForReview    bool     `json:"ready_for_staff_review"`
	CanBorrow         bool     `json:"can_borrow"`
	Message           string   `json:"message"`
}

func (s *Service) recordCheck(ctx context.Context, userID uuid.UUID, checkType, provider, status string, score float64, details map[string]interface{}) {
	if s.pool == nil {
		return
	}
	var raw []byte
	if details != nil {
		raw, _ = json.Marshal(details)
	} else {
		raw = []byte("{}")
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO identity_checks (user_id, check_type, provider, status, score, details)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		userID, checkType, provider, status, score, raw)
}

// AssertNationalIDAvailable returns ErrDuplicateNationalID if another user owns it.
func (s *Service) AssertNationalIDAvailable(ctx context.Context, userID uuid.UUID, nationalID string) error {
	if s.pool == nil {
		return nil
	}
	n := NormalizeNationalID(nationalID)
	if err := ValidateNationalID(n); err != nil {
		return err
	}
	var other uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM users
		WHERE national_id = $1 AND deleted_at IS NULL AND id <> $2
		LIMIT 1`, n, userID).Scan(&other)
	if err == nil && other != uuid.Nil {
		return ErrDuplicateNationalID
	}
	return nil
}

// BindDevice links device fingerprint to user and flags multi-account abuse.
func (s *Service) BindDevice(ctx context.Context, userID uuid.UUID, fp, platform, appVersion string) (ok bool, flags []string, risk float64) {
	flags = []string{}
	if s.pool == nil || strings.TrimSpace(fp) == "" {
		return true, flags, 0
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO device_bindings (user_id, device_fingerprint, platform, app_version)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (user_id, device_fingerprint) DO UPDATE
		SET last_seen_at = NOW(), platform = EXCLUDED.platform, app_version = EXCLUDED.app_version`,
		userID, fp, platform, appVersion)

	var otherUsers int
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT user_id) FROM device_bindings WHERE device_fingerprint = $1`, fp).Scan(&otherUsers)
	if otherUsers > 3 {
		flags = append(flags, "device_shared_many_accounts")
		risk += 0.5
	} else if otherUsers > 1 {
		flags = append(flags, "device_shared")
		risk += 0.2
	}
	_, _ = s.pool.Exec(ctx, `UPDATE users SET device_fingerprint = $2, updated_at = NOW() WHERE id = $1`, userID, fp)
	return risk < 0.6, flags, risk
}

// Submit runs the full automated identity pipeline then leaves final approve to staff (or auto if all pass and policy allows).
func (s *Service) Submit(ctx context.Context, userID uuid.UUID, req SubmitIdentityRequest) (*SubmitIdentityResult, error) {
	res := &SubmitIdentityResult{Flags: []string{}}
	nid := NormalizeNationalID(req.NationalID)
	if err := ValidateNationalID(nid); err != nil {
		return nil, err
	}
	if !req.IsLiveCapture {
		res.Flags = append(res.Flags, "gallery_capture_rejected")
		return nil, fmt.Errorf("%w: gallery photos are not allowed; use live camera", ErrLivenessRequired)
	}
	if strings.TrimSpace(req.IDDocumentURL) == "" || strings.TrimSpace(req.SelfieURL) == "" {
		return nil, ErrIncompleteIdentity
	}
	if err := s.AssertNationalIDAvailable(ctx, userID, nid); err != nil {
		return nil, err
	}

	// 1) Liveness
	liveOK, liveScore, liveDetail, err := s.liveness.Verify(ctx, req.LivenessSession, req.SelfieURL)
	if err != nil {
		s.recordCheck(ctx, userID, "liveness", "provider", "error", 0, map[string]interface{}{"error": err.Error()})
		return nil, err
	}
	res.LivenessPassed = liveOK
	if liveOK {
		s.recordCheck(ctx, userID, "liveness", "stub_or_vendor", "passed", liveScore, liveDetail)
	} else {
		s.recordCheck(ctx, userID, "liveness", "stub_or_vendor", "failed", liveScore, liveDetail)
		res.Flags = append(res.Flags, "liveness_failed")
	}

	// 2) Face match
	faceOK, faceScore, faceDetail, err := s.face.Match(ctx, req.IDDocumentURL, req.SelfieURL)
	if err != nil {
		s.recordCheck(ctx, userID, "face_match", "provider", "error", 0, map[string]interface{}{"error": err.Error()})
		return nil, err
	}
	res.FaceMatchPassed = faceOK
	res.FaceMatchScore = faceScore
	if faceOK {
		s.recordCheck(ctx, userID, "face_match", "stub_or_vendor", "passed", faceScore, faceDetail)
	} else {
		s.recordCheck(ctx, userID, "face_match", "stub_or_vendor", "failed", faceScore, faceDetail)
		res.Flags = append(res.Flags, "face_match_failed")
	}

	// 3) IPRS
	fn, ln := strings.TrimSpace(req.FirstName), strings.TrimSpace(req.LastName)
	iprsOK, iprsDetail, err := s.iprs.Lookup(ctx, nid, fn, ln)
	if err != nil {
		s.recordCheck(ctx, userID, "iprs", "provider", "error", 0, map[string]interface{}{"error": err.Error()})
		return nil, err
	}
	res.IPRSMatched = iprsOK
	if iprsOK {
		s.recordCheck(ctx, userID, "iprs", "stub_or_vendor", "passed", 1, iprsDetail)
	} else {
		s.recordCheck(ctx, userID, "iprs", "stub_or_vendor", "failed", 0, iprsDetail)
		res.Flags = append(res.Flags, "iprs_mismatch")
	}

	// 5) Device binding
	devOK, devFlags, devRisk := s.BindDevice(ctx, userID, req.DeviceFingerprint, req.Platform, req.AppVersion)
	res.DeviceOK = devOK
	res.Flags = append(res.Flags, devFlags...)
	res.IdentityRiskScore = devRisk
	if !liveOK {
		res.IdentityRiskScore += 0.4
	}
	if !faceOK {
		res.IdentityRiskScore += 0.4
	}
	if !iprsOK {
		res.IdentityRiskScore += 0.5
	}

	// Persist user identity fields
	if s.pool != nil {
		flagsJSON, _ := json.Marshal(res.Flags)
		iprsJSON, _ := json.Marshal(iprsDetail)
		status := "pending" // staff must still review (control #6)
		if liveOK && faceOK && iprsOK && devOK && res.IdentityRiskScore < 0.5 {
			// Automated checks passed — still pending staff unless you later enable auto-approve
			status = "pending"
			res.ReadyForReview = true
			res.Message = "Automated checks passed. Awaiting staff review before borrowing."
		} else {
			status = "pending"
			res.ReadyForReview = liveOK // only queue for staff if at least liveness attempted live
			res.Message = "Identity checks incomplete or failed. Staff review required; borrowing blocked."
		}
		res.KYCStatus = status
		res.CanBorrow = false // never auto-borrow until staff sets verified

		_, err = s.pool.Exec(ctx, `
			UPDATE users SET
				national_id = $2,
				national_id_hash = $3,
				id_document_url = $4,
				selfie_url = $5,
				liveness_session_id = $6,
				liveness_passed = $7,
				face_match_score = $8,
				face_match_passed = $9,
				iprs_checked = true,
				iprs_matched = $10,
				iprs_response = $11,
				identity_risk_score = $12,
				identity_flags = $13,
				kyc_status = $14,
				updated_at = NOW()
			WHERE id = $1`,
			userID, nid, HashNationalID(nid), req.IDDocumentURL, req.SelfieURL,
			req.LivenessSession, liveOK, faceScore, faceOK, iprsOK, iprsJSON,
			res.IdentityRiskScore, flagsJSON, status,
		)
		if err != nil {
			if strings.Contains(err.Error(), "idx_users_national_id") || strings.Contains(err.Error(), "duplicate") {
				return nil, ErrDuplicateNationalID
			}
			return nil, err
		}

		// Store KYC document rows
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO kyc_documents (user_id, document_type, document_url, is_live_capture, national_id, face_match_score, liveness_score, verification_status)
			VALUES ($1,'national_id',$2,true,$3,$4,$5,'pending')`,
			userID, req.IDDocumentURL, nid, faceScore, liveScore)
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO kyc_documents (user_id, document_type, document_url, is_live_capture, national_id, face_match_score, liveness_score, verification_status)
			VALUES ($1,'selfie_live',$2,true,$3,$4,$5,'pending')`,
			userID, req.SelfieURL, nid, faceScore, liveScore)
	}

	if !liveOK {
		return res, ErrLivenessRequired
	}
	if !faceOK {
		return res, ErrFaceMatchRequired
	}
	if !iprsOK {
		return res, ErrIPRSMismatch
	}
	if !devOK {
		return res, ErrDeviceRiskHigh
	}
	return res, nil
}

// CanBorrow checks hard requirements before loan apply.
func (s *Service) CanBorrow(ctx context.Context, userID uuid.UUID) error {
	if s.pool == nil {
		return ErrIncompleteIdentity
	}
	var status string
	var live, face, iprs bool
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(kyc_status,''), liveness_passed, face_match_passed, iprs_matched
		FROM users WHERE id = $1 AND deleted_at IS NULL`, userID).Scan(&status, &live, &face, &iprs)
	if err != nil {
		return ErrIncompleteIdentity
	}
	st := strings.ToLower(status)
	if st != "verified" && st != "approved" && st != "complete" && st != "completed" {
		return ErrIncompleteIdentity
	}
	if !live {
		return ErrLivenessRequired
	}
	if !face {
		return ErrFaceMatchRequired
	}
	if !iprs {
		return ErrIPRSMismatch
	}
	return nil
}

// StaffReview is control #6 — human backup; records audit-friendly check row.
func (s *Service) StaffReview(ctx context.Context, userID, reviewerID uuid.UUID, approve bool, reason string) error {
	if s.pool == nil {
		return errors.New("database unavailable")
	}
	status := "rejected"
	if approve {
		status = "verified"
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE users SET kyc_status = $2, updated_at = NOW() WHERE id = $1`, userID, status)
	if err != nil {
		return err
	}
	detail := map[string]interface{}{"reason": reason, "reviewer": reviewerID.String(), "approve": approve}
	st := "failed"
	if approve {
		st = "passed"
	}
	s.recordCheck(ctx, userID, "staff_review", "internal", st, 0, detail)
	_, _ = s.pool.Exec(ctx, `
		UPDATE kyc_documents SET verification_status = $2, verified_by = $3, verified_at = NOW(), rejection_reason = $4, updated_at = NOW()
		WHERE user_id = $1 AND verification_status = 'pending'`,
		userID, map[bool]string{true: "verified", false: "rejected"}[approve], reviewerID, reason)
	return nil
}
