# Implementation Plan — Twilio WhatsApp OTP delivery channel

Add a new OTP delivery transport selectable via `OTP_PROVIDER=whatsapp`, delivering the
code over WhatsApp using Twilio's existing Messages REST API. This ADDS a channel; the
existing SMS path (`OTP_PROVIDER=twilio`) stays fully intact. Work directly in the repo
(no worktree).

Design decisions (grounded in the code I read):
- Reuse the `OTPSender` interface (`Enabled()`, `Send(phone, code string) error`) from
  `internal/modules/auth/otp_service.go`; the WhatsApp sender is just another transport.
- Model `WhatsAppOTPSender` closely on `TwilioOTPSender` in `otp_sender_twilio.go`: same
  endpoint, same HTTP Basic auth, same form-encoded POST, same non-2xx Twilio-error
  decoding, same no-secrets/no-code logging. The only functional difference is prefixing
  BOTH `From` and `To` with `whatsapp:` on top of E.164 normalization.
- Reuse the package-level `toE164` helper (same `auth` package) — do NOT duplicate it.
  WhatsApp has no messaging-service-SID path, so the sender takes only a from number.
- `WhatsAppEnabled()` requires account SID + auth token + a WhatsApp from number
  (messaging service SID is not used for the WhatsApp sandbox/number flow).

Project build/test commands (from Makefile): `make fmt` (gofmt -w .), `make test`
(`go test $(go list ./...)`), and `go build ./...`.

---

- [ ] 1. Add WhatsApp config fields and the `WhatsAppEnabled()` helper.
      In `internal/config/config.go`: add struct fields `TwilioWhatsAppFromNumber string`
      and `OTPWhatsAppTemplate string` (place them alongside the existing Twilio/OTP
      fields). In `Load()`, populate `TwilioWhatsAppFromNumber: os.Getenv("TWILIO_WHATSAPP_FROM_NUMBER")`
      and `OTPWhatsAppTemplate: getEnv("OTP_WHATSAPP_TEMPLATE", "Your Go Connect verification code is {code}. It expires in a few minutes.")`.
      Add helper `func (c *Config) WhatsAppEnabled() bool { return c.TwilioAccountSID != "" && c.TwilioAuthToken != "" && c.TwilioWhatsAppFromNumber != "" }`
      next to `TwilioEnabled()`. Leave every existing field and helper untouched.
      Files: internal/config/config.go
      Verify: `go build ./...` compiles.

- [ ] 2. Create the WhatsApp OTP sender.
      Create `internal/modules/auth/otp_sender_whatsapp.go` in package `auth`, modeled on
      `otp_sender_twilio.go`. Define `const whatsappDefaultTemplate = "Your Go Connect verification code is {code}. It expires in a few minutes."`
      and a `const whatsappPrefix = "whatsapp:"`. Define `type WhatsAppOTPSender struct` with
      fields `accountSID, authToken, fromNumber, template string`, `client *http.Client`,
      `log *slog.Logger`. Constructor
      `func NewWhatsAppOTPSender(accountSID, authToken, fromNumber, template string, client *http.Client, log *slog.Logger) *WhatsAppOTPSender`:
      nil client defaults to `&http.Client{Timeout: 10 * time.Second}`; empty/whitespace
      template defaults to `whatsappDefaultTemplate` (match the twilio `strings.TrimSpace`
      check). `Enabled()` returns `true`. `Send(phone, code string) error`: compute
      `to := whatsappPrefix + toE164(phone)` and `from := whatsappPrefix + toE164(s.fromNumber)`
      (REUSE the existing `toE164`; apply the `whatsapp:` prefix once, after normalization —
      do not mangle the `+`), `body := strings.ReplaceAll(s.template, "{code}", code)`; build
      `url.Values` with `To`, `Body`, `From` (no MessagingServiceSid path); POST
      form-encoded to `https://api.twilio.com/2010-04-01/Accounts/%s/Messages.json` with
      `req.SetBasicAuth(s.accountSID, s.authToken)` and
      `Content-Type: application/x-www-form-urlencoded`; on non-2xx read a limited body,
      decode `{"code":..,"message":".."}`, log provider failure at Warn (status +
      twilio_code only, never the code/secret), and return the same wrapped-error shape as
      twilio; on success log a Debug breadcrumb with the destination only (never the OTP
      code). Add a doc comment noting production WhatsApp requires a Twilio-approved
      message template and that the sandbox from-number is `whatsapp:+14155238886`.
      Files: internal/modules/auth/otp_sender_whatsapp.go
      Verify: `go build ./...` compiles; `go vet ./internal/modules/auth/` is clean.

- [ ] 3. Wire the `whatsapp` provider case into the server OTP switch.
      In `internal/app/server.go`, in the
      `switch strings.ToLower(strings.TrimSpace(cfg.OTPProvider))` block (currently the
      `twilio` and `email` cases, ~lines 99-123), add a new case AFTER the `twilio` case
      and BEFORE `email` (any position in the switch is fine; keep it next to `twilio`):
      ```go
      case "whatsapp":
          if cfg.WhatsAppEnabled() {
              otpSender = auth.NewWhatsAppOTPSender(cfg.TwilioAccountSID, cfg.TwilioAuthToken, cfg.TwilioWhatsAppFromNumber, cfg.OTPWhatsAppTemplate, nil, log)
              otpProviderName = "whatsapp"
          } else {
              log.Warn("OTP_PROVIDER=whatsapp but WhatsApp/Twilio is not configured; falling back to dev/noop")
          }
      ```
      Do not touch the existing `twilio`/`email` cases, the `otpSender == nil` fallback, the
      `log.Info("otp delivery provider selected", ...)` line, or the `auth.WithOTPSender(otpSender)`
      wiring — the new case plugs into them unchanged.
      Files: internal/app/server.go
      Verify: `go build ./...` compiles.

- [ ] 4. Add the WhatsApp sender unit test.
      Create `internal/modules/auth/otp_sender_whatsapp_test.go` in package `auth`,
      mirroring `otp_sender_twilio_test.go`. Reuse the existing `roundTripFunc`
      RoundTripper (same package — do NOT redeclare it) to capture the request with no
      network. Cover: (a) success — assert the URL path contains the account SID and ends
      with `/Messages.json`, Basic auth user/pass match SID/token, and the parsed form has
      `To == "whatsapp:+919876543210"`, `From == "whatsapp:+15551234567"` (from a
      `+15551234567` constructor fromNumber), and `Body` contains the code; (b) non-2xx
      (e.g. 400 with `{"code":63016,"message":"..."}`) returns a non-nil error whose message
      contains the HTTP status but NOT the OTP code and NOT the auth token; (c) default
      template applied when constructed with an empty template string (assert the sent
      `Body` is non-empty and contains the code). Use an injected `*http.Client{Transport: roundTripFunc(...)}`,
      a `nil` logger, and sample numbers like the twilio test.
      Files: internal/modules/auth/otp_sender_whatsapp_test.go
      Verify: `go test ./internal/modules/auth/` passes (new WhatsApp test + existing tests green).

- [ ] 5. Add config tests for WhatsApp.
      In `internal/config/config_test.go` add `TestWhatsAppEnabled` as a table test mirroring
      `TestTwilioEnabled`: cases for all-empty (false), SID+token+whatsapp-from (true),
      SID+token only / missing whatsapp-from (false), and missing token (false), building
      `Config{...}` literals and asserting `cfg.WhatsAppEnabled()`. Also add
      `TestLoadOTPWhatsAppTemplateDefault` mirroring `TestLoadOTPSMSTemplateDefault`:
      `t.Setenv` the required `DATABASE_URL`/`JWT_ACCESS_SECRET`/`JWT_REFRESH_SECRET`,
      `os.Unsetenv("OTP_WHATSAPP_TEMPLATE")`, call `Load()`, and assert
      `cfg.OTPWhatsAppTemplate` is non-empty and contains `{code}`.
      Files: internal/config/config_test.go
      Verify: `go test ./internal/config/` passes.

- [ ] 6. Document the new env keys in `.env.example`.
      In `internal/.env.example` → actually the repo-root `.env.example`: update the
      `# --- OTP SMS provider ---` note to mention `OTP_PROVIDER=whatsapp` as a valid value,
      and add a new commented block near the Twilio block with
      `# TWILIO_WHATSAPP_FROM_NUMBER=whatsapp sandbox is +14155238886` and
      `# OTP_WHATSAPP_TEMPLATE=Your Go Connect verification code is {code}. It expires in a few minutes.`
      plus a one-line note that production WhatsApp requires a Twilio-approved message
      template and that `TWILIO_ACCOUNT_SID`/`TWILIO_AUTH_TOKEN` are shared with the SMS
      sender. Keep all commented (no real values).
      Files: .env.example
      Verify: visual read — new keys present and commented; no uncommented secrets added.

- [ ] 7. Add empty placeholders to `.env`.
      In `.env`, near the existing Twilio block, add `TWILIO_WHATSAPP_FROM_NUMBER=` and
      `OTP_WHATSAPP_TEMPLATE=` with EMPTY values. Do NOT change `OTP_PROVIDER=twilio`
      (leave it exactly as-is) and do NOT modify any existing MSG91/Razorpay/SMTP/Twilio
      values.
      Files: .env
      Verify: `make fmt && make test` still loads config fine; `.env` diff shows only the
      two added empty keys.

- [ ] 8. Document the `whatsapp` option in the features doc.
      In `docs/IMPLEMENTED_FEATURES.md`, under "### OTP delivery (pluggable via `OTP_PROVIDER`)",
      add a `whatsapp` bullet after the `twilio` bullet: WhatsApp via the same Twilio
      Messages REST API (`net/http`, no SDK); requires `TWILIO_ACCOUNT_SID`,
      `TWILIO_AUTH_TOKEN`, and `TWILIO_WHATSAPP_FROM_NUMBER`; `OTP_WHATSAPP_TEMPLATE`
      substitutes the code into `{code}`; both From and To are prefixed `whatsapp:`;
      production requires a Twilio-approved template, sandbox from-number is
      `whatsapp:+14155238886`.
      Files: docs/IMPLEMENTED_FEATURES.md
      Verify: visual read — the whatsapp option is described alongside twilio/email.

- [ ] 9. Final full verification.
      Run the project's formatter, build, and full test suite to confirm nothing regressed
      and the new code/tests pass.
      Files: (none)
      Verify: `make fmt` leaves no reformat diff in the new/edited Go files; `go build ./...`
      succeeds; `make test` passes with all `internal/config` and `internal/modules/auth`
      tests green (including the existing twilio SMS tests, confirming SMS is unaffected).

## Notes / assumptions
- `WhatsAppEnabled()` intentionally does NOT consider `TwilioMessagingServiceSID`: the
  WhatsApp sandbox and typical WhatsApp sender flow use a from number, and the task
  specifies the three-field check (SID + token + WhatsApp from number).
- The `.env.example` path is the repository root `.env.example` (the file I read), not a
  nested one.
