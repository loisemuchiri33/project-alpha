package auth

import (
	"context"
	"os"
	"strings"

	"github.com/zeni-lending/backend/pkg/logger"
)

// ChannelAlerter notifies CEO via email and optional SMS.
type ChannelAlerter struct {
	email   EmailSender
	smsSend func(phone, message string) error
	ceoMail string
	ceoPhone string
	logger  *logger.Logger
}

func NewChannelAlerter(email EmailSender, log *logger.Logger) *ChannelAlerter {
	return &ChannelAlerter{
		email:    email,
		ceoMail:  strings.TrimSpace(os.Getenv("CEO_ALERT_EMAIL")),
		ceoPhone: strings.TrimSpace(os.Getenv("CEO_ALERT_PHONE")),
		logger:   log,
	}
}

func (a *ChannelAlerter) SetSMS(send func(phone, message string) error) {
	a.smsSend = send
}

func (a *ChannelAlerter) Alert(ctx context.Context, title, body string) error {
	if a == nil {
		return nil
	}
	a.logger.Error("SECURITY_ALERT", "title", title, "body", body)
	var last error
	if a.email != nil && a.ceoMail != "" {
		if err := a.email.Send(a.ceoMail, title, body); err != nil {
			a.logger.Error("security alert email failed", "error", err)
			last = err
		}
	}
	if a.smsSend != nil && a.ceoPhone != "" {
		msg := title + " — " + body
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if err := a.smsSend(a.ceoPhone, msg); err != nil {
			a.logger.Error("security alert sms failed", "error", err)
			last = err
		}
	}
	return last
}
