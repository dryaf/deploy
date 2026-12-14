package workerctl

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/dryaf/deploy/internal/notification/signalaccount"
)

// In setup the first credential prompt is already private. Only an explicit
// request for a file switches to the existing path selector.
func askConfigurationInput(ctx context.Context, prompt Prompter, out io.Writer, edit *InventoryEdit, server, field string, guided bool) (string, error) {
	name := credentialName(field)
	label, help := configurationQuestion(field)
	if !guided || name == field {
		if help != "" {
			fmt.Fprintln(out, help)
		}
		answer, err := prompt.Ask(ctx, label, false)
		if err != nil || name == field || answer != "" && answer != "new" {
			return answer, err
		}
	}
	if edit.Mode&0200 == 0 {
		return "", fmt.Errorf("save a writable inventory before staging new credentials")
	}
	label = "Enter " + name + " (hidden)"
	if guided {
		label += " or type file"
	}
	recipient := strings.HasSuffix(field, "signal.recipient_file")
	if recipient {
		label += " [self]"
	}
	for {
		secret, err := prompt.Ask(ctx, label, true)
		if err != nil {
			return "", err
		}
		if guided && secret == "file" {
			return askConfigurationInput(ctx, prompt, out, edit, server, field, false)
		}
		if strings.TrimSpace(secret) == "" {
			if !recipient {
				fmt.Fprintln(out, "A value is required.")
				continue
			}
			secret = "self"
		}
		if err := validateConfigurationValue(field, secret); err != nil {
			fmt.Fprintln(out, "Enter self, an international +country-code phone number, or an approved ACI UUID. Signal usernames are not supported.")
			continue
		}
		keys := strings.Split(field, ".")
		path, err := StageCredentialInput(edit.File, server, keys[len(keys)-2], keys[len(keys)-1], []byte(secret))
		if err != nil {
			return "", err
		}
		return "local:" + path, nil
	}
}

func credentialName(field string) string {
	for suffix, name := range map[string]string{
		"telegram.token_file":   "Telegram bot token",
		"telegram.chat_id_file": "Telegram destination chat ID",
		"signal.account_file":   "Signal account phone number or ACI UUID",
		"signal.recipient_file": "Signal recipient (self, +phone number or ACI UUID)",
	} {
		if strings.HasSuffix(field, suffix) {
			return name
		}
	}
	return field
}

func validateConfigurationValue(field, value string) error {
	if strings.HasSuffix(field, "signal.recipient_file") {
		return signalaccount.ValidateRecipientSelector(strings.TrimSpace(value))
	}
	return nil
}

func configurationQuestion(field string) (string, string) {
	switch field {
	case "notification_worker.providers":
		return "Send alerts with (telegram, signal, or telegram,signal)", "Signal uses a linked device; choose self for your linked account or a recipient phone number. Telegram uses a bot token and chat ID."
	case "monitor_worker.targets":
		return "Servers to monitor (inventory names, comma separated)", "The Pi monitors its own CPU, memory and root filesystem by default. Remote observations use separately restricted read-only SSH keys."
	case "backup_worker.sources":
		return "Servers to back up (inventory names, comma separated)", "Choose source names from server.yaml. Each application's SQLite database must also opt into backups."
	case "notification_worker.providers.telegram.bot_name":
		return "Telegram bot username (without @)", ""
	case "notification_worker.routes.alerts.primary":
		return "Primary notification provider (telegram or signal)", "The other configured provider will be saved as the fallback."
	}
	name := credentialName(field)
	help := "Press Enter (or type new) to enter the value privately. Use local:PATH for a file on this computer, or an absolute/~/path for an existing private file on the worker."
	if strings.HasSuffix(field, "signal.account_file") {
		help = "Use the phone number (including country code) or ACI UUID of the Signal account you will link.\n" + help
	}
	if strings.HasSuffix(field, "signal.recipient_file") {
		help = "Use self to send to your linked account, an international +country-code phone number, or an approved ACI UUID. Phone lookup happens once during setup; sends retain the resolved identity. Phone/self values need new or local:PATH input. Existing worker files must contain an ACI UUID.\n" + help
	}
	return name + " (new / local:PATH / worker file) [new]", help
}
