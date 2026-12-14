package install

import (
	"fmt"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/provider"
	"github.com/dryaf/deploy/internal/notification/worker"
)

func validatePausedCommandDeliveryProviders(m ManagedManifest, before, after Runtime, destination bool) error {
	if !pausedCommandOwner(m, before, after) {
		return fmt.Errorf("provider changes require the original disabled unrecovered Telegram command owner")
	}
	if err := worker.ValidateEnrolledRoutesChange(before.Worker, after.Worker); err != nil {
		return err
	}
	old, next := *before.Telegram, *after.Telegram
	next.TokenFile = old.TokenFile
	if protocol.Hash(old) != protocol.Hash(next) {
		return fmt.Errorf("retain the admitted Telegram account/name; a new bot needs receiver admission")
	}
	for _, a := range []provider.TelegramAccount{*before.Telegram, *after.Telegram} {
		if err := provider.CheckTelegramAccount(a); err != nil {
			return err
		}
	}
	if len(before.Providers) != len(after.Providers) {
		return fmt.Errorf("retain provider presence and command reply dependencies")
	}
	changed := false
	for name, old := range before.Providers {
		next, ok := after.Providers[name]
		if !ok {
			return fmt.Errorf("provider removal requires retained reply disposition")
		}
		if name == "telegram" {
			if old.Conversation != nil || next.Conversation != nil || old.TokenFile != before.Telegram.TokenFile || next.TokenFile != after.Telegram.TokenFile {
				return fmt.Errorf("retain command audiences and one token for intake and alerts")
			}
			for _, p := range []provider.Profile{old, next} {
				if err := provider.CheckTelegramProfile(p); err != nil {
					return err
				}
			}
			if (old.Destination != next.Destination) != destination {
				return fmt.Errorf("review same-destination rotation separately from an alert destination change")
			}
			changed = old.TokenFile != next.TokenFile || old.ChatFile != next.ChatFile || old.Destination != next.Destination
			next.TokenFile, next.ChatFile, next.Destination = old.TokenFile, old.ChatFile, old.Destination
		}
		if protocol.Hash(old) != protocol.Hash(next) {
			return fmt.Errorf("provider update changed retained provider authority")
		}
	}
	want := after
	want.Telegram = before.Telegram
	want.Providers = before.Providers
	want.Worker.Routes = before.Worker.Routes
	if !changed || protocol.Hash(want) != protocol.Hash(before) {
		return fmt.Errorf("change only alert references/destination with the original receiver")
	}
	return nil
}
