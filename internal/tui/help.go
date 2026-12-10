package tui

import (
	"fmt"
	"strings"
)

func HelpText() string {
	return fmt.Sprintf(strings.TrimLeft(`
%s
Lightweight WhatsApp API gateway written in Go
Usage: wago [OPTIONS]

Options:
	-t, --token <TOKEN>    Set superadmin token
	-d, --db <URL>         Set database URL (postgres/sqlite)
	-p, --port <PORT>      Set server port (default: 3451)
		--proxy <URL>      HTTP/HTTPS proxy for outbound WA media/http calls
		--healthcheck      Exit 0 if the local /health answers 200, else 1
	-h, --help             Show this help

	Examples:
	wago --token mysecrettoken
	wago --db sqlite://wago.db --token mytoken
	wago --db postgres://user:pass@localhost/wago --port 8080
`, "\n"), GetLogo())
}
