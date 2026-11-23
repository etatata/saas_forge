package identity

import (
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"os"
)

// ConfigFromEnv reads only named settings. Callers must not log values or dump env.
func ConfigFromEnv() (Config, error) {
	key, err := hex.DecodeString(os.Getenv("IDENTITY_KEY_HEX"))
	if err != nil || len(key) != 32 {
		return Config{}, errors.New("IDENTITY_KEY_HEX must contain a 32-byte encryption key")
	}
	c := Config{Key: key, MerchantOrigin: os.Getenv("MERCHANT_ORIGIN"), AdminOrigin: os.Getenv("ADMIN_ORIGIN")}
	if !validOrigin(c.MerchantOrigin) || !validOrigin(c.AdminOrigin) || c.MerchantOrigin == c.AdminOrigin {
		return Config{}, errors.New("distinct MERCHANT_ORIGIN and ADMIN_ORIGIN are required")
	}
	mode, directory := os.Getenv("PROFILE_DEV_MODE"), os.Getenv("DEV_AVATAR_DIR")
	if mode != "" && mode != "true" {
		return Config{}, errors.New("PROFILE_DEV_MODE must be true or unset")
	}
	if directory != "" && mode != "true" {
		return Config{}, errors.New("avatar directory requires explicit development mode")
	}
	if mode == "true" {
		origin, _ := url.Parse(c.MerchantOrigin)
		host := origin.Hostname()
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return Config{}, errors.New("developer avatar storage requires a loopback merchant origin")
		}
		store, err := NewLocalAvatarStore(directory)
		if err != nil {
			return Config{}, err
		}
		c.AvatarStore = store
	}

	resendKey, resendFrom := os.Getenv("RESEND_API_KEY"), os.Getenv("RESEND_FROM_EMAIL")
	if (resendKey == "") != (resendFrom == "") {
		return Config{}, errors.New("RESEND_API_KEY and RESEND_FROM_EMAIL must be configured together")
	}
	if resendKey != "" {
		if _, err := normalizedSender(resendFrom); err != nil {
			return Config{}, errors.New("RESEND_FROM_EMAIL must be a valid email")
		}
		c.Sender = &ResendSender{APIKey: resendKey, From: resendFrom}
		return c, nil
	}
	if addr := os.Getenv("SMTP_ADDR"); addr != "" {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			return Config{}, errors.New("SMTP_ADDR must be host:port")
		}
		from, err := normalizedEmail(os.Getenv("SMTP_FROM"))
		if err != nil {
			return Config{}, errors.New("SMTP_FROM is required with SMTP_ADDR")
		}
		c.Sender = &SMTPSender{Addr: addr, From: from, Username: os.Getenv("SMTP_USERNAME"), Password: os.Getenv("SMTP_PASSWORD")}
	}
	return c, nil
}
