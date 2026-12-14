package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const whatsappDefaultTemplate = "Your Go Connect verification code is {code}. It expires in a few minutes."

// whatsappPrefix is prepended (once) to both the From and To numbers, on top of
// E.164 normalization, as Twilio's WhatsApp channel requires.
const whatsappPrefix = "whatsapp:"

// WhatsAppOTPSender delivers OTP codes over WhatsApp via the Twilio Messages
// REST API. Like the SMS sender, we keep our own OTP generation/verification;
// Twilio is only the transport. The Twilio Go SDK is intentionally NOT used —
// plain net/http keeps the dependency surface small.
//
// Production WhatsApp delivery requires a Twilio-approved message template; the
// Twilio WhatsApp sandbox uses the shared from-number whatsapp:+14155238886.
type WhatsAppOTPSender struct {
	accountSID string
	authToken  string
	fromNumber string
	template   string
	client     *http.Client
	log        *slog.Logger
}

// NewWhatsAppOTPSender builds a Twilio WhatsApp OTP sender. When client is nil a
// timeout-bounded default client is used. When template is empty the default
// WhatsApp template is applied.
func NewWhatsAppOTPSender(accountSID, authToken, fromNumber, template string, client *http.Client, log *slog.Logger) *WhatsAppOTPSender {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if strings.TrimSpace(template) == "" {
		template = whatsappDefaultTemplate
	}
	return &WhatsAppOTPSender{
		accountSID: accountSID,
		authToken:  authToken,
		fromNumber: fromNumber,
		template:   template,
		client:     client,
		log:        log,
	}
}

// Enabled implements OTPSender.
func (s *WhatsAppOTPSender) Enabled() bool { return true }

// Send implements OTPSender by delivering the code via Twilio WhatsApp. It never
// logs the OTP code, the auth token, or any other secret.
func (s *WhatsAppOTPSender) Send(phone, code string) error {
	to := whatsappPrefix + toE164(phone)
	from := whatsappPrefix + toE164(s.fromNumber)
	body := strings.ReplaceAll(s.template, "{code}", code)

	form := url.Values{}
	form.Set("To", to)
	form.Set("Body", body)
	form.Set("From", from)

	endpoint := fmt.Sprintf("https://api.twilio.com/2010-04-01/Accounts/%s/Messages.json", s.accountSID)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("twilio build request: %w", err)
	}
	req.SetBasicAuth(s.accountSID, s.authToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("twilio send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var twErr struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(respBody, &twErr)
		if s.log != nil {
			// Log provider failure only — never the OTP code or any secret.
			s.log.Warn("twilio whatsapp otp send failed",
				slog.Int("status", resp.StatusCode),
				slog.Int("twilio_code", twErr.Code),
			)
		}
		return fmt.Errorf("twilio send failed: status %d: %s (code %d)", resp.StatusCode, twErr.Message, twErr.Code)
	}

	if s.log != nil {
		// Debug-level success breadcrumb — destination only, never the OTP code.
		s.log.Debug("otp whatsapp sent", slog.String("phone", to))
	}
	return nil
}
