package telemetry_test

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/gobwas/ws"
	"github.com/stretchr/testify/assert"

	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
)

func TestClassifyHandshakeError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want telemetry.HandshakeFailureReason
	}{
		{name: "nil error", err: nil, want: telemetry.HandshakeFailureOther},
		{name: "origin rejected sentinel", err: errors.New("origin rejected"), want: telemetry.HandshakeFailureOriginRejected},
		{name: "forbidden", err: errors.New("Forbidden"), want: telemetry.HandshakeFailureOriginRejected},
		{
			name: "origin mismatch",
			err:  errors.New("request origin https://evil.example does not match host"),
			want: telemetry.HandshakeFailureOriginRejected,
		},
		{name: "upgrade bad method", err: ws.ErrHandshakeBadMethod, want: telemetry.HandshakeFailureUpgradeFailed},
		{name: "upgrade malformed request", err: ws.ErrMalformedRequest, want: telemetry.HandshakeFailureUpgradeFailed},
		{name: "upgrade not hijacker", err: ws.ErrNotHijacker, want: telemetry.HandshakeFailureUpgradeFailed},
		{name: "upgrade bad header", err: ws.ErrHandshakeBadSecVersion, want: telemetry.HandshakeFailureUpgradeFailed},
		{name: "upgrade bad host", err: ws.ErrHandshakeBadHost, want: telemetry.HandshakeFailureUpgradeFailed},
		{
			name: "tls record",
			err:  errors.New("tls: first record does not look like a TLS handshake"),
			want: telemetry.HandshakeFailureTLSError,
		},
		{name: "tls certificate", err: errors.New("remote error: tls: bad certificate"), want: telemetry.HandshakeFailureTLSError},
		{name: "connection closed", err: errors.New("connection closed"), want: telemetry.HandshakeFailureClosed},
		{name: "net closed", err: errors.New("use of closed network connection"), want: telemetry.HandshakeFailureClosed},
		{name: "eof", err: io.EOF, want: telemetry.HandshakeFailureClosed},
		{name: "broken pipe", err: errors.New("write tcp 127.0.0.1: broken pipe"), want: telemetry.HandshakeFailureClosed},
		{name: "connection reset", err: errors.New("read tcp: connection reset by peer"), want: telemetry.HandshakeFailureClosed},
		{name: "original is not origin", err: errors.New("original request failed"), want: telemetry.HandshakeFailureOther},
		{name: "unknown", err: errors.New("mysterious failure"), want: telemetry.HandshakeFailureOther},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, telemetry.ClassifyHandshakeError(test.err))
		})
	}
}

func TestClassifyHandshakeErrorIsBounded(t *testing.T) {
	t.Parallel()

	allowed := []telemetry.HandshakeFailureReason{
		telemetry.HandshakeFailureOriginRejected,
		telemetry.HandshakeFailureUpgradeFailed,
		telemetry.HandshakeFailureTLSError,
		telemetry.HandshakeFailureClosed,
		telemetry.HandshakeFailureOther,
	}

	samples := []string{
		"origin rejected for tab 1",
		"origin rejected for tab 2",
		"handshake error: bad header number 1",
		"handshake error: bad header number 2",
		"tls alert 1",
		"tls alert 2",
		"connection closed 1",
		"connection closed 2",
		"mystery failure 1",
		"mystery failure 2",
	}

	seen := make(map[telemetry.HandshakeFailureReason]bool, len(allowed))

	for _, sample := range samples {
		reason := telemetry.ClassifyHandshakeError(errors.New(sample))

		assert.Containsf(t, allowed, reason, "reason for %q escaped the enum", sample)
		assert.NotEqualf(t, sample, string(reason), "raw error string leaked into the label for %q", sample)

		seen[reason] = true
	}

	for _, reason := range allowed {
		assert.Truef(t, seen[reason], "enum value %q is unreachable", reason)
	}
}

func TestHandshakeFailureReasonCardinality(t *testing.T) {
	t.Parallel()

	reasons := make(map[telemetry.HandshakeFailureReason]struct{})

	for i := range 500 {
		for _, sample := range []string{
			fmt.Sprintf("origin rejected variant %d", i),
			fmt.Sprintf("handshake error: bad header variant %d", i),
			fmt.Sprintf("tls alert variant %d", i),
			fmt.Sprintf("connection closed variant %d", i),
			fmt.Sprintf("unknown failure variant %d", i),
		} {
			reasons[telemetry.ClassifyHandshakeError(errors.New(sample))] = struct{}{}
		}
	}

	assert.Len(t, reasons, 5, "classifier produced unbounded reasons: %v", reasons)
}
