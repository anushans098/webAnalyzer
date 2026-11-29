package web

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

const maxURLLength = 2048

func validateURL(raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("Enter a URL.")
	}

	if len(raw) > maxURLLength {
		return nil, errors.New("The URL must not exceed 2048 bytes.")
	}

	// Literal whitespace is not permitted. Encoded spaces such as %20 are valid.
	if strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return nil, errors.New("Enter exactly one URL without spaces or line breaks.")
	}

	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("Enter a valid URL.")
	}

	u.Scheme = strings.ToLower(u.Scheme)

	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("The URL must start with http:// or https://.")
	}

	if u.Opaque != "" || u.Host == "" {
		return nil, errors.New("Enter an absolute URL with a hostname.")
	}

	if u.User != nil {
		return nil, errors.New("URLs containing usernames or passwords are not allowed.")
	}

	host := u.Hostname()
	if host == "" {
		return nil, errors.New("Enter a URL with a valid hostname.")
	}

	if strings.HasPrefix(u.Host, "[") {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() || addr.Zone() != "" {
			return nil, errors.New("Enter a valid IPv6 address without a zone identifier.")
		}
	} else if !validHostname(host) {
		return nil, errors.New("Enter a URL with a valid hostname.")
	}

	// URL.Port returns an empty string for both no port and an empty port.
	if strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("The URL port cannot be empty.")
	}

	if port := u.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return nil, errors.New("The URL port must be between 1 and 65535.")
		}
	}

	return u, nil
}

func validHostname(host string) bool {
	// A final dot is valid in a fully qualified DNS name.
	host = strings.TrimSuffix(host, ".")

	if len(host) == 0 || len(host) > 253 {
		return false
	}

	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}

		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}

		for _, char := range label {
			if !((char >= 'a' && char <= 'z') ||
				(char >= 'A' && char <= 'Z') ||
				(char >= '0' && char <= '9') ||
				char == '-') {
				return false
			}
		}
	}

	return true
}
