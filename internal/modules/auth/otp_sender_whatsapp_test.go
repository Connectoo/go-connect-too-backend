package auth

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestWhatsAppOTPSenderSend(t *testing.T) {
	const (
		accountSID = "AC0123456789abcdef"
		authToken  = "super-secret-token"
		fromNumber = "+15551234567"
		code       = "654321"
	)

	t.Run("success posts expected request", func(t *testing.T) {
		var captured *http.Request
		var capturedBody string
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			captured = req
			b, _ := io.ReadAll(req.Body)
			capturedBody = string(b)
			return &http.Response{
				StatusCode: http.StatusCreated,
				Body:       io.NopCloser(strings.NewReader(`{"sid":"SM1","status":"queued"}`)),
				Header:     make(http.Header),
			}, nil
		})}

		sender := NewWhatsAppOTPSender(accountSID, authToken, fromNumber, "Code: {code}", client, nil)
		if err := sender.Send("+91 98765 43210", code); err != nil {
			t.Fatalf("Send() error = %v, want nil", err)
		}

		if captured == nil {
			t.Fatal("expected a request to be captured")
		}
		if !strings.Contains(captured.URL.Path, accountSID) {
			t.Errorf("URL path %q should contain account SID", captured.URL.Path)
		}
		if !strings.HasSuffix(captured.URL.Path, "/Messages.json") {
			t.Errorf("URL path %q should end with /Messages.json", captured.URL.Path)
		}
		user, pass, ok := captured.BasicAuth()
		if !ok {
			t.Error("expected Basic auth header to be present")
		}
		if user != accountSID || pass != authToken {
			t.Error("Basic auth credentials did not match account SID / auth token")
		}

		form, err := url.ParseQuery(capturedBody)
		if err != nil {
			t.Fatalf("parse form body: %v", err)
		}

		wantTo := "whatsapp:+919876543210"
		if got := form.Get("To"); got != wantTo {
			t.Errorf("To = %q, want %q", got, wantTo)
		}
		wantFrom := "whatsapp:+15551234567"
		if got := form.Get("From"); got != wantFrom {
			t.Errorf("From = %q, want %q", got, wantFrom)
		}
		if got := form.Get("Body"); !strings.Contains(got, code) {
			t.Errorf("Body = %q, want it to contain the code", got)
		}
		// Verify prefix is applied once (no double whatsapp: prefix).
		if strings.Contains(form.Get("To"), "whatsapp:whatsapp:") {
			t.Error("To has double whatsapp: prefix")
		}
		if strings.Contains(form.Get("From"), "whatsapp:whatsapp:") {
			t.Error("From has double whatsapp: prefix")
		}
		// Verify E.164 '+' is present after the prefix.
		if !strings.HasPrefix(form.Get("To"), "whatsapp:+") {
			t.Errorf("To = %q, expected 'whatsapp:+' prefix for E.164", form.Get("To"))
		}
		if !strings.HasPrefix(form.Get("From"), "whatsapp:+") {
			t.Errorf("From = %q, expected 'whatsapp:+' prefix for E.164", form.Get("From"))
		}
	})

	t.Run("twilio 4xx returns error without leaking secrets", func(t *testing.T) {
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Body:       io.NopCloser(strings.NewReader(`{"code":63016,"message":"Channel not configured"}`)),
				Header:     make(http.Header),
			}, nil
		})}

		sender := NewWhatsAppOTPSender(accountSID, authToken, fromNumber, "Code: {code}", client, nil)
		err := sender.Send("+919876543210", code)
		if err == nil {
			t.Fatal("Send() expected an error on 4xx, got nil")
		}
		msg := err.Error()
		if strings.Contains(msg, code) {
			t.Error("error must not leak the OTP code")
		}
		if strings.Contains(msg, authToken) {
			t.Error("error must not leak the auth token")
		}
		if !strings.Contains(msg, "400") {
			t.Errorf("error = %q, want it to mention the HTTP status", msg)
		}
	})

	t.Run("default template used when constructed with empty string", func(t *testing.T) {
		var capturedBody string
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			capturedBody = string(b)
			return &http.Response{
				StatusCode: http.StatusCreated,
				Body:       io.NopCloser(strings.NewReader(`{"sid":"SM2","status":"queued"}`)),
				Header:     make(http.Header),
			}, nil
		})}

		sender := NewWhatsAppOTPSender(accountSID, authToken, fromNumber, "", client, nil)
		if err := sender.Send("+919876543210", code); err != nil {
			t.Fatalf("Send() error = %v, want nil", err)
		}

		form, err := url.ParseQuery(capturedBody)
		if err != nil {
			t.Fatalf("parse form body: %v", err)
		}
		body := form.Get("Body")
		if body == "" {
			t.Error("Body should be non-empty when default template is used")
		}
		if !strings.Contains(body, code) {
			t.Errorf("Body = %q, want it to contain the code %q", body, code)
		}
	})
}
