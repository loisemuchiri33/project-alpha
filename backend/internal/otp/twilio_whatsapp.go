package otp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/zeni-lending/backend/internal/config"
)

const twilioMessagesURL = "https://api.twilio.com/2010-04-01/Accounts/"

// TwilioWhatsApp sends a phone OTP using an approved Twilio WhatsApp sender.
type TwilioWhatsApp struct {
	accountSID string
	authToken  string
	from       string
	contentSID string
	client     *http.Client
}

func NewTwilioWhatsApp(cfg config.WhatsAppConfig) *TwilioWhatsApp {
	from := strings.TrimSpace(cfg.TwilioFrom)
	if from != "" && !strings.HasPrefix(strings.ToLower(from), "whatsapp:") {
		from = "whatsapp:" + from
	}
	return &TwilioWhatsApp{
		accountSID: strings.TrimSpace(cfg.TwilioAccountSID),
		authToken:  cfg.TwilioAuthToken,
		from:       from,
		contentSID: strings.TrimSpace(cfg.TwilioContentSID),
		client:     &http.Client{Timeout: 12 * time.Second},
	}
}

func (d *TwilioWhatsApp) SendPhoneOTP(ctx context.Context, phoneE164, code string) error {
	if d.accountSID == "" || d.authToken == "" || d.from == "" {
		return fmt.Errorf("WhatsApp OTP provider is not configured")
	}
	if !strings.HasPrefix(phoneE164, "+254") || len(phoneE164) != 13 {
		return fmt.Errorf("invalid E.164 phone number")
	}

	form := url.Values{}
	form.Set("To", "whatsapp:"+phoneE164)
	form.Set("From", d.from)
	if d.contentSID != "" {
		variables, err := json.Marshal(map[string]string{"1": code})
		if err != nil {
			return fmt.Errorf("encode WhatsApp template variables")
		}
		form.Set("ContentSid", d.contentSID)
		form.Set("ContentVariables", string(variables))
	} else {
		form.Set("Body", "Your ZENI security code is "+code+". It expires in 10 minutes. Do not share this code.")
	}

	endpoint := twilioMessagesURL + url.PathEscape(d.accountSID) + "/Messages.json"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("create WhatsApp delivery request")
	}
	req.SetBasicAuth(d.accountSID, d.authToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("WhatsApp provider request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("WhatsApp provider rejected the message (HTTP %d)", resp.StatusCode)
	}
	return nil
}
