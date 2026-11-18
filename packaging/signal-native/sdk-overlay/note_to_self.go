//go:build deploy_signal_native

package signal

import (
	"context"
	"errors"
	"time"

	sspb "github.com/thehappydinoa/signal-go/internal/proto/gen/signalservicepb"
	"github.com/thehappydinoa/signal-go/internal/store"
	"google.golang.org/protobuf/proto"
)

// SendNoteToSelf sends a linked-device sent-sync to the other devices of this
// account. A normal peer DataMessage is not the Note-to-Self wire format.
// This small extension is compiled only with Deploy's pinned native overlay.
func (c *Client) SendNoteToSelf(ctx context.Context, text string) (Receipt, error) {
	if text == "" || c.acct == nil || c.webc == nil || c.stores == nil {
		return Receipt{}, errors.New("note-to-self send dependencies unavailable")
	}
	ts := uint64(time.Now().UnixMilli())
	aci := c.acct.ACI
	body, err := proto.Marshal(&sspb.Content{Content: &sspb.Content_SyncMessage{SyncMessage: &sspb.SyncMessage{Content: &sspb.SyncMessage_Sent_{Sent: &sspb.SyncMessage_Sent{DestinationServiceId: &aci, Timestamp: &ts, Message: &sspb.DataMessage{Body: &text, Timestamp: &ts}}}}}})
	if err != nil {
		return Receipt{}, err
	}
	creds := c.credentials()
	addrs, err := c.discoverNoteToSelfSessions(ctx)
	if err != nil {
		return Receipt{}, err
	}
	others := func(input []store.Address) []store.Address {
		out := make([]store.Address, 0, len(input))
		for _, addr := range input {
			if addr.DeviceID != c.acct.DeviceID {
				out = append(out, addr)
			}
		}
		return out
	}
	addrs = others(addrs)
	if len(addrs) == 0 {
		return Receipt{}, errors.New("note-to-self requires another linked account device")
	}
	padded := padContent(body)
	opts := deliveryOpts{Urgent: true}
	req, err := c.buildSendRequest(ts, addrs, padded, opts)
	if err != nil {
		return Receipt{}, err
	}
	if _, err = c.webc.SendMessage(ctx, creds, aci, req); err != nil {
		// The pinned shared handler returns a retry only for definite 409/410
		// device-list conflicts. Lost/ambiguous submissions are never repeated.
		addrs, err = c.handleSendError(ctx, creds, aci, addrs, err)
		if err != nil {
			return Receipt{}, err
		}
		addrs = others(addrs)
		if len(addrs) == 0 {
			return Receipt{}, errors.New("note-to-self has no remaining destination device")
		}
		req, err = c.buildSendRequest(ts, addrs, padded, opts)
		if err != nil {
			return Receipt{}, err
		}
		if _, err = c.webc.SendMessage(ctx, creds, aci, req); err != nil {
			return Receipt{}, err
		}
	}
	return Receipt{Timestamp: time.UnixMilli(int64(ts)), RecipientACI: aci}, nil
}

func (c *Client) discoverNoteToSelfSessions(ctx context.Context) ([]store.Address, error) {
	resp, err := c.fetchPreKeyBundleDefensive(ctx, c.credentials(), c.acct.ACI, "*")
	if err != nil {
		return nil, err
	}
	var addresses []store.Address
	var ids []uint32
	for _, device := range resp.Devices {
		// Skip our own bundle before session creation as well as delivery.
		if device.DeviceID == c.acct.DeviceID {
			continue
		}
		addr := store.Address{ServiceID: c.acct.ACI, DeviceID: device.DeviceID}
		if _, err := c.stores.LoadSession(addr); err != nil {
			if !errors.Is(err, store.ErrRecordNotFound) {
				return nil, err
			}
			if err = c.processBundle(resp.IdentityKey, device, addr); err != nil {
				return nil, err
			}
		}
		addresses = append(addresses, addr)
		ids = append(ids, device.DeviceID)
	}
	c.mu.Lock()
	if c.knownDevices == nil {
		c.knownDevices = map[string][]uint32{}
	}
	c.knownDevices[c.acct.ACI] = ids
	c.mu.Unlock()
	return addresses, nil
}
