package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/inventory"
	"github.com/dryaf/deploy/internal/workerctl"
)

type restoreGuide struct {
	prompt   workerctl.Prompter
	out      io.Writer
	page     func(config.ServerConfig, string) (backup.ArchiveListing, error)
	download func(config.ServerConfig, backup.SnapshotReceipt, string, io.Writer) error
}

func (g restoreGuide) run(ctx context.Context, name string, server config.ServerConfig) error {
	if _, err := fmt.Fprintf(g.out, "Snapshots on %s (%s). Downloading a copy leaves the running database unchanged.\n", name, server.Host); err != nil {
		return err
	}
	cursor := ""
pages:
	for {
		list, err := g.page(server, cursor)
		if err != nil {
			return err
		}
		if len(list.Entries) == 0 {
			_, err = fmt.Fprintln(g.out, "No snapshots found. Check backup status before trying again.")
			return err
		}
		var menu strings.Builder
		for i, r := range list.Entries {
			warning := ""
			if v, ok := list.Verification[r.BackupID]; ok {
				if v.Definitive != nil && v.Definitive.ErrorKind != "" {
					warning = " · verification failed"
				} else if v.Last.ErrorKind != "" {
					warning = " · verification inconclusive"
				}
			}
			fmt.Fprintf(&menu, "%2d. %s  %s / %s  %.1f MiB%s\n", i+1, r.Header.Attempt.RequestedAt.Local().Format("2006-01-02 15:04 MST"), inventory.DisplayInventoryText(r.SourceAlias), inventory.DisplayInventoryText(r.Header.Attempt.Service), float64(r.Header.Size)/(1<<20), warning)
		}
		if _, err = io.WriteString(g.out, menu.String()); err != nil {
			return err
		}
		label := "Choose a number or q to cancel"
		if list.NextCursor != "" {
			label = "Choose a number, n for older snapshots or q to cancel"
		}
		var r backup.SnapshotReceipt
		for {
			answer, err := g.prompt.Ask(ctx, label+" [1]", false)
			if err != nil {
				return err
			}
			switch strings.ToLower(answer) {
			case "q", "quit":
				return nil
			case "n", "next":
				if list.NextCursor != "" {
					cursor = list.NextCursor
					continue pages
				}
			case "":
				answer = "1"
			}
			index, err := strconv.Atoi(answer)
			if err == nil && index >= 1 && index <= len(list.Entries) {
				r = list.Entries[index-1]
				break
			}
			fmt.Fprintln(g.out, "Choose a number shown above.")
		}
		if _, err = fmt.Fprintf(g.out, "Selected %s (%s)\n", inventory.DisplayInventoryText(r.Header.Attempt.Service), r.BackupID); err != nil {
			return err
		}
		for {
			dest, err := g.prompt.Ask(ctx, "New directory for the verified copy, or q to cancel [./restored]", false)
			if err != nil {
				return err
			}
			if strings.EqualFold(dest, "q") {
				return nil
			}
			if dest == "" {
				dest = "./restored"
			}
			if _, err = os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintln(g.out, "Choose a new directory. That path already exists or is inaccessible.")
				continue
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			return g.download(server, r, dest, g.out)
		}
	}
}
