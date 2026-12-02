package mailer

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"
)

type ResendMailer struct {
	key    string //key is empty in .env
	from   string
	cl     *http.Client
	secret []byte
	log    *zap.Logger
}

type resendEmail struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
}

func NewResendMailer(log *zap.Logger, apikey, from string, secret []byte) *ResendMailer {
	return &ResendMailer{
		key:    apikey,
		from:   from,
		cl:     &http.Client{Timeout: 10 * time.Second},
		secret: secret,
		log:    log.With(zap.String("component", "mailer")),
	}
}

func (rm *ResendMailer) SendResetCode(ctx context.Context, to, code string) error {
	const op = "infrastructure/mailer/resend.go SendResetCode"
	subject := "Otta: password reset code"
	text := fmt.Sprintf(
		"Your password reset code: %s\n\n"+
			"Enter it on the website to set a new password. The code expires soon.\n\n"+
			"If you didn't request a password reset, just ignore this email.",
		code,
	)

	return rm.send(ctx, op, to, subject, text, code)
}

func (rm *ResendMailer) SendVerifyCode(ctx context.Context, to, code string) error {
	const op = "infrastructure/mailer/resend.go SendVerifyCode"

	subject := "Otta: confirm your email"
	text := fmt.Sprintf(
		"Your email verification code: %s\n\n"+
			"Enter it on the website to confirm your email.\n\n"+
			"If you didn't sign up for Otta, just ignore this email.",
		code,
	)

	return rm.send(ctx, op, to, subject, text, code)
}

func (rm *ResendMailer) send(ctx context.Context, op, to, subject, text, code string) error {

	payload, err := json.Marshal(resendEmail{
		From:    rm.from,
		To:      []string{to},
		Subject: subject,
		Text:    text,
	})
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}

	hashedCode := hashCode(code, op, to, rm.secret)

	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.resend.com/emails", bytes.NewBuffer(payload))
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	req.Header.Set("Authorization", "Bearer "+rm.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", hashedCode)

	res, err := rm.cl.Do(req)
	if err != nil {
		return fmt.Errorf("%s:%w", op, err)
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 || res.StatusCode < 200 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("%s: status %d: %s", op, res.StatusCode, body)
	}
	return nil
}

func hashCode(rawCode, op, to string, secret []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("idempotency:" + op + ":" + to + ":" + rawCode))
	return hex.EncodeToString(mac.Sum(nil))
}
