package mail

import (
	"fmt"
	"log/slog"
)

const redacted = "[REDACTED]"

// String renders the config without its password, so %v, %+v and %s never
// leak SMTP credentials into logs.
func (c SMTPConfig) String() string {
	pw := ""
	if c.Password != "" {
		pw = redacted
	}
	return fmt.Sprintf("SMTPConfig{Host:%s Port:%d Username:%s Password:%s Encryption:%s}",
		c.Host, c.Port, c.Username, pw, c.Encryption)
}

// GoString keeps %#v redacted too.
func (c SMTPConfig) GoString() string { return c.String() }

// LogValue keeps log/slog output redacted.
func (c SMTPConfig) LogValue() slog.Value {
	pw := ""
	if c.Password != "" {
		pw = redacted
	}
	return slog.GroupValue(
		slog.String("host", c.Host),
		slog.Int("port", c.Port),
		slog.String("username", c.Username),
		slog.String("password", pw),
		slog.String("encryption", string(c.Encryption)),
	)
}

var _ slog.LogValuer = SMTPConfig{}
