package fetch

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
)

type Kind string

const (
	InvalidURL  Kind = "invalid_url"
	Blocked     Kind = "blocked"
	DNS         Kind = "dns"
	TLS         Kind = "tls"
	Timeout     Kind = "timeout"
	Canceled    Kind = "canceled"
	Network     Kind = "network"
	Redirect    Kind = "redirect"
	HTTPStatus  Kind = "http_status"
	ContentType Kind = "content_type"
	TooLarge    Kind = "too_large"
)

// StatusCode is the last upstream status actually received, or zero.
type Error struct {
	Kind       Kind
	StatusCode int
	Cause      error
}

func (e *Error) Error() string {
	switch e.Kind {
	case InvalidURL:
		return "Enter an absolute HTTP or HTTPS URL without credentials."
	case Blocked:
		return "This destination is blocked. Only public network addresses are allowed."
	case DNS:
		return "We couldn't find this website. Check the address for typos and try again."
	case TLS:
		return "We couldn't connect securely to this website. Its security certificate may be invalid. Please try another website."
	case Timeout:
		return "The website took too long to respond. Please try again later."
	case Canceled:
		return "The page request was canceled."
	case Redirect:
		return "The website exceeded the limit of five redirects."
	case HTTPStatus:
		return "The website couldn't provide this page. Check the address or try again later."
	case ContentType:
		return "The response is not supported HTML content."
	case TooLarge:
		return "The page exceeds the 2 MiB decompressed response limit."
	default:
		return "We couldn't load this website. It may be temporarily unavailable. Please try again later."
	}
}

func (e *Error) Unwrap() error {
	return e.Cause
}

func classify(err error, status int) *Error {
	var known *Error
	if errors.As(err, &known) {
		return &Error{
			Kind:       known.Kind,
			StatusCode: status,
			Cause:      known.Cause,
		}
	}

	kind := Network

	var netErr net.Error
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var unknownCA x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	var recordErr tls.RecordHeaderError

	switch {
	case errors.Is(err, context.Canceled):
		kind = Canceled

	case errors.Is(err, context.DeadlineExceeded):
		kind = Timeout

	case errors.As(err, &netErr) && netErr.Timeout():
		kind = Timeout

	case errors.As(err, &dnsErr):
		kind = DNS

	case errors.As(err, &certErr),
		errors.As(err, &unknownCA),
		errors.As(err, &hostErr),
		errors.As(err, &invalidCert),
		errors.As(err, &recordErr):
		kind = TLS
	}

	return &Error{
		Kind:       kind,
		StatusCode: status,
		Cause:      err,
	}
}

// DiagnosticType returns a type name, not potentially sensitive error text.
func (e *Error) DiagnosticType() string {
	return fmt.Sprintf("%T", e.Cause)
}
