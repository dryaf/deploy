//go:build deploy_signal_native

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/thehappydinoa/signal-go/pkg/signal"
)

type relinkRecord struct {
	Version   int    `json:"version"`
	Operation string `json:"operation"`
	Account   string `json:"account"`
	Name      string `json:"name"`
	Phase     string `json:"phase"`
}

func relink(ctx context.Context, v invocation, out io.Writer) error {
	if !regexp.MustCompile(`^n-[0-9a-f]{32}$`).MatchString(v.operation) || (!aciPattern.MatchString(v.account) && !regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`).MatchString(v.account)) {
		return errors.New("invalid relink identity")
	}
	canonical, err := filepath.EvalSymlinks(v.dir)
	if err != nil || canonical != v.dir {
		return errors.New("unsafe relink path")
	}
	root, err := os.OpenRoot(v.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil || !private(info, true) {
		return errors.New("unsafe relink directory")
	}
	guard, err := root.OpenFile("deploy-native-relink.lock", os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer guard.Close()
	info, err = guard.Stat()
	if err != nil || !private(info, false) {
		return errors.New("unsafe relink lease")
	}
	if err = syscall.Flock(int(guard.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("relink already running")
	}
	name := "deploy-native-relink-" + v.operation + ".json"
	wanted := relinkRecord{Version: 1, Operation: v.operation, Account: v.account, Name: v.name, Phase: "prepared"}
	var record relinkRecord
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if os.IsNotExist(err) {
		record = wanted
		if err = writeRelink(root, name, record, false); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		info, err = file.Stat()
		if err != nil || !private(info, false) {
			file.Close()
			return errors.New("unsafe relink record")
		}
		decoder := json.NewDecoder(io.LimitReader(file, 4097))
		decoder.DisallowUnknownFields()
		err = decoder.Decode(&record)
		file.Close()
		if err != nil {
			return err
		}
	}
	if record.Version != 1 || record.Operation != v.operation || record.Account != v.account || record.Name != v.name {
		return errors.New("relink operation changed")
	}
	if record.Phase == "prepared" {
		// The parent coordinator owns the account lease. Also prove the old
		// native database has no surviving child before moving it intact.
		old, err := root.OpenFile("libsignal-v1/lock", os.O_RDWR|syscall.O_NOFOLLOW, 0)
		if err == nil {
			defer old.Close()
			info, e := old.Stat()
			if e != nil || !private(info, false) {
				return errors.New("unsafe old native lease")
			}
			if err = syscall.Flock(int(old.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
				return errors.New("old native account still running")
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		archive := "deploy-native-archive-" + v.operation
		if _, err = root.Lstat(archive); os.IsNotExist(err) {
			if _, e := root.Lstat("libsignal-v1"); e == nil {
				if err = root.Rename("libsignal-v1", archive); err != nil {
					return err
				}
			} else if !os.IsNotExist(e) {
				return e
			}
		} else if err != nil {
			return err
		}
		if err = syncRoot(root); err != nil {
			return err
		}
		record.Phase = "archived"
		if err = writeRelink(root, name, record, true); err != nil {
			return err
		}
	}
	state, err := openState(v.dir, true)
	if err != nil {
		return err
	}
	defer state.Close()
	if record.Phase == "complete" {
		a, err := state.db.LoadAccount()
		if err != nil {
			return err
		}
		return validateAccount(a, v.account)
	}
	if record.Phase == "started" {
		// A lost response never repeats linking. A fully persisted matching
		// account may finish publication; otherwise the operation stays fenced.
		a, err := state.db.LoadAccount()
		if err != nil || validateAccount(a, v.account) != nil {
			return errors.New("relink outcome unconfirmed; review linked devices before a new operation")
		}
		if !state.complete {
			if err = state.completeLink(); err != nil {
				return err
			}
		}
	} else if record.Phase == "archived" {
		if err = state.startLink(); err != nil {
			return err
		}
		record.Phase = "started"
		if err = writeRelink(root, name, record, true); err != nil {
			return err
		}
		_, err = linkDevice(ctx, signal.LinkOptions{Store: state.db, SignalStores: state.db.SignalStores(), DeviceName: v.name, LinkAndSync: false, OnURL: func(uri string) error { return printLink(out, uri) }})
		if err != nil {
			return err
		}
		a, err := state.db.LoadAccount()
		if err != nil {
			return err
		}
		if err = validateAccount(a, v.account); err != nil {
			return err
		}
		if err = state.completeLink(); err != nil {
			return err
		}
	} else {
		return errors.New("unsupported relink phase")
	}
	record.Phase = "complete"
	return writeRelink(root, name, record, true)
}

func syncRoot(root *os.Root) error {
	f, err := root.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func writeRelink(root *os.Root, name string, record relinkRecord, replace bool) error {
	if !replace {
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		err = json.NewEncoder(f).Encode(record)
		if err == nil {
			err = f.Sync()
		}
		f.Close()
		if err != nil {
			return err
		}
		return syncRoot(root)
	}
	tmp := name + ".pending"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		if err = root.Remove(tmp); err != nil {
			return err
		}
		f, err = root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	}
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	if err = json.NewEncoder(f).Encode(record); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = root.Rename(tmp, name); err != nil {
		return fmt.Errorf("relink publication failed")
	}
	return syncRoot(root)
}
