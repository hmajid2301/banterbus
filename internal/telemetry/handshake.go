package telemetry

import "strings"

type HandshakeFailureReason string

const (
	HandshakeFailureOriginRejected HandshakeFailureReason = "origin_rejected"
	HandshakeFailureUpgradeFailed  HandshakeFailureReason = "upgrade_failed"
	HandshakeFailureTLSError       HandshakeFailureReason = "tls_error"
	HandshakeFailureClosed         HandshakeFailureReason = "closed"
	HandshakeFailureOther          HandshakeFailureReason = "other"
)

func ClassifyHandshakeError(err error) HandshakeFailureReason {
	if err == nil {
		return HandshakeFailureOther
	}

	message := strings.ToLower(err.Error())

	switch {
	case strings.Contains(message, "origin ") ||
		strings.Contains(message, "origin:") ||
		strings.Contains(message, "forbidden"):
		return HandshakeFailureOriginRejected
	case strings.Contains(message, "tls") || strings.Contains(message, "certificate"):
		return HandshakeFailureTLSError
	case strings.Contains(message, "closed") ||
		strings.Contains(message, "broken pipe") ||
		strings.Contains(message, "connection reset") ||
		strings.Contains(message, "connection refused") ||
		strings.Contains(message, "eof"):
		return HandshakeFailureClosed
	case strings.Contains(message, "handshake") ||
		strings.Contains(message, "upgrade") ||
		strings.Contains(message, "malformed") ||
		strings.Contains(message, "hijack"):
		return HandshakeFailureUpgradeFailed
	default:
		return HandshakeFailureOther
	}
}
