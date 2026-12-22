package bot

import "strings"

func buildReply(input, prefix string) string {
	lower := strings.ToLower(strings.TrimSpace(input))
	var body string
	switch lower {
	case "ping", "/ping", ".ping":
		body = "pong"
	case "halo", ".halo":
		body = "Halo! Ketik `.menu` untuk melihat daftar perintah."
	case "help", "/help", ".help", "menu", "/menu", ".menu":
		body = buildMenuFromSpecs(commandMetadata.commandSpecs())
	default:
		return ""
	}

	return applyPrefix(body, prefix)
}

func applyPrefix(body, prefix string) string {
	if prefix != "" {
		return prefix + " " + body
	}
	return body
}
