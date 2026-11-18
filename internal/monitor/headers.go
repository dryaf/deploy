package monitor

import (
	"fmt"
	"strings"

	"github.com/dryaf/deploy/internal/safefs"
)

func parseHeaders(raw []byte) (map[string]string, error) {
	var headers map[string]string
	if err := safefs.DecodeJSON(raw, &headers, 16<<10); err != nil || len(headers) > 32 {
		return nil, fmt.Errorf("HTTP headers must be a bounded JSON object of strings")
	}
	for name, value := range headers {
		if name == "" || strings.ContainsAny(name, "()<>@,;:\\{}/[]?=\" \t") {
			return nil, fmt.Errorf("invalid private HTTP header name")
		}
		for _, b := range []byte(name) {
			if b <= 32 || b >= 127 {
				return nil, fmt.Errorf("invalid private HTTP header name")
			}
		}
		for _, b := range []byte(value) {
			if b < 32 && b != '\t' || b == 127 {
				return nil, fmt.Errorf("invalid private HTTP header value")
			}
		}
		switch strings.ToLower(name) {
		case "host", "content-length", "transfer-encoding", "connection", "proxy-authorization", "proxy-connection", "upgrade", "trailer", "expect":
			return nil, fmt.Errorf("unsupported private HTTP transport header")
		}
	}
	return headers, nil
}

func ValidateHeaders(raw []byte) error { _, err := parseHeaders(raw); return err }
