package tui

import (
	"fmt"
	"strings"
)

func HelpText() string {
	return fmt.Sprintf(strings.TrimLeft(`
%s
WhatsApp REST API Gateway
Usage: waxum [OPTIONS]

Options:
	-t, --token <TOKEN>    Set superadmin token
	-d, --db <URL>         Set database URL (postgres/sqlite)
	-p, --port <PORT>      Set server port (default: 3451)
		--proxy <URL>      HTTP/HTTPS proxy for outbound WA media/http calls
		--healthcheck      Exit 0 if the local /health answers 200, else 1
	-h, --help             Show this help

	Examples:
	waxum --token mysecrettoken
	waxum --db sqlite://waxum.db --token mytoken
	waxum --db postgres://user:pass@localhost/waxum --port 8080
`, "\n"), GetLogo())
}
