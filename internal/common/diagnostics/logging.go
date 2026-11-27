package diagnostics

import (
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
)

func LogAttr(groups []string, attr slog.Attr) slog.Attr {
	for _, group := range groups {
		if sensitiveKey(group) {
			return slog.String(attr.Key, Redacted)
		}
	}
	attr.Value = attr.Value.Resolve()
	if sensitiveKey(attr.Key) {
		return slog.String(attr.Key, Redacted)
	}
	switch attr.Value.Kind() {
	case slog.KindString:
		attr.Value = slog.StringValue(Text(attr.Value.String()))
	case slog.KindAny:
		if _, ok := attr.Value.Any().([]byte); ok {
			attr.Value = slog.StringValue(Redacted)
		} else {
			attr.Value = slog.StringValue(Text(fmt.Sprint(attr.Value.Any())))
		}
	}
	return attr
}

type LogWriter struct{ Output io.Writer }

func (w LogWriter) Write(p []byte) (int, error) {
	text := Text(string(p))
	if text == Redacted {
		text += "\n"
	}
	_, err := io.WriteString(w.Output, text)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// Configure before loading config so parse errors cannot print credentials.
func ConfigureLogging() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{ReplaceAttr: LogAttr})))
	log.SetOutput(LogWriter{Output: os.Stderr})
}
